// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package obstest_test

import (
	"context"
	"slices"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
)

// Histogram reads the points, values, sum, unit and bounds of an int64 histogram, filtered by
// attributes; Count, which reads counters only, sees none of it.
func TestHistogramReadsAnInt64Histogram(t *testing.T) {
	o := obstest.New(t)
	bounds := []float64{1, 4, 16}
	h, err := o.Providers.Meter.Meter("test").Int64Histogram("test.size", metric.WithUnit("{token}"), metric.WithExplicitBucketBoundaries(bounds...))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	a := metric.WithAttributes(attribute.String("k", "a"))
	h.Record(ctx, 3, a)
	h.Record(ctx, 5, a)
	h.Record(ctx, 7, metric.WithAttributes(attribute.String("k", "b")))

	got := o.Histogram("test.size", "k", "a")
	if got.Points != 1 || got.Count != 2 || got.Sum != 8 || got.Unit != "{token}" || !slices.Equal(got.Bounds, bounds) {
		t.Errorf("filtered: %+v", got)
	}
	if all := o.Histogram("test.size"); all.Points != 2 || all.Count != 3 || all.Sum != 15 {
		t.Errorf("all: %+v", all)
	}
	if none := o.Histogram("test.size", "k", "c"); none.Points != 0 || none.Count != 0 || none.Sum != 0 {
		t.Errorf("nothing matches: %+v", none)
	}
	if missing := o.Histogram("other"); missing.Points != 0 || missing.Unit != "" {
		t.Errorf("no such metric: %+v", missing)
	}
	if n := o.Count("test.size"); n != 0 {
		t.Errorf("Count reads counters only: %d", n)
	}
}
