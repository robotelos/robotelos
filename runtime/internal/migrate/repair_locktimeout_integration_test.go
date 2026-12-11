// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package migrate_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/migrate"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// Forgetting a record (repair --status reverted) that waits for the version table longer than the bound fails with a
// lock timeout and keeps the record.
func TestRepairForgetWaitingForTheVersionTableFailsWithALockTimeoutAndKeepsTheRecord(t *testing.T) {
	e := newLockEnv(t)
	if err := migrate.Repair(context.Background(), e.pool, e.ms, e.ms[0].Version, migrate.RepairApplied); err != nil {
		t.Fatalf("record the version first: %v", err)
	}
	release := e.holdTable(t, "robotelos_schema_migrations", "SHARE")
	start := time.Now()
	err := migrate.Repair(context.Background(), e.pool, e.ms, e.ms[0].Version, migrate.RepairReverted, migrate.WithLockTimeout(testBound))
	if !errors.Is(err, pglock.ErrLockTimeout) {
		t.Fatalf("err = %v, want ErrLockTimeout", err)
	}
	if !strings.Contains(err.Error(), "migrate: forget "+e.ms[0].Version) {
		t.Fatalf("err = %v, want it to name the forget of %s", err, e.ms[0].Version)
	}
	if d := time.Since(start); d > testBound+slack {
		t.Fatalf("returned after %v, bound %v", d, testBound)
	}
	release()
	if n := recordedVersions(t, e.observer); n != 1 {
		t.Fatalf("%d versions recorded, want the record kept", n)
	}
	poolIsClean(t, e)
}

// Another session that is creating the version table in an open transaction makes the creation wait for that
// transaction; at the bound the creation fails with a lock timeout, before anything is recorded.
func TestCreatingTheVersionTableBehindAnUncommittedCreationFailsWithALockTimeout(t *testing.T) {
	e := newLockEnv(t)
	tx, err := e.holderDB.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback() })
	if _, err := tx.ExecContext(context.Background(), `CREATE TABLE robotelos_schema_migrations (version text PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	err = migrate.Apply(context.Background(), e.pool, e.ms, migrate.WithLockTimeout(testBound))
	if !errors.Is(err, pglock.ErrLockTimeout) || !strings.Contains(err.Error(), "create the version table") {
		t.Fatalf("err = %v, want ErrLockTimeout while creating the version table", err)
	}
	if d := time.Since(start); d > testBound+slack {
		t.Fatalf("returned after %v, bound %v", d, testBound)
	}
	_ = tx.Rollback()
	if tableExists(t, e.observer, "robotelos_schema_migrations") {
		t.Fatal("a version table exists after the failed creation")
	}
	var noted bool
	if err := e.observer.QueryRowContext(context.Background(), `SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'blocked' AND column_name = 'note')`).Scan(&noted); err != nil {
		t.Fatal(err)
	}
	if noted {
		t.Fatal("the migration ran although its version table could not be created")
	}
	poolIsClean(t, e)
}
