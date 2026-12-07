//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migrate_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/migrate"
	"github.com/robotelos/robotelos/runtime/internal/pgtest"
)

// If PostgreSQL grants the session lock but its result is lost to the caller,
// the connection must unlock it or be discarded before it returns to the pool.
func TestMigrationLockLostResultDoesNotLeakBackend(t *testing.T) {
	if usesExternalTestDatabase {
		t.Skip("the migration lock test uses the database-wide production key; skip on a shared external database")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	db := pgtest.OpenDB(t, pgtest.BaseURL(t), 2)
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()

	err = migrate.TakeMigrationLockWithForTest(ctx, conn, func(ctx context.Context, conn *sql.Conn) (bool, error) {
		var acquired bool
		if err := conn.QueryRowContext(ctx, `SELECT pg_try_advisory_lock(hashtextextended('robotelos.migrate', 0))`).Scan(&acquired); err != nil {
			return false, err
		}
		if !acquired {
			t.Fatal("test backend did not acquire the migration lock")
		}
		// Model cancellation after PostgreSQL granted the lock but before the
		// migration runner learned that it succeeded.
		cancel()
		return false, context.Canceled
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("acquisition error = %v, want context canceled", err)
	}

	oracleCtx, cancelOracle := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancelOracle()
	oracle, err := db.Conn(oracleCtx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = oracle.Close() }()
	var acquired bool
	if err := oracle.QueryRowContext(oracleCtx, `SELECT pg_try_advisory_lock(hashtextextended('robotelos.migrate', 0))`).Scan(&acquired); err != nil {
		t.Fatal(err)
	}
	if !acquired {
		t.Fatal("an independent backend could not acquire the lock after a lost result")
	}
	var released bool
	if err := oracle.QueryRowContext(oracleCtx, `SELECT pg_advisory_unlock(hashtextextended('robotelos.migrate', 0))`).Scan(&released); err != nil || !released {
		t.Fatalf("release oracle lock: released=%v err=%v", released, err)
	}
}
