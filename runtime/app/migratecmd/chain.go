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

	"github.com/robotelos/robotelos/runtime/internal/migrate"
)

// dirEnv names a directory, or a path list, of migrations on disk. The Helm charts set it
// ("/migrations/app:/migrations/control" and "/migrations/data").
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
//     numbers with the control chain, and every database keeps one ledger.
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

// foreignVersions returns the recorded versions in report that belong to another embedded chain and not to
// the chain being applied. The ledger is one table per database, so a database holds one chain (the engine
// with the control chain, or the data chain); applying another chain would mix two chains in it.
func foreignVersions(embedded fs.FS, own []migrate.Migration, report migrate.Report) (chain string, versions []string) {
	ownSet := map[string]bool{}
	for _, m := range own {
		ownSet[m.Version] = true
	}
	for name, c := range chainDirs {
		ms, err := migrate.LoadFS(embedded, c.embedded)
		if err != nil {
			continue
		}
		set := map[string]bool{}
		for _, m := range ms {
			set[m.Version] = true
		}
		var found []string
		for _, v := range report.Orphans {
			if set[v] && !ownSet[v] {
				found = append(found, v)
			}
		}
		if len(found) > 0 && (chain == "" || name < chain) {
			chain, versions = name, found
		}
	}
	return chain, versions
}

// refuseMixedLedger stops an up before it applies anything when the database holds another chain's versions
// or an applied file changed. migrate.Apply checks one migration at a time and would apply the ones before
// the first mismatch.
func refuseMixedLedger(embedded fs.FS, embeddedMode bool, own []migrate.Migration, report migrate.Report) error {
	for _, e := range report.Entries {
		if e.State == migrate.StateChanged {
			return fmt.Errorf("%w: %s; nothing was applied. If this database holds another chain, run the command for that chain (a data database takes \"up data\", an engine and control database takes \"up\"); otherwise add a new migration instead", migrate.ErrChecksum, e.Name)
		}
	}
	if !embeddedMode {
		return nil
	}
	if chain, versions := foreignVersions(embedded, own, report); chain != "" {
		return fmt.Errorf("this database's ledger holds versions of the %s chain (%s ...); it does not belong to the chain you are applying, and one database keeps one chain. Nothing was applied", chain, versions[0])
	}
	return nil
}
