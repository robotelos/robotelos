//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformtest

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"net/url"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/internal/migrate"
	"github.com/robotelos/robotelos/runtime/internal/pgtest"
)

// DataMigrationsDir is the path of db/data/migrations seen from a package four levels below the
// repository root (runtime/internal/x/y): the migration chain of the data database (ADR 0013).
const DataMigrationsDir = "../../../../db/data/migrations"

// DataDB is a data plane database: a real PostgreSQL database of its own, created next to the
// control plane's, with only the data chain applied. PostgreSQL cannot join or reference across
// databases, so nothing in a test can reach the control plane's tables through it.
type DataDB struct {
	T    testing.TB
	Name string
	// Admin is the superuser: for assertions that must see everything.
	Admin *pgxpool.Pool
	// WriterURL connects as robotelos_release_writer. A process outside the test (the fleet agent
	// binary) uses it; it carries the test database's credentials and works only against it.
	WriterURL string
	// AppURL connects as robotelos_app, for a process under test (the gateway's data pool) that opens its own pool.
	AppURL string
	// Writer is as robotelos_release_writer: the distributor's role, which adds releases and moves pointers.
	Writer *pgxpool.Pool
	// App is as robotelos_app: admission, bound to one account by robotelos.account_id.
	App *pgxpool.Pool
	// Engine is as robotelos_engine: the engine, across accounts.
	Engine *pgxpool.Pool
}

// NewDataDB creates a new database in the test PostgreSQL, applies the data chain and opens a
// pool per role. The database is dropped when the test ends.
func NewDataDB(tb testing.TB) *DataDB { return NewDataDBIn(tb, DataMigrationsDir) }

// NewDataDBIn is NewDataDB for a test in a package at another depth: migrationsDir is the path of
// db/data/migrations seen from that package.
func NewDataDBIn(tb testing.TB, migrationsDir string) *DataDB {
	tb.Helper()
	base := pgtest.BaseURL(tb)
	name := "data_" + pgtestRandom(tb)
	root, err := sql.Open("pgx", base)
	if err != nil {
		tb.Fatal(err)
	}
	if _, err := root.ExecContext(context.Background(), `CREATE DATABASE `+name); err != nil {
		_ = root.Close()
		tb.Fatalf("create the data database: %v", err)
	}
	tb.Cleanup(func() {
		_, _ = root.ExecContext(context.Background(), `DROP DATABASE IF EXISTS `+name+` WITH (FORCE)`)
		_ = root.Close()
	})
	u, err := url.Parse(base)
	if err != nil {
		tb.Fatal(err)
	}
	u.Path = "/" + name
	admin := u.String()

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	db := pgtest.OpenDB(tb, admin, 2)
	migrations, err := migrate.LoadDir(migrationsDir)
	if err != nil {
		tb.Fatal(err)
	}
	if err := migrate.Apply(ctx, db, migrations); err != nil {
		tb.Fatalf("apply the data migrations: %v", err)
	}
	as := func(role string) string { return pgtest.WithParams(tb, admin, "options", "-c role="+role) }
	return &DataDB{
		T: tb, Name: name, WriterURL: as("robotelos_release_writer"), AppURL: as("robotelos_app"), Admin: openPool(tb, admin, 4),
		Writer: openPool(tb, as("robotelos_release_writer"), 8), App: openPool(tb, as("robotelos_app"), 8), Engine: openPool(tb, as("robotelos_engine"), 8),
	}
}

func pgtestRandom(tb testing.TB) string {
	tb.Helper()
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		tb.Fatal(err)
	}
	return hex.EncodeToString(b[:])
}

// CurrentDatabase returns the name of the database a pool is connected to.
func CurrentDatabase(tb testing.TB, pool *pgxpool.Pool) string {
	tb.Helper()
	var name string
	if err := pool.QueryRow(context.Background(), `SELECT current_database()`).Scan(&name); err != nil {
		tb.Fatal(err)
	}
	return name
}

// TableExists reports whether the pool's database has a table of that name in its search path.
func TableExists(tb testing.TB, pool *pgxpool.Pool, table string) bool {
	tb.Helper()
	var found *string
	if err := pool.QueryRow(context.Background(), `SELECT to_regclass($1)::text`, table).Scan(&found); err != nil {
		tb.Fatal(err)
	}
	return found != nil
}
