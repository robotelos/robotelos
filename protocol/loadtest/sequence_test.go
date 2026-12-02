// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import "testing"

func TestSequenceChecker(t *testing.T) {
	cases := []struct {
		name string
		seen []uint64
		sent uint64
		want Counts
	}{
		{"in order", []uint64{1, 2, 3, 4}, 4, Counts{}},
		{"duplicate", []uint64{1, 2, 2, 3}, 3, Counts{Duplicates: 1}},
		{"a gap filled later is a reorder", []uint64{1, 3, 2, 4}, 4, Counts{Reordered: 1}},
		{"a gap never filled is a loss", []uint64{1, 3, 4}, 4, Counts{Lost: 1}},
		{"events missing at the end are lost", []uint64{1, 2}, 4, Counts{Lost: 2}},
		{"nothing received", nil, 3, Counts{Lost: 3}},
		{"a late arrival seen twice", []uint64{1, 3, 2, 2}, 3, Counts{Reordered: 1, Duplicates: 1}},
		{"several losses and a duplicate", []uint64{1, 4, 4, 7}, 7, Counts{Lost: 4, Duplicates: 1}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var s SequenceChecker
			for _, q := range c.seen {
				s.Observe(q)
			}
			if got := s.Finish(c.sent); got != c.want {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestCountsAdd(t *testing.T) {
	a := Counts{Lost: 1, Duplicates: 2, Reordered: 3}
	if got := a.Add(Counts{Lost: 10, Duplicates: 20, Reordered: 30}); got != (Counts{Lost: 11, Duplicates: 22, Reordered: 33}) {
		t.Fatalf("got %+v", got)
	}
}
