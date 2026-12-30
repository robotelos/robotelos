// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities

import (
	"sort"
	"time"
)

// BusySpan is one time a person is busy. The caller has checked that End is after Start.
type BusySpan struct{ Start, End time.Time }

// BusyOfTheDay is what calendar.busy gives of the spans a source named for the day from until to: those that touch the day, in the
// order they start, with those that overlap or touch joined, and at most MaxBusy of them. How many things fill a busy time is not told.
// It changes no element of spans' backing array that the caller still needs: it works on a copy.
func BusyOfTheDay(spans []BusySpan, from, to time.Time) []BusySpan {
	var inDay []BusySpan
	for _, s := range spans {
		if s.Start.Before(to) && s.End.After(from) {
			inDay = append(inDay, s)
		}
	}
	sort.SliceStable(inDay, func(i, j int) bool { return inDay[i].Start.Before(inDay[j].Start) })
	merged := inDay[:0]
	for _, s := range inDay {
		if n := len(merged); n > 0 && !s.Start.After(merged[n-1].End) {
			if s.End.After(merged[n-1].End) {
				merged[n-1].End = s.End
			}
			continue
		}
		merged = append(merged, s)
	}
	return merged[:min(len(merged), MaxBusy)]
}
