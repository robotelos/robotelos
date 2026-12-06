// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals_test

import (
	"math"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

func TestWordErrorRate(t *testing.T) {
	for _, tc := range []struct {
		name, ref, hyp string
		want           float64
	}{
		{"identical", "Book a table for two", "book a table for two", 0},
		{"case and punctuation do not count", "Hallo, ich möchte einen Tisch!", "hallo ich möchte einen tisch", 0},
		{"one word missing of five", "book a table for two", "book a table two", 0.2},
		{"one word replaced of four", "book a table now", "book a cable now", 0.25},
		{"one word added of two", "hello there", "hello there friend", 0.5},
		{"nothing heard", "hello there", "", 1},
		{"nothing said, nothing heard", "", "", 0},
		{"nothing said, something heard", "", "hello", 1},
		{"more errors than words is above one", "yes", "no way at all", 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := evals.WordErrorRate(tc.ref, tc.hyp); math.Abs(got-tc.want) > 1e-9 {
				t.Errorf("WordErrorRate(%q, %q) = %v, want %v", tc.ref, tc.hyp, got, tc.want)
			}
		})
	}
}
