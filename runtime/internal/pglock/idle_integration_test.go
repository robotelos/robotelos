//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package pglock_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/internal/pgdsn"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

const idleSettingSQL = `SELECT setting FROM pg_settings WHERE name = 'idle_in_transaction_session_timeout'`

// The DSN a process builds from its environment bounds an idle transaction on every connection of a pool: two held at once
// with pgxpool and with database/sql, and the new one a pool opens after PostgreSQL ended the old one. An existing value of
// 0 (no limit), as a parameter and inside options, is replaced.
func TestDSNFromEnvBoundsIdleTransactionsOnEveryPooledConnection(t *testing.T) {
	base := pgtest.BaseURL(t)
	dsn, err := pgdsn.DSNFromEnv(func(string) string { return "" },
		pgtest.WithParams(t, base, "idle_in_transaction_session_timeout", "0", "options", "-c idle_in_transaction_session_timeout=0"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	want := "10000" // pg_settings reports the setting in milliseconds

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var pids []int
	for range 2 {
		c, err := pool.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Release()
		var got string
		var pid int
		if err := c.QueryRow(ctx, `SELECT pg_backend_pid(), (`+idleSettingSQL+`)`).Scan(&pid, &got); err != nil || got != want {
			t.Fatalf("pgxpool connection %d: idle bound %q, %v; want %s", len(pids), got, err, want)
		}
		pids = append(pids, pid)
	}
	if pids[0] == pids[1] {
		t.Fatal("the two pgxpool connections are one session")
	}

	db := pgtest.OpenDB(t, dsn, 2)
	held := make([]*sql.Conn, 0, 2)
	for range 2 {
		c, err := db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, c)
		var got string
		if err := c.QueryRowContext(ctx, idleSettingSQL).Scan(&got); err != nil || got != want {
			t.Fatalf("database/sql connection %d: idle bound %q, %v; want %s", len(held), got, err, want)
		}
	}
	for _, c := range held {
		_ = c.Close()
	}

	// PostgreSQL ends a session of the pool; the pool opens a new one, which carries the bound again.
	db1 := pgtest.OpenDB(t, dsn, 1)
	var old int
	if err := db1.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&old); err != nil {
		t.Fatal(err)
	}
	admin := pgtest.OpenDB(t, base, 1)
	if _, err := admin.ExecContext(ctx, `SELECT pg_terminate_backend($1)`, old); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		var pid int
		var got string
		err := db1.QueryRowContext(ctx, `SELECT pg_backend_pid(), (`+idleSettingSQL+`)`).Scan(&pid, &got)
		if err == nil {
			if pid == old {
				t.Fatal("the ended session still answers")
			}
			if got != want {
				t.Fatalf("the new connection: idle bound %q; want %s", got, want)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the pool did not recover: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
