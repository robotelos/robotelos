//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package pgtest

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// databaseName is the database a URL connects to.
func databaseName(t *testing.T, u string) string {
	t.Helper()
	var name string
	if err := OpenDB(t, u, 1).QueryRowContext(t.Context(), `SELECT current_database()`).Scan(&name); err != nil {
		t.Fatal(err)
	}
	return name
}

// databaseExists asks the server, outside the database in question.
func databaseExists(t *testing.T, base, name string) bool {
	t.Helper()
	var n int
	if err := OpenDB(t, base, 1).QueryRowContext(t.Context(), `SELECT count(*) FROM pg_database WHERE datname = $1`, name).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n == 1
}

// Every call gives a database of its own, with every migration applied in the fixed schema.
func TestNewDatabaseIsAMigratedCloneOfItsOwn(t *testing.T) {
	base := BaseURL(t)
	a := NewDatabase(t, base, MigrationsDir(t))
	b := NewDatabase(t, base, MigrationsDir(t))
	if a.Name != templateSchema || b.Name != templateSchema {
		t.Fatalf("schema names %q and %q, want %q", a.Name, b.Name, templateSchema)
	}
	if templateSchema == "robotelos_test" {
		t.Fatal("the schema must not be named like the container's login role: it would be on the default search_path")
	}
	da, db := databaseName(t, a.Admin), databaseName(t, b.Admin)
	if da == db || da == databaseName(t, base) {
		t.Fatalf("databases %q and %q (base %q): each call needs a database of its own", da, db, databaseName(t, base))
	}
	var schema string
	var applied int
	if err := OpenDB(t, a.Admin, 1).QueryRowContext(t.Context(),
		`SELECT current_schema(), (SELECT count(*) FROM robotelos_schema_migrations)`).Scan(&schema, &applied); err != nil {
		t.Fatal(err)
	}
	if schema != templateSchema || applied == 0 {
		t.Fatalf("current schema %q with %d applied migrations, want %q with every migration", schema, applied, templateSchema)
	}
}

// A row written in one clone is not in the other.
func TestNewDatabaseClonesDoNotSeeEachOthersRows(t *testing.T) {
	base := BaseURL(t)
	a := NewDatabase(t, base, MigrationsDir(t))
	b := NewDatabase(t, base, MigrationsDir(t))
	if _, err := OpenDB(t, a.Admin, 1).ExecContext(t.Context(),
		`INSERT INTO robotelos_conversations (conversation_id, account_id) VALUES ('conv_a', 'acct_a')`); err != nil {
		t.Fatal(err)
	}
	count := func(u string) int {
		var n int
		if err := OpenDB(t, u, 1).QueryRowContext(t.Context(), `SELECT count(*) FROM robotelos_conversations`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if got := count(a.Admin); got != 1 {
		t.Fatalf("clone a has %d conversations, want 1", got)
	}
	if got := count(b.Admin); got != 0 {
		t.Fatalf("clone b has %d conversations, want 0: clones must not share rows", got)
	}
}

// NOTIFY is per database: a listener in one clone hears its own clone, never another
// one on the same channel. The scenario worlds rely on this, as they all use one channel name.
func TestNewDatabaseClonesDoNotSeeEachOthersNotifications(t *testing.T) {
	base := BaseURL(t)
	a := NewDatabase(t, base, MigrationsDir(t))
	b := NewDatabase(t, base, MigrationsDir(t))
	ctx := t.Context()
	listener, err := pgx.Connect(ctx, a.Admin)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close(context.Background()) })
	if _, err := listener.Exec(ctx, `LISTEN same_channel`); err != nil {
		t.Fatal(err)
	}
	notify := func(u, payload string) {
		if _, err := OpenDB(t, u, 1).ExecContext(ctx, `SELECT pg_notify('same_channel', $1)`, payload); err != nil {
			t.Fatal(err)
		}
	}
	notify(b.Admin, "from b")
	notify(a.Admin, "from a")
	wait, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	n, err := listener.WaitForNotification(wait)
	if err != nil {
		t.Fatalf("the listener in clone a heard nothing: %v", err)
	}
	if n.Payload != "from a" {
		t.Fatalf("the listener in clone a heard %q first, want %q: a notification crossed clones", n.Payload, "from a")
	}
	quiet, cancelQuiet := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancelQuiet()
	if n, err := listener.WaitForNotification(quiet); err == nil {
		t.Fatalf("the listener in clone a heard %q as well", n.Payload)
	}
}

// The application roles connect to the clone with their grants and row level security,
// and with the lock bound, as in a schema of NewSchema.
func TestNewDatabaseKeepsRolesAndRowLevelSecurity(t *testing.T) {
	sch := NewDatabase(t, BaseURL(t), MigrationsDir(t))
	ctx := t.Context()
	for role, u := range map[string]string{
		"robotelos_app": sch.App, "robotelos_worker": sch.Worker, "robotelos_engine": sch.Engine,
		"robotelos_retention": sch.Retention, "robotelos_control": sch.Control, "robotelos_fleet": sch.Fleet,
	} {
		var user, lock, schema string
		if err := OpenDB(t, u, 1).QueryRowContext(ctx, `SELECT current_user, current_setting('lock_timeout'), current_schema()`).Scan(&user, &lock, &schema); err != nil {
			t.Fatalf("%s: %v", role, err)
		}
		if user != role || lock == "0" || schema != templateSchema {
			t.Errorf("connected as %q with lock_timeout %q in schema %q, want %q with a bound in %q", user, lock, schema, role, templateSchema)
		}
	}

	app := OpenDB(t, sch.App, 1)
	inAccount := func(account string, f func(*sql.Tx) error) error {
		tx, err := app.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin: %w", err)
		}
		defer func() { _ = tx.Rollback() }()
		if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, account); err != nil {
			return fmt.Errorf("set the account: %w", err)
		}
		if err := f(tx); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit: %w", err)
		}
		return nil
	}
	if err := inAccount("acct_a", func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO robotelos_conversations (conversation_id, account_id) VALUES ('conv_a', 'acct_a')`)
		return wrapInsert(err)
	}); err != nil {
		t.Fatalf("the app role writes in its own account: %v", err)
	}
	seen := func(account string) int {
		var n int
		if err := inAccount(account, func(tx *sql.Tx) error {
			return tx.QueryRowContext(ctx, `SELECT count(*) FROM robotelos_conversations`).Scan(&n)
		}); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if got := seen("acct_a"); got != 1 {
		t.Errorf("account a sees %d of its conversations, want 1", got)
	}
	if got := seen("acct_b"); got != 0 {
		t.Errorf("account b sees %d conversations of account a, want 0", got)
	}
	err := inAccount("acct_b", func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO robotelos_conversations (conversation_id, account_id) VALUES ('conv_x', 'acct_a')`)
		return wrapInsert(err)
	})
	if err == nil || !strings.Contains(err.Error(), "row-level security") {
		t.Errorf("account b wrote a row of account a: %v", err)
	}
}

// The clone is dropped when its test ends.
func TestNewDatabaseIsDroppedAfterTheTest(t *testing.T) {
	base := BaseURL(t)
	var name string
	t.Run("uses a clone", func(t *testing.T) {
		sch := NewDatabase(t, base, MigrationsDir(t))
		OpenDB(t, sch.App, 1) // a pool still open when the cleanups start
		name = databaseName(t, sch.Admin)
		if !databaseExists(t, base, name) {
			t.Fatalf("database %q does not exist while its test runs", name)
		}
	})
	if name == "" || databaseExists(t, base, name) {
		t.Fatalf("database %q still exists after its test", name)
	}
}

// The template is made once per migrations directory and dropped when the tests of the
// binary end, also when the server is the caller's (no container to stop).
func TestTheTemplateIsDroppedWhenTheTestsEnd(t *testing.T) {
	base := BaseURL(t)
	t.Setenv(envURL, base) // the caller's server: serve has nothing to stop
	s := &server{start: func(context.Context) (string, func() error, error) {
		return "", nil, errors.New("must not start a server")
	}}
	var first, second string
	var templates []string
	code := s.serve(func() int {
		first = databaseName(t, s.newDatabase(t, base, MigrationsDir(t)).Admin)
		second = databaseName(t, s.newDatabase(t, base, MigrationsDir(t)).Admin)
		if len(s.templates) != 1 {
			t.Errorf("%d templates for one migrations directory, want 1", len(s.templates))
		}
		for _, tmpl := range s.templates {
			templates = append(templates, tmpl.name)
			if !databaseExists(t, base, tmpl.name) {
				t.Errorf("template %q does not exist while the tests run", tmpl.name)
			}
		}
		return 0
	})
	if code != 0 {
		t.Fatalf("serve returned %d", code)
	}
	if first == second {
		t.Fatalf("two calls got the same database %q", first)
	}
	if len(s.templates) != 0 {
		t.Fatalf("templates left after the tests: %v", s.templates)
	}
	if len(templates) != 1 {
		t.Fatalf("templates seen: %v", templates)
	}
	for _, name := range templates {
		if databaseExists(t, base, name) {
			t.Errorf("template %q still exists after the tests", name)
		}
	}
}

// Without Run nothing would drop the template, so NewDatabase refuses.
func TestNewDatabaseNeedsRun(t *testing.T) {
	s := &server{}
	if _, err := s.template(t.Context(), BaseURL(t), MigrationsDir(t)); err == nil || !strings.Contains(err.Error(), "pgtest.Run") {
		t.Fatalf("err = %v, want a pointer to pgtest.Run", err)
	}
}

func wrapInsert(err error) error {
	if err != nil {
		return fmt.Errorf("insert a conversation: %w", err)
	}
	return nil
}
