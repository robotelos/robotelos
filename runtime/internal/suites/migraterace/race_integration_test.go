//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package migraterace checks that the gateway's migration chain (engine and control, one database) and
// the fleet agent's chain (data, another database) can run at the same time on one PostgreSQL server,
// as a fresh install runs them. Roles are cluster-wide, so both chains create robotelos_app and
// robotelos_engine, and the loser of a race must not fail. The tests own their server: they drop every
// non-system role between runs, so they never run against ROBOTELOS_TEST_DATABASE_URL.
package migraterace

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robotelos/robotelos/internal/repo"
	"github.com/robotelos/robotelos/runtime/internal/migrate"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

func engineDir(tb testing.TB) string {
	tb.Helper()
	return repo.Path(tb, "db", "migrations")
}
func controlDir(tb testing.TB) string {
	tb.Helper()
	return repo.Path(tb, "db", "control", "migrations")
}
func dataDir(tb testing.TB) string {
	tb.Helper()
	return repo.Path(tb, "db", "data", "migrations")
}

// externalServer is true when the caller named a database; the tests then skip, because they
// drop roles of the whole cluster.
var externalServer = os.Getenv("ROBOTELOS_TEST_DATABASE_URL") != ""

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

func server(t *testing.T) *sql.DB {
	t.Helper()
	if externalServer {
		t.Skip("ROBOTELOS_TEST_DATABASE_URL names a server: these tests drop roles cluster-wide and need a container of their own")
	}
	db, err := sql.Open("pgx", pgtest.BaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func dbURL(t *testing.T, name string) string {
	t.Helper()
	u, err := url.Parse(pgtest.BaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	return u.String()
}

// newDatabase creates an empty database and returns a pool on it. The pool and the database go
// when the test ends.
func newDatabase(t *testing.T, admin *sql.DB, name string) *sql.DB {
	t.Helper()
	if _, err := admin.Exec(`CREATE DATABASE ` + name); err != nil {
		t.Fatalf("create database %s: %v", name, err)
	}
	db, err := sql.Open("pgx", dbURL(t, name))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(3)
	t.Cleanup(func() {
		_ = db.Close()
		_, _ = admin.Exec(`DROP DATABASE IF EXISTS ` + name + ` WITH (FORCE)`)
	})
	return db
}

// dropRoles removes every role the migrations made: all but the system roles and the superusers.
// Run it after the databases are gone, or the roles still hold privileges there.
func dropRoles(t *testing.T, admin *sql.DB) {
	t.Helper()
	rows, err := admin.Query(`SELECT rolname FROM pg_roles WHERE rolname NOT LIKE 'pg\_%' AND NOT rolsuper`)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		names = append(names, n)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	_ = rows.Close()
	for _, n := range names {
		if _, err := admin.Exec(`DROP ROLE "` + strings.ReplaceAll(n, `"`, `""`) + `"`); err != nil {
			t.Fatalf("drop role %s: %v", n, err)
		}
	}
}

func roleNames(t *testing.T, admin *sql.DB) map[string]bool {
	t.Helper()
	rows, err := admin.Query(`SELECT rolname FROM pg_roles`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	got := map[string]bool{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		got[n] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return got
}

func gatewayChain(t *testing.T) []migrate.Migration {
	t.Helper()
	ms, err := migrate.LoadDirs(engineDir(t), controlDir(t))
	if err != nil {
		t.Fatal(err)
	}
	return ms
}

func dataChain(t *testing.T) []migrate.Migration {
	t.Helper()
	ms, err := migrate.LoadDir(dataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	return ms
}

func assertRoles(t *testing.T, admin *sql.DB, label string, want ...string) {
	t.Helper()
	roles := roleNames(t, admin)
	// Every role the migrations made (not a system role, not a superuser) carries the product prefix.
	rows, err := admin.Query(`SELECT rolname FROM pg_roles WHERE rolname NOT LIKE 'pg\_%' AND NOT rolsuper`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(n, "robotelos_") {
			t.Errorf("%s: the role %s does not carry the product prefix robotelos_", label, n)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for _, want := range want {
		if !roles[want] {
			t.Errorf("%s: the role %s is missing", label, want)
		}
	}
}

// Both chains, started together on two fresh databases of one server, both succeed. Twenty rounds,
// because a race shows only some of the time.
func TestBothChainsMigrateConcurrentlyOnOneServer(t *testing.T) {
	admin := server(t)
	gateway, data := gatewayChain(t), dataChain(t)
	const rounds = 20
	for i := range rounds {
		ok := t.Run(fmt.Sprintf("round_%02d", i), func(t *testing.T) {
			gw := newDatabase(t, admin, fmt.Sprintf("race_gw_%02d", i))
			fa := newDatabase(t, admin, fmt.Sprintf("race_fa_%02d", i))
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			start := make(chan struct{})
			var wg sync.WaitGroup
			var gwErr, faErr error
			wg.Add(2)
			go func() { defer wg.Done(); <-start; gwErr = migrate.Apply(ctx, gw, gateway) }()
			go func() { defer wg.Done(); <-start; faErr = migrate.Apply(ctx, fa, data) }()
			close(start)
			wg.Wait()
			if gwErr != nil {
				t.Errorf("gateway chain: %v", gwErr)
			}
			if faErr != nil {
				t.Errorf("fleet agent chain: %v", faErr)
			}
			assertRoles(t, admin, fmt.Sprintf("round %d", i), "robotelos_app", "robotelos_engine", "robotelos_worker")
		})
		// t.Run has run its cleanups, which dropped the databases; the roles go now, so the next
		// round starts on an empty cluster.
		dropRoles(t, admin)
		if !ok {
			t.Log("stopping after the first failing round")
			break
		}
	}
}

// guardBlock returns the first DO block of a migration file, as it stands in the file.
func guardBlock(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // a fixed path in the repository
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	start := strings.Index(s, "DO $$")
	if start < 0 {
		t.Fatalf("%s: no DO block found", path)
	}
	end := strings.Index(s[start:], "\n$$;")
	if end < 0 {
		t.Fatalf("%s: the DO block does not end", path)
	}
	return s[start : start+end+len("\n$$;")]
}

// The collision, made certain: one session has created robotelos_app and not committed yet, and the
// other chain's migration reaches its own CREATE ROLE and waits on it. When the first session commits,
// the waiting CREATE ROLE fails with unique_violation unless the migration handles that. The test
// fails if the second migration never waits, so it cannot pass without a real collision.
func TestAMigrationSurvivesTheRoleBeingCreatedByAnUncommittedSession(t *testing.T) {
	admin := server(t)
	cases := []struct {
		name   string
		holder string // the file whose first DO block the open transaction runs
		waiter func(*testing.T) []migrate.Migration
		roles  []string // what must exist afterwards
	}{
		{"control chain holds, fleet agent chain waits", controlDir(t) + "/20261115100000_control_roles.sql", dataChain, []string{"robotelos_app", "robotelos_engine"}},
		{"fleet agent chain holds, gateway chain waits", dataDir(t) + "/20261118090000_release_store.sql", gatewayChain, []string{"robotelos_app", "robotelos_engine", "robotelos_worker"}},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dropRoles(t, admin)
			heldName, waitName := fmt.Sprintf("held_%d", i), fmt.Sprintf("waiting_%d", i)
			held := newDatabase(t, admin, heldName)
			waiting := newDatabase(t, admin, waitName)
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
			if _, err := tx.ExecContext(ctx, guardBlock(t, tc.holder)); err != nil {
				t.Fatalf("the holder's guard block: %v", err)
			}

			done := make(chan error, 1)
			chain := tc.waiter(t)
			go func() { done <- migrate.Apply(ctx, waiting, chain) }()

			deadline := time.Now().Add(90 * time.Second)
			for {
				var n int
				if err := admin.QueryRow(`SELECT count(*) FROM pg_stat_activity
					WHERE datname = $1 AND wait_event_type = 'Lock'`, waitName).Scan(&n); err != nil {
					t.Fatal(err)
				}
				if n > 0 {
					break
				}
				select {
				case err := <-done:
					t.Fatalf("the migration ended (%v) without ever waiting on the open role: no collision happened", err)
				default:
				}
				if time.Now().After(deadline) {
					t.Fatal("no backend of the second migration ever waited on a lock: no collision happened")
				}
				time.Sleep(50 * time.Millisecond)
			}

			if err := tx.Commit(); err != nil {
				t.Fatalf("commit the holder: %v", err)
			}
			if err := <-done; err != nil {
				var pgErr *pgconn.PgError
				if errors.As(err, &pgErr) {
					t.Fatalf("the colliding migration failed with SQLSTATE %s: %v", pgErr.Code, err)
				}
				t.Fatalf("the colliding migration failed: %v", err)
			}
			assertRoles(t, admin, tc.name, tc.roles...)
		})
	}
}
