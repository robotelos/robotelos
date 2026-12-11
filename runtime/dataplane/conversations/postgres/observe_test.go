// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"database/sql"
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
