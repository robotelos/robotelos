// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package migrate_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/migrate"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// boundConn opens a connection of a fresh schema, with its backend pid, and an observer pool.
func boundConn(t *testing.T) (conn *sql.Conn, pid int, observer *sql.DB) {
	t.Helper()
	url := pgtest.EmptySchema(t, pgtest.BaseURL(t))
	pool := pgtest.OpenDB(t, url, 2)
	observer = pgtest.OpenDB(t, url, 1)
	conn, err := pool.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := conn.QueryRowContext(context.Background(), `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	return conn, pid, observer
}

// advisoryOf counts the advisory locks the session pid holds.
func advisoryOf(t *testing.T, observer *sql.DB, pid int) int {
	t.Helper()
	var n int
	if err := observer.QueryRowContext(context.Background(), `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND pid = $1`, pid).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestLockAndBoundHoldsTheLockWithTheBoundUntilRelease(t *testing.T) {
	conn, pid, observer := boundConn(t)
	release, err := migrate.LockAndBoundForTest(context.Background(), conn, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if n := advisoryOf(t, observer, pid); n != 1 {
		t.Fatalf("%d advisory locks held, want the migration lock", n)
	}
	var got string
	if err := conn.QueryRowContext(context.Background(), `SHOW lock_timeout`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != "1s" {
		t.Fatalf("lock_timeout = %s, want 1s", got)
	}
	release()
	if n := advisoryOf(t, observer, pid); n != 0 {
		t.Fatalf("%d advisory locks held after release, want 0", n)
	}
}

func TestLockAndBoundReleasesTheLockWhenTheBoundIsRefused(t *testing.T) {
	conn, pid, observer := boundConn(t)
	// A negative bound is refused by PostgreSQL after the lock is taken; the lock must not stay with the session.
	release, err := migrate.LockAndBoundForTest(context.Background(), conn, -time.Millisecond)
	if err == nil {
		release()
		t.Fatal("a negative lock timeout was accepted")
	}
	if release != nil {
		t.Fatal("a release was returned with the error")
	}
	if !strings.Contains(err.Error(), "set the lock timeout") {
		t.Fatalf("err = %v, want the failure to set the lock timeout", err)
	}
	if n := advisoryOf(t, observer, pid); n != 0 {
		t.Fatalf("%d advisory locks held after the refused bound, want 0", n)
	}
}

func TestLockAndBoundWithAnEndedContextTakesNoLock(t *testing.T) {
	conn, pid, observer := boundConn(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	release, err := migrate.LockAndBoundForTest(ctx, conn, time.Second)
	// database/sql reports the ended context on a pinned connection as context.Canceled or, through the driver, as
	// driver.ErrBadConn; either way the first statement fails and nothing is taken.
	if !errors.Is(err, context.Canceled) && !errors.Is(err, driver.ErrBadConn) {
		t.Fatalf("err = %v, want context.Canceled or driver.ErrBadConn", err)
	}
	if release != nil {
		t.Fatal("a release was returned with the error")
	}
	if !strings.Contains(err.Error(), "clear the lock timeout") {
		t.Fatalf("err = %v, want the failure to clear the lock timeout", err)
	}
	if n := advisoryOf(t, observer, pid); n != 0 {
		t.Fatalf("%d advisory locks held, want 0", n)
	}
}
