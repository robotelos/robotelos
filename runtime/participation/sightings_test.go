// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

// lookCase is one good look in a table test, or a failed one. Its list starts at second at, and the database answers 100 ms later.
type lookCase struct {
	at            float64
	failed        bool
	listed, inUse []string
	remove, gone  []string
	fresh         []string
	settled       bool
}

func TestSightings(t *testing.T) {
	const settle = 5 * time.Second
	for name, looks := range map[string][]lookCase{
		"two looks settle apart remove": {
			{at: 0, listed: []string{"a"}, fresh: []string{"a"}},
			{at: 5.1, listed: []string{"a"}, remove: []string{"a"}, settled: true},
			{at: 10, listed: nil, gone: []string{"a"}, settled: true},
		},
		"a second look too early removes nothing": {
			{at: 0, listed: []string{"a"}, fresh: []string{"a"}},
			{at: 5, listed: []string{"a"}}, // 4.9 s after the answer of the first
			{at: 5.2, listed: []string{"a"}, remove: []string{"a"}, settled: true},
		},
		"in use is forgotten": {
			{at: 0, listed: []string{"a"}, fresh: []string{"a"}},
			{at: 6, listed: []string{"a"}, inUse: []string{"a"}, settled: true},
			{at: 12, listed: []string{"a"}, fresh: []string{"a"}, settled: true},
		},
		"not listed is forgotten without a removal": {
			{at: 0, listed: []string{"a"}, fresh: []string{"a"}},
			{at: 6, settled: true},
			{at: 12, listed: []string{"a"}, fresh: []string{"a"}, settled: true},
		},
		"a failed look forgets": {
			{at: 0, listed: []string{"a"}, fresh: []string{"a"}},
			{at: 6, failed: true},
			{at: 12, listed: []string{"a"}, fresh: []string{"a"}},
			{at: 18, listed: []string{"a"}, remove: []string{"a"}, settled: true},
		},
		"a removal that failed is tried again": {
			{at: 0, listed: []string{"a"}, fresh: []string{"a"}},
			{at: 6, listed: []string{"a"}, remove: []string{"a"}, settled: true},
			{at: 12, listed: []string{"a"}, remove: []string{"a"}, settled: true},
			{at: 18, gone: []string{"a"}, settled: true},
		},
		"good, failed, good does not settle": {
			{at: 0},
			{at: 6, failed: true},
			{at: 12},
		},
		"good, failed, good, good settles": {
			{at: 0},
			{at: 6, failed: true},
			{at: 12},
			{at: 18, settled: true},
		},
		"a leftover first seen in the second look does not hold it open": {
			{at: 0},
			{at: 6, listed: []string{"b"}, fresh: []string{"b"}, settled: true},
		},
		"several": {
			{at: 0, listed: []string{"b", "a", "live"}, inUse: []string{"live"}, fresh: []string{"a", "b"}},
			{at: 6, listed: []string{"a", "c", "live"}, inUse: []string{"live"}, fresh: []string{"c"}, remove: []string{"a"}, settled: true},
		},
	} {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			s := newSightings(settle)
			for i, l := range looks {
				listedAt := start.Add(time.Duration(l.at * float64(time.Second)))
				if l.failed {
					s.failed()
					continue
				}
				inUse := map[string]struct{}{}
				for _, n := range l.inUse {
					inUse[n] = struct{}{}
				}
				v := s.seen(listedAt, listedAt.Add(100*time.Millisecond), l.listed, inUse)
				want := outcome{fresh: l.fresh, remove: l.remove, gone: l.gone, settled: l.settled}
				if !same(v.fresh, want.fresh) || !same(v.remove, want.remove) || !same(v.gone, want.gone) || v.settled != want.settled {
					t.Fatalf("look %d: %s, want %s", i, show(v), show(want))
				}
			}
		})
	}
}

func same(a, b []string) bool { return len(a) == 0 && len(b) == 0 || slices.Equal(a, b) }

func show(v outcome) string {
	return fmt.Sprintf("fresh %q, remove %q, gone %q, settled %t", v.fresh, v.remove, v.gone, v.settled)
}
