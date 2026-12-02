// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"context"
	"fmt"
	"runtime/metrics"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// MetricsReader reads the OpenTelemetry metrics of a server that runs in this process, so that
// a run reports what the server did and not only how long it took. The names are the ones a
// production dashboard shows (robotelos.stream.frames, robotelos.stream.delivery.lag and others).
type MetricsReader struct{ r *sdkmetric.ManualReader }

// NewMetricsReader returns a reader to give to sdkmetric.NewMeterProvider through Reader.
func NewMetricsReader() *MetricsReader { return &MetricsReader{r: sdkmetric.NewManualReader()} }

// Reader is the reader to register with a MeterProvider.
func (m *MetricsReader) Reader() sdkmetric.Reader { return m.r }

// Snapshot returns one number per metric, summed over all attribute sets: the total of a
// counter, the current value of a gauge, and for a histogram its count (name.count) and its sum
// (name.sum, in the metric's unit).
func (m *MetricsReader) Snapshot(ctx context.Context) (map[string]float64, error) {
	var rm metricdata.ResourceMetrics
	if err := m.r.Collect(ctx, &rm); err != nil {
		return nil, fmt.Errorf("collect metrics: %w", err)
	}
	out := map[string]float64{}
	for _, sm := range rm.ScopeMetrics {
		for _, met := range sm.Metrics {
			switch d := met.Data.(type) {
			case metricdata.Sum[int64]:
				for _, p := range d.DataPoints {
					out[met.Name] += float64(p.Value)
				}
			case metricdata.Sum[float64]:
				for _, p := range d.DataPoints {
					out[met.Name] += p.Value
				}
			case metricdata.Gauge[int64]:
				for _, p := range d.DataPoints {
					out[met.Name] += float64(p.Value)
				}
			case metricdata.Gauge[float64]:
				for _, p := range d.DataPoints {
					out[met.Name] += p.Value
				}
			case metricdata.Histogram[int64]:
				for _, p := range d.DataPoints {
					out[met.Name+".count"] += float64(p.Count)
					out[met.Name+".sum"] += float64(p.Sum)
				}
			case metricdata.Histogram[float64]:
				for _, p := range d.DataPoints {
					out[met.Name+".count"] += float64(p.Count)
					out[met.Name+".sum"] += p.Sum
				}
			}
		}
	}
	return out, nil
}

// Delta is what changed between two snapshots: after minus before, without the entries that did
// not move. A counter that appeared in between counts from zero.
func Delta(before, after map[string]float64) map[string]float64 {
	out := map[string]float64{}
	for k, v := range after {
		if d := v - before[k]; d != 0 {
			out[k] = d
		}
	}
	for k, v := range before {
		if _, ok := after[k]; !ok && v != 0 {
			out[k] = -v
		}
	}
	return out
}

// ProcessStats is a reading of the process. The generator and an in-process server share it, so
// these numbers are the cost of both together; use them to compare two builds of the same
// setup, not as the server's own cost.
type ProcessStats struct {
	CPUSeconds float64 // cpu time used by the process since it started
	Goroutines int
	HeapBytes  uint64 // live heap objects
}

// ProcessDelta is what a run cost the process: the cpu time it used, and the goroutines and heap
// at its end.
type ProcessDelta struct {
	CPUSeconds float64 `json:"cpu_seconds"`
	Goroutines int     `json:"goroutines"`
	HeapBytes  uint64  `json:"heap_bytes"`
}

// ReadProcess reads the process's cpu time, goroutines and heap.
func ReadProcess() ProcessStats {
	s := []metrics.Sample{
		{Name: "/cpu/classes/total:cpu-seconds"},
		{Name: "/sched/goroutines:goroutines"},
		{Name: "/memory/classes/heap/objects:bytes"},
	}
	metrics.Read(s)
	var p ProcessStats
	if s[0].Value.Kind() == metrics.KindFloat64 {
		p.CPUSeconds = s[0].Value.Float64()
	}
	if s[1].Value.Kind() == metrics.KindUint64 {
		p.Goroutines = int(s[1].Value.Uint64())
	}
	if s[2].Value.Kind() == metrics.KindUint64 {
		p.HeapBytes = s[2].Value.Uint64()
	}
	return p
}

// Since is what the process used between before and p.
func (p ProcessStats) Since(before ProcessStats) ProcessDelta {
	return ProcessDelta{CPUSeconds: max(p.CPUSeconds-before.CPUSeconds, 0), Goroutines: p.Goroutines, HeapBytes: p.HeapBytes}
}
