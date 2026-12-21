//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package pgtap runs the pgTAP database unit tests in db/tests against a real
// PostgreSQL. There is no pg_prove and no Perl: the test reads the TAP lines that
// pgTAP returns as ordinary query results and checks them itself. A test file
// that ran no tests, or fewer than it planned, fails, so a green run proves
// something.
package pgtap

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	testcontainers "github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/robotelos/robotelos/internal/repo"
)

func migrationsDir(tb testing.TB) string {
	tb.Helper()
	return repo.Path(tb, "db", "migrations")
}
func testsDir(tb testing.TB) string {
	tb.Helper()
	return repo.Path(tb, "db", "tests")
}

// The control plane has its own migration chain and its own tests (ADR 0013, review R9).
func controlMigrationsDir(tb testing.TB) string {
	tb.Helper()
	return repo.Path(tb, "db", "control", "migrations")
}
func controlTestsDir(tb testing.TB) string {
	tb.Helper()
	return repo.Path(tb, "db", "control", "tests")
}

// The data database has its own migration chain and its own tests (ADR 0013).
func dataMigrationsDir(tb testing.TB) string {
	tb.Helper()
	return repo.Path(tb, "db", "data", "migrations")
}
func dataTestsDir(tb testing.TB) string {
	tb.Helper()
	return repo.Path(tb, "db", "tests", "data")
}

// adminURL returns a database that has the pgTAP extension available:
// ROBOTELOS_TEST_PGTAP_DATABASE_URL, or a throwaway container built from
// db/tests/Dockerfile.pgtap (the first build downloads the package and takes
// about a minute; Docker caches it afterwards).
func adminURL(t *testing.T) string {
	t.Helper()
	if u := os.Getenv("ROBOTELOS_TEST_PGTAP_DATABASE_URL"); u != "" {
		return u
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	ctx0, err := filepath.Abs(testsDir(t))
	if err != nil {
		t.Fatal(err)
	}
	c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			FromDockerfile: testcontainers.FromDockerfile{Context: ctx0, Dockerfile: "Dockerfile.pgtap", KeepImage: true},
			ExposedPorts:   []string{"5432/tcp"},
			Env:            map[string]string{"POSTGRES_USER": "robotelos_test", "POSTGRES_PASSWORD": "robotelos_test", "POSTGRES_DB": "robotelos_test"},
			WaitingFor: wait.ForAll(
				wait.ForLog("database system is ready to accept connections").WithOccurrence(2).WithStartupTimeout(2*time.Minute),
				wait.ForListeningPort("5432/tcp"),
			),
		},
		Started: true,
	})
	if err != nil {
		t.Fatalf("start the pgTAP PostgreSQL container: %v", err)
	}
	t.Cleanup(func() {
		if err := testcontainers.TerminateContainer(c); err != nil {
			t.Errorf("terminate container: %v", err)
		}
	})
	host, err := c.Host(ctx)
	if err != nil {
		t.Fatal(err)
	}
	port, err := c.MappedPort(ctx, "5432/tcp")
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("postgres://robotelos_test:robotelos_test@%s:%s/robotelos_test?sslmode=disable", host, port.Port())
}

func sqlFiles(t *testing.T, dir, pattern string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, pattern))
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	return files
}

// applyMigrations applies every migration twice: the DDL must be idempotent,
// because the migration runner executes all files on every run.
func applyMigrations(ctx context.Context, t *testing.T, conn *pgx.Conn, dir string) {
	t.Helper()
	files := sqlFiles(t, dir, "*.sql")
	if len(files) == 0 {
		t.Fatal("no migrations found")
	}
	for pass := 1; pass <= 2; pass++ {
		for _, f := range files {
			text, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := conn.Exec(ctx, string(text)); err != nil {
				t.Fatalf("apply %s (pass %d): %v", filepath.Base(f), pass, err)
			}
		}
	}
}

var (
	planRe = regexp.MustCompile(`^1\.\.(\d+)$`)
	okRe   = regexp.MustCompile(`^(not )?ok \d+`)
)

type tapResult struct {
	planned, ran int
	failures     []string
	diagnostics  []string
}

// parseTAP reads TAP lines. A failure carries the line and the diagnostics that
// follow it.
func parseTAP(lines []string) tapResult {
	var r tapResult
	for _, l := range lines {
		l = strings.TrimRight(l, "\r")
		switch {
		case planRe.MatchString(l):
			r.planned, _ = strconv.Atoi(planRe.FindStringSubmatch(l)[1])
		case okRe.MatchString(l):
			r.ran++
			if strings.HasPrefix(l, "not ok") {
				r.failures = append(r.failures, l)
			}
		case strings.HasPrefix(l, "#"):
			r.diagnostics = append(r.diagnostics, l)
		}
	}
	return r
}

// runFile applies the migrations in a private schema and runs one pgTAP file in it.
func runFile(t *testing.T, admin, file, migrations string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	schema := "t_" + hex.EncodeToString(b[:])

	ac, err := pgx.Connect(ctx, admin)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = ac.Close(context.Background()) }()
	if _, err := ac.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS pgtap`); err != nil {
		t.Fatalf("create extension pgtap (is it installed in this database?): %v", err)
	}
	if _, err := ac.Exec(ctx, `CREATE SCHEMA `+schema); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = ac.Exec(context.Background(), `DROP SCHEMA IF EXISTS `+schema+` CASCADE`) }()

	u, err := url.Parse(admin)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema+",public")
	u.RawQuery = q.Encode()
	conn, err := pgx.Connect(ctx, u.String())
	if err != nil {
		t.Fatalf("connect to the schema: %v", err)
	}
	defer func() { _ = conn.Close(context.Background()) }()

	applyMigrations(ctx, t, conn, migrations)

	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	// Simple protocol, several statements: one result set per statement.
	results, err := conn.PgConn().Exec(ctx, string(text)).ReadAll()
	if err != nil {
		t.Fatalf("run %s: %v", filepath.Base(file), err)
	}
	var lines []string
	for _, res := range results {
		for _, row := range res.Rows {
			if len(row) > 0 {
				lines = append(lines, string(row[0]))
			}
		}
	}
	r := parseTAP(lines)
	switch {
	case r.planned == 0:
		t.Fatalf("%s declared no plan: SELECT plan(n) is required", filepath.Base(file))
	case r.ran == 0:
		t.Fatalf("%s ran no tests", filepath.Base(file))
	case r.ran != r.planned:
		t.Errorf("%s planned %d tests and ran %d", filepath.Base(file), r.planned, r.ran)
	}
	for _, f := range r.failures {
		t.Errorf("%s", f)
	}
	if len(r.failures) > 0 || r.ran != r.planned {
		for _, d := range r.diagnostics {
			t.Log(d)
		}
	}
	t.Logf("%s: %d of %d passed", filepath.Base(file), r.ran-len(r.failures), r.planned)
}

func TestPgTAP(t *testing.T) {
	files := sqlFiles(t, testsDir(t), "*.test.sql")
	if len(files) == 0 {
		t.Fatal("no pgTAP test files found in db/tests: a run that finds nothing proves nothing")
	}
	admin := adminURL(t)
	for _, f := range files {
		t.Run(strings.TrimSuffix(filepath.Base(f), ".test.sql"), func(t *testing.T) { runFile(t, admin, f, migrationsDir(t)) })
	}
}

// The control plane is a chain of its own: its tests run on its migrations alone, so a table or a role it needs from the
// engine's chain would fail here instead of in a deployment that keeps them in separate databases.
func TestPgTAPControlDatabase(t *testing.T) {
	files := sqlFiles(t, controlTestsDir(t), "*.test.sql")
	if len(files) == 0 {
		t.Fatal("no pgTAP test files found in db/control/tests")
	}
	admin := adminURL(t)
	for _, f := range files {
		t.Run(strings.TrimSuffix(filepath.Base(f), ".test.sql"), func(t *testing.T) { runFile(t, admin, f, controlMigrationsDir(t)) })
	}
}

// The data database is a chain of its own: its tests run on its migrations alone, so a table
// that crept in from the control plane's chain would be seen by hasnt_table.
func TestPgTAPDataDatabase(t *testing.T) {
	files := sqlFiles(t, dataTestsDir(t), "*.test.sql")
	if len(files) == 0 {
		t.Fatal("no pgTAP test files found in db/tests/data")
	}
	admin := adminURL(t)
	for _, f := range files {
		t.Run(strings.TrimSuffix(filepath.Base(f), ".test.sql"), func(t *testing.T) { runFile(t, admin, f, dataMigrationsDir(t)) })
	}
}

// The parser must not read a failing run as a passing one.
func TestParseTAP(t *testing.T) {
	good := parseTAP([]string{"1..2", "ok 1 - a", "ok 2 - b"})
	if good.planned != 2 || good.ran != 2 || len(good.failures) != 0 {
		t.Fatalf("good run: %+v", good)
	}
	bad := parseTAP([]string{"1..2", "ok 1 - a", "not ok 2 - b", "# Failed test 2"})
	if len(bad.failures) != 1 || len(bad.diagnostics) != 1 {
		t.Fatalf("bad run: %+v", bad)
	}
	short := parseTAP([]string{"1..3", "ok 1 - a"})
	if short.ran == short.planned {
		t.Fatalf("a short run must differ from its plan: %+v", short)
	}
}
