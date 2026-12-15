// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package obstest gives the tests of a component an in-memory OpenTelemetry SDK and the two checks
// that every component has to pass: its metrics carry only bounded attributes, and nothing that
// a person said is in any attribute of any metric, span or span event.
package obstest

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// Observer records what a component emits.
type Observer struct {
	t         testing.TB
	Providers obs.Providers
	reader    *sdkmetric.ManualReader
	recorder  *tracetest.SpanRecorder
}

// New returns an observer whose providers record in memory.
func New(tb testing.TB) *Observer {
	tb.Helper()
	reader := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	recorder := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	tb.Cleanup(func() { _ = mp.Shutdown(context.Background()); _ = tp.Shutdown(context.Background()) })
	return &Observer{t: tb, Providers: obs.Providers{Meter: mp, Tracer: tp}, reader: reader, recorder: recorder}
}

// Metrics collects what was recorded.
func (o *Observer) Metrics() metricdata.ResourceMetrics {
	o.t.Helper()
	var rm metricdata.ResourceMetrics
	if err := o.reader.Collect(context.Background(), &rm); err != nil {
		o.t.Fatal(err)
	}
	return rm
}

// Metric returns the metric of that name.
func (o *Observer) Metric(name string) (metricdata.Metrics, bool) {
	for _, sm := range o.Metrics().ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name == name {
				return m, true
			}
		}
	}
	return metricdata.Metrics{}, false
}

// Count adds up the data points of every counter of that name, in any scope, whose attributes
// include all the given pairs (key, value, key, value, ...).
func (o *Observer) Count(name string, pairs ...string) int64 {
	var total int64
	for _, sm := range o.Metrics().ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != name {
				continue
			}
			if sum, ok := m.Data.(metricdata.Sum[int64]); ok {
				for _, dp := range sum.DataPoints {
					if matches(dp.Attributes, pairs) {
						total += dp.Value
					}
				}
			}
		}
	}
	return total
}

// Int64Histogram is what an int64 histogram recorded: the unit of the instrument, how many data
// points (attribute sets) match, how many values they hold together and their sum, and the bucket
// bounds of the first matching point. Count reads only counters, so it sees no histogram; "nothing
// recorded" is Points == 0.
type Int64Histogram struct {
	Unit   string
	Points int
	Count  uint64
	Sum    int64
	Bounds []float64
}

// Histogram adds up the data points of every int64 histogram of that name, in any scope, whose
// attributes include all the given pairs (key, value, key, value, ...).
func (o *Observer) Histogram(name string, pairs ...string) Int64Histogram {
	var h Int64Histogram
	for _, sm := range o.Metrics().ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != name {
				continue
			}
			hist, ok := m.Data.(metricdata.Histogram[int64])
			if !ok {
				continue
			}
			h.Unit = m.Unit
			for _, dp := range hist.DataPoints {
				if !matches(dp.Attributes, pairs) {
					continue
				}
				if h.Points == 0 {
					h.Bounds = append([]float64(nil), dp.Bounds...)
				}
				h.Points++
				h.Count += dp.Count
				h.Sum += dp.Sum
			}
		}
	}
	return h
}

func matches(set attribute.Set, pairs []string) bool {
	for i := 0; i+1 < len(pairs); i += 2 {
		v, ok := set.Value(attribute.Key(pairs[i]))
		if !ok || v.String() != pairs[i+1] {
			return false
		}
	}
	return true
}

// Spans returns the spans that have ended.
func (o *Observer) Spans() []sdktrace.ReadOnlySpan { return o.recorder.Ended() }

// SpansNamed returns the ended spans whose name starts with prefix.
func (o *Observer) SpansNamed(prefix string) []sdktrace.ReadOnlySpan {
	var out []sdktrace.ReadOnlySpan
	for _, s := range o.recorder.Ended() {
		if strings.HasPrefix(s.Name(), prefix) {
			out = append(out, s)
		}
	}
	return out
}

// UnboundedMetricAttributes lists, as "metric: key", every attribute of a metric that is not on the
// allowed list.
func (o *Observer) UnboundedMetricAttributes() []string {
	seen := map[string]bool{}
	for _, sm := range o.Metrics().ScopeMetrics {
		for _, m := range sm.Metrics {
			for _, set := range attributeSets(m) {
				for _, kv := range set.ToSlice() {
					if !obs.Allowed[kv.Key] {
						seen[fmt.Sprintf("%s: %s", m.Name, kv.Key)] = true
					}
				}
			}
		}
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Leaks lists the places where one of the given pieces of content, text that a person wrote or
// a value they gave, appears in an attribute of a metric, a span or a span event, or in the name of
// one. A component passes the words of its scenario and expects none.
func (o *Observer) Leaks(content ...string) []string {
	var out []string
	check := func(where, v string) {
		for _, c := range content {
			if c != "" && strings.Contains(strings.ToLower(v), strings.ToLower(c)) {
				out = append(out, fmt.Sprintf("%s contains %q", where, c))
			}
		}
	}
	for _, sm := range o.Metrics().ScopeMetrics {
		for _, m := range sm.Metrics {
			check("metric name "+m.Name, m.Name)
			for _, set := range attributeSets(m) {
				for _, kv := range set.ToSlice() {
					check("metric "+m.Name+" attribute "+string(kv.Key), kv.Value.String())
				}
			}
		}
	}
	for _, s := range o.recorder.Ended() {
		check("span name "+s.Name(), s.Name())
		for _, kv := range s.Attributes() {
			check("span "+s.Name()+" attribute "+string(kv.Key), kv.Value.String())
		}
		for _, ev := range s.Events() {
			check("span "+s.Name()+" event "+ev.Name, ev.Name)
			for _, kv := range ev.Attributes {
				check("span "+s.Name()+" event attribute "+string(kv.Key), kv.Value.String())
			}
		}
		if st := s.Status(); st.Description != "" {
			check("span "+s.Name()+" status", st.Description)
		}
	}
	sort.Strings(out)
	return out
}

func attributeSets(m metricdata.Metrics) []attribute.Set {
	var out []attribute.Set
	switch d := m.Data.(type) {
	case metricdata.Sum[int64]:
		for _, dp := range d.DataPoints {
			out = append(out, dp.Attributes)
		}
	case metricdata.Sum[float64]:
		for _, dp := range d.DataPoints {
			out = append(out, dp.Attributes)
		}
	case metricdata.Gauge[int64]:
		for _, dp := range d.DataPoints {
			out = append(out, dp.Attributes)
		}
	case metricdata.Gauge[float64]:
		for _, dp := range d.DataPoints {
			out = append(out, dp.Attributes)
		}
	case metricdata.Histogram[float64]:
		for _, dp := range d.DataPoints {
			out = append(out, dp.Attributes)
		}
	case metricdata.Histogram[int64]:
		for _, dp := range d.DataPoints {
			out = append(out, dp.Attributes)
		}
	}
	return out
}
