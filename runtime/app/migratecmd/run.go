// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migratecmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"text/tabwriter"
	"time"

	"github.com/robotelos/robotelos/internal/clikit"
	"github.com/robotelos/robotelos/runtime/internal/migrate"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// chainArg is the optional chain name of up, status and repair.
func chainArg(positional []string) (string, []string) {
	if len(positional) > 0 {
		if !isVersion(positional[0]) {
			return positional[0], positional[1:]
		}
	}
	return "", positional
}

func isVersion(s string) bool {
	if len(s) != 14 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// checkChain refuses, as a usage error, a chain name that is unknown or given together with ROBOTELOS_MIGRATIONS_DIR.
// resolveChain checks the same; this check comes first so that the mistake exits 2.
func checkChain(env Env, chain string) error {
	if chain == "" {
		return nil
	}
	if env.Getenv(dirEnv) != "" {
		return clikit.Usagef("give a chain name (%s) or %s, not both", chain, dirEnv)
	}
	if _, ok := chainDirs[chain]; !ok {
		return clikit.Usagef("unknown chain %s: use engine, control or data", chain)
	}
	return nil
}

// databaseURL returns ROBOTELOS_DATABASE_URL; a missing one is a configuration mistake (exit 2).
func databaseURL(env Env) (string, error) {
	url := env.Getenv("ROBOTELOS_DATABASE_URL")
	if url == "" {
		return "", clikit.Usagef("ROBOTELOS_DATABASE_URL is required")
	}
	return url, nil
}

// open checks the chain and the URL, reads the chain and opens the database. The caller closes the store and calls
// cancel.
func open(ctx context.Context, env Env, chain string) (*database, []migrate.Migration, context.Context, context.CancelFunc, error) {
	if err := checkChain(env, chain); err != nil {
		return nil, nil, ctx, func() {}, err
	}
	url, err := databaseURL(env)
	if err != nil {
		return nil, nil, ctx, func() {}, err
	}
	migrations, err := resolveChain(env.FS, chain, env.Getenv(dirEnv))
	if err != nil {
		return nil, nil, ctx, func() {}, err
	}
	ctx, cancel := context.WithTimeout(ctx, migrationTimeout)
	store, err := openDatabase(ctx, url)
	if err != nil {
		cancel()
		return nil, nil, ctx, func() {}, err
	}
	return store, migrations, ctx, cancel, nil
}

func runUp(ctx context.Context, env Env, chain string, dryRun bool, lockTimeout time.Duration) error {
	if err := pglock.ValidateBound(lockTimeout); err != nil {
		return clikit.Usage(err)
	}
	store, migrations, ctx, cancel, err := open(ctx, env, chain)
	if err != nil {
		return err
	}
	defer cancel()
	defer func() { _ = store.Close() }()

	before, err := store.InspectMigrations(ctx, migrations)
	if err != nil {
		return err
	}
	var pending []migrate.Migration
	for _, e := range before.Entries {
		if e.State == migrate.StatePending {
			pending = append(pending, e.Migration)
		}
	}
	if err := refuseMixedLedger(env.FS, env.Getenv(dirEnv) == "", chain, before); err != nil {
		return err
	}
	if dryRun {
		return dryRunReport(ctx, store, before, pending, env.Stdout, migrate.WithLockTimeout(lockTimeout))
	}
	// Apply runs even with nothing pending: it is the step that refuses a file edited after it was applied.
	if err := store.ApplyMigrations(ctx, migrations, migrate.WithLockTimeout(lockTimeout)); err != nil {
		return err
	}
	if len(pending) == 0 {
		_, err := fmt.Fprintln(env.Stdout, "no pending migrations; the database is up to date")
		return err
	}
	for _, m := range pending {
		if _, err := fmt.Fprintln(env.Stdout, "applied", m.Name); err != nil {
			return err
		}
	}
	return nil
}

// dryRunReport checks the pending migrations in one rolled-back transaction. It refuses when an applied
// file changed, exactly as up does, because the check would be misleading otherwise.
func dryRunReport(ctx context.Context, store *database, before migrate.Report, pending []migrate.Migration, stdout io.Writer, opts ...migrate.Option) error {
	for _, e := range before.Entries {
		if e.State == migrate.StateChanged {
			return fmt.Errorf("an applied migration was changed: %s; add a new migration instead", e.Name)
		}
	}
	if len(pending) == 0 {
		_, err := fmt.Fprintln(stdout, "no pending migrations; nothing to dry-run")
		return err
	}
	if err := store.DryRunMigrations(ctx, pending, opts...); err != nil {
		return err
	}
	_, err := fmt.Fprintf(stdout, "dry run passed: %d pending migration(s) apply cleanly; nothing was changed\n", len(pending))
	return err
}

type statusEntryJSON struct {
	Version string `json:"version"`
	File    string `json:"file"`
	State   string `json:"state"`
}

type statusJSON struct {
	Entries []statusEntryJSON `json:"entries"`
	Orphans []string          `json:"orphans"`
}

func runStatus(ctx context.Context, env Env, chain, format string) error {
	switch format {
	case "", "text", "json":
	default:
		return clikit.Usagef("unknown output format %q; use text or json", format)
	}
	store, migrations, ctx, cancel, err := open(ctx, env, chain)
	if err != nil {
		return err
	}
	defer cancel()
	defer func() { _ = store.Close() }()
	report, err := store.InspectMigrations(ctx, migrations)
	if err != nil {
		return err
	}
	// Without the check, status would show the five versions that the control chain and the data chain share as
	// changed files of the wrong chain.
	if env.Getenv(dirEnv) == "" {
		if err := refuseMixedChains(env.FS, chain, report); err != nil {
			return err
		}
	}
	if format == "json" {
		out := statusJSON{Entries: []statusEntryJSON{}, Orphans: []string{}}
		for _, e := range report.Entries {
			out.Entries = append(out.Entries, statusEntryJSON{Version: e.Version, File: e.Name, State: string(e.State)})
		}
		out.Orphans = append(out.Orphans, report.Orphans...)
		raw, err := json.MarshalIndent(out, "", "  ")
		if err != nil {
			return fmt.Errorf("encode status: %w", err)
		}
		_, err = fmt.Fprintf(env.Stdout, "%s\n", raw)
		return err
	}
	w := tabwriter.NewWriter(env.Stdout, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "VERSION\tFILE\tSTATE")
	for _, e := range report.Entries {
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\n", e.Version, e.Name, e.State)
	}
	for _, v := range report.Orphans {
		_, _ = fmt.Fprintf(w, "%s\t(no file in the chain)\trecorded\n", v)
	}
	return w.Flush()
}

// runRepair records a migration as applied, or forgets a record, without running its SQL.
// It refuses until the command is confirmed with --yes, and it never rewrites a checksum.
func runRepair(ctx context.Context, env Env, chain, version, status string, confirmed bool, lockTimeout time.Duration) error {
	if err := pglock.ValidateBound(lockTimeout); err != nil {
		return clikit.Usage(err)
	}
	repairStatus, err := migrate.ParseRepairStatus(status)
	if err != nil {
		return clikit.Usage(err)
	}
	if !confirmed {
		return clikit.Usagef("repair %s %s is not confirmed: repair changes the version table without running the migration's SQL or checking the schema. Re-run with --yes to confirm", repairStatus, version)
	}
	store, migrations, ctx, cancel, err := open(ctx, env, chain)
	if err != nil {
		return err
	}
	defer cancel()
	defer func() { _ = store.Close() }()
	// A repair of the wrong chain would record or forget a version that another chain owns: the control chain and
	// the data chain share version numbers.
	if env.Getenv(dirEnv) == "" {
		report, err := store.InspectMigrations(ctx, migrations)
		if err != nil {
			return err
		}
		if err := refuseMixedChains(env.FS, chain, report); err != nil {
			return err
		}
	}
	if err := store.Repair(ctx, migrations, version, repairStatus, migrate.WithLockTimeout(lockTimeout)); err != nil {
		return err
	}
	if repairStatus == migrate.RepairApplied {
		_, err = fmt.Fprintf(env.Stdout, "recorded %s as applied; its SQL was not run\n", version)
	} else {
		_, err = fmt.Fprintf(env.Stdout, "forgot the record of %s; up applies it again\n", version)
	}
	return err
}

// runNew writes an empty migration file. It works on the source tree, so the chain name means a directory
// relative to the working directory (the repository root); --dir names another one.
// args is NAME or CHAIN NAME; the command's Args validator has checked that there are one or two.
func runNew(env Env, dir string, args []string) error {
	rest := args
	chain := ""
	if len(rest) == 2 {
		chain, rest = rest[0], rest[1:]
	}
	if chain != "" && (dir != "" || env.Getenv(dirEnv) != "") {
		return clikit.Usagef("give a chain name (%s) or --dir/%s, not both", chain, dirEnv)
	}
	target := dir
	if chain != "" {
		c, ok := chainDirs[chain]
		if !ok {
			return clikit.Usagef("unknown chain %s: use engine, control or data", chain)
		}
		target = filepath.FromSlash(c.disk)
	}
	if target == "" {
		target = env.Getenv(dirEnv)
	}
	if target == "" || len(filepath.SplitList(target)) != 1 {
		return clikit.Usagef("name the chain the new migration belongs to: engine, control or data (or --dir DIR with one directory)")
	}
	// An invalid name is a usage mistake (exit 2); what Create still returns is a failure to write the file (exit 1).
	if err := migrate.CheckName(rest[0]); err != nil {
		return clikit.Usage(err)
	}
	path, err := migrate.Create(target, rest[0], env.Now())
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(env.Stdout, "created", path)
	return err
}
