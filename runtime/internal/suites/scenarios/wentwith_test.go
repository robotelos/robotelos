//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// After a cancelled table is given up, the person is asked whether to cancel what went with it (ADR 0059 decision 14, plan 3.77,
// robotelos/robotelos#1123). Code finds it and no model is asked; without a yes it stays.

// withTaxiCancel lets the taxi service of eveningOut cancel a ride.
func withTaxiCancel(cancel *ender) func(*world) {
	return func(w *world) {
		def := capabilities.TaxiCancelDef()
		w.catalog.(Catalog)[def.ID], w.providers[def.ID] = def, cancel
	}
}

func taxiCancel() *ender {
	return &ender{source: "taxi.example", result: taxiCancelled}
}

// onceEnder is a taxi service that cancels once for each idempotency key and remembers what it did.
type onceEnder struct {
	mu   sync.Mutex
	done map[string]bool
}

const taxiCancelled = `{"status":"cancelled","reservation_id":"T-1"}`

func (o *onceEnder) Source() string { return "taxi.example" }

func (o *onceEnder) Invoke(_ context.Context, c engine.Call) (json.RawMessage, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.done == nil {
		o.done = map[string]bool{}
	}
	o.done[c.IdempotencyKey] = true
	return json.RawMessage(taxiCancelled), nil
}

func (o *onceEnder) Lookup(_ context.Context, c engine.Call) (json.RawMessage, bool, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.done[c.IdempotencyKey] {
		return nil, false, nil
	}
	return json.RawMessage(taxiCancelled), true, nil
}

func (o *onceEnder) effects() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.done)
}

// tableGone reports the table as cancelled and answers the question for a new one.
func (w *world) tableGone(answer string) {
	w.t.Helper()
	if got := w.observe(cancelled("booking/R-1", 1)); got.Followed != 1 {
		w.t.Fatalf("the report: %+v, want one successor", got)
	}
	w.asksAgain(1)
	w.decideOpen(answer, "evt_table")
	w.successorsEnd(1)
}

// offers are the runs that ask whether to cancel what went with something.
func (w *world) offers() int {
	w.t.Helper()
	return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE (request::jsonb)->'cancel'->>'gone' IS NOT NULL`)
}

// asksToCancel waits for the question whether to cancel what went with the table, and checks what the narrator is given.
func (w *world) asksToCancel(starts string, questions int) {
	w.t.Helper()
	w.eventually("the question about what went with it", func() bool {
		asked := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`) > 0 // the first question may not exist yet
		return asked && w.offers() == 1 && w.approvalStatus() == "OPEN/" && w.questionsTold() == questions
	})
	var last map[string]any
	for _, r := range w.narr.Requests() {
		for _, f := range r.Facts {
			if f.Kind == narrator.KindApprovalRequested {
				last = f.Data
			}
		}
	}
	gone, _ := last["no_longer_takes_place"].(map[string]any)
	about, _ := last["details"].(map[string]any)
	if gone["type"] != capabilities.ThingReservation || gone["starts"] != "2030-06-15T19:00" || about["type"] != capabilities.ThingRide || about["starts"] != starts || last["booking"] != true {
		w.t.Errorf("the narrator is told %v, want the ride at %s and that it went with the table", last, starts)
	}
	if _, reported := last["reported_undone"]; reported {
		w.t.Error("the question says that the ride was reported as cancelled")
	}
}

func (w *world) offersEnd() {
	w.t.Helper()
	w.eventually("the question to be settled", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE (request::jsonb)->'cancel'->>'gone' IS NOT NULL AND status = 'RUNNING'`) == 0
	})
}

// The person does not want another table. They are asked once about the taxi of the same request; nothing in the plan relates the two, and
// no model is asked. The reminder is not asked about: nothing here can cancel one.
func TestWW1_WhatWentWithAGivenUpTableIsAskedAbout(t *testing.T) {
	for _, c := range []struct {
		answer string
		sent   []string
	}{{"APPROVE", []string{`{"reservation_id":"T-1"}`}}, {"REJECT", nil}, {"", nil}} {
		t.Run("answer "+c.answer, func(t *testing.T) {
			cancel := taxiCancel()
			w := eveningOut(t, withTaxiCancel(cancel))
			calls := w.model.Calls()
			w.tableGone("REJECT")
			w.asksToCancel("2030-06-15T18:30", 2)
			cancel.wantSent(t)
			if c.answer != "" {
				w.decideOpen(c.answer, "evt_taxi")
			} else {
				w.exec(`UPDATE robotelos_engine_waits SET expires_at = now() WHERE kind = 'APPROVAL' AND status = 'OPEN'`)
				w.exec(`UPDATE robotelos_engine_runs SET wake_at = now() WHERE status = 'RUNNING'`)
			}
			w.offersEnd()
			cancel.wantSent(t, c.sent...)
			w.want(1, 1)
			if got := w.offers(); got != 1 || w.model.Calls() != calls || len(w.model.ReferRequests()) != 0 {
				t.Errorf("%d questions about the taxi, %d planner calls and %d picks, want one and no model", got, w.model.Calls()-calls, len(w.model.ReferRequests()))
			}
			if c.answer == "APPROVE" {
				// Its own cancellation is no news: the report of the taxi service that follows starts nothing.
				if got := w.observe(cancelled("taxi/T-1", 1)); got.Followed != 0 {
					t.Errorf("the report of the cancelled taxi: %+v, want nothing to follow", got)
				}
			}
		})
	}
}

// Engines die after the table was given up, before the question, and after the taxi service cancelled: one question, one ride cancelled.
func TestWW2_CrashesAskOnceAndCancelOnce(t *testing.T) {
	var on, asking, cancelling atomic.Bool
	hooks := engine.Hooks{
		AfterIntent: func(key string) error {
			if on.Load() && strings.Contains(key, "cancel") && asking.CompareAndSwap(false, true) {
				return engine.ErrCrash
			}
			return nil
		},
		AfterDispatch: func(key string) error {
			if on.Load() && strings.HasPrefix(key, "c/") && strings.Contains(key, "cancel") && cancelling.CompareAndSwap(false, true) {
				return engine.ErrCrash
			}
			return nil
		},
	}
	stub := &onceEnder{}
	w := eveningOut(t, func(w *world) {
		def := capabilities.TaxiCancelDef()
		w.catalog.(Catalog)[def.ID], w.providers[def.ID] = def, stub
	}, hooks)
	on.Store(true)
	for _, name := range []string{"engine-2", "engine-3"} {
		w.start(w.engine(name, hooks))
	}
	w.tableGone("REJECT")
	w.asksToCancel("2030-06-15T18:30", 2)
	w.decideOpen("APPROVE", "evt_taxi")
	w.offersEnd()
	if !asking.Load() || !cancelling.Load() {
		t.Fatalf("the engines did not die: before the question %t, after the cancel %t", asking.Load(), cancelling.Load())
	}
	if got := stub.effects(); got != 1 || w.offers() != 1 {
		t.Errorf("%d rides cancelled and %d questions, want one each", got, w.offers())
	}
}

// Nobody asks about the taxi while the evening may still take place, or when nobody can say that it went with this table.
func TestWW3_WhatMayStillBeWantedIsNotAskedAbout(t *testing.T) {
	for _, c := range []struct {
		name, answer string
		cancels      bool
		before       func(eveningMade)
	}{
		{"the new table is taken", "APPROVE", true, nil},
		{"nothing can cancel a taxi", "REJECT", false, nil},
		{"the taxi is cancelled already", "REJECT", true, func(w eveningMade) {
			w.exec(`UPDATE robotelos_goal_effects SET undone_at = now(), successor_run_id = 'run_x' WHERE key = 'taxi/T-1'`)
		}},
		{"the taxi is over", "REJECT", true, func(w eveningMade) {
			w.exec(`UPDATE robotelos_things SET starts_at = now() - interval '1 hour', ends_at = NULL WHERE type = 'ride'`)
		}},
		{"the taxi is for another table", "REJECT", true, func(w eveningMade) {
			w.exec(`INSERT INTO robotelos_things (thing_id, account_id, owner_id, agent_id, type, source, external_id, starts_at, run_id, op_key)
				SELECT 'thing_' || repeat('a', 32), account_id, owner_id, agent_id, type, source, 'R-9', starts_at, 'run_other', op_key FROM robotelos_things WHERE type = 'reservation'`)
			w.exec(`INSERT INTO robotelos_thing_links (account_id, owner_id, from_thing_id, relation, to_thing_id, basis, run_id, op_key)
				SELECT account_id, owner_id, thing_id, 'for', 'thing_' || repeat('a', 32), 'confirmed', run_id, op_key FROM robotelos_things WHERE type = 'ride'`)
		}},
		{"another table of the request stands", "REJECT", true, func(w eveningMade) {
			w.exec(`INSERT INTO robotelos_things (thing_id, account_id, owner_id, agent_id, type, source, external_id, starts_at, run_id, op_key)
				SELECT 'thing_' || repeat('b', 32), account_id, owner_id, agent_id, type, source, 'R-9', starts_at, run_id, op_key FROM robotelos_things WHERE type = 'reservation'`)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			cancel := taxiCancel()
			w := eveningOut(t, func(w *world) {
				if c.cancels {
					withTaxiCancel(cancel)(w)
				}
			})
			if c.before != nil {
				c.before(w)
			}
			w.tableGone(c.answer)
			// The question is made in the transaction that ends the run, so there is nothing to wait for.
			if n := w.offers(); n != 0 {
				t.Errorf("the person is asked %d times about the taxi, want never", n)
			}
			cancel.wantSent(t)
		})
	}
}

// The person does not answer the question for a new table: they are not asked another one.
func TestWW4_WhoDoesNotAnswerIsNotAskedMore(t *testing.T) {
	cancel := taxiCancel()
	w := eveningOut(t, withTaxiCancel(cancel))
	if got := w.observe(cancelled("booking/R-1", 1)); got.Followed != 1 {
		t.Fatalf("the report: %+v, want one successor", got)
	}
	w.asksAgain(1)
	w.exec(`UPDATE robotelos_engine_waits SET expires_at = now() WHERE kind = 'APPROVAL' AND status = 'OPEN'`)
	w.exec(`UPDATE robotelos_engine_runs SET wake_at = now() WHERE status = 'RUNNING'`)
	w.successorsEnd(1)
	if n := w.offers(); n != 0 {
		t.Errorf("the person is asked %d times about the taxi, want never", n)
	}
	cancel.wantSent(t)
}

// The table cannot be booked again at all: after the person is told so, they are asked about the taxi.
func TestWW5_ATableThatCannotBeBookedAgainIsGivenUpToo(t *testing.T) {
	cancel := taxiCancel()
	w := eveningOut(t, withTaxiCancel(cancel))
	w.policy.Deny(capabilities.RestaurantReserve)
	if got := w.observe(cancelled("booking/R-1", 1)); got.Followed != 1 {
		t.Fatalf("the report: %+v, want one successor", got)
	}
	w.asksToCancel("2030-06-15T18:30", 1)
	w.decideOpen("APPROVE", "evt_taxi")
	w.offersEnd()
	cancel.wantSent(t, `{"reservation_id":"T-1"}`)
}

// A taxi that was ordered later, for the table, is asked about too, and the taxi home, which is for nothing, is not.
func TestWW6_ARelatedTaxiOfAnotherRequestIsAskedAbout(t *testing.T) {
	w, enders := tableEvening(t)
	w.goes("booking/R-1")
	w.decideOpen("REJECT", "evt_table")
	w.successorsEnd(1)
	w.asksToCancel("2030-06-15T18:00", 2)
	w.decideOpen("APPROVE", "evt_taxi")
	w.offersEnd()
	enders[1].wantSent(t, `{"reservation_id":"T-1"}`)
	enders[0].wantSent(t)
	enders[2].wantSent(t)
}

// The planner's model is never shown the capability that cancels a taxi, also when the person changes the question in words.
func TestWW7_NoModelIsOfferedTheCancellation(t *testing.T) {
	cancel := taxiCancel()
	w := eveningOut(t, withTaxiCancel(cancel))
	w.tableGone("REJECT")
	w.asksToCancel("2030-06-15T18:30", 2)
	calls := w.model.Calls()
	account, conversation := w.ids()
	if _, err := engine.RequestReplan(w.ctx, w.appDB(), engine.ReplanRequest{AccountID: account, ConversationID: conversation, TriggerEventID: "evt_words", Words: "Cancel the other one", By: w.starter()}); err != nil {
		t.Fatal(err)
	}
	w.eventually("the planner to be asked", func() bool { return w.model.Calls() > calls })
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE kind = 'model' AND input::text LIKE '%taxi.cancel%'`); n != 0 {
		t.Errorf("%d calls of a model name taxi.cancel, want none", n)
	}
	cancel.wantSent(t)
}
