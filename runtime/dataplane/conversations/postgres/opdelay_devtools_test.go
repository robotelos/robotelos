//go:build devtools

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/robotelos/robotelos/protocol/telemetry"
)

const testDelay = 150 * time.Millisecond

// delayedStore is a store that waits testDelay in updates, with what it records. It never
// connects: observe is what is tested.
func delayedStore(t *testing.T) (*Store, *sdkmetric.ManualReader, *tracetest.SpanRecorder) {
	t.Helper()
	db, err := sql.Open("pgx", "postgres://nobody@127.0.0.1:1/none")
	if err != nil {
		t.Fatal(err)
	}
	reader, spans := sdkmetric.NewManualReader(), tracetest.NewSpanRecorder()
	s := New(db,
		WithTelemetry(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)), sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans))),
		WithOperationDelay("update", testDelay))
	t.Cleanup(func() { _ = s.Close(); _ = db.Close() })
	return s, reader, spans
}

func metricNamed(t *testing.T, reader *sdkmetric.ManualReader, name string) metricdata.Aggregation {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name == name {
				return m.Data
			}
		}
	}
	t.Fatalf("no metric %s", name)
	return nil
}

func TestTheDelayIsInTheDurationAndSpanOfTheNamedOperationOnly(t *testing.T) {
	s, reader, spans := delayedStore(t)
	took := map[string]time.Duration{}
	for _, op := range []string{"view", "update", "create"} {
		started := time.Now()
		if err := s.observe(context.Background(), op, func(context.Context) error { took[op] = time.Since(started); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	if took["update"] < testDelay || took["view"] >= testDelay || took["create"] >= testDelay {
		t.Errorf("the wait before the operation: %v", took)
	}
	durations, ok := metricNamed(t, reader, "robotelos.store.operation.duration").(metricdata.Histogram[float64])
	if !ok || len(durations.DataPoints) != 3 {
		t.Fatalf("%+v", durations)
	}
	for _, p := range durations.DataPoints {
		op, _ := p.Attributes.Value(telemetry.KeyOperation)
		if slow := p.Sum >= testDelay.Seconds(); slow != (op.AsString() == "update") {
			t.Errorf("recorded duration of %s: %gs", op.AsString(), p.Sum)
		}
	}
	if got := spans.Ended(); len(got) != 3 {
		t.Fatalf("%d spans", len(got))
	}
	for _, span := range spans.Ended() {
		if slow := span.EndTime().Sub(span.StartTime()) >= testDelay; slow != (span.Name() == "robotelos.store.update") {
			t.Errorf("span %s took %s", span.Name(), span.EndTime().Sub(span.StartTime()))
		}
	}
}

// A wait that ends with the context does not run the operation. A caller that left is
// counted "caller_gone", a deadline "other".
func TestACancelledDelayReturnsTheErrorOfTheContext(t *testing.T) {
	s, reader, _ := delayedStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	started := time.Now()
	err := s.observe(ctx, "update", func(context.Context) error { t.Error("the operation ran"); return nil })
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(started) >= testDelay {
		t.Errorf("%v after %s", err, time.Since(started))
	}
	cancelled, stop := context.WithCancel(context.Background())
	stop()
	if err := s.observe(cancelled, "update", func(context.Context) error { t.Error("the operation ran"); return nil }); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	sum, ok := metricNamed(t, reader, "robotelos.store.errors").(metricdata.Sum[int64])
	if !ok || len(sum.DataPoints) != 2 {
		t.Fatalf("%+v", sum)
	}
	got := map[string]int64{}
	for _, p := range sum.DataPoints {
		reason, _ := p.Attributes.Value(telemetry.KeyReason)
		got[reason.AsString()] = p.Value
	}
	if len(got) != 2 || got["caller_gone"] != 1 || got["other"] != 1 {
		t.Errorf("store errors by reason %v, want caller_gone 1 and other 1", got)
	}
}
