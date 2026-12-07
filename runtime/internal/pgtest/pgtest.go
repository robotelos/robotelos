//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package pgtest gives integration tests a real PostgreSQL: one throwaway
// container per test binary (Testcontainers, see Run) or the database named by
// ROBOTELOS_TEST_DATABASE_URL, a private schema per test with every migration applied, and connection URLs
// for the roles the application really uses. It is built only with the
// integration tag.
package pgtest

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // the "pgx" database/sql driver
	testcontainers "github.com/testcontainers/testcontainers-go"
	postgrescontainer "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/robotelos/robotelos/internal/repo"
	"github.com/robotelos/robotelos/runtime/internal/migrate"
)

// MigrationsDir is the absolute path of db/migrations.
func MigrationsDir(tb testing.TB) string {
	tb.Helper()
	return repo.Path(tb, "db", "migrations")
}

// envURL names a database of the caller; Run exports it for child processes.
const envURL = "ROBOTELOS_TEST_DATABASE_URL"

// maxConnections is what the started server accepts. The default of 100 is for one
// test's pools; here one server serves a whole binary, and the pools of a single large
// test (a scenario world, a load test with WithMaxConns(32) per role) already come close
// to it. An unused slot costs little, so there is a wide margin for parallel tests.
const maxConnections = 500

// server is the one PostgreSQL of a test binary.
type server struct {
	// start is the seam of the tests of this package.
	start func(context.Context) (url string, stop func() error, err error)

	mu      sync.Mutex
	serving bool // the tests run inside serve, which stops what was started
	url     string
	stop    func() error
	err     error // of the start, kept for every later caller
}

var shared = &server{start: startContainer}

// Run runs the tests of a package that uses BaseURL. The first call of BaseURL starts one
// PostgreSQL container for the whole test binary, unless ROBOTELOS_TEST_DATABASE_URL names a
// database, and Run terminates it after the tests. Call it from TestMain:
//
//	func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }
func Run(m *testing.M) int {
	return shared.serve(func() int {
		// Start before test execution and export the shared URL. A test in a
		// package that pgtest cannot be imported from (for example migrate,
		// which pgtest itself imports) can still share this one server through
		// ROBOTELOS_TEST_DATABASE_URL.
		if _, err := shared.baseURL(); err != nil {
			fmt.Fprintf(os.Stderr, "start PostgreSQL for integration tests: %v\n", err)
			return 1
		}
		return m.Run()
	})
}

// BaseURL returns the database to test against: ROBOTELOS_TEST_DATABASE_URL, or the
// container of this test binary, which needs Run in TestMain. The user is a superuser:
// tests create schemas and then switch to the application roles. The database is shared
// by all tests of the binary, so a test keeps to a schema of its own (NewSchema).
func BaseURL(t testing.TB) string {
	t.Helper()
	u, err := shared.baseURL()
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func (s *server) serve(tests func() int) (code int) {
	s.mu.Lock()
	s.serving = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.serving = false
		if s.stop == nil {
			return
		}
		if err := s.stop(); err != nil {
			fmt.Fprintf(os.Stderr, "terminate the PostgreSQL test container: %v\n", err)
			if code == 0 {
				code = 1
			}
		}
		s.stop = nil
	}()
	return tests()
}

func (s *server) baseURL() (string, error) {
	if u := os.Getenv(envURL); u != "" {
		return u, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.serving {
		return "", errors.New("no PostgreSQL for this test binary: call pgtest.Run from TestMain, or set " + envURL)
	}
	if s.url == "" && s.err == nil {
		s.url, s.stop, s.err = s.start(context.Background())
		if s.err == nil {
			// Child processes (fuzz workers and crash tests re-run the test binary) reuse this database.
			s.err = os.Setenv(envURL, s.url)
		}
	}
	if s.err != nil {
		return "", fmt.Errorf("start the PostgreSQL test container (is Docker or Podman running? otherwise set %s): %w", envURL, s.err)
	}
	return s.url, nil
}

func startContainer(ctx context.Context) (string, func() error, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	container, err := postgrescontainer.Run(ctx, "postgres:17.6-alpine",
		postgrescontainer.WithDatabase("robotelos_test"),
		postgrescontainer.WithUsername("robotelos_test"),
		postgrescontainer.WithPassword("robotelos_test"),
		postgrescontainer.BasicWaitStrategies(),
		// WithCmdArgs appends; WithCmd would drop the module's fsync=off.
		testcontainers.WithCmdArgs("-c", "max_connections="+strconv.Itoa(maxConnections)),
	)
	stop := func() error { return testcontainers.TerminateContainer(container) }
	if err != nil {
		return "", nil, errors.Join(err, stop())
	}
	u, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		return "", nil, errors.Join(fmt.Errorf("connection string: %w", err), stop())
	}
	return u, stop, nil
}

// WithParams returns the URL with extra query parameters. pgx does not decode '+'
// as a space, so spaces are written as %20.
func WithParams(t testing.TB, base string, kv ...string) string {
	t.Helper()
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	for i := 0; i+1 < len(kv); i += 2 {
		q.Set(kv[i], kv[i+1])
	}
	u.RawQuery = strings.ReplaceAll(q.Encode(), "+", "%20")
	return u.String()
}

// Schema is a private schema with every migration applied, and how to connect to it.
type Schema struct {
	Name   string
	Admin  string // the superuser in the schema: for setup and for assertions that must see everything
	App    string // as robotelos_app: bound by row level security
	Worker string // as robotelos_worker: claims queued work across accounts
	// Engine is as robotelos_engine: runs the durable engine across accounts.
	Engine string
	// Retention is as robotelos_retention: closes idle conversations and deletes
	// expired ones across accounts.
	Retention string
	// Control is as robotelos_control: the control plane's workers (outbox, reconciler,
	// platform administration) across accounts.
	Control string
	// Fleet is as robotelos_fleet: the fleet coordinator, scoped to one fleet by the
	// robotelos.fleet_id setting and to the accounts that fleet was granted.
	Fleet string
}

func randomName(t testing.TB) string {
	t.Helper()
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	return "t_" + hex.EncodeToString(b[:])
}

func createSchema(t testing.TB, base string) string {
	t.Helper()
	name := randomName(t)
	root, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = root.Exec(`DROP SCHEMA IF EXISTS ` + name + ` CASCADE`)
		_ = root.Close()
	})
	if _, err := root.Exec(`CREATE SCHEMA ` + name); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	return name
}

// EmptySchema creates a schema with nothing in it and returns the superuser URL.
func EmptySchema(t testing.TB, base string) string {
	t.Helper()
	return WithParams(t, base, "search_path", createSchema(t, base))
}

// NewSchema creates a private schema, applies every migration in it and returns
// URLs for the superuser and for the two application roles. Each call is isolated
// from every other, and nothing outside the schema is touched. migrationsDir is
// where the *.sql files are (MigrationsDir(t) for the engine chain).
func NewSchema(t testing.TB, base, migrationsDir string) Schema {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	name := createSchema(t, base)
	s := Schema{
		Name:      name,
		Admin:     WithParams(t, base, "search_path", name),
		App:       WithParams(t, base, "search_path", name, "options", "-c role=robotelos_app"),
		Worker:    WithParams(t, base, "search_path", name, "options", "-c role=robotelos_worker"),
		Retention: WithParams(t, base, "search_path", name, "options", "-c role=robotelos_retention"),
		Engine:    WithParams(t, base, "search_path", name, "options", "-c role=robotelos_engine"),
		Control:   WithParams(t, base, "search_path", name, "options", "-c role=robotelos_control"),
		Fleet:     WithParams(t, base, "search_path", name, "options", "-c role=robotelos_fleet"),
	}
	db := OpenDB(t, s.Admin, 2)
	migrations, err := migrate.LoadInstance(migrationsDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrate.Apply(ctx, db, migrations); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	return s
}

// OpenDB opens a pool that is closed when the test ends.
func OpenDB(t testing.TB, url string, maxConns int) *sql.DB {
	t.Helper()
	db, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(maxConns)
	t.Cleanup(func() { _ = db.Close() })
	return db
}
