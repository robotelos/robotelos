// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package otelsetup

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// exported runs Setup against a fake collector, ends one span and returns everything it received.
func exported(t *testing.T) []byte {
	t.Helper()
	var mu sync.Mutex
	var got bytes.Buffer
	collector := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got.Write(b)
		mu.Unlock()
	}))
	t.Cleanup(collector.Close)
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", collector.URL)
	t.Setenv("OTEL_EXPORTER_OTLP_PROTOCOL", "http/protobuf")
	t.Setenv("OTEL_LOGS_EXPORTER", "none")
	tel, err := Setup(context.Background(), Config{ServiceName: "test", Stdout: io.Discard})
	if err != nil {
		t.Fatal(err)
	}
	_, s := otel.Tracer("t").Start(context.Background(), "op")
	s.End()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := tel.Shutdown(ctx); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	return got.Bytes()
}

func TestRuntimeMetricsAreExportedWhenMetricsAreOn(t *testing.T) {
	restore(t)
	clearOTelEnv(t)
	if got := exported(t); !bytes.Contains(got, []byte("go.goroutine.count")) {
		t.Fatalf("go.goroutine.count was not exported (%d bytes received)", len(got))
	}
}

func TestNoRuntimeMetricsWhenTelemetryIsOff(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"nothing configured": nil,
		"sdk disabled":       {"OTEL_SDK_DISABLED": "true", "OTEL_METRICS_EXPORTER": "console"},
		"metrics none":       {"OTEL_METRICS_EXPORTER": "none", "OTEL_TRACES_EXPORTER": "console"},
	} {
		t.Run(name, func(t *testing.T) {
			restore(t)
			clearOTelEnv(t)
			for k, v := range env {
				t.Setenv(k, v)
			}
			// A provider that was there before: Setup must not register anything on it.
			reader := sdkmetric.NewManualReader()
			mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
			t.Cleanup(func() { _ = mp.Shutdown(context.Background()) })
			otel.SetMeterProvider(mp)
			tel, err := Setup(context.Background(), Config{ServiceName: "test", Stdout: io.Discard})
			if err != nil {
				t.Fatal(err)
			}
			var rm metricdata.ResourceMetrics
			if err := reader.Collect(context.Background(), &rm); err != nil {
				t.Fatal(err)
			}
			if err := tel.Shutdown(context.Background()); err != nil {
				t.Fatal(err)
			}
			for _, sm := range rm.ScopeMetrics {
				for _, m := range sm.Metrics {
					t.Errorf("unexpected metric %s", m.Name)
				}
			}
		})
	}
}

// A stress run names itself with OTEL_RESOURCE_ATTRIBUTES: no code of ours is involved.
func TestTheLoadRunIDReachesTheResource(t *testing.T) {
	restore(t)
	clearOTelEnv(t)
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "robotelos.load.run.id=run-4711-unit")
	t.Setenv("OTEL_METRICS_EXPORTER", "none")
	got := exported(t)
	if !bytes.Contains(got, []byte("robotelos.load.run.id")) || !bytes.Contains(got, []byte("run-4711-unit")) {
		t.Fatalf("the run id is not on the exported resource")
	}
}
