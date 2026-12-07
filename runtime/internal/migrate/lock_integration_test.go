//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migrate

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// If PostgreSQL grants the session lock but its result is lost to the caller,
// the connection must unlock it or be discarded before it returns to the pool.
func TestMigrationLockLostResultDoesNotLeakBackend(t *testing.T) {
	url := os.Getenv("ROBOTELOS_TEST_DATABASE_URL")
	if url == "" {
		t.Fatal("pgtest TestMain did not provide the shared PostgreSQL URL")
	}
	db, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(2)
	t.Cleanup(func() { _ = db.Close() })
	conn, err := db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()

	err = takeMigrationLockWith(context.Background(), conn, func(ctx context.Context, conn *sql.Conn) (bool, error) {
		var acquired bool
		if err := conn.QueryRowContext(ctx, `SELECT pg_try_advisory_lock(hashtextextended('robotelos.migrate', 0))`).Scan(&acquired); err != nil {
			return false, err
		}
		if !acquired {
			t.Fatal("test backend did not acquire the migration lock")
		}
		// Model the network/context race after PostgreSQL granted the lock but
		// before the migration runner learned that it succeeded.
		return false, context.Canceled
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("acquisition error = %v, want context canceled", err)
	}

	oracle, err := db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = oracle.Close() }()
	var acquired bool
	if err := oracle.QueryRowContext(context.Background(), `SELECT pg_try_advisory_lock(hashtextextended('robotelos.migrate', 0))`).Scan(&acquired); err != nil {
		t.Fatal(err)
	}
	if !acquired {
		t.Fatal("an independent backend could not acquire the lock after a lost result")
	}
	var released bool
	if err := oracle.QueryRowContext(context.Background(), `SELECT pg_advisory_unlock(hashtextextended('robotelos.migrate', 0))`).Scan(&released); err != nil || !released {
		t.Fatalf("release oracle lock: released=%v err=%v", released, err)
	}
}
