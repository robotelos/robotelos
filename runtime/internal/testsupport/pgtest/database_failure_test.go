//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package pgtest

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// recordTB records Fatal, Fatalf and Errorf of the code under test. Fatal and Fatalf stop
// the caller like a real test does (by a panic that fatalOf recovers); Cleanup and the rest
// go to the embedded test.
type recordTB struct {
	testing.TB
	fatal  string
	errors []string
}

func (r *recordTB) Helper() {}

func (r *recordTB) Fatal(args ...any) {
	r.fatal = fmt.Sprint(args...)
	panic(r)
}

func (r *recordTB) Fatalf(format string, args ...any) {
	r.fatal = fmt.Sprintf(format, args...)
	panic(r)
}

func (r *recordTB) Errorf(format string, args ...any) {
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
}

// fatalOf runs f with r and returns the message of the Fatal that stopped it, or "" when f returned.
func fatalOf(t *testing.T, r *recordTB, f func()) (msg string) {
	t.Helper()
	defer func() {
		if v := recover(); v != nil {
			if v != r {
				panic(v)
			}
			msg = r.fatal
		}
	}()
	f()
	return ""
}

// migrationsWith is a migrations directory with one file.
func migrationsWith(t *testing.T, name, sqlText string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(sqlText), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// testRole is a login role of its own, so that the databases it owns can be counted
// without seeing the databases of tests that run at the same time.
type testRole struct {
	name string
	url  string // base as this role
}

func newTestRole(t *testing.T, base string, createdb bool) testRole {
	t.Helper()
	h, err := randomHex()
	if err != nil {
		t.Fatal(err)
	}
	name, password := "pgtest_owner_"+h, "pw_"+h
	attrs := "LOGIN NOCREATEDB"
	if createdb {
		attrs = "LOGIN CREATEDB"
	}
	admin := OpenDB(t, base, 1)
	if _, err := admin.ExecContext(t.Context(), `CREATE ROLE `+name+` `+attrs+` PASSWORD '`+password+`'`); err != nil {
		t.Fatal(err)
	}
	// Registered before the code under test registers its cleanups, so it runs after them.
	t.Cleanup(func() {
		ctx := context.Background()
		rows, err := admin.QueryContext(ctx, `SELECT d.datname FROM pg_database d JOIN pg_roles r ON r.oid = d.datdba WHERE r.rolname = $1`, name)
		if err != nil {
			t.Errorf("list the databases of %s: %v", name, err)
			return
		}
		var left []string
		for rows.Next() {
			var d string
			if err := rows.Scan(&d); err != nil {
				t.Error(err)
			}
			left = append(left, d)
		}
		_ = rows.Close()
		for _, d := range left {
			_, _ = admin.ExecContext(ctx, `ALTER DATABASE `+d+` IS_TEMPLATE false`)
			_, _ = admin.ExecContext(ctx, `DROP DATABASE IF EXISTS `+d+` WITH (FORCE)`)
		}
		if _, err := admin.ExecContext(ctx, `DROP ROLE IF EXISTS `+name); err != nil {
			t.Errorf("drop role %s: %v", name, err)
		}
	})
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(name, password)
	return testRole{name: name, url: u.String()}
}

// databases is how many databases the role owns.
func (r testRole) databases(t *testing.T, base string) int {
	t.Helper()
	var n int
	if err := OpenDB(t, base, 1).QueryRowContext(t.Context(),
		`SELECT count(*) FROM pg_database d JOIN pg_roles r ON r.oid = d.datdba WHERE r.rolname = $1`, r.name).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A migrations directory that cannot be applied fails NewDatabase and NewSchema with the
// step named, and leaves no template database behind.
func TestABrokenMigrationLeavesNoTemplate(t *testing.T) {
	base := BaseURL(t)
	for _, tc := range []struct {
		name, file, sql string
		want            []string
	}{
		{"broken SQL", "20260101000000_broken.sql", "THIS IS NOT SQL;", []string{"migrate the template database", "apply migrations"}},
		{"bad file name", "broken.sql", "SELECT 1;", []string{"load migrations", "the name must look like"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := migrationsWith(t, tc.file, tc.sql)
			role := newTestRole(t, base, true)
			s := &server{serving: true}
			rec := &recordTB{TB: t}
			msg := fatalOf(t, rec, func() { s.newDatabase(rec, role.url, dir) })
			for _, w := range tc.want {
				if !strings.Contains(msg, w) {
					t.Errorf("NewDatabase failed with %q, want it to contain %q", msg, w)
				}
			}
			if n := role.databases(t, base); n != 0 {
				t.Errorf("%d databases left behind by the failed template", n)
			}
			if len(s.templates) != 0 {
				t.Errorf("a failed template was kept: %v", s.templates)
			}

			rec = &recordTB{TB: t}
			msg = fatalOf(t, rec, func() { NewSchema(rec, base, dir) })
			if !strings.Contains(msg, tc.want[len(tc.want)-1]) {
				t.Errorf("NewSchema failed with %q, want it to contain %q", msg, tc.want[len(tc.want)-1])
			}
		})
	}
}

// A server that cannot be reached fails at the first statement, and the error names the step.
func TestAnUnreachableServerFailsWithTheStep(t *testing.T) {
	bad := "postgres://nobody:nothing@127.0.0.1:1/none?sslmode=disable&connect_timeout=2"
	s := &server{serving: true}
	rec := &recordTB{TB: t}
	msg := fatalOf(t, rec, func() { s.newDatabase(rec, bad, t.TempDir()) })
	if !strings.Contains(msg, "create the template database") || !strings.Contains(msg, "drop database tmpl_") {
		t.Errorf("NewDatabase failed with %q, want the failed create and the failed clean-up drop", msg)
	}
	if len(s.templates) != 0 {
		t.Errorf("a failed template was kept: %v", s.templates)
	}
	rec = &recordTB{TB: t}
	if msg := fatalOf(t, rec, func() { NewSchema(rec, bad, t.TempDir()) }); !strings.Contains(msg, "create schema") {
		t.Errorf("NewSchema failed with %q, want the failed create schema", msg)
	}
}

// A role that may not create databases gets an error that names the step.
func TestARoleWithoutCreateDBNamesTheStep(t *testing.T) {
	base := BaseURL(t)
	role := newTestRole(t, base, false)
	s := &server{serving: true}
	rec := &recordTB{TB: t}
	msg := fatalOf(t, rec, func() { s.newDatabase(rec, role.url, MigrationsDir(t)) })
	if !strings.Contains(msg, "create the template database") || !strings.Contains(msg, "permission denied") {
		t.Errorf("NewDatabase failed with %q, want the denied create of the template database", msg)
	}
	if n := role.databases(t, base); n != 0 {
		t.Errorf("%d databases owned by a role that may not create any", n)
	}
}

func TestURLsThatCannotBeParsedAreErrors(t *testing.T) {
	const bad = "postgres://host/%zz"
	if _, err := inDatabase(bad, "x"); err == nil || !strings.Contains(err.Error(), "parse the test database URL") {
		t.Errorf("inDatabase: %v, want a parse error", err)
	}
	if _, err := withParams(bad, "search_path", "x"); err == nil || !strings.Contains(err.Error(), "parse the test database URL") {
		t.Errorf("withParams: %v, want a parse error", err)
	}
	rec := &recordTB{TB: t}
	if msg := fatalOf(t, rec, func() { WithParams(rec, bad, "a", "b") }); !strings.Contains(msg, "parse the test database URL") {
		t.Errorf("WithParams failed with %q, want the parse error", msg)
	}
	got, err := inDatabase("postgres://u@h:5/old?sslmode=disable", "new")
	if err != nil || got != "postgres://u@h:5/new?sslmode=disable" {
		t.Errorf("inDatabase = %q, %v; want the database replaced and the rest kept", got, err)
	}
}

// A template that is gone fails the copy with the step named.
func TestACloneThatCannotBeCreatedFailsTheTest(t *testing.T) {
	base := BaseURL(t)
	dir := t.TempDir()
	h, err := randomHex()
	if err != nil {
		t.Fatal(err)
	}
	s := &server{serving: true, templates: map[string]*tmplDB{
		base + "\x00" + filepath.Clean(dir): {base: base, name: "tmpl_gone_" + h},
	}}
	rec := &recordTB{TB: t}
	msg := fatalOf(t, rec, func() { s.newDatabase(rec, base, dir) })
	if !strings.Contains(msg, "create test database from the template") || !strings.Contains(msg, "tmpl_gone_"+h) {
		t.Errorf("NewDatabase failed with %q, want the failed copy of the missing template", msg)
	}
}

// markTemplate makes a database undroppable (a template database cannot be dropped, also
// not WITH (FORCE)) and registers its reset and drop on owner, so that nothing leaks.
func markTemplate(t, owner *testing.T, base, name string) {
	t.Helper()
	admin := OpenDB(owner, base, 1)
	owner.Cleanup(func() {
		ctx := context.Background()
		if _, err := admin.ExecContext(ctx, `ALTER DATABASE `+name+` IS_TEMPLATE false`); err != nil {
			owner.Errorf("reset %s: %v", name, err)
		}
		if _, err := admin.ExecContext(ctx, `DROP DATABASE IF EXISTS `+name+` WITH (FORCE)`); err != nil {
			owner.Errorf("drop %s: %v", name, err)
		}
	})
	if _, err := admin.ExecContext(t.Context(), `ALTER DATABASE `+name+` IS_TEMPLATE true`); err != nil {
		t.Fatal(err)
	}
}

// A clone that cannot be dropped fails its test.
func TestACloneThatCannotBeDroppedFailsItsTest(t *testing.T) {
	base := BaseURL(t)
	dir := migrationsWith(t, "20260101000000_one_table.sql", "CREATE TABLE one_table (id int);")
	t.Setenv(envURL, base) // the caller's server: serve has nothing to stop
	s := &server{}
	var clone string
	rec := &recordTB{}
	parent := t
	code := s.serve(func() int {
		t.Run("uses a clone", func(t *testing.T) {
			rec.TB = t
			sch := s.newDatabase(rec, base, dir)
			clone = databaseName(t, sch.Admin)
			// The reset is registered on the parent: it runs after the subtest's failed drop.
			markTemplate(t, parent, base, clone)
		})
		return 0
	})
	if code != 0 {
		t.Errorf("serve returned %d, want 0: the template could be dropped", code)
	}
	if len(rec.errors) != 1 || !strings.Contains(rec.errors[0], "drop test database "+clone) {
		t.Fatalf("errors of the test = %q, want the failed drop of %s", rec.errors, clone)
	}
}

// A template that cannot be dropped makes the tests of the binary fail.
func TestATemplateThatCannotBeDroppedFailsTheBinary(t *testing.T) {
	base := BaseURL(t)
	dir := migrationsWith(t, "20260101000000_one_table.sql", "CREATE TABLE one_table (id int);")
	t.Setenv(envURL, base)
	s := &server{}
	code := s.serve(func() int {
		name, err := s.template(t.Context(), base, dir)
		if err != nil {
			t.Fatal(err)
		}
		markTemplate(t, t, base, name) // recorded before dropTemplates forgets it
		return 0
	})
	if code == 0 {
		t.Errorf("serve returned 0 although the template could not be dropped")
	}
	if len(s.templates) != 0 {
		t.Errorf("templates kept after the tests: %v", s.templates)
	}
}

// A container that cannot be stopped makes the tests of the binary fail, even when they passed.
func TestAContainerThatCannotBeStoppedFailsTheBinary(t *testing.T) {
	t.Setenv(envURL, "")
	stops := 0
	s := &server{start: func(context.Context) (string, func() error, error) {
		return "postgres://fake", func() error { stops++; return errors.New("container is stuck") }, nil
	}}
	code := s.serve(func() int {
		if _, err := s.baseURL(); err != nil {
			t.Errorf("baseURL: %v", err)
		}
		return 0
	})
	if code != 1 || stops != 1 || s.stop != nil {
		t.Fatalf("code %d, stops %d, stop kept %v; want 1, 1, false", code, stops, s.stop != nil)
	}
}

// NewSchema applies the migrations in a schema of its own; EmptySchema leaves its schema empty.
func TestNewSchemaAndEmptySchema(t *testing.T) {
	base := BaseURL(t)
	dir := migrationsWith(t, "20260101000000_one_table.sql", "CREATE TABLE one_table (id int);")
	sch := NewSchema(t, base, dir)
	tables := func(u string) (schema string, n int) {
		t.Helper()
		if err := OpenDB(t, u, 1).QueryRowContext(t.Context(),
			`SELECT current_schema(), (SELECT count(*) FROM pg_tables WHERE schemaname = current_schema() AND tablename = 'one_table')`).Scan(&schema, &n); err != nil {
			t.Fatal(err)
		}
		return schema, n
	}
	if schema, n := tables(sch.Admin); schema != sch.Name || n != 1 {
		t.Errorf("NewSchema: schema %q with %d one_table, want %q with 1", schema, n, sch.Name)
	}
	empty := EmptySchema(t, base)
	if schema, n := tables(empty); schema == sch.Name || !strings.HasPrefix(schema, "t_") || n != 0 {
		t.Errorf("EmptySchema: schema %q with %d one_table, want a new t_ schema with none", schema, n)
	}
}
