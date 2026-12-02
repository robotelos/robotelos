// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package audit

import "testing"

func TestAPageHoldsTheRequestedNumberOfEntriesAndNoMoreThanTwoHundred(t *testing.T) {
	for name, tc := range map[string]struct{ in, want int }{
		"unset":       {0, 50},
		"one":         {1, 1},
		"in range":    {120, 120},
		"the maximum": {200, 200},
		"beyond":      {5000, 200},
	} {
		if got, err := pageSize(Filter{Limit: tc.in}); err != nil || got != tc.want {
			t.Errorf("%s: pageSize = %d, %v, want %d", name, got, err, tc.want)
		}
	}
}

func TestThePageIsTrimmedToItsSizeAndTheCursorIsTheLastEntryKept(t *testing.T) {
	entries := func(ids ...int64) []Event {
		var out []Event
		for _, id := range ids {
			out = append(out, Event{ID: id})
		}
		return out
	}
	// The query reads one entry more than the page: its presence says there is another page.
	got, next := trimPage(entries(9, 8, 7, 6), 3)
	if len(got) != 3 || next != 7 {
		t.Fatalf("a full page with more behind it: %d entries, cursor %d, want 3 and 7", len(got), next)
	}
	got, next = trimPage(entries(9, 8, 7), 3)
	if len(got) != 3 || next != 0 {
		t.Fatalf("exactly a page: %d entries, cursor %d, want 3 and 0", len(got), next)
	}
	if got, next = trimPage(nil, 3); len(got) != 0 || next != 0 {
		t.Fatalf("no entries: %d, cursor %d", len(got), next)
	}
}
