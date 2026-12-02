// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

// With a server that answers at once, every tick starts exactly at its intended time: no
// drift, however many ticks run.
func TestPaceStartsEveryTickAtItsIntendedTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var starts []time.Time
		st, err := Pace(context.Background(), 50, 100*time.Millisecond, func(_ context.Context, k Tick) error {
			if !k.Intended.Equal(start.Add(time.Duration(k.Index) * 100 * time.Millisecond)) {
				t.Errorf("tick %d intended %v", k.Index, k.Intended.Sub(start))
			}
			starts = append(starts, time.Now())
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if st.Ticks != 50 || st.MaxLag != 0 {
			t.Fatalf("ticks %d, max lag %v: want 50 and 0", st.Ticks, st.MaxLag)
		}
		for i, s := range starts {
			if want := start.Add(time.Duration(i) * 100 * time.Millisecond); !s.Equal(want) {
				t.Fatalf("tick %d started at %v, want %v", i, s.Sub(start), want.Sub(start))
			}
		}
	})
}

// Coordinated omission: when the server stalls for a second, the ticks behind it are not
// dropped or spread out; they run late, and the lag says by how much. A latency taken from
// the intended time then includes the stall, as the user's wait did.
func TestPaceReportsTheLagAStallCauses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		lag := map[int]time.Duration{}
		st, err := Pace(context.Background(), 20, 100*time.Millisecond, func(_ context.Context, k Tick) error {
			lag[k.Index] = time.Since(k.Intended)
			if k.Index == 2 {
				time.Sleep(time.Second) // the server stalls
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if st.Ticks != 20 {
			t.Fatalf("ticks = %d: a stall must not drop ticks", st.Ticks)
		}
		// tick 2 ends at 1.2 s; tick 3 was due at 0.3 s and starts at 1.2 s, 0.9 s late
		if lag[3] != 900*time.Millisecond || st.MaxLag != 900*time.Millisecond {
			t.Fatalf("tick 3 lag %v, max lag %v, want 900ms", lag[3], st.MaxLag)
		}
		// the ticks due during the stall run at once, then the schedule is caught up and the pace resumes
		if lag[9] != 300*time.Millisecond || lag[12] != 0 || lag[19] != 0 {
			t.Fatalf("lags of ticks 9, 12, 19: %v %v %v, want 300ms 0 0", lag[9], lag[12], lag[19])
		}
		if got := time.Since(start); got != 1900*time.Millisecond {
			t.Fatalf("the run took %v, want 1.9 s: the last tick is due at 1.9 s", got)
		}
	})
}

// The first error ends the run and is returned; ticks already run are counted.
func TestPaceStopsOnTheFirstError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		boom := context.DeadlineExceeded
		st, err := Pace(context.Background(), 10, 10*time.Millisecond, func(_ context.Context, k Tick) error {
			if k.Index == 3 {
				return boom
			}
			return nil
		})
		if !errors.Is(err, boom) || st.Ticks != 4 {
			t.Fatalf("err %v ticks %d, want the error after 4 ticks", err, st.Ticks)
		}
	})
}

// Cancelling the context ends the wait between ticks at once.
func TestPaceStopsWhenItsContextEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(250*time.Millisecond, cancel)
		st, err := Pace(ctx, 1000, 100*time.Millisecond, func(context.Context, Tick) error { return nil })
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if st.Ticks != 3 { // at 0, 100 and 200 ms
			t.Fatalf("ticks = %d, want 3", st.Ticks)
		}
	})
}

// A context that ends while a tick is already late stops the run at that tick, without
// sending it.
func TestPaceStopsWhenItsContextEndsDuringALateTick(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		st, err := Pace(ctx, 10, 10*time.Millisecond, func(_ context.Context, k Tick) error {
			if k.Index == 1 {
				time.Sleep(time.Second) // tick 2 is now late
				cancel()
			}
			return nil
		})
		if !errors.Is(err, context.Canceled) || st.Ticks != 2 {
			t.Fatalf("err %v ticks %d, want canceled after 2 ticks", err, st.Ticks)
		}
	})
}
