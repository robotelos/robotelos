//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
)

// JustATaxi is a plan of one step that needs the person's yes.
const JustATaxi = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Get to the restaurant"},
  "steps":[{"key":"by_taxi","capability":"taxi.book","input":{"date":"2030-06-15","time":"18:30"}}]}`

// OnFootInstead is what the planner answers when the person says that they walk.
const OnFootInstead = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Get to the restaurant"},
  "steps":[{"key":"on_foot","capability":"route.walk","input":{"to":"the restaurant"}}]}`

// TableThenTaxi books a table, and then a taxi that needs the person's yes.
const TableThenTaxi = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table at 19:00 or 20:00 and a way there"},
  "steps":[{"key":"table","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"19:00","party_size":2}},
           {"key":"by_taxi","capability":"taxi.book","input":{"date":"2030-06-15","time":"18:30"},"dependsOn":["table"]}]}`

const amendment = "Forget the taxi, I will walk"

func replanWorld(t *testing.T, answers ...string) (*world, *walker, *obstest.Observer) {
	t.Helper()
	o := obstest.New(t)
	w := plannerWorld(t, answers...)
	w.catalog = transportCatalog(t)
	w.interp.On(askToGo, InterpretWork)
	walk := &walker{}
	w.providers = map[string]engine.Provider{"restaurant.reserve": w.rest, "taxi.book": w.taxi, "route.walk": walk}
	w.telemetry = o.Providers
	return w, walk, o
}

// amend is the person changing what is being worked on, as the application records it.
func (w *world) amend(words, message string) error {
	w.t.Helper()
	account, conversation := w.ids()
	_, err := engine.RequestReplan(w.ctx, w.appDB(), engine.ReplanRequest{AccountID: account, ConversationID: conversation, TriggerEventID: message, Words: words, By: w.starter()})
	return err
}

// The person changes their mind while the taxi waits for their yes: the taxi is never sent, the way on foot
// is, and it is the same run and the same goal, with its plan revised once.
func TestAChangeOfMindWhileAnApprovalWaitsRevisesThePlanOfTheSameRun(t *testing.T) {
	w, walk, o := replanWorld(t, JustATaxi, OnFootInstead)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askToGo, "yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	runID, goalID := w.str(`SELECT run_id FROM robotelos_engine_runs`), w.str(`SELECT goal_id FROM robotelos_engine_runs`)
	revision, definition := w.str(`SELECT revision FROM robotelos_goals`), w.str(`SELECT definition_revision FROM robotelos_goals`)

	if err := w.amend(amendment, "evt_walk"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if r, inv := w.taxi.Counts(); r != 0 || inv != 0 {
		t.Errorf("the taxi was never sent: %d, %d", r, inv)
	}
	if walk.calls.Load() != 1 {
		t.Errorf("the way on foot was asked for once: %d", walk.calls.Load())
	}
	if w.str(`SELECT run_id FROM robotelos_engine_runs`) != runID || w.str(`SELECT goal_id FROM robotelos_engine_runs`) != goalID {
		t.Error("the run and the goal are the same")
	}
	if got := w.str(`SELECT definition_revision FROM robotelos_goals`); got != definition {
		t.Errorf("what the person wants did not change: definition revision %s, was %s", got, definition)
	}
	if got := w.str(`SELECT revision FROM robotelos_goals`); got == revision {
		t.Error("the journal of the goal says that its criteria were revised")
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ACHIEVED" {
		t.Errorf("the goal is reached with the revised plan: %s", got)
	}
	if got := w.str(`SELECT plan_revision FROM robotelos_engine_runs`); got != "2" {
		t.Errorf("the run follows the second revision of its plan: %s", got)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_plan_revisions WHERE run_id = '` + runID + `' AND revision = 1`); n != 1 {
		t.Errorf("the plan that was replaced is kept: %d", n)
	}
	if got := w.str(`SELECT status FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`); got != "CANCELLED" {
		t.Errorf("the approval for the taxi is closed: %s", got)
	}
	if got := w.str(`SELECT status || '/' || outcome FROM robotelos_engine_commands WHERE kind = 'REPLAN'`); got != "APPLIED/REVISED" {
		t.Errorf("the command was applied: %s", got)
	}
	if n := o.Count("robotelos.engine.replans", "robotelos.outcome", "applied"); n != 1 {
		t.Errorf("one revision is counted: %d", n)
	}
	if leaks := o.Leaks("Forget the taxi", "I will walk", "the restaurant"); len(leaks) != 0 {
		t.Errorf("what a person said is in the telemetry: %v", leaks)
	}
	if bad := o.UnboundedMetricAttributes(); len(bad) != 0 {
		t.Errorf("an attribute of a metric is not on the list: %v", bad)
	}
}

// What took effect before the change stays, and is not sent again.
func TestWhatTookEffectBeforeTheChangeStaysAndIsNotSentAgain(t *testing.T) {
	w, walk, _ := replanWorld(t, TableThenTaxi, OnFootInstead)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askToGo, "yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	if n, _ := w.rest.Counts(); n != 1 {
		t.Fatalf("the table was reserved before the question: %d", n)
	}
	if err := w.amend(amendment, "evt_walk"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if r, inv := w.rest.Counts(); r != 1 || inv != 1 {
		t.Errorf("the table was reserved once and never again: %d, %d", r, inv)
	}
	if _, inv := w.taxi.Counts(); inv != 0 {
		t.Errorf("the taxi was never sent: %d", inv)
	}
	if walk.calls.Load() != 1 {
		t.Errorf("the way on foot once: %d", walk.calls.Load())
	}
	if got := w.str(`SELECT string_agg(s ->> 'key', ',' ORDER BY s ->> 'key') FROM robotelos_engine_runs, jsonb_array_elements(plan::jsonb -> 'steps') s`); got != "on_foot,table" {
		t.Errorf("the revised plan has the step that was done and the new one: %s", got)
	}
	if got := w.str(`SELECT string_agg(c ->> 'key', ',' ORDER BY c ->> 'key') FROM robotelos_goals, jsonb_array_elements(criteria::jsonb) c`); got != "on_foot,table" {
		t.Errorf("the goal reads what the revised plan promises: %s", got)
	}
	if got := w.str(`SELECT string_agg(key, ',' ORDER BY key) FROM robotelos_facts WHERE key IN ('table.status', 'on_foot.status')`); got != "on_foot.status,table.status" {
		t.Errorf("the facts of what was done and of what is new: %s", got)
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ACHIEVED" {
		t.Errorf("goal %s", got)
	}
}

// If the planner cannot make a plan of the change, the person is told, and the work goes on as it was.
func TestAChangeThatCannotBePlannedLeavesTheWorkAsItWasAndTellsThePerson(t *testing.T) {
	w, walk, _ := replanWorld(t, JustATaxi, CannotSendMail)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(askToGo, "yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	if err := w.amend("Forget the taxi and send my landlord an email", "evt_mail"); err != nil {
		t.Fatal(err)
	}
	c.hear("cannot")
	w.eventually("the command to be rejected", func() bool {
		return strings.HasPrefix(w.str(`SELECT status FROM robotelos_engine_commands WHERE kind = 'REPLAN'`), "REJECTED")
	})
	if got := w.approvalStatus(); got != "OPEN/" {
		t.Errorf("the approval for the taxi is still open: %s", got)
	}
	if got := w.str(`SELECT plan_revision FROM robotelos_engine_runs`); got != "1" {
		t.Errorf("the plan is as it was: %s", got)
	}
	if walk.calls.Load() != 0 {
		t.Errorf("nothing else was done: %d", walk.calls.Load())
	}
	// And the person can still say yes to what was asked.
	if err := w.decide("APPROVE", "evt_yes"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if r, _ := w.taxi.Counts(); r != 1 {
		t.Errorf("the taxi, as first planned: %d", r)
	}
}

// A new step cannot use the key of one that was done: the planner is told, and answers again.
func TestAPlannerThatTakesTheKeyOfADoneStepIsToldAndAnswersAgain(t *testing.T) {
	clash := `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[{"key":"table","capability":"route.walk","input":{"to":"the restaurant"}}]}`
	w, walk, _ := replanWorld(t, TableThenTaxi, clash, OnFootInstead)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askToGo, "yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	if err := w.amend(amendment, "evt_walk"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if w.model.Calls() != 3 {
		t.Errorf("the planner was asked three times: %d", w.model.Calls())
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'mr1/%'`); n != 2 {
		t.Errorf("both calls are Operations of the revision: %d", n)
	}
	if r, inv := w.rest.Counts(); r != 1 || inv != 1 {
		t.Errorf("the table is as it was: %d, %d", r, inv)
	}
	if walk.calls.Load() != 1 {
		t.Errorf("%d", walk.calls.Load())
	}
}

// The process dies while the revision is being made: the next one finishes it, once.
func TestARevisionIsMadeOnceWhateverHappensToTheProcess(t *testing.T) {
	w, walk, _ := replanWorld(t, JustATaxi, OnFootInstead)
	a := w.start(w.engine("engine-A", crashAt("mr1/", true)))
	w.ask(askToGo, "yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	if err := w.amend(amendment, "evt_walk"); err != nil {
		t.Fatal(err)
	}
	w.crashed(a)
	w.start(w.engine("engine-B", engine.Hooks{}))
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if got := w.str(`SELECT plan_revision FROM robotelos_engine_runs`); got != "2" {
		t.Errorf("one revision: %s", got)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_plan_revisions`); n != 1 {
		t.Errorf("the replaced plan is kept once: %d", n)
	}
	if walk.calls.Load() != 1 {
		t.Errorf("%d", walk.calls.Load())
	}
	if err := w.amend(amendment, "evt_walk"); err != nil && !errors.Is(err, engine.ErrNothingToChange) {
		t.Errorf("the same delivery again is not an error: %v", err)
	}
	time.Sleep(300 * time.Millisecond)
	if got := w.str(`SELECT plan_revision FROM robotelos_engine_runs`); got != "2" {
		t.Errorf("and changes nothing: %s", got)
	}
}

// The person says it in the conversation: the interpreter finds the change, the agent records it, and
// the plan of the run that is going on is revised. The agent confirms briefly; what comes next is the
// result, from the run.
func TestAChangeOfMindInTheConversationRevisesThePlan(t *testing.T) {
	w, walk, _ := replanWorld(t, JustATaxi, OnFootInstead)
	w.interp.On(amendment, InterpretAmend)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(askToGo, "yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	c.say(amendment, "")
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if _, inv := w.taxi.Counts(); inv != 0 {
		t.Errorf("the taxi was never sent: %d", inv)
	}
	if walk.calls.Load() != 1 {
		t.Errorf("the way on foot once: %d", walk.calls.Load())
	}
	if got := w.str(`SELECT plan_revision FROM robotelos_engine_runs`); got != "2" {
		t.Errorf("one revision: %s", got)
	}
	var told [][]string
	told = w.interp.OpenWorks()
	if len(told) < 2 || len(told[len(told)-1]) == 0 {
		t.Errorf("the interpreter was told what is open: %v", told)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_runs`); n != 1 {
		t.Errorf("no second run: %d", n)
	}
}

// Where nothing is going on there is nothing to change: the words are a request of their own.
func TestAChangeWhereNothingIsGoingOnIsARequest(t *testing.T) {
	w, _, _ := replanWorld(t, OnFootInstead)
	w.interp.On(amendment, InterpretAmend)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(amendment, "")
	w.eventually("a run for the words", func() bool { return w.count(`SELECT count(*) FROM robotelos_engine_runs`) == 1 })
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands`); n != 0 {
		t.Errorf("no command: %d", n)
	}
}

// A run is not changed for ever: after two revisions the person is told that it cannot be changed again.
func TestAThirdChangeOfTheSameRunIsRefusedAndTold(t *testing.T) {
	w, walk, _ := replanWorld(t, JustATaxi, OnFootInstead)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(askToGo, "yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	// Two revisions were made before: only they count, not the number of the plan (robotelos/robotelos#1011).
	if _, err := w.admin.ExecContext(w.ctx, `
		INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, reason, payload, status, outcome)
		SELECT 'cmd_before_' || n, account_id, conversation_id, run_id, 'REPLAN', 'before', '{}', 'APPLIED', 'REVISED'
		  FROM robotelos_engine_runs, generate_series(1, 2) n`); err != nil {
		t.Fatal(err)
	}
	if err := w.amend(amendment, "evt_walk"); err != nil {
		t.Fatal(err)
	}
	c.hear("cannot")
	w.eventually("the command to be rejected", func() bool {
		return w.str(`SELECT status || '/' || outcome FROM robotelos_engine_commands WHERE kind = 'REPLAN' AND reason <> 'before'`) == "REJECTED/TOO_MANY_CHANGES"
	})
	if w.model.Calls() != 1 {
		t.Errorf("the planner was not asked again: %d", w.model.Calls())
	}
	if walk.calls.Load() != 0 || w.approvalStatus() != "OPEN/" {
		t.Errorf("the work is as it was: walk %d, approval %s", walk.calls.Load(), w.approvalStatus())
	}
}
