//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// Issue #293, part B-ii: the person who started a run that stopped revisable takes it up again by saying a change.

// TableAtEight is the revision the person asks for: the same table, an hour later.
const TableAtEight = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table for two at 20:00"},
  "steps":[{"key":"at_eight","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"20:00","party_size":2}}]}`

const thenEight = "Then 20:00"

// sevenRefused refuses every table at 19:00 with evidence that nothing was done and books every other one.
type sevenRefused struct {
	*Restaurant
	mu      sync.Mutex
	invoked map[string]int
}

func timeOf(c engine.Call) string {
	var in struct {
		Time string `json:"time"`
	}
	_ = json.Unmarshal(c.Input, &in)
	return in.Time
}

func (r *sevenRefused) seen(at string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.invoked[at]
}

func (r *sevenRefused) InvokeOutcome(ctx context.Context, c engine.Call) (engine.ProviderOutcome, error) {
	r.mu.Lock()
	if r.invoked == nil {
		r.invoked = map[string]int{}
	}
	r.invoked[timeOf(c)]++
	r.mu.Unlock()
	if timeOf(c) == "19:00" {
		return engine.ProviderOutcome{Status: engine.OutcomeNotApplied, Reason: "fully booked"}, nil
	}
	result, err := r.Restaurant.Invoke(ctx, c)
	if err != nil {
		return engine.ProviderOutcome{Status: engine.OutcomeUnknown, Reason: err.Error()}, err
	}
	return appliedRestaurantOutcome(result), nil
}

func (r *sevenRefused) LookupOutcome(ctx context.Context, c engine.Call) (engine.ProviderOutcome, bool, error) {
	if timeOf(c) == "19:00" {
		return engine.ProviderOutcome{Status: engine.OutcomeNotApplied, Reason: "fully booked"}, true, nil
	}
	result, found, err := r.Restaurant.Lookup(ctx, c)
	if err != nil || !found {
		return engine.ProviderOutcome{}, found, err
	}
	return appliedRestaurantOutcome(result), true, nil
}

func (r *sevenRefused) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	o, err := r.InvokeOutcome(ctx, c)
	return o.Result, err
}

func (r *sevenRefused) Lookup(ctx context.Context, c engine.Call) (json.RawMessage, bool, error) {
	o, found, err := r.LookupOutcome(ctx, c)
	return o.Result, found, err
}

func sevenRefusedWorld(t *testing.T, answers ...string) (*world, *sevenRefused) {
	t.Helper()
	w := plannerWorld(t, answers...)
	w.interp.On(askTable, InterpretWork).On(thenEight, InterpretAmend)
	r := &sevenRefused{Restaurant: w.rest}
	w.providers = map[string]engine.Provider{"restaurant.reserve": r, "taxi.book": w.taxi}
	return w, r
}

func (w *world) pausedRevisable() {
	w.t.Helper()
	w.eventually("the run to pause revisable", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED' AND revisable`) == 1
	})
}

// runUntilPaused runs an engine until the run paused revisable and stops it, so that commands can be recorded while no engine runs.
func (w *world) runUntilPaused(name string) {
	w.t.Helper()
	ctx, cancel := context.WithCancel(w.ctx)
	done := make(chan error, 1)
	go func() { done <- w.engine(name, engine.Hooks{}).Run(ctx) }()
	w.pausedRevisable()
	cancel()
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		w.t.Fatalf("engine %s: %v", name, err)
	}
}

func (w *world) completed() {
	w.t.Helper()
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
}

// Both tables at 19:00 are refused and the run pauses revisable; another principal cannot change it; the person who started it says
// "then 20:00", and the same goal's plan is revised once, the table at 20:00 is booked once, and the goal is achieved.
func TestThePersonTakesUpARevisableRunBySayingAChange(t *testing.T) {
	w, r := sevenRefusedWorld(t, TableForTwoOrThree, TableAtEight)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(askTable, "On it")
	w.pausedRevisable()
	account, conversation := w.ids()
	if _, err := engine.RequestReplan(w.ctx, w.appDB(), engine.ReplanRequest{AccountID: account, ConversationID: conversation, TriggerEventID: "evt_bob", Words: thenEight, By: "par_bob"}); !errors.Is(err, engine.ErrNotYourWork) {
		t.Fatalf("another principal cannot change the work: %v", err)
	}
	c.send(thenEight)
	w.completed()
	if n := w.count(`SELECT count(*) FROM robotelos_goals`); n != 1 {
		t.Errorf("one goal in the conversation: %d", n)
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ACHIEVED" {
		t.Errorf("the goal is achieved: %s", got)
	}
	if got := w.str(`SELECT plan_revision::text || '/' || revisable::text FROM robotelos_engine_runs`); got != "2/false" {
		t.Errorf("the plan was revised once and the run is no longer revisable: %s", got)
	}
	if got := w.str(`SELECT status || '/' || outcome FROM robotelos_engine_commands WHERE kind = 'REPLAN'`); got != "APPLIED/REVISED" {
		t.Errorf("the change was applied: %s", got)
	}
	if r.seen("20:00") != 1 || r.seen("19:00") != 2 {
		t.Errorf("20:00 booked once, 19:00 never again: 20:00 %d, 19:00 %d", r.seen("20:00"), r.seen("19:00"))
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'mr1/%'`); n != 1 {
		t.Errorf("one planning Operation of the revision: %d", n)
	}
}

// The process dies right after the planning call of the resumed run was sent: after the restart the call is not made again, and the
// table at 20:00 is booked once.
func TestAResumedRunThatCrashedBeforeItsPlanIsPlannedOnce(t *testing.T) {
	w, r := sevenRefusedWorld(t, TableForTwoOrThree, TableAtEight)
	a := w.start(w.engine("engine-A", crashAt("mr1/", true)))
	w.ask(askTable, "On it")
	w.pausedRevisable()
	if err := w.amend(thenEight, "evt_eight"); err != nil {
		t.Fatal(err)
	}
	w.crashed(a)
	w.start(w.engine("engine-B", engine.Hooks{}))
	w.completed()
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'mr1/%'`); n != 1 {
		t.Errorf("one planning Operation: %d", n)
	}
	if r.seen("20:00") != 1 {
		t.Errorf("20:00 booked once: %d", r.seen("20:00"))
	}
}

// A stop and a change of the same revisable run wait at once: the stop comes first, and the run is never taken up again.
func TestAStopAndAChangeOfARevisableRunEndItAndNeverResumeIt(t *testing.T) {
	w, r := sevenRefusedWorld(t, TableForTwoOrThree, TableAtEight)
	w.ask(askTable, "On it")
	w.runUntilPaused("engine-A")
	if err := w.amend(thenEight, "evt_eight"); err != nil {
		t.Fatal(err)
	}
	account, conversation := w.ids()
	if _, err := engine.RequestAbandon(w.ctx, w.appDB(), engine.AbandonRequest{AccountID: account, ConversationID: conversation, TriggerEventID: "evt_forget", Reason: "never mind", By: w.starter()}); err != nil {
		t.Fatal(err)
	}
	w.start(w.engine("engine-B", engine.Hooks{}))
	w.eventually("the run to end as cancelled", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'mr1/%'`); n != 0 {
		t.Errorf("the change was never planned: %d", n)
	}
	if r.seen("20:00") != 0 {
		t.Errorf("nothing was booked: %d", r.seen("20:00"))
	}
}

// A change of a fact that reached the run just before it paused is dismissed in silence, the run stays paused revisable, and the person's
// change after it is taken.
func TestAFactChangeOfARevisableRunIsDismissedAndTheNextChangeIsTaken(t *testing.T) {
	w, r := sevenRefusedWorld(t, TableForTwoOrThree, TableAtEight)
	w.ask(askTable, "On it")
	w.runUntilPaused("engine-A")
	account, conversation := w.ids()
	if _, err := w.admin.ExecContext(w.ctx, `INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, reason, payload)
		SELECT 'cmd_fact', account_id, conversation_id, run_id, 'FACT_CHANGED', '', '{"fact":"time","to":"21:00"}' FROM robotelos_engine_runs`); err != nil {
		t.Fatal(err)
	}
	w.start(w.engine("engine-B", engine.Hooks{}))
	w.eventually("the change of the fact to be dismissed", func() bool {
		return w.str(`SELECT status FROM robotelos_engine_commands WHERE command_id = 'cmd_fact'`) == "REJECTED"
	})
	if got := w.str(`SELECT status || '/' || revisable::text FROM robotelos_engine_runs`); got != "PAUSED/true" {
		t.Errorf("the run stays paused revisable: %s", got)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/replan/%'`); n != 0 {
		t.Errorf("nobody is told about a dismissed fact: %d", n)
	}
	if _, err := engine.RequestReplan(w.ctx, w.appDB(), engine.ReplanRequest{AccountID: account, ConversationID: conversation, TriggerEventID: "evt_eight", Words: thenEight, By: w.starter()}); err != nil {
		t.Fatal(err)
	}
	w.completed()
	if r.seen("20:00") != 1 {
		t.Errorf("20:00 booked once: %d", r.seen("20:00"))
	}
}

// The planner proposes only what was refused: the change is refused by code, the person is told, and the run pauses revisable again
// without a second report of the stop.
func TestARefusedChangeOfARevisableRunPausesItAgainWithoutASecondStopReport(t *testing.T) {
	w, _ := sevenRefusedWorld(t, TableForTwoOrThree, TwoAgain, TwoOnceMore)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askTable, "On it")
	w.pausedRevisable()
	if err := w.amend(thenEight, "evt_eight"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the change to be refused and the run to pause again", func() bool {
		return w.str(`SELECT status FROM robotelos_engine_commands WHERE kind = 'REPLAN'`) == "REJECTED" &&
			w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/replan/%' AND state = 'SUCCEEDED'`) == 1 &&
			w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED' AND revisable`) == 1
	})
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/stop/%'`); n != 1 {
		t.Errorf("the stop was reported once: %d", n)
	}
}

// FourAtSeven and FiveAtSeven are revisions the restaurant refuses again: other tables at the same full hour.
const FourAtSeven = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table for four at 19:00"},
  "steps":[{"key":"four","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"19:00","party_size":4}}]}`

const FiveAtSeven = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table for five at 19:00"},
  "steps":[{"key":"five","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"19:00","party_size":5}}]}`

// Each revision is refused again and reported once under its own revision; once the plan was revised as often as it can be, the next
// change is refused by code without a planning call, the person is told, and the run pauses revisable again without another stop report.
func TestEveryRefusalAfterARevisionIsReportedOnceUntilTheBudgetIsSpent(t *testing.T) {
	w, _ := sevenRefusedWorld(t, TableForTwoOrThree, FourAtSeven, FiveAtSeven)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askTable, "On it")
	w.pausedRevisable()
	for i, report := range []string{"r/stop/refused/2", "r/stop/refused/3"} {
		if err := w.amend("Another table", "evt_more_"+report); err != nil {
			t.Fatalf("change %d: %v", i+1, err)
		}
		w.eventually("the revision to be refused again and reported", func() bool {
			return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key = $1 AND state = 'SUCCEEDED'`, report) == 1 &&
				w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED' AND revisable`) == 1
		})
	}
	calls := w.model.Calls()
	if err := w.amend("Yet another table", "evt_too_many"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the change to be refused, told, and the run to pause again", func() bool {
		return w.str(`SELECT coalesce(max(outcome), '') FROM robotelos_engine_commands WHERE command_id IN (SELECT command_id FROM robotelos_engine_commands WHERE kind = 'REPLAN' AND status = 'REJECTED')`) == "TOO_MANY_CHANGES" &&
			w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/replan/%' AND state = 'SUCCEEDED'`) == 1 &&
			w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED' AND revisable`) == 1
	})
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/stop/%'`); n != 3 {
		t.Errorf("one stop report per plan revision, none for the refused change: %d", n)
	}
	if n := w.model.Calls(); n != calls {
		t.Errorf("a change beyond the budget makes no planning call: %d, was %d", n, calls)
	}
}
