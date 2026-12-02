// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"text/tabwriter"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/migrate"
	"github.com/robotelos/robotelos/runtime/internal/persistence/postgres"

	"github.com/spf13/cobra"
)

const environmentUsage = `Environment:
  ROBOTELOS_CONTEXT          context to use when --context is not given
  ROBOTELOS_CONFIG           config file (default ~/.robotelos/config)
  ROBOTELOS_DATABASE_URL     PostgreSQL connection string (db migrate up and status). Read from the
                          environment only, so that it stays out of the command line.
  ROBOTELOS_MIGRATIONS_DIR   migrations directory or path list (default db/migrations and db/control/migrations; --dir overrides it)
  TRACEPARENT             a W3C trace context to continue: the command's span and its calls to the API
                          join that trace. OTEL_* variables choose where spans are sent.
`

// defaultMigrationsDir is relative to the working directory, which is the
// repository root when run from there.
// defaultMigrationsDir is the engine chain and the control plane's chain, which one installation applies to one
// database. --dir (or ROBOTELOS_MIGRATIONS_DIR) names one directory, or a path list, to apply something else.
const defaultMigrationsDir = "db/migrations" + string(os.PathListSeparator) + "db/control/migrations"

// migrationTimeout bounds one whole migrate command, as the earlier migrate command did.
const migrationTimeout = 2 * time.Minute

func migrateCommand(cmd *cobra.Command, sub string, getenv func(string) string) commandAction {
	defaultDir := getenv("ROBOTELOS_MIGRATIONS_DIR")
	if defaultDir == "" {
		defaultDir = defaultMigrationsDir
	}
	flags := cmd.Flags()
	dir := flags.String("dir", defaultDir, "migrations directory")
	var format *string
	if sub == "status" {
		format = outputFlag(flags)
	}
	var dryRun *bool
	if sub == "up" {
		dryRun = flags.Bool("dry-run", false, "run the pending migrations in a transaction and roll back, to check them against the database")
	}
	var repairStatus *string
	var confirmed *bool
	if sub == "repair" {
		repairStatus = flags.String("status", "", "applied (record a migration that the schema already has) or reverted (forget a record, so up applies it again)")
		confirmed = flags.Bool("yes", false, "confirm: repair records or forgets a migration without running its SQL or checking the schema")
	}
	return func(ctx context.Context, positional []string, stdout, _ io.Writer) error {
		switch sub {
		case "new":
			if len(positional) != 1 {
				return errors.New("usage: robotelos db migrate new <name>, for example create_employees")
			}
			if len(filepath.SplitList(*dir)) != 1 {
				return errors.New("name the chain the new migration belongs to: --dir db/migrations (the engine) or --dir db/control/migrations (the control plane)")
			}
			path, err := migrate.Create(*dir, positional[0], time.Now())
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(stdout, "created", path)
			return err
		case "up":
			return migrateUp(ctx, *dir, stdout, getenv("ROBOTELOS_DATABASE_URL"), *dryRun)
		case "repair":
			return migrateRepair(ctx, *dir, positional, *repairStatus, *confirmed, stdout, getenv("ROBOTELOS_DATABASE_URL"))
		default: // status
			if err := validateOutput(*format); err != nil {
				return err
			}
			return migrateStatus(ctx, *dir, stdout, getenv("ROBOTELOS_DATABASE_URL"), *format)
		}
	}
}

func migrateUp(ctx context.Context, dir string, stdout io.Writer, databaseURL string, dryRun bool) error {
	if databaseURL == "" {
		return errors.New("ROBOTELOS_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(ctx, migrationTimeout)
	defer cancel()
	store, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()

	before, err := store.MigrationStatus(ctx, dir)
	if err != nil {
		return err
	}
	var pending []string
	var pendingFiles []migrate.Migration
	for _, e := range before.Entries {
		if e.State == migrate.StatePending {
			pending = append(pending, e.Name)
			pendingFiles = append(pendingFiles, e.Migration)
		}
	}
	if dryRun {
		return migrateDryRun(ctx, store, before, pendingFiles, stdout)
	}
	// Migrate runs even with nothing pending: it is the step that refuses a
	// file edited after it was applied.
	if err := store.Migrate(ctx, dir); err != nil {
		return err
	}
	if len(pending) == 0 {
		_, err := fmt.Fprintln(stdout, "no pending migrations; the database is up to date")
		return err
	}
	for _, name := range pending {
		if _, err := fmt.Fprintln(stdout, "applied", name); err != nil {
			return err
		}
	}
	return nil
}

func migrateStatus(ctx context.Context, dir string, stdout io.Writer, databaseURL, format string) error {
	if databaseURL == "" {
		return errors.New("ROBOTELOS_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(ctx, migrationTimeout)
	defer cancel()
	store, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()

	report, err := store.MigrationStatus(ctx, dir)
	if err != nil {
		return err
	}
	if format == "json" {
		return writeMigrateStatusJSON(stdout, report)
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "VERSION\tFILE\tSTATE")
	for _, e := range report.Entries {
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\n", e.Version, e.Name, e.State)
	}
	for _, v := range report.Orphans {
		_, _ = fmt.Fprintf(w, "%s\t(no file in %s)\trecorded\n", v, dir)
	}
	return w.Flush()
}

// migrateDryRun checks the pending migrations in one rolled-back transaction. It refuses
// when an applied file changed, exactly as up does, because the check would be misleading otherwise.
func migrateDryRun(ctx context.Context, store *postgres.Store, before migrate.Report, pending []migrate.Migration, stdout io.Writer) error {
	for _, e := range before.Entries {
		if e.State == migrate.StateChanged {
			return fmt.Errorf("an applied migration was changed: %s; add a new migration instead", e.Name)
		}
	}
	if len(pending) == 0 {
		_, err := fmt.Fprintln(stdout, "no pending migrations; nothing to dry-run")
		return err
	}
	if err := store.DryRunMigrations(ctx, pending); err != nil {
		return err
	}
	_, err := fmt.Fprintf(stdout, "dry run passed: %d pending migration(s) apply cleanly; nothing was changed\n", len(pending))
	return err
}

// migrateRepair records a migration as applied, or forgets a record, without running its SQL.
// It refuses until the command is confirmed with --yes, and it never rewrites a checksum.
func migrateRepair(ctx context.Context, dir string, positional []string, status string, confirmed bool, stdout io.Writer, databaseURL string) error {
	if len(positional) != 1 {
		return errors.New("usage: robotelos db migrate repair --status applied|reverted --yes VERSION")
	}
	repairStatus, err := migrate.ParseRepairStatus(status)
	if err != nil {
		return err
	}
	version := positional[0]
	if !confirmed {
		return fmt.Errorf("repair %s %s is not confirmed: repair changes the version table without running the migration's SQL or checking the schema. Re-run with --yes to confirm", repairStatus, version)
	}
	if databaseURL == "" {
		return errors.New("ROBOTELOS_DATABASE_URL is required")
	}
	migrations, err := migrate.LoadDirs(filepath.SplitList(dir)...)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, migrationTimeout)
	defer cancel()
	store, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()
	if err := store.Repair(ctx, migrations, version, repairStatus); err != nil {
		return err
	}
	if repairStatus == migrate.RepairApplied {
		_, err = fmt.Fprintf(stdout, "recorded %s as applied; its SQL was not run\n", version)
	} else {
		_, err = fmt.Fprintf(stdout, "forgot the record of %s; up applies it again\n", version)
	}
	return err
}
