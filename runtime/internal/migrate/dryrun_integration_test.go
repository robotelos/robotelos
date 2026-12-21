// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package migrate_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/migrate"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

func tableExists(t *testing.T, db *sql.DB, name string) bool {
	t.Helper()
	var exists bool
	if err := db.QueryRow(`SELECT to_regclass($1) IS NOT NULL`, name).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	return exists
}

func TestDryRunChecksTheSQLAndChangesNothing(t *testing.T) {
	url := pgtest.EmptySchema(t, pgtest.BaseURL(t))
	db := pgtest.OpenDB(t, url, 2)
	pending := []migrate.Migration{
		{Version: "20261113120000", Name: "20261113120000_create_probe.sql", SQL: "CREATE TABLE dry_run_probe (id int);"},
		// Later statements see the earlier ones, because the whole run is one transaction.
		{Version: "20261113120100", Name: "20261113120100_use_probe.sql", SQL: "ALTER TABLE dry_run_probe ADD COLUMN note text;"},
	}
	if err := migrate.DryRun(context.Background(), db, pending); err != nil {
		t.Fatalf("a valid dry run must pass: %v", err)
	}
	if tableExists(t, db, "dry_run_probe") {
		t.Fatal("a dry run must roll back: the table must not exist afterwards")
	}
}

func TestDryRunReportsTheFailingFileAndChangesNothing(t *testing.T) {
	url := pgtest.EmptySchema(t, pgtest.BaseURL(t))
	db := pgtest.OpenDB(t, url, 2)
	pending := []migrate.Migration{
		{Version: "20261113120000", Name: "20261113120000_create_probe.sql", SQL: "CREATE TABLE dry_run_probe (id int);"},
		{Version: "20261113120100", Name: "20261113120100_broken.sql", SQL: "CREATE TABLE broken (;"},
	}
	err := migrate.DryRun(context.Background(), db, pending)
	if err == nil || !strings.Contains(err.Error(), "20261113120100_broken.sql") {
		t.Fatalf("the failing file must be named: %v", err)
	}
	if tableExists(t, db, "dry_run_probe") {
		t.Fatal("a failed dry run must leave nothing behind")
	}
}
