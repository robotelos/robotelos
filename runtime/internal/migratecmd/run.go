// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migratecmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"text/tabwriter"
	"time"

	"github.com/spf13/pflag"

	"github.com/robotelos/robotelos/runtime/internal/migrate"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

const usage = `robotelos-migrate applies the SQL migrations to PostgreSQL.

Usage:
  robotelos-migrate up [CHAIN] [--dry-run] [--lock-timeout DURATION]
  robotelos-migrate status [CHAIN] [-o text|json]
  robotelos-migrate repair [CHAIN] --status applied|reverted --yes VERSION [--lock-timeout DURATION]
  robotelos-migrate new (CHAIN | --dir DIR) NAME
  robotelos-migrate roles [--wait DURATION] --role LOGIN=GROUP ...
  robotelos-migrate --version

CHAIN is engine, control or data; all three are embedded in the binary, so the command works from any
directory. Without a CHAIN, up, status and repair use the engine chain and the control chain together (one
database). The data chain shares version numbers with the control chain, so it has a database of its own.
With no subcommand the command is "up".

--lock-timeout (default 60s) bounds how long a migration statement waits for a lock another session holds; a longer
wait fails with a lock timeout and the migration is not recorded. Waiting for the migration lock itself, behind
another migrator, is bounded only by the 2 minute command timeout.

roles waits until PostgreSQL accepts connections, then creates each LOGIN role (NOLOGIN groups come from the
migrations) with LOGIN NOSUPERUSER NOBYPASSRLS and makes it a member of GROUP. A password is never read from
the command line: it comes from ROBOTELOS_ROLE_PASSWORD_<LOGIN in upper case>, or from the file named LOGIN in the
directory --password-dir.

Environment:
  ROBOTELOS_DATABASE_URL     PostgreSQL connection string (read from the environment only)
  ROBOTELOS_MIGRATIONS_DIR   read the migrations from this directory or path list on disk instead of the embedded
                             chains (the Helm charts set it); not allowed together with a CHAIN
`

// lockTimeoutFlag registers --lock-timeout (the bound on every lock wait of the migration SQL) on a flag set.
func lockTimeoutFlag(f *pflag.FlagSet) *time.Duration {
	return f.Duration("lock-timeout", migrate.DefaultLockTimeout, "longest a migration statement waits for a lock held by another session; waiting for the migration lock itself is bounded by the 2 minute command timeout")
}

// migrationTimeout bounds one migrate command, as the earlier migrate command did.
const migrationTimeout = 2 * time.Minute

// Env is what the command reads from its surroundings, so that tests can replace it.
type Env struct {
	Getenv func(string) string
	Stdout io.Writer
	Stderr io.Writer
	FS     fs.FS // the embedded chains: db.Migrations
	Now    func() time.Time
}

// Run executes one robotelos-migrate command line (without the program name and without --version,
// which the entry point handles).
func Run(ctx context.Context, args []string, env Env) error {
	sub := "up"
	if len(args) > 0 && (args[0] == "" || args[0][0] != '-') {
		sub, args = args[0], args[1:]
	}
	switch sub {
	case "up":
		return runUp(ctx, args, env)
	case "status":
		return runStatus(ctx, args, env)
	case "repair":
		return runRepair(ctx, args, env)
	case "new":
		return runNew(args, env)
	case "roles":
		return runRoles(ctx, args, env)
	case "help":
		_, err := io.WriteString(env.Stdout, usage)
		return err
	}
	return fmt.Errorf("unknown command %q; run robotelos-migrate help", sub)
}

func newFlags(name string) *pflag.FlagSet {
	f := pflag.NewFlagSet(name, pflag.ContinueOnError)
	f.SetOutput(io.Discard)
	return f
}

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

// open reads the chain and opens the database. The caller closes the store and calls cancel.
func open(ctx context.Context, env Env, chain string) (*database, []migrate.Migration, context.Context, context.CancelFunc, error) {
	migrations, err := resolveChain(env.FS, chain, env.Getenv(dirEnv))
	if err != nil {
		return nil, nil, ctx, func() {}, err
	}
	url := env.Getenv("ROBOTELOS_DATABASE_URL")
	if url == "" {
		return nil, nil, ctx, func() {}, errors.New("ROBOTELOS_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(ctx, migrationTimeout)
	store, err := openDatabase(ctx, url)
	if err != nil {
		cancel()
		return nil, nil, ctx, func() {}, err
	}
	return store, migrations, ctx, cancel, nil
}

func runUp(ctx context.Context, args []string, env Env) error {
	flags := newFlags("up")
	dryRun := flags.Bool("dry-run", false, "run the pending migrations in a transaction and roll back, to check them against the database")
	lockTimeout := lockTimeoutFlag(flags)
	if err := flags.Parse(args); err != nil {
		return err
	}
	if err := pglock.ValidateBound(*lockTimeout); err != nil {
		return err
	}
	chain, rest := chainArg(flags.Args())
	if len(rest) != 0 {
		return errors.New("usage: robotelos-migrate up [engine|control|data] [--dry-run]")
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
	if err := refuseMixedLedger(env.FS, env.Getenv(dirEnv) == "", migrations, before); err != nil {
		return err
	}
	if *dryRun {
		return dryRunReport(ctx, store, before, pending, env.Stdout, migrate.WithLockTimeout(*lockTimeout))
	}
	// Apply runs even with nothing pending: it is the step that refuses a file edited after it was applied.
	if err := store.ApplyMigrations(ctx, migrations, migrate.WithLockTimeout(*lockTimeout)); err != nil {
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

func runStatus(ctx context.Context, args []string, env Env) error {
	flags := newFlags("status")
	format := flags.StringP("o", "o", "text", "output format: text or json")
	if err := flags.Parse(args); err != nil {
		return err
	}
	switch *format {
	case "", "text", "json":
	default:
		return fmt.Errorf("unknown output format %q; use text or json", *format)
	}
	chain, rest := chainArg(flags.Args())
	if len(rest) != 0 {
		return errors.New("usage: robotelos-migrate status [engine|control|data] [-o text|json]")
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
	if *format == "json" {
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
func runRepair(ctx context.Context, args []string, env Env) error {
	flags := newFlags("repair")
	status := flags.String("status", "", "applied (record a migration that the schema already has) or reverted (forget a record, so up applies it again)")
	confirmed := flags.Bool("yes", false, "confirm: repair records or forgets a migration without running its SQL or checking the schema")
	lockTimeout := lockTimeoutFlag(flags)
	if err := flags.Parse(args); err != nil {
		return err
	}
	if err := pglock.ValidateBound(*lockTimeout); err != nil {
		return err
	}
	chain, rest := chainArg(flags.Args())
	if len(rest) != 1 {
		return errors.New("usage: robotelos-migrate repair [engine|control|data] --status applied|reverted --yes VERSION")
	}
	repairStatus, err := migrate.ParseRepairStatus(*status)
	if err != nil {
		return err
	}
	version := rest[0]
	if !*confirmed {
		return fmt.Errorf("repair %s %s is not confirmed: repair changes the version table without running the migration's SQL or checking the schema. Re-run with --yes to confirm", repairStatus, version)
	}
	store, migrations, ctx, cancel, err := open(ctx, env, chain)
	if err != nil {
		return err
	}
	defer cancel()
	defer func() { _ = store.Close() }()
	if err := store.Repair(ctx, migrations, version, repairStatus, migrate.WithLockTimeout(*lockTimeout)); err != nil {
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
func runNew(args []string, env Env) error {
	flags := newFlags("new")
	dir := flags.String("dir", "", "migrations directory of the chain")
	if err := flags.Parse(args); err != nil {
		return err
	}
	rest := flags.Args()
	chain := ""
	if len(rest) == 2 {
		chain, rest = rest[0], rest[1:]
	}
	if len(rest) != 1 {
		return errors.New("usage: robotelos-migrate new (engine|control|data | --dir DIR) NAME, for example create_employees")
	}
	if chain != "" && (*dir != "" || env.Getenv(dirEnv) != "") {
		return fmt.Errorf("give a chain name (%s) or --dir/%s, not both", chain, dirEnv)
	}
	target := *dir
	if chain != "" {
		c, ok := chainDirs[chain]
		if !ok {
			return errors.New("unknown chain " + chain + ": use engine, control or data")
		}
		target = filepath.FromSlash(c.disk)
	}
	if target == "" {
		target = env.Getenv(dirEnv)
	}
	if target == "" || len(filepath.SplitList(target)) != 1 {
		return errors.New("name the chain the new migration belongs to: engine, control or data (or --dir DIR with one directory)")
	}
	path, err := migrate.Create(target, rest[0], env.Now())
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(env.Stdout, "created", path)
	return err
}
