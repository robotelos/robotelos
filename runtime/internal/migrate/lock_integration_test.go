//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migrate

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	testcontainers "github.com/testcontainers/testcontainers-go"
	postgrescontainer "github.com/testcontainers/testcontainers-go/modules/postgres"
)

// If PostgreSQL grants the session lock but its result is lost to the caller,
// the connection must unlock it or be discarded before it returns to the pool.
func TestMigrationLockLostResultDoesNotLeakBackend(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	container, err := postgrescontainer.Run(ctx, "postgres:17.6-alpine",
		postgrescontainer.WithDatabase("robotelos_test"),
		postgrescontainer.WithUsername("robotelos_test"),
		postgrescontainer.WithPassword("robotelos_test"),
		postgrescontainer.BasicWaitStrategies(),
		testcontainers.WithCmdArgs("-c", "max_connections=30"),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := testcontainers.TerminateContainer(container); err != nil {
			t.Errorf("terminate PostgreSQL test container: %v", err)
		}
	})
	url, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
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
