// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

// Every look counts with its result, whichever of the two questions fails, and each one of a row of failures counts.
func TestEveryLookOfTheSearchIsCountedWithItsResult(t *testing.T) {
	for name, c := range map[string]struct {
		fault func(w *world)
		ok    bool
	}{
		"the media server does not list": {func(w *world) {
			w.provider.plan = func(_ context.Context, op, _ string) fate { return fate{lost: op == "list"} }
		}, false},
		"the database does not answer": {func(w *world) { w.store.setBefore(fails("in use")) }, false},
		"nothing fails":                {func(*world) {}, true},
	} {
		t.Run(name, func(t *testing.T) {
			virtual(t, func(w *world) {
				w.withLeftover()
				c.fault(w)
				_, stop := w.search(w.t.Context())
				w.at(40 * time.Second) // between two looks, and no look is cut short
				stop()
				made := len(w.provider.asked("list"))
				if made < 3 || w.metrics.count(c.ok) != made || w.metrics.count(!c.ok) != 0 {
					w.t.Errorf("%d looks made, %d counted with the result %t and %d with the other", made, w.metrics.count(c.ok), c.ok,
						w.metrics.count(!c.ok))
				}
			})
		})
	}
}

// Each request to the media server counts, with the result that it had.
func TestEveryRemovalOfTheSearchIsCountedWithItsResult(t *testing.T) {
	virtual(t, func(w *world) {
		w.withLeftover()
		failures := 0
		w.provider.onRemove = func(context.Context) error {
			if failures < 2 {
				failures++
				return errors.New("the media server refuses")
			}
			return nil
		}
		_, stop := w.search(w.t.Context())
		w.at(50 * time.Second)
		stop()
		if _, _, removed := w.metrics.heard(); !slices.Equal(removed, []bool{false, false, true}) {
			w.t.Errorf("removals counted %v, want two that failed and one that worked", removed)
		}
	})
}

// A removal that takes longer than its limit has failed, although the search goes on.
func TestARemovalThatTimesOutIsCountedAsFailed(t *testing.T) {
	virtual(t, func(w *world) {
		w.withLeftover()
		w.provider.plan = func(_ context.Context, op, _ string) fate { return fate{lost: op == "remove"} }
		_, stop := w.search(w.t.Context())
		w.at(20 * time.Second)
		stop()
		if _, _, removed := w.metrics.heard(); len(removed) == 0 || slices.Contains(removed, true) {
			w.t.Errorf("removals counted %v, want only failed ones", removed)
		}
	})
}

// What the end of the context cuts short says nothing about the media server or the database, and nothing is counted after the end.
func TestTheSearchCountsNothingAfterTheEndOfTheContext(t *testing.T) {
	lost := func(op string) func(w *world) {
		return func(w *world) {
			w.provider.plan = func(_ context.Context, asked, _ string) fate { return fate{lost: asked == op} }
		}
	}
	for name, c := range map[string]struct {
		fault func(w *world)
		at    time.Duration // in the first look, or in the removal of the second
	}{
		"a list that hangs":     {lost("list"), 2 * time.Second},
		"a question that hangs": {func(w *world) { w.store.setBefore(hangs("in use")) }, 2 * time.Second},
		"a removal that hangs":  {lost("remove"), 12 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			virtual(t, func(w *world) {
				w.withLeftover()
				c.fault(w)
				_, stop := w.search(w.t.Context())
				w.at(c.at)
				stop()
				looks, _, removed := w.metrics.heard()
				time.Sleep(time.Minute)
				synctest.Wait()
				after, _, gone := w.metrics.heard()
				if len(after) != len(looks) || len(gone) != len(removed) {
					w.t.Errorf("counted after the end: looks %d to %d, removals %d to %d", len(looks), len(after), len(removed), len(gone))
				}
				if len(removed) != 0 || slices.Contains(looks, false) {
					w.t.Errorf("what the end cut short was counted: looks %v, removals %v", looks, removed)
				}
			})
		})
	}
}
