// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
)

// visits wants exactly these outcomes of the visits so far.
func (w *world) visits(want ...VisitOutcome) {
	w.t.Helper()
	if _, got, _ := w.metrics.heard(); !slices.Equal(got, want) {
		w.t.Fatalf("after %v the visits ended %q, want %q; the log: %s", time.Since(w.started), got, want, w.logs)
	}
}

// Each row of the table that decides how a visit is counted: one outcome for each visit, or none.
func TestEachVisitHasOneOutcomeOrNone(t *testing.T) {
	for name, c := range map[string]struct {
		prepare func(w *world)
		stopAt  time.Duration // the context of Run ends then; zero: at the end
		at      time.Duration
		want    []VisitOutcome
	}{
		"the call is given back": {prepare: func(w *world) { w.leave(testKey, 0) }, at: 3 * time.Second, want: []VisitOutcome{VisitCleaned}},
		"the call is given back after the context ended": {
			prepare: func(w *world) { w.leave(testKey, 0); w.store.setBefore(late("release", 3*time.Second)) },
			stopAt:  time.Second, at: time.Second, want: []VisitOutcome{VisitCleaned},
		},
		"the media server does not answer": {
			prepare: func(w *world) { w.leave(testKey, 0); w.provider.plan = nothingArrives },
			at:      21 * time.Second, want: []VisitOutcome{VisitFailed},
		},
		"the database does not take the call back": {
			prepare: func(w *world) { w.leave(testKey, 0); w.store.setBefore(fails("release", "postpone")) },
			at:      3 * time.Second, want: []VisitOutcome{VisitFailed},
		},
		"the lease ended before the try began": {
			prepare: func(w *world) {
				w.leave(testKey, 0)
				w.store.setBefore(late("start check", 5*time.Second)) // the lease less its margin
				time.AfterFunc(4*time.Second, func() { w.store.setBefore(nil) })
			},
			at: 8 * time.Second, want: []VisitOutcome{VisitFailed, VisitCleaned},
		},
		"the claim fails": {
			prepare: func(w *world) {
				w.leave(testKey, 0)
				w.store.beforeCall = func(_ context.Context, _ participationstore.Key, op string) error {
					if op == "claim" {
						return errDatabase
					}
					return nil
				}
			},
			at: 500 * time.Millisecond, want: []VisitOutcome{VisitNotClaimed},
		},
		"another process was faster": {
			prepare: func(w *world) {
				w.leave(testKey, 0)
				w.store.setBefore(func(_ context.Context, op string) error {
					if op == "claim" {
						w.store.edit(func() { w.store.owner, w.store.leaseUntil = "another", time.Now().Add(time.Hour) })
					}
					return nil
				})
			},
			at: 10 * time.Second, want: []VisitOutcome{VisitTakenOver},
		},
		"another process takes the call during the try": {
			prepare: func(w *world) {
				w.leave(testKey, 0)
				w.provider.plan = nothingArrives
				time.AfterFunc(time.Second, func() {
					w.store.edit(func() { w.store.owner, w.store.epoch, w.store.leaseUntil = "another", 7, time.Now().Add(time.Hour) })
				})
			},
			at: 5 * time.Second, want: []VisitOutcome{VisitTakenOver},
		},
		"the context ends before the claim": {
			prepare: func(w *world) { w.leave(testKey, 0); w.store.setBefore(hangs("claim")) },
			stopAt:  time.Second, at: time.Second,
		},
		"the context ends while the try is counted": {
			prepare: func(w *world) { w.leave(testKey, 0); w.store.setBefore(hangs("start check")) },
			stopAt:  time.Second, at: time.Second,
		},
		"the context ends during the try": {
			prepare: func(w *world) { w.leave(testKey, 0); w.provider.plan = nothingArrives },
			stopAt:  3 * time.Second, at: 3 * time.Second,
		},
	} {
		t.Run(name, func(t *testing.T) {
			virtual(t, func(w *world) {
				c.prepare(w)
				stop := w.sweep(w.t.Context())
				w.at(c.at)
				if c.stopAt != 0 {
					stop()
					time.Sleep(time.Minute)
					synctest.Wait()
				}
				w.visits(c.want...)
				if c.stopAt == 0 {
					stop()
				}
			})
		})
	}
}

// The end of the context during the pause that follows a failed try does not hide that the try failed.
func TestAFailedTryIsCountedAlsoWhenTheContextEndsWhileThePauseIsStored(t *testing.T) {
	virtual(t, func(w *world) {
		w.leave(testKey, 0)
		w.provider.plan = nothingArrives
		w.store.setBefore(hangs("postpone"))
		stop := w.sweep(w.t.Context())
		w.at(22 * time.Second) // the try ended at second 21, and the pause is being stored
		stop()
		w.visits(VisitFailed)
	})
}

// Every look counts, each one that fails too, and not only the first of a row of failures.
func TestEveryLookOfTheSweepIsCountedWithItsResult(t *testing.T) {
	virtual(t, func(w *world) {
		var failing atomic.Bool
		var made atomic.Int32 // the looks that reached the database
		failing.Store(true)
		w.store.setBefore(func(_ context.Context, op string) error {
			if op != "find" {
				return nil
			}
			made.Add(1)
			if failing.Load() {
				return errDatabase
			}
			return nil
		})
		stop := w.sweep(w.t.Context())
		w.at(5 * time.Second)
		failed := w.metrics.count(false)
		if failed < 3 || failed != int(made.Load()) || w.metrics.count(true) != 0 {
			w.t.Fatalf("%d failed looks counted, %d looks made", failed, made.Load())
		}
		failing.Store(false)
		w.at(10 * time.Second)
		if good := w.metrics.count(true); good < 3 || good+failed != int(made.Load()) || w.metrics.count(false) != failed {
			w.t.Fatalf("%d good and %d failed looks counted, %d looks made", good, w.metrics.count(false), made.Load())
		}
		stop()
	})
}

// A look that the end of the context cut short is no failure of the database, and nothing is counted after the end.
func TestTheSweepCountsNoLookAfterTheEndOfTheContext(t *testing.T) {
	for name, hook := range map[string]hook{"a look that hangs": hangs("find"), "looks that are good": nil} {
		t.Run(name, func(t *testing.T) {
			virtual(t, func(w *world) {
				w.store.setBefore(hook)
				stop := w.sweep(w.t.Context())
				w.at(3 * time.Second)
				stop()
				before, _, _ := w.metrics.heard()
				time.Sleep(time.Minute)
				synctest.Wait()
				after, _, _ := w.metrics.heard()
				if len(after) != len(before) {
					w.t.Errorf("%d looks were counted after the end", len(after)-len(before))
				}
				if hook != nil && len(before) != 0 {
					w.t.Errorf("a look that the end cut short was counted: %v", before)
				}
			})
		})
	}
}
