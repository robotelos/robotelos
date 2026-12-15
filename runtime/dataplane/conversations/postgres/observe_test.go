// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/telemetry"
)

// unreachableStore is a store whose database cannot be reached, with the reader of its
// metrics. Nothing it is used for gets as far as a connection.
func unreachableStore(t *testing.T) (*Store, *sdkmetric.ManualReader) {
	t.Helper()
	db, err := sql.Open("pgx", "postgres://nobody@127.0.0.1:1/none")
	if err != nil {
		t.Fatal(err)
	}
	reader := sdkmetric.NewManualReader()
	s := New(db, WithTelemetry(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)), sdktrace.NewTracerProvider()))
	t.Cleanup(func() { _ = s.Close(); _ = db.Close() })
	return s, reader
}

// storeErrorsByReason reads robotelos.store.errors as counts by reason; none recorded is empty.
func storeErrorsByReason(t *testing.T, reader *sdkmetric.ManualReader) map[string]int64 {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != "robotelos.store.errors" {
				continue
			}
			sum, ok := m.Data.(metricdata.Sum[int64])
			if !ok {
				t.Fatalf("robotelos.store.errors is %T", m.Data)
			}
			for _, p := range sum.DataPoints {
				reason, _ := p.Attributes.Value(telemetry.KeyReason)
				got[reason.AsString()] += p.Value
			}
		}
	}
	return got
}

// connectError is a real error of pgconn.Connect to a port nobody listens on, made with ctx.
func connectError(t *testing.T, ctx context.Context) error {
	t.Helper()
	conn, err := pgconn.Connect(ctx, "postgres://nobody@127.0.0.1:1/none?connect_timeout=5")
	if err == nil {
		_ = conn.Close(context.Background())
		t.Fatal("connected to 127.0.0.1:1")
	}
	if _, ok := errors.AsType[*pgconn.ConnectError](err); !ok {
		t.Fatalf("not a ConnectError: %T %v", err, err)
	}
	return fmt.Errorf("connect: %w", err)
}

// A caller that left is its own reason, so the alert can ignore it; a deadline is still
// "other", and a code of the database wins over a cancelled context joined to it.
func TestStoreErrorsAreCountedByReason(t *testing.T) {
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	cancelledConnect := connectError(t, cancelled)
	if !errors.Is(cancelledConnect, context.Canceled) {
		t.Fatalf("the connect error of a cancelled context is not context.Canceled: %v", cancelledConnect)
	}
	short, stop := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer stop()
	time.Sleep(60 * time.Millisecond)
	timedOutConnect := connectError(t, short)

	for _, tc := range []struct {
		name string
		err  error
		want string // "" is not counted
	}{
		{"cancelled", context.Canceled, "caller_gone"},
		{"wrapped cancelled", fmt.Errorf("claim turn: %w", context.Canceled), "caller_gone"},
		{"lock timeout joined to cancelled", errors.Join(&pgconn.PgError{Code: "55P03"}, context.Canceled), "lock_timeout"},
		{"serialization joined to cancelled", errors.Join(&pgconn.PgError{Code: "40001"}, context.Canceled), "serialization"},
		{"deadlock joined to cancelled", errors.Join(&pgconn.PgError{Code: "40P01"}, context.Canceled), "serialization"},
		{"connection class joined to cancelled", errors.Join(&pgconn.PgError{Code: "08006"}, context.Canceled), "connection"},
		{"other code", &pgconn.PgError{Code: "23505"}, "other"},
		{"connect of a cancelled context", cancelledConnect, "caller_gone"},
		{"connect past its deadline", timedOutConnect, "connection"},
		{"deadline", context.DeadlineExceeded, "other"},
		{"wrapped deadline", fmt.Errorf("view: %w", context.DeadlineExceeded), "other"},
		{"connection done", fmt.Errorf("x: %w", sql.ErrConnDone), "connection"},
		{"plain", errors.New("boom"), "other"},
		{"not found", fmt.Errorf("view: %w", store.ErrNotFound), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.want != "" {
				if got := errorKind(tc.err); got != tc.want {
					t.Errorf("errorKind = %q, want %q", got, tc.want)
				}
			}
			s, reader := unreachableStore(t)
			if err := s.observe(context.Background(), "view", func(context.Context) error { return tc.err }); !errors.Is(err, tc.err) {
				t.Errorf("observe returned %v", err)
			}
			want := map[string]int64{}
			if tc.want != "" {
				want[tc.want] = 1
			}
			if got := storeErrorsByReason(t, reader); fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("store errors %v, want %v", got, want)
			}
		})
	}
}

// A claim whose caller already left counts caller_gone, not a store fault.
func TestAClaimOfACallerThatLeftCountsCallerGone(t *testing.T) {
	s, reader := unreachableStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	turn, err := s.ClaimTurn(ctx, "worker-1", time.Minute)
	if turn != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("ClaimTurn = %v, %v", turn, err)
	}
	if got := storeErrorsByReason(t, reader); len(got) != 1 || got["caller_gone"] != 1 {
		t.Errorf("store errors %v", got)
	}
}

// txConnector is a driver whose connections begin, commit and roll back transactions and
// do nothing else, so a test gets a real *sql.Tx without a database.
type txConnector struct{}

func (txConnector) Connect(context.Context) (driver.Conn, error) { return txConn{}, nil }
func (txConnector) Driver() driver.Driver                        { return nil }

type txConn struct{}

func (txConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("not supported") }
func (txConn) Close() error                        { return nil }
func (txConn) Begin() (driver.Tx, error)           { return txConn{}, nil }
func (txConn) Commit() error                       { return nil }
func (txConn) Rollback() error                     { return nil }

// txStore is a store over txConnector, with the reader of its metrics.
func txStore(t *testing.T) (*Store, *sdkmetric.ManualReader) {
	t.Helper()
	db := sql.OpenDB(txConnector{})
	reader := sdkmetric.NewManualReader()
	s := New(db, WithTelemetry(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)), sdktrace.NewTracerProvider()))
	t.Cleanup(func() { _ = s.Close(); _ = db.Close() })
	return s, reader
}

// rolledBackCommit begins a transaction on begin, rolls it back (as database/sql does in the
// background once the context of the transaction ends), runs between, and commits. The
// commit returns sql.ErrTxDone, unwrapped as database/sql returns it.
func rolledBackCommit(begin context.Context, t *testing.T, s *Store, between func()) error {
	t.Helper()
	tx, err := s.db.BeginTx(begin, nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	between()
	return tx.Commit() //nolint:wrapcheck // the test needs the bare error of database/sql
}

// A commit that finds its transaction already rolled back because the caller left (issue
// 503) is caller_gone. The same error with a live caller, with a passed deadline, or with
// a code of the database is not.
func TestACommitAfterTheCallerLeftCountsCallerGone(t *testing.T) {
	expired := func() (context.Context, context.CancelFunc) {
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		<-ctx.Done()
		return ctx, cancel
	}
	// commit is rolledBackCommit bound to the test and its store.
	type commit func(begin context.Context, between func()) error
	for _, tc := range []struct {
		name     string
		deadline bool                                                    // the caller's context is past its deadline instead of cancellable
		txDone   bool                                                    // the error is sql.ErrTxDone and not context.Canceled
		fn       func(context.Context, context.CancelFunc, commit) error // run inside observe
		want     string
	}{
		{"cancelled, ErrTxDone", false, true, func(ctx context.Context, cancel context.CancelFunc, c commit) error {
			return c(ctx, cancel)
		}, "caller_gone"},
		{"cancelled, wrapped ErrTxDone", false, true, func(ctx context.Context, cancel context.CancelFunc, c commit) error {
			return fmt.Errorf("commit: %w", c(ctx, cancel))
		}, "caller_gone"},
		{"live, ErrTxDone", false, true, func(ctx context.Context, _ context.CancelFunc, c commit) error {
			return c(ctx, func() {})
		}, "other"},
		{"deadline, ErrTxDone", true, true, func(_ context.Context, _ context.CancelFunc, c commit) error {
			return c(context.Background(), func() {})
		}, "other"},
		{"cancelled, other code", false, false, func(_ context.Context, cancel context.CancelFunc, _ commit) error {
			cancel()
			return &pgconn.PgError{Code: "23505"}
		}, "other"},
		{"cancelled, ErrTxDone joined to a code", false, true, func(ctx context.Context, cancel context.CancelFunc, c commit) error {
			return errors.Join(&pgconn.PgError{Code: "40001"}, c(ctx, cancel))
		}, "serialization"},
		{"cancelled, ErrTxDone joined to an other code", false, true, func(ctx context.Context, cancel context.CancelFunc, c commit) error {
			return errors.Join(&pgconn.PgError{Code: "23505"}, c(ctx, cancel))
		}, "other"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, reader := txStore(t)
			ctx, cancel := context.WithCancel(context.Background())
			if tc.deadline {
				ctx, cancel = expired()
			}
			defer cancel()
			c := func(begin context.Context, between func()) error { return rolledBackCommit(begin, t, s, between) }
			err := s.observe(ctx, "update", func(ctx context.Context) error { return tc.fn(ctx, cancel, c) })
			if err == nil {
				t.Fatal("observe returned nil")
			}
			if tc.txDone && (!errors.Is(err, sql.ErrTxDone) || errors.Is(err, context.Canceled)) {
				t.Fatalf("error = %v, want sql.ErrTxDone and not context.Canceled", err)
			}
			if got := storeErrorsByReason(t, reader); len(got) != 1 || got[tc.want] != 1 {
				t.Errorf("store errors %v, want only %s", got, tc.want)
			}
		})
	}
}
