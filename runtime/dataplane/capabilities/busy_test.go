// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities_test

import (
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
)

func TestBusyOfTheDayDropsMergesAndCaps(t *testing.T) {
	day := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	from, to := day, day.AddDate(0, 0, 1)
	at := func(h int) time.Time { return day.Add(time.Duration(h) * time.Hour) }
	span := func(a, b int) capabilities.BusySpan { return capabilities.BusySpan{Start: at(a), End: at(b)} }

	got := capabilities.BusyOfTheDay([]capabilities.BusySpan{
		span(14, 15), span(9, 10), span(10, 11), span(9, 12), // out of order, touching and overlapping
		{Start: at(-5), End: at(-1)}, // the day before
		{Start: at(24), End: at(26)}, // the day after
		{Start: at(-2), End: at(1)},  // reaches into the day
	}, from, to)
	want := []capabilities.BusySpan{{Start: at(-2), End: at(1)}, span(9, 12), span(14, 15)}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if !got[i].Start.Equal(want[i].Start) || !got[i].End.Equal(want[i].End) {
			t.Fatalf("got %v, want %v", got, want)
		}
	}

	var many []capabilities.BusySpan
	for i := range capabilities.MaxBusy + 5 {
		s := day.Add(time.Duration(i) * 20 * time.Minute)
		many = append(many, capabilities.BusySpan{Start: s, End: s.Add(10 * time.Minute)})
	}
	if n := len(capabilities.BusyOfTheDay(many, from, to)); n != capabilities.MaxBusy {
		t.Fatalf("%d spans, want the cap %d", n, capabilities.MaxBusy)
	}
	if got := capabilities.BusyOfTheDay(nil, from, to); len(got) != 0 {
		t.Fatalf("got %v from nothing", got)
	}
}
