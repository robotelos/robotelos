// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

// exactQuantile is the reference: sort the values and take the nearest rank.
func exactQuantile(sorted []time.Duration, q float64) time.Duration {
	i := int(math.Ceil(q*float64(len(sorted)))) - 1
	return sorted[max(i, 0)]
}

// Every reported percentile is within the histogram's stated precision (three significant
// digits, so 0.1 %) of the exact value, over a wide spread of values.
func TestHistogramQuantilesMatchAnExactSort(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	h := NewHistogram()
	var all []time.Duration
	for range 50000 {
		// log-uniform from 10 µs to 5 s: a tail as long as a real latency distribution
		d := time.Duration(math.Exp(rng.Float64()*(math.Log(5e9)-math.Log(1e4)) + math.Log(1e4)))
		all = append(all, d)
		h.Record(d)
	}
	slices.Sort(all)
	if got := h.Count(); got != int64(len(all)) {
		t.Fatalf("count = %d, want %d", got, len(all))
	}
	for _, q := range []float64{0.5, 0.9, 0.95, 0.99, 0.999} {
		want, got := exactQuantile(all, q), h.Quantile(q)
		if rel := math.Abs(float64(got-want)) / float64(want); rel > 0.002 {
			t.Errorf("p%v = %v, exact %v (relative error %.4f)", q*100, got, want, rel)
		}
	}
	if h.Max() < all[len(all)-1] {
		t.Errorf("max %v is below the exact maximum %v", h.Max(), all[len(all)-1])
	}
}

// A value outside the range is clamped and counted, never dropped: a silent drop would make
// the tail look better than it was.
func TestHistogramCountsValuesOutsideItsRange(t *testing.T) {
	h := NewHistogram()
	h.Record(2 * time.Hour) // far beyond the upper bound
	h.Record(-time.Second)  // a clock that went backwards
	h.Record(10 * time.Millisecond)
	if h.Count() != 3 {
		t.Fatalf("count = %d, want 3: nothing may be dropped", h.Count())
	}
	if h.Clamped() != 2 {
		t.Fatalf("clamped = %d, want 2", h.Clamped())
	}
	if h.Max() < time.Minute {
		t.Fatalf("max = %v: the over-range value must show as at least the upper bound", h.Max())
	}
}

// Histograms of several connections merge into one without losing counts or the tail.
func TestHistogramMerge(t *testing.T) {
	a, b := NewHistogram(), NewHistogram()
	for range 1000 {
		a.Record(time.Millisecond)
	}
	b.Record(900 * time.Millisecond)
	m := NewHistogram()
	m.Merge(a)
	m.Merge(b)
	if m.Count() != 1001 {
		t.Fatalf("count = %d", m.Count())
	}
	if m.Quantile(0.5) > 2*time.Millisecond || m.Quantile(1) < 800*time.Millisecond {
		t.Fatalf("p50 %v, max %v: the merge lost the shape", m.Quantile(0.5), m.Quantile(1))
	}
}

func TestEmptyHistogramReportsZero(t *testing.T) {
	h := NewHistogram()
	if h.Count() != 0 || h.Quantile(0.99) != 0 || h.Max() != 0 {
		t.Fatalf("an empty histogram must report zero, got %d %v %v", h.Count(), h.Quantile(0.99), h.Max())
	}
}
