// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package migrate_test

import (
	"context"
	"testing"
	"testing/fstest"

	"github.com/robotelos/robotelos/runtime/internal/migrate"
	"github.com/robotelos/robotelos/runtime/internal/pgtest"
)

// The table is created by hand, as a team would after a manual change. Repair records the
// migration without running it, so up leaves it alone. Forgetting the record makes up run
// the SQL again, which then fails because the table exists: that is the proof that a
// forgotten record is applied again.
func TestRepairRecordsAndForgetsWithoutRunningTheSQL(t *testing.T) {
	url := pgtest.EmptySchema(t, pgtest.BaseURL(t))
	db := pgtest.OpenDB(t, url, 2)
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `CREATE TABLE repair_probe (id int)`); err != nil {
		t.Fatal(err)
	}
	fsys := fstest.MapFS{"migrations/20261113120000_create_probe.sql": {Data: []byte("CREATE TABLE repair_probe (id int);")}}
	ms, err := migrate.LoadFS(fsys, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	version := ms[0].Version

	if err := migrate.Repair(ctx, db, ms, version, migrate.RepairApplied); err != nil {
		t.Fatalf("repair applied: %v", err)
	}
	if err := migrate.Apply(ctx, db, ms); err != nil {
		t.Fatalf("up must leave a repaired migration alone: %v", err)
	}

	if err := migrate.Repair(ctx, db, ms, version, migrate.RepairReverted); err != nil {
		t.Fatalf("repair reverted: %v", err)
	}
	if err := migrate.Apply(ctx, db, ms); err == nil {
		t.Fatal("after the record is forgotten, up runs the SQL again, and it must fail on the existing table")
	}
}

// Repair refuses to record a version whose file differs from what was applied.
func TestRepairRefusesAChangedFileAgainstTheDatabase(t *testing.T) {
	url := pgtest.EmptySchema(t, pgtest.BaseURL(t))
	db := pgtest.OpenDB(t, url, 2)
	ctx := context.Background()
	original := fstest.MapFS{"migrations/20261113120000_a.sql": {Data: []byte("CREATE TABLE a_probe (id int);")}}
	ms, err := migrate.LoadFS(original, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	if err := migrate.Apply(ctx, db, ms); err != nil {
		t.Fatal(err)
	}
	edited := fstest.MapFS{"migrations/20261113120000_a.sql": {Data: []byte("CREATE TABLE a_probe (id int, note text);")}}
	changed, err := migrate.LoadFS(edited, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	if err := migrate.Repair(ctx, db, changed, changed[0].Version, migrate.RepairReverted); err == nil {
		t.Fatal("a changed file cannot be forgotten: that would run the edited SQL again")
	}
	if err := migrate.Apply(ctx, db, changed); err == nil {
		t.Fatal("up must refuse the edited file")
	}
}
