// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package otelsetup

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// Genkit puts the whole text of an error, which can hold what a person said, into the metric
// attribute errorMessage. The installed pipeline drops it, from exemplars too, and only for Genkit.
func TestTheErrorTextOfGenkitMetricsIsNotExported(t *testing.T) {
	restore(t)
	clearOTelEnv(t)
	var mu sync.Mutex
	var bodies [][]byte
	collector := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path == "/v1/metrics" {
			mu.Lock()
			bodies = append(bodies, b)
			mu.Unlock()
		}
	}))
	t.Cleanup(collector.Close)
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", collector.URL)
	t.Setenv("OTEL_EXPORTER_OTLP_PROTOCOL", "http/protobuf")
	t.Setenv("OTEL_LOGS_EXPORTER", "none")

	tel, err := Setup(context.Background(), Config{ServiceName: "test", Stdout: io.Discard, Sampler: sdktrace.AlwaysSample()})
	if err != nil {
		t.Fatal(err)
	}
	// A sampled span makes the SDK keep exemplars, which hold the attributes a view dropped.
	ctx, span := otel.Tracer("t").Start(context.Background(), "op")
	counter, err := otel.Meter("genkit").Int64Counter("genkit/action/requests")
	if err != nil {
		t.Fatal(err)
	}
	latency, err := otel.Meter("genkit").Int64Histogram("genkit/action/latency")
	if err != nil {
		t.Fatal(err)
	}
	attrs := metric.WithAttributes(attribute.String("name", "kept-action"), attribute.String("errorMessage", "SECRETWORDS"))
	counter.Add(ctx, 1, attrs)
	latency.Record(ctx, 3, attrs)
	other, err := otel.Meter("other").Int64Counter("other/requests")
	if err != nil {
		t.Fatal(err)
	}
	other.Add(ctx, 1, metric.WithAttributes(attribute.String("errorMessage", "OTHERSCOPE")))
	span.End()

	stop, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := tel.Shutdown(stop); err != nil {
		t.Logf("shutdown: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	all := string(bytes.Join(bodies, nil))
	if !strings.Contains(all, "genkit/action/latency") || !strings.Contains(all, "kept-action") {
		t.Fatal("the Genkit measurements were not exported")
	}
	if strings.Contains(all, "SECRETWORDS") {
		t.Error("the error text of a Genkit measurement was exported")
	}
	if !strings.Contains(all, "OTHERSCOPE") {
		t.Error("the view must leave other scopes alone")
	}
}
