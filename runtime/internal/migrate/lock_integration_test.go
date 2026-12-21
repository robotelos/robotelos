// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package migrate_test

import (
	"context"
	"database/sql"
	"testing"
	"testing/fstest"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/migrate"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

const lockKey = `hashtextextended('robotelos.migrate', 0)`

func lockFixture(t *testing.T) (pool *sql.DB, observer *sql.DB, holder *sql.Conn, ms []migrate.Migration) {
	t.Helper()
	url := pgtest.EmptySchema(t, pgtest.BaseURL(t))
	pool = pgtest.OpenDB(t, url, 2)
	observer = pgtest.OpenDB(t, url, 1)
	holderDB := pgtest.OpenDB(t, url, 1)
	var err error
	holder, err = holderDB.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Close() })
	fsys := fstest.MapFS{"m/20261113120000_lock_probe.sql": {Data: []byte("CREATE TABLE lock_probe (id int);")}}
	ms, err = migrate.LoadFS(fsys, "m")
	if err != nil {
		t.Fatal(err)
	}
	return pool, observer, holder, ms
}

func holderLock(t *testing.T, holder *sql.Conn) int {
	t.Helper()
	ctx := context.Background()
	if _, err := holder.ExecContext(ctx, `SELECT pg_advisory_lock(`+lockKey+`)`); err != nil {
		t.Fatal(err)
	}
	var pid int
	if err := holder.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	return pid
}

// advisoryHeldElsewhere counts advisory locks (granted or waiting) that belong to a session other than holderPID,
// seen from a separate session while the pool is still open with its idle connections.
func advisoryHeldElsewhere(t *testing.T, observer *sql.DB, holderPID int) int {
	t.Helper()
	// A backend that was waiting when its client went away only notices later; give it two seconds to end.
	n := 0
	for deadline := time.Now().Add(2 * time.Second); ; {
		n = advisoryNow(t, observer, holderPID)
		if n == 0 || time.Now().After(deadline) {
			return n
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func advisoryNow(t *testing.T, observer *sql.DB, holderPID int) int {
	t.Helper()
	var n int
	var detail string
	if err := observer.QueryRowContext(context.Background(),
		`SELECT count(*), COALESCE(string_agg(pid || ' granted=' || granted, ', '), '') FROM pg_locks WHERE locktype = 'advisory' AND pid <> $1`, holderPID).Scan(&n, &detail); err != nil {
		t.Fatal(err)
	}
	if n > 0 {
		t.Logf("advisory entries: %s", detail)
	}
	return n
}

func TestACancelledWaitForTheLockLeavesNoLockOnAPooledConnection(t *testing.T) {
	ops := map[string]func(context.Context, *sql.DB, []migrate.Migration) error{
		"apply": func(ctx context.Context, db *sql.DB, ms []migrate.Migration) error { return migrate.Apply(ctx, db, ms) },
		"repair": func(ctx context.Context, db *sql.DB, ms []migrate.Migration) error {
			return migrate.Repair(ctx, db, ms, ms[0].Version, migrate.RepairApplied)
		},
	}
	for name, op := range ops {
		t.Run(name, func(t *testing.T) {
			pool, observer, holder, ms := lockFixture(t)
			holderPID := holderLock(t, holder)

			for i := 0; i < 5; i++ {
				ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
				err := op(ctx, pool, ms)
				cancel()
				if err == nil {
					t.Fatal("the lock is held by another session: the call must fail when its context ends")
				}
				if n := advisoryHeldElsewhere(t, observer, holderPID); n != 0 {
					t.Fatalf("round %d: %d advisory lock entries remain on pool sessions after the cancelled wait", i, n)
				}
			}

			if _, err := holder.ExecContext(context.Background(), `SELECT pg_advisory_unlock(`+lockKey+`)`); err != nil {
				t.Fatal(err)
			}
			if err := op(context.Background(), pool, ms); err != nil {
				t.Fatalf("with the lock free the call must succeed: %v", err)
			}
			if n := advisoryHeldElsewhere(t, observer, holderPID); n != 0 {
				t.Fatalf("%d advisory locks remain after a successful call", n)
			}
		})
	}
}

// A lock granted just as the context ends must be released, not left on a connection that goes back to the pool.
func TestALockGrantedAtTheMomentOfCancellationIsNotLeaked(t *testing.T) {
	pool, observer, holder, ms := lockFixture(t)
	holderPID := holderLock(t, holder)
	for i := 0; i < 30; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- migrate.Apply(ctx, pool, ms) }()
		time.Sleep(40 * time.Millisecond) // the migrator waits on the lock
		// Free the lock and cancel at the same moment, so the grant and the cancellation race.
		if _, err := holder.ExecContext(context.Background(), `SELECT pg_advisory_unlock(`+lockKey+`)`); err != nil {
			t.Fatal(err)
		}
		cancel()
		<-done
		if n := advisoryHeldElsewhere(t, observer, holderPID); n != 0 {
			t.Fatalf("round %d: %d advisory locks left on pool sessions", i, n)
		}
		if _, err := holder.ExecContext(context.Background(), `SELECT pg_advisory_lock(`+lockKey+`)`); err != nil {
			t.Fatal(err)
		}
		// A migration that did run is undone so each round starts equal.
		if _, err := pool.ExecContext(context.Background(), `DROP TABLE IF EXISTS lock_probe; DROP TABLE IF EXISTS robotelos_schema_migrations`); err != nil {
			t.Fatal(err)
		}
	}
}
