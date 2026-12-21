// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"fmt"
	"testing"
	"time"
)

// R1: the spread is stable for one run and cycle, stays inside half the period and the jitter, and thins out a crowd that began together.
func TestSpreadIsStableBoundedAndThinsACrowd(t *testing.T) {
	every, jitter := 60*time.Second, 20*time.Second
	if first, again := spread("run_a", 2, every, jitter), spread("run_a", 2, every, jitter); first != again {
		t.Fatal("the spread of one run and cycle differs between two evaluations")
	}
	if spread("run_a", 2, every, 0) != 0 {
		t.Fatal("no jitter must put nothing off")
	}
	buckets := map[time.Duration]int{}
	for i := range 1000 {
		d := spread(fmt.Sprintf("run_%d", i), 2, every, jitter)
		if d < 0 || d >= jitter {
			t.Fatalf("spread %v is outside [0, %v)", d, jitter)
		}
		buckets[d.Truncate(time.Second)]++
	}
	// 1000 runs over 20 one-second buckets: about 50 each. A herd would put them all in one.
	for b, n := range buckets {
		if n > 100 {
			t.Errorf("%d of 1000 runs read in the second %v: the crowd is not thinned", n, b)
		}
	}
	if len(buckets) != 20 {
		t.Errorf("the crowd uses %d of 20 seconds", len(buckets))
	}
	// Half the period bounds it when the jitter is larger.
	for i := range 200 {
		if d := spread(fmt.Sprintf("run_%d", i), 3, 4*time.Second, time.Minute); d >= 2*time.Second {
			t.Fatalf("spread %v is not below half the period", d)
		}
	}
}

// R1: the first reading of the work of a standing slot is spread too, because every slot of every person due at 9:00 would read at once;
// the first reading of any other watch is made at once.
func TestTheFirstReadingOfASlotIsSpread(t *testing.T) {
	created := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	w := &taskplannerWatch{EverySeconds: 60, Until: created.Add(time.Hour).Format(time.RFC3339), Field: "price", Op: "lt", Value: []byte("800")}
	st := &runState{ID: "run_slot", CreatedAt: created, Now: created, Jitter: 20 * time.Second, Ops: map[string]op{}}
	if ob := observe(st, "cap:watch", w, "c/x/watch"); ob.Set || ob.Cycle != 1 {
		t.Fatalf("a watch that is no slot's work: %+v, want its first reading at once", ob)
	}
	st.Request.Slot = &SlotRef{Standing: "std_1", Slot: 1}
	want := created.Add(spread("run_slot", 1, time.Minute, 20*time.Second))
	if want.Equal(created) {
		t.Skip("the spread of this run is zero; pick another id")
	}
	ob := observe(st, "cap:watch", w, "c/x/watch")
	if !ob.Waiting || !ob.Due.Equal(want) {
		t.Fatalf("the work of a slot: %+v, want it to wait until %v", ob, want)
	}
	st.Now = want
	if ob := observe(st, "cap:watch", w, "c/x/watch"); ob.Set || ob.Cycle != 1 {
		t.Fatalf("at its spread time: %+v, want the first reading", ob)
	}
}
