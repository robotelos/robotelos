// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package otelsetup

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"github.com/robotelos/robotelos/protocol/protocoltest"
)

// restore puts the global OpenTelemetry state back after a test.
func restore(t *testing.T) {
	t.Helper()
	tp, mp, prop := otel.GetTracerProvider(), otel.GetMeterProvider(), otel.GetTextMapPropagator()
	t.Cleanup(func() { otel.SetTracerProvider(tp); otel.SetMeterProvider(mp); otel.SetTextMapPropagator(prop) })
}

func clearOTelEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{
		"OTEL_SDK_DISABLED", "OTEL_TRACES_EXPORTER", "OTEL_METRICS_EXPORTER", "OTEL_LOGS_EXPORTER",
		"OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT",
		"OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", "OTEL_EXPORTER_OTLP_PROTOCOL", "OTEL_SERVICE_NAME",
	} {
		t.Setenv(k, "")
	}
}

func TestNothingIsExportedWithoutConfiguration(t *testing.T) {
	restore(t)
	clearOTelEnv(t)
	var out bytes.Buffer
	tel, err := Setup(context.Background(), Config{ServiceName: "test", Stdout: &out})
	if err != nil {
		t.Fatal(err)
	}
	tel.Logger.Info("hello", "k", "v")
	if err := tel.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"msg":"hello"`) {
		t.Fatalf("logs should go to standard output as JSON: %q", out.String())
	}
}

func TestAnUnknownExporterIsAConfigurationError(t *testing.T) {
	restore(t)
	clearOTelEnv(t)
	t.Setenv("OTEL_TRACES_EXPORTER", "no-such-exporter")
	if _, err := Setup(context.Background(), Config{ServiceName: "test", Stdout: io.Discard}); err == nil {
		t.Fatal("an unknown exporter must be refused at startup")
	}
}

// A log line written inside a span carries the span's ids.
func TestLogsCarryTheTraceIds(t *testing.T) {
	restore(t)
	clearOTelEnv(t)
	t.Setenv("OTEL_SDK_DISABLED", "true")
	var out bytes.Buffer
	tel, err := Setup(context.Background(), Config{Stdout: &out})
	if err != nil {
		t.Fatal(err)
	}
	tp := sdktrace.NewTracerProvider()
	ctx, span := tp.Tracer("t").Start(context.Background(), "op")
	tel.Logger.InfoContext(ctx, "inside")
	span.End()
	if !strings.Contains(out.String(), span.SpanContext().TraceID().String()) || !strings.Contains(out.String(), `"span_id"`) {
		t.Fatalf("trace ids missing from %q", out.String())
	}
	tel.Logger.Info("outside")
	if lines := strings.Split(strings.TrimSpace(out.String()), "\n"); strings.Contains(lines[1], "trace_id") {
		t.Fatalf("a log with no span must not carry ids: %q", lines[1])
	}
}

// With an OTLP endpoint configured, a real conversation produces traces, metrics
// and logs at the collector.
func TestExportsToAnOTLPCollector(t *testing.T) {
	restore(t)
	clearOTelEnv(t)
	var mu sync.Mutex
	got := map[string]int{}
	collector := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		mu.Lock()
		got[r.URL.Path]++
		mu.Unlock()
	}))
	t.Cleanup(collector.Close)
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", collector.URL)
	t.Setenv("OTEL_EXPORTER_OTLP_PROTOCOL", "http/protobuf")
	t.Setenv("OTEL_METRIC_EXPORT_INTERVAL", "100")
	t.Setenv("OTEL_BSP_SCHEDULE_DELAY", "50")

	tel, err := Setup(context.Background(), Config{ServiceName: "test", ServiceVersion: "1", Stdout: io.Discard})
	if err != nil {
		t.Fatal(err)
	}

	env := protocoltest.Start(t)
	conv, err := env.Connect(protocoltest.NewPrincipal("u", "a")).Start(env.Context(), "mock", "t")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conv.Ask(env.Context(), "hello"); err != nil {
		t.Fatal(err)
	}
	tel.Logger.Info("a record for the logs pipeline")
	time.Sleep(200 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := tel.Shutdown(ctx); err != nil {
		t.Logf("shutdown: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, path := range []string{"/v1/traces", "/v1/metrics", "/v1/logs"} {
		if got[path] == 0 {
			t.Errorf("the collector received nothing on %s (got %v)", path, got)
		}
	}
	_ = slog.LevelInfo
}

// The options reach the pipeline: the sampler decides, the filter drops, the
// processor sees spans, and the extra resource attribute is exported.
func TestOptionsSamplerFilterProcessorAndResource(t *testing.T) {
	restore(t)
	clearOTelEnv(t)
	var mu sync.Mutex
	var bodies [][]byte
	collector := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path == "/v1/traces" {
			mu.Lock()
			bodies = append(bodies, b)
			mu.Unlock()
		}
	}))
	t.Cleanup(collector.Close)
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", collector.URL)
	t.Setenv("OTEL_EXPORTER_OTLP_PROTOCOL", "http/protobuf")
	t.Setenv("OTEL_METRICS_EXPORTER", "none")
	t.Setenv("OTEL_LOGS_EXPORTER", "none")
	t.Setenv("OTEL_BSP_SCHEDULE_DELAY", "50")

	var started atomic.Int32
	tel, err := Setup(context.Background(), Config{
		ServiceName: "test", Stdout: io.Discard,
		Sampler:            sdktrace.AlwaysSample(),
		SpanFilter:         func(s sdktrace.ReadOnlySpan) bool { return !strings.HasPrefix(s.Name(), "drop.") },
		SpanProcessors:     []sdktrace.SpanProcessor{countingProcessor{&started}},
		ResourceAttributes: []attribute.KeyValue{attribute.String("deployment.environment.name", "unit-test-env")},
	})
	if err != nil {
		t.Fatal(err)
	}
	tr := otel.Tracer("t")
	for _, n := range []string{"keep.one", "drop.one", "keep.two"} {
		_, s := tr.Start(context.Background(), n)
		s.End()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := tel.Shutdown(ctx); err != nil {
		t.Logf("shutdown: %v", err)
	}
	if started.Load() != 3 {
		t.Errorf("the processor should see all 3 spans, saw %d", started.Load())
	}
	mu.Lock()
	defer mu.Unlock()
	all := string(bytes.Join(bodies, nil))
	if !strings.Contains(all, "keep.one") || !strings.Contains(all, "keep.two") {
		t.Errorf("kept spans were not exported")
	}
	if strings.Contains(all, "drop.one") {
		t.Errorf("the filter must drop a span before export")
	}
	if !strings.Contains(all, "unit-test-env") {
		t.Errorf("the extra resource attribute is missing")
	}
}

type countingProcessor struct{ n *atomic.Int32 }

func (p countingProcessor) OnStart(context.Context, sdktrace.ReadWriteSpan) { p.n.Add(1) }
func (countingProcessor) OnEnd(sdktrace.ReadOnlySpan)                       {}
func (countingProcessor) Shutdown(context.Context) error                    { return nil }
func (countingProcessor) ForceFlush(context.Context) error                  { return nil }
