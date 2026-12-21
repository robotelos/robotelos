// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package migrate_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"testing/fstest"
	"time"

	"github.com/robotelos/robotelos/internal/pgdsn"
	"github.com/robotelos/robotelos/runtime/internal/migrate"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

const (
	testBound = 500 * time.Millisecond
	slack     = 3 * time.Second
)

type lockEnv struct {
	pool, observer *sql.DB
	ms             []migrate.Migration
	holderDB       *sql.DB
}

// newLockEnv has a table "blocked" and one migration that alters it, so that a lock on the table makes the DDL wait.
func newLockEnv(t *testing.T) lockEnv {
	t.Helper()
	url := pgtest.EmptySchema(t, pgtest.BaseURL(t))
	e := lockEnv{pool: pgtest.OpenDB(t, url, 2), observer: pgtest.OpenDB(t, url, 1), holderDB: pgtest.OpenDB(t, url, 2)}
	if _, err := e.observer.Exec(`CREATE TABLE blocked (id int)`); err != nil {
		t.Fatal(err)
	}
	fsys := fstest.MapFS{"m/20261113120000_alter_blocked.sql": {Data: []byte("ALTER TABLE blocked ADD COLUMN note text;")}}
	ms, err := migrate.LoadFS(fsys, "m")
	if err != nil {
		t.Fatal(err)
	}
	e.ms = ms
	return e
}

// holdTable opens a transaction in another session that holds the given lock mode on a table until release is called.
func (e lockEnv) holdTable(t *testing.T, table, mode string) (release func()) {
	t.Helper()
	tx, err := e.holderDB.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`LOCK TABLE ` + table + ` IN ` + mode + ` MODE`); err != nil {
		t.Fatal(err)
	}
	var once bool
	release = func() {
		if !once {
			once = true
			_ = tx.Rollback()
		}
	}
	t.Cleanup(release)
	return release
}

func recordedVersions(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM robotelos_schema_migrations`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// poolIsClean checks that no connection of the pool kept the migration bound or an advisory lock.
func poolIsClean(t *testing.T, e lockEnv) {
	t.Helper()
	ctx := context.Background()
	var conns []*sql.Conn
	defer func() {
		for _, c := range conns {
			_ = c.Close()
		}
	}()
	for i := 0; i < 2; i++ { // the pool allows two connections: look at both
		c, err := e.pool.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		conns = append(conns, c)
		var got string
		if err := c.QueryRowContext(ctx, `SHOW lock_timeout`).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != "0" {
			t.Fatalf("connection %d of the pool kept lock_timeout = %s", i, got)
		}
	}
	if n := advisoryNow(t, e.observer, -1); n != 0 {
		t.Fatalf("%d advisory lock entries remain", n)
	}
}

func TestMigrationDDLWaitingForATableLockFailsWithALockTimeoutAndIsNotRecorded(t *testing.T) {
	e := newLockEnv(t)
	e.holdTable(t, "blocked", "ACCESS SHARE")
	start := time.Now()
	err := migrate.Apply(context.Background(), e.pool, e.ms, migrate.WithLockTimeout(testBound))
	if !errors.Is(err, pglock.ErrLockTimeout) {
		t.Fatalf("err = %v, want ErrLockTimeout", err)
	}
	if d := time.Since(start); d > testBound+slack {
		t.Fatalf("returned after %v, bound %v", d, testBound)
	}
	if n := recordedVersions(t, e.observer); n != 0 {
		t.Fatalf("%d versions recorded after a failed migration", n)
	}
	poolIsClean(t, e)
}

func TestOnlineMigrationDDLAlsoFailsWithALockTimeout(t *testing.T) {
	e := newLockEnv(t)
	fsys := fstest.MapFS{"m/20261113120000_online.sql": {Data: []byte("-- robotelos:online\nALTER TABLE blocked ADD COLUMN IF NOT EXISTS note text;")}}
	ms, err := migrate.LoadFS(fsys, "m")
	if err != nil {
		t.Fatal(err)
	}
	e.holdTable(t, "blocked", "ACCESS SHARE")
	err = migrate.Apply(context.Background(), e.pool, ms, migrate.WithLockTimeout(testBound))
	if !errors.Is(err, pglock.ErrLockTimeout) {
		t.Fatalf("err = %v, want ErrLockTimeout", err)
	}
	if n := recordedVersions(t, e.observer); n != 0 {
		t.Fatalf("%d versions recorded", n)
	}
	poolIsClean(t, e)
}

func TestDryRunWaitingForATableLockFailsWithALockTimeout(t *testing.T) {
	e := newLockEnv(t)
	e.holdTable(t, "blocked", "ACCESS SHARE")
	start := time.Now()
	err := migrate.DryRun(context.Background(), e.pool, e.ms, migrate.WithLockTimeout(testBound))
	if !errors.Is(err, pglock.ErrLockTimeout) {
		t.Fatalf("err = %v, want ErrLockTimeout", err)
	}
	if d := time.Since(start); d > testBound+slack {
		t.Fatalf("returned after %v, bound %v", d, testBound)
	}
	poolIsClean(t, e)
}

func TestRepairWaitingForTheVersionTableFailsWithALockTimeoutAndRecordsNothing(t *testing.T) {
	e := newLockEnv(t)
	// A first repair of nothing creates the version table through an unrelated, failing plan.
	if err := migrate.Repair(context.Background(), e.pool, e.ms, "20990101000000", migrate.RepairReverted); err == nil {
		t.Fatal("repairing an unknown version must fail")
	}
	release := e.holdTable(t, "robotelos_schema_migrations", "SHARE")
	start := time.Now()
	err := migrate.Repair(context.Background(), e.pool, e.ms, e.ms[0].Version, migrate.RepairApplied, migrate.WithLockTimeout(testBound))
	if !errors.Is(err, pglock.ErrLockTimeout) {
		t.Fatalf("err = %v, want ErrLockTimeout", err)
	}
	if d := time.Since(start); d > testBound+slack {
		t.Fatalf("returned after %v, bound %v", d, testBound)
	}
	release()
	if n := recordedVersions(t, e.observer); n != 0 {
		t.Fatalf("%d versions recorded", n)
	}
	poolIsClean(t, e)
}

func TestAHolderThatReleasesOneSecondBeforeTheBoundLetsTheMigrationSucceed(t *testing.T) {
	e := newLockEnv(t)
	release := e.holdTable(t, "blocked", "ACCESS SHARE")
	bound := 2500 * time.Millisecond
	time.AfterFunc(bound-time.Second, release)
	if err := migrate.Apply(context.Background(), e.pool, e.ms, migrate.WithLockTimeout(bound)); err != nil {
		t.Fatalf("the holder released before the bound: %v", err)
	}
	if n := recordedVersions(t, e.observer); n != 1 {
		t.Fatalf("%d versions recorded, want 1", n)
	}
	poolIsClean(t, e)
}

// The wait for the migration lock itself is bounded by the caller's context, not by the migration bound:
// a second migrator queued behind a long migration keeps waiting.
func TestWaitingForTheAdvisoryLockLongerThanTheBoundStillSucceeds(t *testing.T) {
	pool, observer, holder, ms := lockFixture(t)
	holderLock(t, holder)
	time.AfterFunc(1500*time.Millisecond, func() {
		_, _ = holder.ExecContext(context.Background(), `SELECT pg_advisory_unlock(`+lockKey+`)`)
	})
	start := time.Now()
	if err := migrate.Apply(context.Background(), pool, ms, migrate.WithLockTimeout(300*time.Millisecond)); err != nil {
		t.Fatalf("the advisory wait must not be bounded by the migration bound: %v", err)
	}
	if d := time.Since(start); d < time.Second {
		t.Fatalf("returned after %v: the lock was not waited for", d)
	}
	if !tableExists(t, observer, "lock_probe") {
		t.Fatal("the migration did not run")
	}
}

// A migration that ends its own backend leaves a connection on which neither the reset nor the unlock can run;
// it must be discarded, not returned to the pool.
func TestAConnectionThatCannotBeResetIsDiscardedNotPooled(t *testing.T) {
	e := newLockEnv(t)
	fsys := fstest.MapFS{"m/20261113120000_kill.sql": {Data: []byte("SELECT pg_terminate_backend(pg_backend_pid());")}}
	ms, err := migrate.LoadFS(fsys, "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := migrate.Apply(context.Background(), e.pool, ms, migrate.WithLockTimeout(time.Second)); err == nil {
		t.Fatal("a migration that ends its backend must fail")
	}
	poolIsClean(t, e)
	if err := e.pool.PingContext(context.Background()); err != nil {
		t.Fatalf("the pool is unusable: %v", err)
	}
}

// A pool whose DSN carries a lock_timeout (the runtime default of every process) must not bound the wait for the
// migration advisory lock: the migration clears the setting on its connection before it waits.
func TestAPoolDSNBoundDoesNotBoundTheWaitForTheAdvisoryLock(t *testing.T) {
	_, observer, holder, ms := lockFixture(t)
	url := pgtest.EmptySchema(t, pgtest.BaseURL(t))
	bounded, err := pgdsn.WithLockTimeoutDSN(url, 200*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	pool := pgtest.OpenDB(t, bounded, 2)
	holderLock(t, holder)
	time.AfterFunc(1200*time.Millisecond, func() {
		_, _ = holder.ExecContext(context.Background(), `SELECT pg_advisory_unlock(`+lockKey+`)`)
	})
	_ = observer
	start := time.Now()
	if err := migrate.Apply(context.Background(), pool, ms); err != nil {
		t.Fatalf("the advisory wait must ignore the DSN bound: %v", err)
	}
	if d := time.Since(start); d < time.Second {
		t.Fatalf("returned after %v: the lock was not waited for", d)
	}
}
