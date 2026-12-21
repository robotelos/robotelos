//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migraterace

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robotelos/robotelos/runtime/internal/migrate"
)

// workerNoBypassFile is the engine migration that removes BYPASSRLS from robotelos_worker (issue #446).
const workerNoBypassFile = "20261213121804_worker_no_bypassrls.sql"

func workerBypasses(t *testing.T, admin *sql.DB) bool {
	t.Helper()
	var bypass bool
	if err := admin.QueryRow(`SELECT rolbypassrls FROM pg_roles WHERE rolname = 'robotelos_worker'`).Scan(&bypass); err != nil {
		t.Fatal(err)
	}
	return bypass
}

// Two engine databases of one cluster migrate at the same time. The migration lock is per database, so both
// reach the ALTER ROLE of robotelos_worker together; both must succeed and leave the role without BYPASSRLS.
func TestTwoEngineDatabasesRemoveTheWorkerBypassConcurrently(t *testing.T) {
	admin := server(t)
	chain := gatewayChain(t)
	const rounds = 10
	for i := range rounds {
		ok := t.Run(fmt.Sprintf("round_%02d", i), func(t *testing.T) {
			a := newDatabase(t, admin, fmt.Sprintf("worker_a_%02d", i))
			b := newDatabase(t, admin, fmt.Sprintf("worker_b_%02d", i))
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			start := make(chan struct{})
			var wg sync.WaitGroup
			var aErr, bErr error
			wg.Add(2)
			go func() { defer wg.Done(); <-start; aErr = migrate.Apply(ctx, a, chain) }()
			go func() { defer wg.Done(); <-start; bErr = migrate.Apply(ctx, b, chain) }()
			close(start)
			wg.Wait()
			if aErr != nil || bErr != nil {
				t.Fatalf("first database: %v; second database: %v", aErr, bErr)
			}
			if workerBypasses(t, admin) {
				t.Fatal("robotelos_worker still bypasses row level security")
			}
		})
		dropRoles(t, admin)
		if !ok {
			break
		}
	}
}

// The collision, made certain: one database has altered robotelos_worker and not committed yet, and the
// other database's migration reaches its own ALTER ROLE and waits. When the first commits, the waiting
// ALTER fails with "tuple concurrently updated"; the migration must re-check and pass.
func TestTheWorkerBypassMigrationSurvivesAnUncommittedAlterInAnotherDatabase(t *testing.T) {
	admin := server(t)
	dropRoles(t, admin)
	t.Cleanup(func() { dropRoles(t, admin) })
	// The role as the first engine migration creates it.
	if _, err := admin.Exec(`CREATE ROLE robotelos_worker NOLOGIN NOSUPERUSER BYPASSRLS`); err != nil {
		t.Fatal(err)
	}
	held := newDatabase(t, admin, "worker_held")
	waiting := newDatabase(t, admin, "worker_waiting")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	conn, err := held.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, guardBlock(t, engineDir(t)+"/"+workerNoBypassFile)); err != nil {
		t.Fatalf("the holder's block: %v", err)
	}

	done := make(chan error, 1)
	chain := gatewayChain(t)
	go func() { done <- migrate.Apply(ctx, waiting, chain) }()

	deadline := time.Now().Add(90 * time.Second)
	for {
		var n int
		if err := admin.QueryRow(`SELECT count(*) FROM pg_stat_activity
			WHERE datname = 'worker_waiting' AND wait_event_type = 'Lock' AND query LIKE '%robotelos_worker%'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("the migration ended (%v) without ever waiting on the open ALTER: no collision happened", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("the second migration never waited on the open ALTER: no collision happened")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit the holder: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("the colliding migration failed: %v", err)
	}
	if workerBypasses(t, admin) {
		t.Fatal("robotelos_worker still bypasses row level security")
	}
}

// An owner with CREATEROLE but without BYPASSRLS runs the engine chain. PostgreSQL 16 and later refuse any
// BYPASSRLS clause from such a role, so the migration passes only when robotelos_worker is already plain,
// and otherwise fails with a permission error and leaves the role as it was.
func TestACreateRoleOwnerWithoutBypassPassesOnlyWhenTheWorkerIsAlreadyPlain(t *testing.T) {
	admin := server(t)
	engine, err := migrate.LoadDir(engineDir(t))
	if err != nil {
		t.Fatal(err)
	}
	for i, tc := range []struct {
		name       string
		bypass     bool
		wantDenied bool
	}{
		{"worker already plain", false, false},
		{"worker still bypasses", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dropRoles(t, admin)
			t.Cleanup(func() { dropRoles(t, admin) })
			attr := "NOBYPASSRLS"
			if tc.bypass {
				attr = "BYPASSRLS"
			}
			for _, s := range []string{
				`CREATE ROLE robotelos_worker NOLOGIN NOSUPERUSER ` + attr,
				`CREATE ROLE robotelos_test_owner LOGIN CREATEROLE NOSUPERUSER NOBYPASSRLS PASSWORD 'owner-pw'`,
				`GRANT robotelos_worker TO robotelos_test_owner WITH ADMIN OPTION`,
			} {
				if _, err := admin.Exec(s); err != nil {
					t.Fatalf("%s: %v", s, err)
				}
			}
			name := fmt.Sprintf("worker_owner_%d", i)
			if _, err := admin.Exec(`CREATE DATABASE ` + name + ` OWNER robotelos_test_owner`); err != nil {
				t.Fatal(err)
			}
			u, err := url.Parse(dbURL(t, name))
			if err != nil {
				t.Fatal(err)
			}
			u.User = url.UserPassword("robotelos_test_owner", "owner-pw")
			owner, err := sql.Open("pgx", u.String())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				_ = owner.Close()
				_, _ = admin.Exec(`DROP DATABASE IF EXISTS ` + name + ` WITH (FORCE)`)
			})
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			err = migrate.Apply(ctx, owner, engine)
			if !tc.wantDenied {
				if err != nil {
					t.Fatalf("the engine chain as a CREATEROLE owner: %v", err)
				}
			} else {
				var pgErr *pgconn.PgError
				if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
					t.Fatalf("err = %v, want a permission error (42501)", err)
				}
			}
			if got := workerBypasses(t, admin); got != tc.bypass {
				t.Fatalf("robotelos_worker bypassrls = %v, want it unchanged (%v)", got, tc.bypass)
			}
		})
	}
}
