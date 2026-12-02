// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package loadtest measures the delivery path under load: a histogram, a schedule of intended
// send times, a check that every follower sees every event once and in order, and a result that
// both people and benchstat can read. Design: docs/architecture/measurement-design.md.
package loadtest

import (
	"time"

	"github.com/HdrHistogram/hdrhistogram-go"
)

// The range of a latency histogram: from one microsecond to one minute, three significant
// digits (a relative error of 0.1 %). A delivery slower than a minute is a failure, and is
// clamped to the upper bound so that it still counts.
const (
	histMin    = int64(time.Microsecond)
	histMax    = int64(time.Minute)
	histDigits = 3
)

// Histogram records latencies. It is not safe for concurrent use: each connection records into
// its own and the runner merges them after the run, so recording takes no lock.
type Histogram struct {
	h       *hdrhistogram.Histogram
	clamped int64
}

// NewHistogram returns an empty histogram.
func NewHistogram() *Histogram {
	return &Histogram{h: hdrhistogram.New(histMin, histMax, histDigits)}
}

// Record adds one latency. A value outside the range is clamped to the range and counted by
// Clamped, never dropped.
func (h *Histogram) Record(d time.Duration) {
	v := int64(d)
	switch {
	case v < histMin:
		if v < 0 {
			h.clamped++ // a clock that went backwards
		}
		v = histMin
	case v > histMax:
		h.clamped++
		v = histMax
	}
	_ = h.h.RecordValue(v) // in range by construction
}

// Merge adds the counts of o to h.
func (h *Histogram) Merge(o *Histogram) {
	h.h.Merge(o.h)
	h.clamped += o.clamped
}

// Count is the number of recorded values, clamped ones included.
func (h *Histogram) Count() int64 { return h.h.TotalCount() }

// Clamped is the number of values that were outside the range.
func (h *Histogram) Clamped() int64 { return h.clamped }

// Max is the largest recorded value, zero for an empty histogram.
func (h *Histogram) Max() time.Duration {
	if h.Count() == 0 {
		return 0 // the library reports its lowest bucket for an empty histogram
	}
	return time.Duration(h.h.Max())
}

// Quantile is the value below which a fraction q (0 to 1) of the recordings fall.
func (h *Histogram) Quantile(q float64) time.Duration {
	if h.Count() == 0 {
		return 0
	}
	return time.Duration(h.h.ValueAtQuantile(q * 100))
}
