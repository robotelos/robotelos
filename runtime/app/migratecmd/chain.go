// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package migratecmd is the robotelos-migrate command: it applies, inspects, repairs and creates the SQL
// migrations, and prepares the NOBYPASSRLS login roles. It carries the engine, control and data chains
// embedded, so it works from any directory.
package migratecmd

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/robotelos/robotelos/runtime/internal/migrate"
)

// dirEnv names a directory, or a path list, of migrations on disk. The Helm charts set it
// ("/migrations/app:/migrations/data" for the data database, "/migrations/data" for the fleet agent).
const dirEnv = "ROBOTELOS_MIGRATIONS_DIR"

// chainDirs maps a chain name to its directory: inside the embedded file system and, relative to the
// repository root, on disk (for "new").
var chainDirs = map[string]struct{ embedded, disk string }{
	"engine":  {"migrations", "db/migrations"},
	"control": {"control/migrations", "db/control/migrations"},
	"data":    {"data/migrations", "db/data/migrations"},
}

// resolveChain returns the migrations to work on.
//
//   - envDir set: read from disk exactly as before (a directory or a path list); a chain name is an error.
//   - a chain name: that chain alone, from the embedded copy.
//   - neither: the engine chain and the control chain together, from the embedded copy. This is what one
//     installation with a single database applies. The data chain is never part of it: it shares version
//     numbers with the control chain, and every database keeps one ledger. The data database of the data plane
//     takes the engine chain and the data chain by name, one after the other (refuseMixedChains).
func resolveChain(embedded fs.FS, chain, envDir string) ([]migrate.Migration, error) {
	if envDir != "" {
		if chain != "" {
			return nil, fmt.Errorf("give a chain name (%s) or %s, not both", chain, dirEnv)
		}
		return migrate.LoadDirs(filepath.SplitList(envDir)...)
	}
	if chain == "" {
		return migrate.LoadInstanceFS(embedded, chainDirs["engine"].embedded)
	}
	c, ok := chainDirs[chain]
	if !ok {
		return nil, errors.New("unknown chain " + chain + ": use engine, control or data")
	}
	return migrate.LoadFS(embedded, c.embedded)
}

// selectedChains are the embedded chains a command works on: the named chain, or the engine chain with the control
// chain when no chain is named.
func selectedChains(chain string) []string {
	if chain == "" {
		return []string{"engine", "control"}
	}
	return []string{chain}
}

// recordedChains returns, per embedded chain, the recorded versions whose version and checksum are a file of that
// chain. The checksum matters: the control chain and the data chain use five version numbers each.
func recordedChains(embedded fs.FS, recorded map[string]string) map[string][]string {
	out := map[string][]string{}
	for name, c := range chainDirs {
		ms, err := migrate.LoadFS(embedded, c.embedded)
		if err != nil {
			continue
		}
		for _, m := range ms {
			if sum, ok := recorded[m.Version]; ok && sum == m.Checksum {
				out[name] = append(out[name], m.Version)
			}
		}
	}
	return out
}

// sharedChainVersions are the versions that both the control chain and the data chain use.
func sharedChainVersions(embedded fs.FS) []string {
	control, _ := migrate.LoadFS(embedded, chainDirs["control"].embedded)
	data, _ := migrate.LoadFS(embedded, chainDirs["data"].embedded)
	inControl := map[string]bool{}
	for _, m := range control {
		inControl[m.Version] = true
	}
	var shared []string
	for _, m := range data {
		if inControl[m.Version] {
			shared = append(shared, m.Version)
		}
	}
	return shared
}

// refuseMixedChains refuses a command that would bring the control chain and the data chain into one ledger. The
// ledger is one table per database, keyed by version, and the two chains share version numbers. The engine chain
// shares none with either, so a database holds the engine chain with the control chain (one installation with one
// database) or the engine chain with the data chain (the data database of the data plane), or one chain alone.
func refuseMixedChains(embedded fs.FS, chain string, report migrate.Report) error {
	present := recordedChains(embedded, report.Recorded)
	has := map[string]bool{}
	for _, c := range selectedChains(chain) {
		has[c] = true
	}
	for c, versions := range present {
		if len(versions) > 0 {
			has[c] = true
		}
	}
	if !has["control"] || !has["data"] {
		return nil
	}
	var held []string
	for _, c := range []string{"control", "data"} {
		if v := present[c]; len(v) > 0 {
			held = append(held, fmt.Sprintf("%s chain (%s ...)", c, v[0]))
		}
	}
	return fmt.Errorf("the control chain and the data chain share the versions %s, so they never share a database; this database's ledger holds versions of the %s, and the command works on the %s chain. Nothing was changed. An engine and control database takes \"up\"; an engine and data database takes \"up engine\" and \"up data\"",
		strings.Join(sharedChainVersions(embedded), ", "), strings.Join(held, " and the "), strings.Join(selectedChains(chain), " and "))
}

// refuseMixedLedger stops an up before it applies anything when the database would mix the control chain and the
// data chain, or an applied file changed. migrate.Apply checks one migration at a time and would apply the ones
// before the first mismatch. The chain check needs the embedded chains; with ROBOTELOS_MIGRATIONS_DIR only the
// checksums protect the ledger.
func refuseMixedLedger(embedded fs.FS, embeddedMode bool, chain string, report migrate.Report) error {
	if embeddedMode {
		if err := refuseMixedChains(embedded, chain, report); err != nil {
			return err
		}
	}
	for _, e := range report.Entries {
		if e.State == migrate.StateChanged {
			return fmt.Errorf("%w: %s; nothing was applied. If this database holds other chains, run the command for those: an engine and control database takes \"up\", an engine and data database takes \"up engine\" and \"up data\" (on disk: ROBOTELOS_MIGRATIONS_DIR with the engine and the data directory); otherwise add a new migration instead", migrate.ErrChecksum, e.Name)
		}
	}
	return nil
}
