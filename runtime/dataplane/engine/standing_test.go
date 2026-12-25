// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/goals"
)

// dueSlots is a pure function of its arguments: which slots have fallen due at a time that is passed in.
func TestDueSlots(t *testing.T) {
	base := time.Date(2030, 1, 1, 9, 0, 0, 0, time.UTC)
	every := time.Minute
	until := base.Add(time.Hour)
	for _, c := range []struct {
		name string
		now  time.Time
		max  int
		want []int64
	}{
		{"nothing is due before the first slot", base.Add(-time.Second), 64, nil},
		{"the first slot on its time", base, 64, []int64{5}},
		{"three slots after an absence", base.Add(2*time.Minute + 5*time.Second), 64, []int64{5, 6, 7}},
		{"at most max in a pass", base.Add(10 * time.Minute), 2, []int64{5, 6}},
		{"none after the end", base.Add(3 * time.Hour), 1000, nil}, // set below: the slots up to until are 61
	} {
		t.Run(c.name, func(t *testing.T) {
			got := dueSlots(base, 5, every, c.now, until, c.max)
			if c.name == "none after the end" {
				if len(got) != 61 || got[len(got)-1].Due.After(until) {
					t.Fatalf("%d slots, last %v: want 61 and none after the end", len(got), got[len(got)-1].Due)
				}
				return
			}
			if len(got) != len(c.want) {
				t.Fatalf("got %d slots, want %d", len(got), len(c.want))
			}
			for i, s := range got {
				if s.N != c.want[i] || !s.Due.Equal(base.Add(time.Duration(i)*every)) {
					t.Errorf("slot %d: %+v", i, s)
				}
			}
		})
	}
}

func TestNoticeFor(t *testing.T) {
	for decision, want := range map[goals.SlotDecision]string{
		goals.SlotSpawned: "", goals.SlotSkippedCatchUp: "", goals.SlotSkippedOverlap: "STANDING_OVERLAP", goals.SlotSkippedFull: "STANDING_FULL", goals.SlotSkippedBudget: "STANDING_BUDGET",
	} {
		if got := noticeFor(decision); got != want {
			t.Errorf("%s: %q, want %q", decision, got, want)
		}
	}
}

// dueSlotsLatest always ends at the true latest due slot, however long the absence was, and lists at most max slots.
func TestDueSlotsLatest(t *testing.T) {
	base := time.Date(2030, 1, 1, 9, 0, 0, 0, time.UTC)
	every := time.Second
	until := base.Add(24 * time.Hour)
	got := dueSlotsLatest(base, 10, every, base.Add(199*time.Second), until, 64) // 200 slots due: 10 .. 209
	if len(got) != 64 || got[len(got)-1].N != 209 || !got[len(got)-1].Due.Equal(base.Add(199*time.Second)) || got[0].N != 146 {
		t.Fatalf("slots %d..%d (%d), want 146..209 (64)", got[0].N, got[len(got)-1].N, len(got))
	}
	if got := dueSlotsLatest(base, 10, every, base.Add(2*time.Second), until, 64); len(got) != 3 || got[2].N != 12 {
		t.Fatalf("a short absence lists every slot: %v", got)
	}
	if got := dueSlotsLatest(base, 10, every, base.Add(-time.Second), until, 64); got != nil {
		t.Fatalf("nothing is due before the first slot: %v", got)
	}
	if got := dueSlotsLatest(base, 10, every, base.Add(time.Hour), base.Add(5*time.Second), 64); got[len(got)-1].N != 15 {
		t.Fatalf("the end caps the latest slot: %v", got)
	}
	if got := dueSlotsLatest(base, 10, every, base.Add(9*time.Second), until, 1); len(got) != 1 || got[0].N != 19 {
		t.Fatalf("a bound of one lists the latest slot alone: %v", got)
	}
	if got := dueSlotsLatest(base, 10, every, base.Add(9*time.Second), until, 0); got != nil {
		t.Fatalf("a bound below one lists nothing: %v", got)
	}
}
