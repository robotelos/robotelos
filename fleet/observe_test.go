// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet_test

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/robotelos/robotelos/fleet"
)

// telemetryForTest installs in-memory providers for one test.
func telemetryForTest(t *testing.T) (*tracetest.InMemoryExporter, *sdkmetric.ManualReader) {
	t.Helper()
	spans := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(spans))
	reader := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	prevT, prevM := otel.GetTracerProvider(), otel.GetMeterProvider()
	otel.SetTracerProvider(tp)
	otel.SetMeterProvider(mp)
	t.Cleanup(func() {
		_ = tp.Shutdown(context.Background())
		_ = mp.Shutdown(context.Background())
		otel.SetTracerProvider(prevT)
		otel.SetMeterProvider(prevM)
	})
	return spans, reader
}

func attrOf(attrs []attribute.KeyValue, key string) string {
	for _, a := range attrs {
		if string(a.Key) == key {
			return a.Value.String()
		}
	}
	return ""
}

func counterValue(t *testing.T, reader *sdkmetric.ManualReader, name string, want map[string]string) int64 {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	total := int64(0)
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			sum, ok := m.Data.(metricdata.Sum[int64])
			if m.Name != name || !ok {
				continue
			}
			for _, dp := range sum.DataPoints {
				match := true
				for k, v := range want {
					if got, found := dp.Attributes.Value(attribute.Key(k)); !found || got.String() != v {
						match = false
					}
				}
				if match {
					total += dp.Value
				}
			}
		}
	}
	return total
}

func TestTheAgentReportsEachReconcileAndEachReleaseItActivates(t *testing.T) {
	spans, reader := telemetryForTest(t)
	good := release(1, `{"v":1}`)
	bad := release(1, `{"v":2}`)
	bad.AgentID = "agent-2"
	c := &scriptedControl{snapshots: []fleet.Snapshot{snap(5, good, bad)}}
	rt := newRecordingRuntime()
	rt.failFor[bad.Digest] = true
	a := newAgent(t, c, rt, nil, nil)
	if err := a.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}

	var reconcile *tracetest.SpanStub
	applies := map[string]tracetest.SpanStub{}
	for _, s := range spans.GetSpans() {
		switch s.Name {
		case "robotelos.fleet.reconcile":
			reconcile = &s
		case "robotelos.fleet.apply":
			applies[attrOf(s.Attributes, "robotelos.agent.id")] = s
		}
	}
	if reconcile == nil {
		t.Fatalf("no reconcile span; spans: %v", spans.GetSpans())
	}
	if got := attrOf(reconcile.Attributes, "robotelos.fleet.revision"); got != "5" {
		t.Fatalf("the reconcile span's revision = %q, want 5", got)
	}
	if len(applies) != 2 {
		t.Fatalf("%d apply spans, want 2", len(applies))
	}
	g, b := applies[good.AgentID], applies["agent-2"]
	if attrOf(g.Attributes, "robotelos.phase") != "Ready" || g.Status.Code == codes.Error {
		t.Fatalf("the good release's span: phase %q status %v", attrOf(g.Attributes, "robotelos.phase"), g.Status)
	}
	if attrOf(b.Attributes, "robotelos.phase") != "Degraded" || b.Status.Code != codes.Error {
		t.Fatalf("the rejected release's span: phase %q status %v, want Degraded and an error status", attrOf(b.Attributes, "robotelos.phase"), b.Status)
	}
	if g.Parent.SpanID() != reconcile.SpanContext.SpanID() || g.SpanContext.TraceID() != reconcile.SpanContext.TraceID() {
		t.Fatal("an apply span is not a child of its reconcile span")
	}
	if counterValue(t, reader, "robotelos.fleet.releases.applied", map[string]string{"robotelos.phase": "Ready"}) != 1 ||
		counterValue(t, reader, "robotelos.fleet.releases.applied", map[string]string{"robotelos.phase": "Degraded"}) != 1 {
		t.Fatal("the counter of applied releases does not show one Ready and one Degraded")
	}

	// A second pass with nothing to do activates nothing and says so only in the reconcile.
	c.snapshots = []fleet.Snapshot{snap(6, good, bad)}
	before := len(spans.GetSpans())
	if err := a.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, s := range spans.GetSpans()[before:] {
		if s.Name == "robotelos.fleet.apply" && attrOf(s.Attributes, "robotelos.agent.id") == good.AgentID {
			t.Fatal("an unchanged, Ready release was applied again")
		}
	}
	if got := counterValue(t, reader, "robotelos.fleet.reconciles", map[string]string{"robotelos.outcome": "ok"}); got != 2 {
		t.Fatalf("reconciles counted = %d, want 2", got)
	}
}

func TestAReconcileThatCannotFetchTheSnapshotIsAnErrorSpanAndACountedFailure(t *testing.T) {
	spans, reader := telemetryForTest(t)
	c := &scriptedControl{snapshots: []fleet.Snapshot{snap(1)}, failNext: 1}
	a := newAgent(t, c, newRecordingRuntime(), nil, nil)
	if err := a.Reconcile(context.Background()); err == nil {
		t.Fatal("the reconcile did not fail")
	}
	var found bool
	for _, s := range spans.GetSpans() {
		if s.Name == "robotelos.fleet.reconcile" {
			found = true
			if s.Status.Code != codes.Error {
				t.Fatalf("the span's status = %v, want an error", s.Status)
			}
		}
	}
	if !found {
		t.Fatal("no reconcile span for a failed reconcile")
	}
	if got := counterValue(t, reader, "robotelos.fleet.reconciles", map[string]string{"robotelos.outcome": "error"}); got != 1 {
		t.Fatalf("failed reconciles counted = %d, want 1", got)
	}
}
