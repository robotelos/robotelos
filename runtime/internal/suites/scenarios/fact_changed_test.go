//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"errors"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
)

// TableAndTaxi books a table, and then a taxi that needs the person's yes and does not depend on the table
// (the steps run in the order they are written).
// The goal statement names 19:00 and 20:00: in a revision the words of the change and the old goal statement are all the check reads
// (a time nobody said is asked back), and the plan of the revision (LaterTable) books 20:00.
const TableAndTaxi = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table at 19:00 or 20:00 and a way there"},
  "steps":[{"key":"table","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"19:00","party_size":2}},
           {"key":"taxi","capability":"taxi.book","input":{"date":"2030-06-15","time":"18:30"}}]}`

// LaterTable is what the planner answers when the table is gone: the same table, an hour later.
const LaterTable = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table and a way there"},
  "steps":[{"key":"table_later","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"20:00","party_size":2}}]}`

func factWorld(t *testing.T, answers ...string) (*world, *obstest.Observer) {
	t.Helper()
	w, _, o := replanWorld(t, answers...)
	return w, o
}

// factChanged is a trusted source of the application telling that a fact is not what it was.
func (w *world) factChanged(fact, from, to, event string) error {
	w.t.Helper()
	account, conversation := w.ids()
	_, err := engine.RequestFactChange(w.ctx, w.appDB(), engine.FactChange{
		AccountID: account, ConversationID: conversation, EventID: event, Fact: fact, From: from, To: to,
	})
	return err
}

// The restaurant takes the table back while the taxi waits for the yes. The table and the taxi, which
// came after it, are in question: the old taxi is never sent, its question is closed, the table is asked
// for again, the person is told, and it is the same run and the same goal. The planner first leaves the
// taxi out; a change nobody asked for may not drop an outcome (issue 292), so it is asked again with the
// outcome it dropped, keeps the taxi, and the goal is reached with both.
func TestAFactThatChangesPutsWhatDependsOnItInQuestionAndPlansTheRest(t *testing.T) {
	w, o := factWorld(t, TableThenTaxi, LaterTable, LaterTableAndTaxi)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askToGo, "yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	runID, goalID := w.str(`SELECT run_id FROM robotelos_engine_runs`), w.str(`SELECT goal_id FROM robotelos_engine_runs`)

	if err := w.factChanged("table.status", "confirmed", "cancelled", "evt_gone"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the question for the new taxi", func() bool {
		// The question is asked once it was told: the person is asked a second time, for the new taxi.
		return w.str(`SELECT plan_revision FROM robotelos_engine_runs`) == "2" && w.count(`SELECT count(*) FROM robotelos_conversation_events WHERE event_type = 'robotelos.message' AND event::text LIKE '%yes or no%'`) == 2
	})
	if err := w.decide("APPROVE", "evt_yes"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if _, inv := w.taxi.Counts(); inv != 1 {
		t.Errorf("the old taxi, which depended on the table, was never sent; the new one once: %d", inv)
	}
	if n := w.model.Calls(); n != 3 {
		t.Errorf("the planner was asked for the plan and twice for the revision: %d", n)
	}
	if got := w.str(`SELECT string_agg(c ->> 'key', ',' ORDER BY c ->> 'key') FROM robotelos_goals, jsonb_array_elements(criteria::jsonb) c`); got != "table_later,taxi_later" {
		t.Errorf("the goal reads the new table and the taxi: %s", got)
	}
	if r, inv := w.rest.Counts(); r != 2 || inv != 2 {
		t.Errorf("the table was reserved, and reserved again: %d, %d", r, inv)
	}
	if w.str(`SELECT run_id FROM robotelos_engine_runs`) != runID || w.str(`SELECT goal_id FROM robotelos_engine_runs`) != goalID {
		t.Error("the run and the goal are the same")
	}
	if got := w.str(`SELECT plan_revision FROM robotelos_engine_runs`); got != "2" {
		t.Errorf("the plan was revised once: %s", got)
	}
	if got := w.str(`SELECT status FROM robotelos_engine_waits WHERE kind = 'APPROVAL' ORDER BY created_at LIMIT 1`); got != "CANCELLED" {
		t.Errorf("the question for the old taxi is closed: %s", got)
	}
	if got := w.str(`SELECT status || '/' || outcome FROM robotelos_engine_commands WHERE kind = 'FACT_CHANGED'`); got != "APPLIED/REVISED" {
		t.Errorf("the command was applied: %s", got)
	}
	if got := w.str(`SELECT value::text FROM robotelos_facts WHERE key = 'table.status'`); got != `"cancelled"` {
		t.Errorf("the fact is what the source said it is now: %s", got)
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ACHIEVED" {
		t.Errorf("the goal is reached with the revised plan: %s", got)
	}
	if n := w.saidTimes(nil, "something changed"); n != 1 {
		t.Errorf("the person is told once that the plan changed: %d", n)
	}
	if n := o.Count("robotelos.engine.replans", "robotelos.outcome", "applied"); n != 1 {
		t.Errorf("one revision is counted: %d", n)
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

// What the change does not touch stays as it is, and so does the yes that was asked for it.
func TestWhatTheChangeDoesNotTouchStaysAndKeepsItsQuestion(t *testing.T) {
	w, _ := factWorld(t, TableAndTaxi, LaterTable)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askToGo, "yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	waitID := w.str(`SELECT wait_id FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`)

	if err := w.factChanged("table.status", "confirmed", "cancelled", "evt_gone"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the plan to be revised", func() bool { return w.str(`SELECT plan_revision FROM robotelos_engine_runs`) == "2" })
	if got := w.approvalStatus(); got != "OPEN/" {
		t.Errorf("the taxi does not depend on the table, so its question stays open: %s", got)
	}
	if got := w.str(`SELECT wait_id FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`); got != waitID {
		t.Errorf("and it is the same question: %s, was %s", got, waitID)
	}
	if err := w.decide("APPROVE", "evt_yes"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if r, inv := w.taxi.Counts(); r != 1 || inv != 1 {
		t.Errorf("the taxi was booked once, on the yes that was given for it: %d, %d", r, inv)
	}
	if r, _ := w.rest.Counts(); r != 2 {
		t.Errorf("the table was reserved, and reserved again: %d", r)
	}
}

// A source that names a fact that no step of the plan produces is refused, and the person is not
// bothered with it: the run goes on as it was.
func TestAFactThatNoStepProducesChangesNothingAndSaysNothing(t *testing.T) {
	w, _ := factWorld(t, TableThenTaxi)
	w.start(w.engine("engine-1", engine.Hooks{}))
	said := w.ask(askToGo, "yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })

	if err := w.factChanged("weather.rain", "no", "yes", "evt_rain"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the command to be decided", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_commands WHERE kind = 'FACT_CHANGED' AND status = 'REJECTED'`) == 1
	})
	if got := w.str(`SELECT outcome FROM robotelos_engine_commands WHERE kind = 'FACT_CHANGED'`); got != "UNKNOWN_FACT" {
		t.Errorf("the reason is recorded: %s", got)
	}
	if got := w.str(`SELECT plan_revision FROM robotelos_engine_runs`); got != "1" {
		t.Errorf("the plan is as it was: %s", got)
	}
	if got := w.approvalStatus(); got != "OPEN/" {
		t.Errorf("and the question is still open: %s", got)
	}
	if n := w.saidTimes(said, "something changed"); n != 0 {
		t.Errorf("the person was told of a change that did not happen: %d", n)
	}
}

// A change with no work going on, and one that names nothing, are refused where they are made.
func TestAChangeOfAFactWithNothingToChangeIsRefusedWhereItIsMade(t *testing.T) {
	w, _ := factWorld(t, TableThenTaxi)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askToGo, "yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	account, conversation := w.ids()
	db := w.appDB()
	if _, err := engine.RequestFactChange(w.ctx, db, engine.FactChange{AccountID: account, ConversationID: conversation, EventID: "e1", To: "x"}); err == nil {
		t.Error("a change that names no fact is refused")
	}
	if _, err := engine.RequestFactChange(w.ctx, db, engine.FactChange{AccountID: account, ConversationID: "conv_nothing", EventID: "e2", Fact: "table.status", To: "x"}); !errors.Is(err, engine.ErrNothingToChange) {
		t.Errorf("a conversation with no work: %v", err)
	}
	if err := w.factChanged("table.status", "confirmed", "cancelled", "evt_gone"); err != nil {
		t.Fatal(err)
	}
	if err := w.factChanged("table.status", "confirmed", "cancelled", "evt_gone"); err != nil {
		t.Fatal(err)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands WHERE kind = 'FACT_CHANGED'`); n != 1 {
		t.Errorf("the same event names the same command, so a delivery that is repeated is one change: %d", n)
	}
}
