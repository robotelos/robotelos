// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetevents_test

import (
	"errors"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/fleetevents"
)

func TestAPageHoldsTheRequestedNumberOfEventsAndNoMoreThanTwoHundred(t *testing.T) {
	for name, tc := range map[string]struct{ in, want int }{"unset": {0, 50}, "one": {1, 1}, "in range": {120, 120}, "beyond": {5000, 200}} {
		if got, err := fleetevents.PageSize(tc.in, 0); err != nil || got != tc.want {
			t.Errorf("%s: PageSize = %d, %v, want %d", name, got, err, tc.want)
		}
	}
	if _, err := fleetevents.PageSize(-1, 0); !errors.Is(err, core.ErrInvalid) {
		t.Errorf("a negative page size: err = %v", err)
	}
	if _, err := fleetevents.PageSize(0, -1); !errors.Is(err, core.ErrInvalid) {
		t.Errorf("a negative cursor: err = %v", err)
	}
}

func TestThePageIsTrimmedAndTheCursorIsTheLastEventKept(t *testing.T) {
	events := func(ids ...int64) []fleetevents.Event {
		var out []fleetevents.Event
		for _, id := range ids {
			out = append(out, fleetevents.Event{ID: id})
		}
		return out
	}
	if got, next := fleetevents.Trim(events(9, 8, 7, 6), 3); len(got) != 3 || next != 7 {
		t.Fatalf("a full page with more behind it: %d, cursor %d, want 3 and 7", len(got), next)
	}
	if got, next := fleetevents.Trim(events(9, 8, 7), 3); len(got) != 3 || next != 0 {
		t.Fatalf("exactly a page: %d, cursor %d", len(got), next)
	}
	if got, next := fleetevents.Trim(nil, 3); len(got) != 0 || next != 0 {
		t.Fatalf("no events: %d, cursor %d", len(got), next)
	}
}
