//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package pglock_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/internal/pgdsn"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

func TestDSNBoundAppliesToPgxpoolAndDatabaseSQLAndFailsAWaitWith55P03(t *testing.T) {
	base := pgtest.BaseURL(t)
	const bound = 200 * time.Millisecond
	// A DSN that already carries another bound and a role option: the bound must win, the role stay.
	dsn, err := pgdsn.WithLockTimeoutDSN(pgtest.WithParams(t, base, "lock_timeout", "30000", "options", "-c lock_timeout=40s"), bound)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	db := pgtest.OpenDB(t, dsn, 2)

	var got string
	if err := pool.QueryRow(ctx, `SHOW lock_timeout`).Scan(&got); err != nil || got != "200ms" {
		t.Fatalf("pgxpool lock_timeout = %q, %v", got, err)
	}
	if err := db.QueryRowContext(ctx, `SHOW lock_timeout`).Scan(&got); err != nil || got != "200ms" {
		t.Fatalf("database/sql lock_timeout = %q, %v", got, err)
	}

	const name = "dsn_probe"
	admin := pgtest.OpenDB(t, base, 2)
	_, _ = admin.ExecContext(ctx, `DROP TABLE IF EXISTS `+name)
	if _, err := admin.ExecContext(ctx, `CREATE TABLE `+name+` (id int PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(`DROP TABLE IF EXISTS ` + name) })
	if _, err := admin.ExecContext(ctx, `INSERT INTO `+name+` VALUES (1)`); err != nil {
		t.Fatal(err)
	}
	holder, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(ctx) }()
	if _, err := holder.Exec(ctx, `SELECT id FROM `+name+` FOR UPDATE`); err != nil {
		t.Fatal(err)
	}

	waiter, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = waiter.Rollback(ctx) }()
	start := time.Now()
	_, err = waiter.Exec(ctx, `SELECT id FROM `+name+` FOR UPDATE`)
	elapsed := time.Since(start)
	if !errors.Is(pglock.Classify(err), pglock.ErrLockTimeout) {
		t.Fatalf("err = %v, want a lock timeout (55P03)", err)
	}
	if elapsed < bound || elapsed > bound+3*time.Second {
		t.Fatalf("waited %v, want about %v", elapsed, bound)
	}
}
