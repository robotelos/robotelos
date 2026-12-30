//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformtest

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/url"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/internal/repo"
	"github.com/robotelos/robotelos/runtime/internal/migrate"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// DataMigrationsDir is the absolute path of db/data/migrations: the migration chain of the data
// database (ADR 0013).
func DataMigrationsDir(tb testing.TB) string {
	tb.Helper()
	return repo.Path(tb, "db", "data", "migrations")
}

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
	// Broker is as robotelos_broker: the personal connections, bound to one account and one person.
	Broker *pgxpool.Pool
	// adminURL connects as the superuser; Login derives the URL of a login from it.
	adminURL string
}

// NewDataDB creates a new database in the test PostgreSQL, applies the data chain and opens a
// pool per role. The database is dropped when the test ends.
func NewDataDB(tb testing.TB) *DataDB { return NewDataDBIn(tb, DataMigrationsDir(tb)) }

// NewDataDBIn is NewDataDB with another data chain: migrationsDir is the path of its directory.
func NewDataDBIn(tb testing.TB, migrationsDir string) *DataDB {
	tb.Helper()
	return newDataDB(tb, migrationsDir)
}

// NewSharedDataDB is the data database of a Helm install (robotelos_data): the engine chain and the data chain in one
// database. The gateway and the engine need the engine chain beside the data chain: the gateway reads the version of
// the data chain from the ledger with the right that the engine chain grants.
func NewSharedDataDB(tb testing.TB) *DataDB {
	tb.Helper()
	return newDataDB(tb, repo.Path(tb, "db", "migrations"), DataMigrationsDir(tb))
}

func newDataDB(tb testing.TB, migrationsDirs ...string) *DataDB {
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
	migrations, err := migrate.LoadDirs(migrationsDirs...)
	if err != nil {
		tb.Fatal(err)
	}
	if err := migrate.Apply(ctx, db, migrations); err != nil {
		tb.Fatalf("apply the data migrations: %v", err)
	}
	as := func(role string) string { return pgtest.WithParams(tb, admin, "options", "-c role="+role) }
	return &DataDB{
		T: tb, Name: name, adminURL: admin, WriterURL: as("robotelos_release_writer"), AppURL: as("robotelos_app"), Admin: openPool(tb, admin, 4),
		Writer: openPool(tb, as("robotelos_release_writer"), 8), App: openPool(tb, as("robotelos_app"), 8), Engine: openPool(tb, as("robotelos_engine"), 8),
		Broker: openPool(tb, as("robotelos_broker"), 8),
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

// The fleet's secret roles, as production logins are members of them (deploy/gateway/README.md).
const (
	SecretIntakeRole  = "robotelos_secret_intake"
	SecretRevokerRole = "robotelos_secret_revoker"
)

// Login creates a login with a random password that is a member of role and nothing else, and returns the URL that
// connects to this database as it. A component that checks its login (the intake, the fleet agent's revoker) refuses a
// superuser session, so it needs a real login rather than a "role" option. The login is dropped when the test ends.
func (d *DataDB) Login(role string) string {
	d.T.Helper()
	name, password := "t_login_"+pgtestRandom(d.T), pgtestRandom(d.T)+pgtestRandom(d.T)
	ctx := context.Background()
	if _, err := d.Admin.Exec(ctx, fmt.Sprintf(`CREATE ROLE %s LOGIN PASSWORD '%s' IN ROLE %s`, name, password, role)); err != nil {
		d.T.Fatalf("create a login in %s: %v", role, err)
	}
	d.T.Cleanup(func() { _, _ = d.Admin.Exec(context.Background(), `DROP ROLE IF EXISTS `+name) })
	u, err := url.Parse(d.adminURL)
	if err != nil {
		d.T.Fatal(err)
	}
	u.User = url.UserPassword(name, password)
	return u.String()
}

// RequireSecretVersionKept fails the test unless the version is still stored, ACTIVE and with its ciphertext: a
// revocation adds a row of its own and never changes or removes the version. It reads as the superuser, so the end-to-end
// tests assert this without naming the fleet's tables.
func (d *DataDB) RequireSecretVersionKept(accountID, environment, secretID, versionID string) {
	d.T.Helper()
	var state string
	var ciphertext int
	err := d.Admin.QueryRow(context.Background(), `SELECT state, octet_length(ciphertext) FROM fleet_secret_versions
		WHERE account_id = $1 AND environment = $2 AND secret_id = $3 AND version_id = $4`, accountID, environment, secretID, versionID).Scan(&state, &ciphertext)
	if err != nil {
		d.T.Fatalf("the stored secret version: %v", err)
	}
	if state != "ACTIVE" || ciphertext == 0 {
		d.T.Fatalf("the stored secret version is %s with %d bytes of ciphertext; want it kept ACTIVE with its ciphertext", state, ciphertext)
	}
}

// SecretRevocations counts the account's revocations in the fleet's data database.
func (d *DataDB) SecretRevocations(accountID string) int {
	d.T.Helper()
	var n int
	if err := d.Admin.QueryRow(context.Background(), `SELECT count(*) FROM fleet_secret_revocations WHERE account_id = $1`, accountID).Scan(&n); err != nil {
		d.T.Fatal(err)
	}
	return n
}
