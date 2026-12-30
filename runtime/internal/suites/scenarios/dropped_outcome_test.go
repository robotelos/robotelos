//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
)

// Answers of the planner to a change of the table. Every time is one of the old goal statement ("19:00 or 20:00"): a time nobody said
// would be asked back.
const (
	// LaterTableAndTaxi keeps the way there: a table an hour later and a taxi for it.
	LaterTableAndTaxi = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table and a way there"},
  "steps":[{"key":"table_later","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"20:00","party_size":2}},
           {"key":"taxi_later","capability":"taxi.book","input":{"date":"2030-06-15","time":"19:00"},"dependsOn":["table_later"]}]}`
	// LaterTableOnFoot keeps the way there by another means that serves the same purpose.
	LaterTableOnFoot = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table and a way there"},
  "steps":[{"key":"table_later","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"20:00","party_size":2}},
           {"key":"on_foot","capability":"route.walk","input":{"to":"the restaurant"},"dependsOn":["table_later"]}]}`
	// LaterTaxiOnly keeps the taxi and leaves the table out.
	LaterTaxiOnly = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A way there"},
  "steps":[{"key":"taxi_later","capability":"taxi.book","input":{"date":"2030-06-15","time":"19:00"}}]}`
)

// tableGone starts TableThenTaxi, waits for the question about the taxi, and has the restaurant take the table back.
func tableGone(t *testing.T, w *world, hooks engine.Hooks) <-chan error {
	t.Helper()
	ch := w.start(w.engine("engine-1", hooks))
	w.ask(askToGo, "yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	if err := w.factChanged("table.status", "confirmed", "cancelled", "evt_gone"); err != nil {
		t.Fatal(err)
	}
	return ch
}

// stoppedForADroppedOutcome checks what a revision that kept leaving out an outcome leaves behind: the run waits for a person, the
// change is recorded, the taxi was never sent and its question is closed, the person was told once, and the goal is not reached.
func stoppedForADroppedOutcome(t *testing.T, w *world, o *obstest.Observer) {
	t.Helper()
	w.eventually("the run to pause", func() bool { return w.str(`SELECT status FROM robotelos_engine_runs`) == "PAUSED" })
	if got := w.str(`SELECT status || '/' || outcome FROM robotelos_engine_commands WHERE kind = 'FACT_CHANGED'`); got != "REJECTED/DROPPED_OUTCOME" {
		t.Errorf("the change is refused for the outcome it would drop: %s", got)
	}
	if got := w.str(`SELECT coalesce(pause_reason, '') FROM robotelos_engine_runs`); got == "" {
		t.Error("a paused run says why")
	}
	if got := w.revisableOf(); got != "false" {
		t.Errorf("a dropped outcome is for a person, not revisable: %s", got)
	}
	if got := w.str(`SELECT value::text FROM robotelos_facts WHERE key = 'table.status'`); got != `"cancelled"` {
		t.Errorf("the fact is what the source said it is now: %s", got)
	}
	if _, inv := w.taxi.Counts(); inv != 0 {
		t.Errorf("the taxi was never sent: %d", inv)
	}
	if got := w.str(`SELECT status FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`); got != "CANCELLED" {
		t.Errorf("the question for the taxi is closed: %s", got)
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ACTIVE" {
		t.Errorf("the goal is not reached and not given up: %s", got)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/stop/%' AND state = 'SUCCEEDED'`); n != 1 {
		t.Errorf("one stop report: %d", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/replan/%'`); n != 0 {
		t.Errorf("no second report that the change was refused: %d", n)
	}
	if n := w.saidTimes(nil, "had to stop"); n != 1 {
		t.Errorf("the person is told once that the work stopped: %d", n)
	}
	// A person who asks how it stands is told so too, with what they were told then (robotelos/robotelos#855).
	views, err := engine.GoalViews(w.ctx, w.appDB(), alice.Account, w.str(`SELECT conversation_id FROM robotelos_engine_runs`), alice.ID, engine.Owner{})
	if err != nil || len(views) != 1 || views[0].State != engine.GoalStopped || views[0].Reason != "CHANGED" || len(views[0].Reports) != 1 || views[0].Others {
		t.Errorf("the goal to ask about: %+v %v", views, err)
	}
	if o != nil {
		if n := o.Count("robotelos.engine.replans", "robotelos.outcome", "rejected"); n != 1 {
			t.Errorf("one refused revision is counted: %d", n)
		}
		if n := o.Count("robotelos.engine.replans", "robotelos.kind", "fact_changed"); n != 1 {
			t.Errorf("and counted by what caused it: %d", n)
		}
		if leaks := o.Leaks("table.status", "cancelled", "confirmed"); len(leaks) != 0 {
			t.Errorf("what the source said is in the telemetry: %v", leaks)
		}
		if bad := o.UnboundedMetricAttributes(); len(bad) != 0 {
			t.Errorf("an attribute of a metric is not on the list: %v", bad)
		}
	}
}

// The planner leaves the taxi out twice: it is asked again once, with the outcome it dropped, and then the run stops and the person is
// told, instead of the goal quietly becoming smaller. A later yes sends nothing.
func TestAChangedFactThatKeepsDroppingTheTaxiStopsTheRunAndTellsThePerson(t *testing.T) {
	w, _, o := replanWorld(t, TableThenTaxi, LaterTable, LaterTable)
	tableGone(t, w, engine.Hooks{})
	stoppedForADroppedOutcome(t, w, o)
	if n := w.model.Calls(); n != 3 {
		t.Errorf("the planner was asked for the plan and twice for the revision: %d", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'mr1/cmd_%/2' AND input::text LIKE '%DROPPED_OUTCOME%' AND input::text LIKE '%outcomes.by_taxi%'`); n != 1 {
		t.Errorf("the second call names the outcome that was dropped: %d", n)
	}
	_ = w.decide("APPROVE", "evt_late_yes")
	time.Sleep(time.Second)
	if _, inv := w.taxi.Counts(); inv != 0 {
		t.Errorf("a yes after the stop sends nothing: %d", inv)
	}
}

// The taxi may be replaced by a means that serves the same purpose.
func TestAChangedFactMayReplaceTheTaxiByTheWayOnFoot(t *testing.T) {
	w, walk, _ := replanWorld(t, TableThenTaxi, LaterTableOnFoot)
	tableGone(t, w, engine.Hooks{})
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if walk.calls.Load() != 1 {
		t.Errorf("the way on foot once: %d", walk.calls.Load())
	}
	if _, inv := w.taxi.Counts(); inv != 0 {
		t.Errorf("the taxi was never sent: %d", inv)
	}
	if got := w.str(`SELECT status || '/' || outcome FROM robotelos_engine_commands WHERE kind = 'FACT_CHANGED'`); got != "APPLIED/REVISED" {
		t.Errorf("the revision is admitted: %s", got)
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ACHIEVED" {
		t.Errorf("goal %s", got)
	}
}

// Keeping the taxi and leaving out the table the restaurant took back is no revision either: the table is demanded again.
func TestAChangedFactThatDropsTheTableItselfStopsTheRun(t *testing.T) {
	w, _, _ := replanWorld(t, TableThenTaxi, LaterTaxiOnly, LaterTaxiOnly)
	tableGone(t, w, engine.Hooks{})
	stoppedForADroppedOutcome(t, w, nil)
	if r, _ := w.rest.Counts(); r != 1 {
		t.Errorf("the table was not reserved again: %d", r)
	}
}

// When the revision ends otherwise after an outcome was dropped (here the planner says it cannot do it), the run stops all the same:
// it does not go on with the old plan and its taxi.
func TestAChangedFactThatDropsAnOutcomeAndThenFailsStopsTheRun(t *testing.T) {
	w, _, _ := replanWorld(t, TableThenTaxi, LaterTable, CannotSendMail)
	tableGone(t, w, engine.Hooks{})
	stoppedForADroppedOutcome(t, w, nil)
}

// The process dies between the decision that writes the stop report and the one that pauses the run: the next one finishes it, and the
// person is told once.
func TestAStopForADroppedOutcomeIsMadeOnceWhateverHappensToTheProcess(t *testing.T) {
	w, _, _ := replanWorld(t, TableThenTaxi, LaterTable, LaterTable)
	a := tableGone(t, w, crashAt("r/stop/", false))
	w.crashed(a)
	if got := w.str(`SELECT status FROM robotelos_engine_commands WHERE kind = 'FACT_CHANGED'`); got != "PENDING" {
		t.Fatalf("the command stays pending between the two decisions: %s", got)
	}
	w.start(w.engine("engine-B", engine.Hooks{}))
	stoppedForADroppedOutcome(t, w, nil)
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/stop/%'`); n != 1 {
		t.Errorf("one stop report after the restart: %d", n)
	}
}

// refusingPlanner is the scripted planner that refuses its n-th call (counting from 1), as a provider of the model that will not answer
// does: the call is recorded as failed, without a retry.
type refusingPlanner struct {
	*ScriptedModel
	n int
}

func (p refusingPlanner) Complete(ctx context.Context, req engine.ModelRequest) (json.RawMessage, error) {
	answer, err := p.ScriptedModel.Complete(ctx, req)
	if p.Calls() == p.n {
		return nil, fmt.Errorf("the planner is not available: %w", engine.ErrRefused)
	}
	return answer, err
}

// The planner leaves the taxi out and then cannot be asked again: the run stops all the same, instead of the change being refused and
// the run going on with the old plan and its taxi.
func TestAChangedFactThatDropsAnOutcomeAndThenLosesThePlannerStopsTheRun(t *testing.T) {
	w, _, _ := replanWorld(t, TableThenTaxi, LaterTable)
	models := w.modelSet()
	models.Planner = refusingPlanner{ScriptedModel: w.model, n: 3}
	w.live = &models // the engine plans with the refusing planner; the agent keeps the scripted models it was made with
	tableGone(t, w, engine.Hooks{})
	stoppedForADroppedOutcome(t, w, nil)
	if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE op_key LIKE 'mr1/cmd_%/2'`); got != "FAILED" {
		t.Errorf("the second call of the revision failed: %s", got)
	}
}

// The planner keeps the way there on foot after it left the taxi out, but walking stops being allowed for the account while it is asked
// again (the catalog it was shown still had it): the revision is not admitted, and since an outcome was dropped on the way the run stops
// instead of going on with the old plan.
func TestAChangedFactWhoseRepairedPlanIsNotAllowedStopsTheRun(t *testing.T) {
	w, walk, _ := replanWorld(t, TableThenTaxi, LaterTable, LaterTableOnFoot)
	tableGone(t, w, engine.Hooks{AfterIntent: func(opKey string) error {
		if strings.HasPrefix(opKey, "mr1/cmd_") && strings.HasSuffix(opKey, "/2") {
			w.policy.Deny("route.walk")
		}
		return nil
	}})
	stoppedForADroppedOutcome(t, w, nil)
	if n := w.model.Calls(); n != 3 {
		t.Errorf("the planner was asked for the plan and twice for the revision: %d", n)
	}
	if n := walk.calls.Load(); n != 0 {
		t.Errorf("the way on foot that is not allowed was never asked for: %d", n)
	}
}

// The person stops the work between the decision that writes the stop report and the one that pauses the run: the stop of the person
// comes first, the run ends as cancelled, and the taxi is never sent.
func TestAnAbandonWhileTheStopForADroppedOutcomeIsInProgressEndsTheRun(t *testing.T) {
	w, _, _ := replanWorld(t, TableThenTaxi, LaterTable, LaterTable)
	a := tableGone(t, w, crashAt("r/stop/", false))
	w.crashed(a)
	account, conversation := w.ids()
	if _, err := engine.RequestAbandon(w.ctx, w.appDB(), engine.AbandonRequest{AccountID: account, ConversationID: conversation, TriggerEventID: "evt_stop", Reason: "forget it", By: w.starter()}); err != nil {
		t.Fatalf("the person can stop work whose revision is being stopped: %v", err)
	}
	w.start(w.engine("engine-B", engine.Hooks{}))
	w.eventually("the run to end", func() bool { return w.str(`SELECT status FROM robotelos_engine_runs`) == "CANCELLED" })
	if _, inv := w.taxi.Counts(); inv != 0 {
		t.Errorf("the taxi was never sent: %d", inv)
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got == "ACHIEVED" {
		t.Errorf("the goal is not reached: %s", got)
	}
	if got := w.str(`SELECT status FROM robotelos_engine_commands WHERE kind = 'ABANDON'`); got != "APPLIED" {
		t.Errorf("the stop of the person is applied: %s", got)
	}
}
