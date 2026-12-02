// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
)

func newReader(t *testing.T) (*MetricsReader, *sdkmetric.MeterProvider) {
	t.Helper()
	r := NewMetricsReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(r.Reader()))
	t.Cleanup(func() { _ = mp.Shutdown(context.Background()) })
	return r, mp
}

// A snapshot has one number per counter, and a count and a sum per histogram, summed over all
// attribute sets.
func TestSnapshotReadsCountersAndHistograms(t *testing.T) {
	r, mp := newReader(t)
	m := mp.Meter("t")
	c, _ := m.Int64Counter("robotelos.test.frames")
	c.Add(t.Context(), 3, metric.WithAttributes(attribute.String("transport", "ws")))
	c.Add(t.Context(), 4, metric.WithAttributes(attribute.String("transport", "grpc")))
	h, _ := m.Float64Histogram("robotelos.test.lag")
	h.Record(t.Context(), 0.5)
	h.Record(t.Context(), 1.5)
	g, _ := m.Float64UpDownCounter("robotelos.test.open")
	g.Add(t.Context(), 2)

	got, err := r.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]float64{
		"robotelos.test.frames": 7, "robotelos.test.lag.count": 2, "robotelos.test.lag.sum": 2, "robotelos.test.open": 2,
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v (all: %v)", k, got[k], v, got)
		}
	}
}

// The delta keeps only what changed between two snapshots.
func TestDeltaKeepsWhatChanged(t *testing.T) {
	before := map[string]float64{"a": 1, "b": 5, "c": 2}
	after := map[string]float64{"a": 4, "b": 5, "d": 7}
	got := Delta(before, after)
	want := map[string]float64{"a": 3, "d": 7, "c": -2}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
}

func TestProcessStatsReadAndDelta(t *testing.T) {
	a := ReadProcess()
	if a.Goroutines < 1 || a.HeapBytes == 0 {
		t.Fatalf("nothing read: %+v", a)
	}
	sink := 0
	for i := range 20_000_000 {
		sink += i % 7
	}
	_ = sink
	b := ReadProcess()
	if b.CPUSeconds < a.CPUSeconds {
		t.Fatalf("cpu went backwards: %v then %v", a.CPUSeconds, b.CPUSeconds)
	}
}

// The result carries the server's numbers and the process's, so a run is explained as well as
// timed.
func TestResultJSONCarriesServerAndProcessNumbers(t *testing.T) {
	r := sampleResult()
	r.Server = map[string]float64{"robotelos.stream.frames": 42}
	r.Process = ProcessDelta{CPUSeconds: 1.5, Goroutines: 120, HeapBytes: 1 << 20}
	var buf bytes.Buffer
	if err := r.WriteJSON(&buf); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Server  map[string]float64
		Process struct {
			CPUSeconds float64 `json:"cpu_seconds"`
			Goroutines int
		}
	}
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Server["robotelos.stream.frames"] != 42 || got.Process.CPUSeconds != 1.5 || got.Process.Goroutines != 120 {
		t.Fatalf("%+v\n%s", got, buf.String())
	}
}

func TestProcessSince(t *testing.T) {
	before := ProcessStats{CPUSeconds: 2, Goroutines: 5, HeapBytes: 50}
	after := ProcessStats{CPUSeconds: 5, Goroutines: 10, HeapBytes: 100}
	if got := after.Since(before); got != (ProcessDelta{CPUSeconds: 3, Goroutines: 10, HeapBytes: 100}) {
		t.Fatalf("got %+v", got)
	}
	if got := before.Since(after).CPUSeconds; got != 0 {
		t.Fatalf("cpu went backwards by %v: a negative cost is not a cost", got)
	}
}

// Every instrument type a server may use is read.
func TestSnapshotReadsEveryInstrumentType(t *testing.T) {
	r, mp := newReader(t)
	m := mp.Meter("t")
	fc, _ := m.Float64Counter("f.counter")
	fc.Add(t.Context(), 1.5)
	ih, _ := m.Int64Histogram("i.hist")
	ih.Record(t.Context(), 10)
	ih.Record(t.Context(), 20)
	ig, _ := m.Int64Gauge("i.gauge")
	ig.Record(t.Context(), 7)
	fg, _ := m.Float64Gauge("f.gauge")
	fg.Record(t.Context(), 2.5)
	got, err := r.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]float64{"f.counter": 1.5, "i.hist.count": 2, "i.hist.sum": 30, "i.gauge": 7, "f.gauge": 2.5}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v (all: %v)", k, got[k], v, got)
		}
	}
}
