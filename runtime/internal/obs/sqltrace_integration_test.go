//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package obs_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/obs"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

// secretArgument stands for something a person wrote: it must be in no attribute of any span.
const secretArgument = "zebra-secret-argument-7391"

type sqlFixture struct {
	o   *obstest.Observer
	url string
	ctx context.Context
}

func newSQLFixture(t *testing.T) sqlFixture {
	t.Helper()
	env := platformtest.New(t, platformtest.WithMigrationsDir(platformtest.MigrationsDir(t)))
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	return sqlFixture{o: obstest.New(t), url: env.Schema.Admin, ctx: ctx}
}

func (f sqlFixture) parent() (context.Context, trace.Span) {
	return f.o.Providers.TracerOf("test").Start(f.ctx, "parent")
}

func attrs(s sdktrace.ReadOnlySpan) map[string]string {
	out := map[string]string{}
	for _, kv := range s.Attributes() {
		out[string(kv.Key)] = kv.Value.String()
	}
	return out
}

// requireOne returns the one span of a statement whose text contains part, a child of parent.
func (f sqlFixture) requireOne(t *testing.T, part string, parent trace.Span) sdktrace.ReadOnlySpan {
	t.Helper()
	var got []sdktrace.ReadOnlySpan
	for _, s := range f.o.Spans() {
		if strings.Contains(attrs(s)["db.query.text"], part) {
			got = append(got, s)
		}
	}
	if len(got) != 1 {
		t.Fatalf("want one span for %q, got %d (of %d spans)", part, len(got), len(f.o.Spans()))
	}
	s := got[0]
	if s.Parent().SpanID() != parent.SpanContext().SpanID() {
		t.Errorf("the statement span is not a child of the parent span")
	}
	if s.SpanKind() != trace.SpanKindClient || attrs(s)["db.system.name"] != "postgresql" {
		t.Errorf("kind %v, attributes %v", s.SpanKind(), attrs(s))
	}
	return s
}

// A statement of any of the three ways to open a database is a span with its text and without its arguments.
func TestAStatementIsASpanWithoutItsArguments(t *testing.T) {
	f := newSQLFixture(t)
	pool, err := obs.NewPool(f.ctx, f.url, f.o.Providers)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	db := obs.OpenSQL(f.url, f.o.Providers)
	t.Cleanup(func() { _ = db.Close() })
	conn, err := obs.Connect(f.ctx, f.url, f.o.Providers)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })

	ctx, parent := f.parent()
	var got string
	if err := pool.QueryRow(ctx, `SELECT $1::text AS from_pool`, secretArgument).Scan(&got); err != nil || got != secretArgument {
		t.Fatalf("pool: %q %v", got, err)
	}
	if err := db.QueryRowContext(ctx, `SELECT $1::text AS from_sql`, secretArgument).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `SELECT $1::text AS from_exec`, secretArgument); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(ctx, `SELECT $1::text AS from_conn`, secretArgument).Scan(&got); err != nil {
		t.Fatal(err)
	}
	// The server's error text repeats the argument; the span must not.
	if _, err := pool.Exec(ctx, `SELECT $1::text::int AS from_error`, secretArgument); err == nil || !strings.Contains(err.Error(), secretArgument) {
		t.Fatalf("expected an error that quotes the argument, got %v", err)
	}
	parent.End()

	for _, part := range []string{"from_pool", "from_sql", "from_exec", "from_conn"} {
		f.requireOne(t, part, parent)
	}
	failed := f.requireOne(t, "from_error", parent)
	if failed.Status().Code.String() != "Error" || attrs(failed)["error.type"] != "22P02" {
		t.Errorf("status %v, attributes %v", failed.Status(), attrs(failed))
	}
	if leaks := f.o.Leaks(secretArgument); len(leaks) > 0 {
		t.Errorf("an argument reached the telemetry: %v", leaks)
	}
}

// Polls, heartbeats and listeners run without a span: they must not start traces of their own.
func TestAStatementWithoutAParentSpanIsNoSpan(t *testing.T) {
	f := newSQLFixture(t)
	pool, err := obs.NewPool(f.ctx, f.url, f.o.Providers)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	db := obs.OpenSQL(f.url, f.o.Providers)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := pool.Exec(f.ctx, `SELECT 1 AS poll`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(f.ctx, `SELECT 1 AS poll`); err != nil {
		t.Fatal(err)
	}
	if n := len(f.o.Spans()); n != 0 {
		t.Fatalf("want no span without a parent, got %d", n)
	}
}

// A connection made from a copy of the pool's configuration (as the listeners of the control plane
// do) keeps the tracer.
func TestACopyOfThePoolConfigurationIsTraced(t *testing.T) {
	f := newSQLFixture(t)
	pool, err := obs.NewPool(f.ctx, f.url, f.o.Providers)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	conn, err := pgx.ConnectConfig(f.ctx, pool.Config().ConnConfig.Copy())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	ctx, parent := f.parent()
	if _, err := conn.Exec(ctx, `SELECT 1 AS from_copy`); err != nil {
		t.Fatal(err)
	}
	parent.End()
	f.requireOne(t, "from_copy", parent)
}

// The text is capped, and a statement that carries a password as a literal keeps its text to itself.
func TestTheStatementTextIsCappedAndAPasswordIsWithheld(t *testing.T) {
	f := newSQLFixture(t)
	pool, err := obs.NewPool(f.ctx, f.url, f.o.Providers)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	ctx, parent := f.parent()
	if _, err := pool.Exec(ctx, `SELECT 1 AS long_one /* `+strings.Repeat("é", 10000)+` */`); err != nil {
		t.Fatal(err)
	}
	// The role does not exist: only the statement matters.
	_, _ = pool.Exec(ctx, `ALTER ROLE robotelos_no_such_role PASSWORD '`+secretArgument+`'`)
	parent.End()

	text := attrs(f.requireOne(t, "long_one", parent))["db.query.text"]
	if len(text) > 4096 || len(text) < 4000 || !utf8.ValidString(text) {
		t.Errorf("text of %d bytes, valid UTF-8: %v", len(text), utf8.ValidString(text))
	}
	if n := len(f.o.Spans()); n != 3 {
		t.Errorf("want 2 statement spans and the parent, got %d spans", n)
	}
	if leaks := f.o.Leaks(secretArgument); len(leaks) > 0 {
		t.Errorf("a password reached the telemetry: %v", leaks)
	}
}
