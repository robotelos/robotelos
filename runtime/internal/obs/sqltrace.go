// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package obs

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"regexp"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib" // also registers the "pgx" driver
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// A span per SQL statement. It carries the text of the statement and never its arguments, and not
// the server's error text either, which can repeat an argument. A statement gets a span only under
// a valid span: polls, heartbeats and listeners start no traces of their own.

// maxQueryText is the most of a statement's text, in bytes, that a span carries.
const maxQueryText = 4096

// passwordLiteral finds a statement that holds a password as a literal (ALTER ROLE ... PASSWORD '...'
// takes no parameter), whose text must not be recorded.
var passwordLiteral = regexp.MustCompile(`(?i)\bpassword\s*=?\s*(e?'|\$D)`) // a quoted or dollar-quoted literal, not a parameter such as $1

type sqlSpanKey struct{}

type sqlTracer struct{ tracer trace.Tracer }

func newSQLTracer(p Providers) sqlTracer { return sqlTracer{tracer: p.TracerOf(ScopeSQL)} }

func (t sqlTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	if !trace.SpanContextFromContext(ctx).IsValid() {
		return ctx
	}
	ctx, span := t.tracer.Start(ctx, "postgresql", trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(attribute.String("db.system.name", "postgresql")))
	if span.IsRecording() {
		span.SetAttributes(attribute.String("db.query.text", queryText(data.SQL)))
	}
	// Kept under a key of our own: without one, TraceQueryEnd would end the caller's span.
	return context.WithValue(ctx, sqlSpanKey{}, span)
}

func (sqlTracer) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	span, ok := ctx.Value(sqlSpanKey{}).(trace.Span)
	if !ok {
		return
	}
	if data.Err != nil {
		code := "_OTHER"
		if pgErr, ok := errors.AsType[*pgconn.PgError](data.Err); ok {
			code = pgErr.Code
		}
		span.SetAttributes(KeyErrorType.String(code))
		span.SetStatus(codes.Error, "")
	}
	span.End()
}

func queryText(statement string) string {
	if passwordLiteral.MatchString(statement) {
		return "[withheld: the statement holds a password]"
	}
	if len(statement) <= maxQueryText {
		return statement
	}
	end := maxQueryText
	for end > 0 && !utf8.RuneStart(statement[end]) {
		end--
	}
	return statement[:end]
}

// sqlConnector is what sql.Open("pgx", url) does, with the tracer set: the URL is parsed for every
// new connection, so a changed password or certificate file is picked up as before.
type sqlConnector struct {
	url    string
	tracer sqlTracer
}

func (c sqlConnector) Connect(ctx context.Context) (driver.Conn, error) {
	cfg, err := pgx.ParseConfig(c.url)
	if err != nil {
		return nil, err //nolint:wrapcheck // the error of the driver, as sql.Open reports it
	}
	cfg.Tracer = c.tracer
	return stdlib.GetConnector(*cfg).Connect(ctx) //nolint:wrapcheck // the same
}

func (sqlConnector) Driver() driver.Driver { return stdlib.GetDefaultDriver() }

// OpenSQL is sql.Open("pgx", url) whose statements are traced. Like it, it connects to nothing yet.
func OpenSQL(url string, p Providers) *sql.DB {
	return sql.OpenDB(sqlConnector{url: url, tracer: newSQLTracer(p)})
}

// NewPool is pgxpool.New whose statements are traced. A connection made from a copy of the pool's
// ConnConfig is traced too.
func NewPool(ctx context.Context, url string, p Providers) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err //nolint:wrapcheck // the error pgxpool.New returns
	}
	cfg.ConnConfig.Tracer = newSQLTracer(p)
	return pgxpool.NewWithConfig(ctx, cfg) //nolint:wrapcheck // the same
}

// Connect is pgx.Connect whose statements are traced.
func Connect(ctx context.Context, url string, p Providers) (*pgx.Conn, error) {
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		return nil, err //nolint:wrapcheck // the error pgx.Connect returns
	}
	cfg.Tracer = newSQLTracer(p)
	return pgx.ConnectConfig(ctx, cfg) //nolint:wrapcheck // the same
}
