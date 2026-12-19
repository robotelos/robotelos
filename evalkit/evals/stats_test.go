// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import (
	"math"
	"testing"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// pass@k is the chance that at least one of k runs drawn from n runs with c passes passes; pass^k is the chance that all k pass.
// Both are the unbiased estimators over the n runs that were made: with k=n, pass^k is 1 only when every run passed.
func TestPassAtKAndPassHatK(t *testing.T) {
	for _, tc := range []struct {
		name         string
		n, c, k      int
		atK, hatK    float64
		unrunnableOK bool
	}{
		{"all passed", 5, 5, 3, 1, 1, false},
		{"none passed", 5, 0, 3, 0, 0, false},
		{"one run, passed", 1, 1, 1, 1, 1, false},
		{"one of two, k=1", 2, 1, 1, 1 - 0.5, 0.5, false},
		{"four of five, k=2: one pair in ten has the failing run", 5, 4, 2, 1, 0.6, false},
		{"four of five, k=5: only the whole set counts", 5, 4, 5, 1, 0, false},
		{"two of four, k=2", 4, 2, 2, 1 - 1.0/6, 1.0 / 6, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			at, err := PassAtK(tc.n, tc.c, tc.k)
			if err != nil || !near(at, tc.atK) {
				t.Errorf("pass@k = %v (%v), want %v", at, err, tc.atK)
			}
			hat, err := PassHatK(tc.n, tc.c, tc.k)
			if err != nil || !near(hat, tc.hatK) {
				t.Errorf("pass^k = %v (%v), want %v", hat, err, tc.hatK)
			}
		})
	}
}

// k above the runs made, or counts that cannot be, are not estimated: a number from them would look like a measurement.
func TestPassKRefusesWhatItCannotEstimate(t *testing.T) {
	for _, tc := range [][3]int{{3, 2, 4}, {3, 4, 1}, {3, -1, 1}, {0, 0, 1}, {3, 2, 0}} {
		if _, err := PassAtK(tc[0], tc[1], tc[2]); err == nil {
			t.Errorf("pass@k(%v) gave no error", tc)
		}
		if _, err := PassHatK(tc[0], tc[1], tc[2]); err == nil {
			t.Errorf("pass^k(%v) gave no error", tc)
		}
	}
}

// The Wilson interval of a share: wide for few runs, narrow for many, always inside 0 and 1, and never a point at 0 or 1 for a finite sample.
func TestWilsonInterval(t *testing.T) {
	lo, hi := Wilson(0, 0)
	if lo != 0 || hi != 1 {
		t.Errorf("no runs: [%v, %v], want [0, 1]: nothing is known", lo, hi)
	}
	lo, hi = Wilson(10, 10)
	if hi != 1 || lo <= 0.6 || lo >= 0.8 {
		t.Errorf("10 of 10: [%v, %v], want a lower bound near 0.72 and the upper bound 1", lo, hi)
	}
	lo, hi = Wilson(0, 10)
	if lo != 0 || hi <= 0.2 || hi >= 0.4 {
		t.Errorf("0 of 10: [%v, %v], want the lower bound 0 and an upper bound near 0.28", lo, hi)
	}
	l1, h1 := Wilson(5, 10)
	l2, h2 := Wilson(50, 100)
	if !(h2-l2 < h1-l1) {
		t.Errorf("more runs must be narrower: %v against %v", h2-l2, h1-l1)
	}
	if !near((l1+h1)/2, 0.5) {
		t.Errorf("a half is centred on a half, got %v", (l1+h1)/2)
	}
}

// A percentile is the value that this share of the measurements does not exceed (nearest rank): the P95 of twenty values is the nineteenth.
func TestPercentile(t *testing.T) {
	var v []int64
	for i := int64(1); i <= 20; i++ {
		v = append(v, i*10)
	}
	for _, tc := range []struct {
		p    float64
		want int64
	}{{50, 100}, {95, 190}, {99, 200}, {100, 200}, {1, 10}} {
		if got, ok := Percentile(v, tc.p); !ok || got != tc.want {
			t.Errorf("P%v = %v (%v), want %v", tc.p, got, ok, tc.want)
		}
	}
	if _, ok := Percentile(nil, 95); ok {
		t.Error("no measurements gave a percentile")
	}
	shuffled := []int64{30, 10, 20}
	if got, _ := Percentile(shuffled, 100); got != 30 || shuffled[0] != 30 {
		t.Errorf("the input must not be sorted in place: %v, %v", got, shuffled)
	}
}
