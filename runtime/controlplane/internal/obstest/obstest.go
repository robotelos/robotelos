// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package obstest installs in-memory OpenTelemetry providers for a test, so that a test can look at
// the spans and metrics a piece of code produced. It replaces the global providers and restores
// them when the test ends, so tests that use it must not run in parallel.
package obstest

import (
	"context"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

// Recorder holds what the code under test produced.
type Recorder struct {
	spans  *tracetest.InMemoryExporter
	reader *sdkmetric.ManualReader
}

// Install replaces the global tracer and meter providers and the propagator for the test.
func Install(tb testing.TB) *Recorder {
	tb.Helper()
	spans := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(spans))
	reader := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	prevTP, prevMP, prevProp := otel.GetTracerProvider(), otel.GetMeterProvider(), otel.GetTextMapPropagator()
	otel.SetTracerProvider(tp)
	otel.SetMeterProvider(mp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))
	tb.Cleanup(func() {
		_ = tp.Shutdown(context.Background())
		_ = mp.Shutdown(context.Background())
		otel.SetTracerProvider(prevTP)
		otel.SetMeterProvider(prevMP)
		otel.SetTextMapPropagator(prevProp)
	})
	return &Recorder{spans: spans, reader: reader}
}

// Spans returns the finished spans.
func (r *Recorder) Spans() tracetest.SpanStubs { return r.spans.GetSpans() }

// Span returns the first finished span with the name, and whether there is one.
func (r *Recorder) Span(name string) (tracetest.SpanStub, bool) {
	for _, s := range r.spans.GetSpans() {
		if s.Name == name {
			return s, true
		}
	}
	return tracetest.SpanStub{}, false
}

// WaitServerSpan is ServerSpan that waits up to two seconds for the span. A server span ends after the handler has
// answered, so a caller that has its answer may be a moment ahead of it.
func (r *Recorder) WaitServerSpan(name string) (tracetest.SpanStub, bool) {
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if s, ok := r.ServerSpan(name); ok || time.Now().After(deadline) {
			return s, ok
		}
	}
}

// ServerSpan returns the first finished span of kind server with the name, and whether there is one.
func (r *Recorder) ServerSpan(name string) (tracetest.SpanStub, bool) {
	for _, s := range r.spans.GetSpans() {
		if s.Name == name && s.SpanKind == trace.SpanKindServer {
			return s, true
		}
	}
	return tracetest.SpanStub{}, false
}

// Metrics returns the metrics collected now.
func (r *Recorder) Metrics(tb testing.TB) metricdata.ResourceMetrics {
	tb.Helper()
	var rm metricdata.ResourceMetrics
	if err := r.reader.Collect(context.Background(), &rm); err != nil {
		tb.Fatalf("collect metrics: %v", err)
	}
	return rm
}

// Sum returns the total of the named counter over the data points whose attributes include all of
// want (a key/value list such as "environment", "dev"), or -1 when the metric does not exist.
func (r *Recorder) Sum(tb testing.TB, name string, want ...string) int64 {
	tb.Helper()
	total, found := int64(0), false
	for _, scope := range r.Metrics(tb).ScopeMetrics {
		for _, m := range scope.Metrics {
			if m.Name != name {
				continue
			}
			sum, ok := m.Data.(metricdata.Sum[int64])
			if !ok {
				tb.Fatalf("metric %s is not an int64 sum", name)
			}
			found = true
			for _, dp := range sum.DataPoints {
				if matches(dp.Attributes.ToSlice(), want) {
					total += dp.Value
				}
			}
		}
	}
	if !found {
		return -1
	}
	return total
}

func matches(attrs []attribute.KeyValue, want []string) bool {
	for i := 0; i+1 < len(want); i += 2 {
		ok := false
		for _, a := range attrs {
			if string(a.Key) == want[i] && a.Value.String() == want[i+1] {
				ok = true
			}
		}
		if !ok {
			return false
		}
	}
	return true
}
