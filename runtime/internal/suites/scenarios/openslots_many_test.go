//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// Step E of the task contract (docs/architecture/robotelos-agent/DESIGN-TASK-CONTRACT.md): a Goal with several steps that wait for the
// person's values. The person is asked once, for all of them; the answer is split among the steps that asked; a step goes on as soon as
// its own values are in, and the Goal is the same throughout.

// askedFacts is the data of every plan.needs_input fact that the narrator was given, in order: each one is a question to the person.
func (w *world) askedFacts() []map[string]any {
	var out []map[string]any
	for _, r := range w.narr.Requests() {
		for _, f := range r.Facts {
			if f.Kind == "plan.needs_input" {
				out = append(out, f.Data)
			}
		}
	}
	return out
}

func fieldsOf(data map[string]any) []string {
	var out []string
	// The first question comes from the engine, as JSON; a later one from the agent, as Go values.
	switch asks := data["ask"].(type) {
	case []any:
		for _, a := range asks {
			if m, ok := a.(map[string]any); ok {
				out = append(out, m["field"].(string))
			}
		}
	case []map[string]any:
		for _, m := range asks {
			out = append(out, m["field"].(string))
		}
	}
	slices.Sort(out)
	return out
}

func (w *world) openObligations() int {
	return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'INPUT' AND status = 'OPEN' AND task_key <> ''`)
}

func (w *world) opInput(suffix string) string {
	return w.str(`SELECT input::text FROM robotelos_engine_operations WHERE op_key LIKE 'c/%/' || $1`, suffix)
}

func TestSeveralStepsAreAskedInOneQuestionAndAnsweredTogether(t *testing.T) {
	const request, answer = "Book a table at 19:00 and a taxi", "four, and the taxi at 18:30"
	w := plannerWorld(t, TwoOpen)
	w.interp.On(request, InterpretWork).On(answer, InterpretValues("party_size", "4", "time", "18:30"))
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(request, "Quick question")
	w.eventually("both steps to wait", func() bool { return w.openObligations() == 2 })

	if facts := w.askedFacts(); len(facts) != 1 || !slices.Equal(fieldsOf(facts[0]), []string{"party_size", "time"}) {
		t.Fatalf("the person is asked once, for both values: %v", facts)
	}
	goal := w.str(`SELECT goal_id FROM robotelos_engine_runs`)

	c.say(answer, "Done:")
	w.achieved()
	if got := w.str(`SELECT goal_id FROM robotelos_engine_runs`); got != goal || w.count(`SELECT count(*) FROM robotelos_goals`) != 1 {
		t.Errorf("the answer did not go on with the Goal that was adopted")
	}
	if got := w.opInput("reserve"); got != `{"date":"2030-06-15","party_size":4,"time":"19:00"}` {
		t.Errorf("the table was sent with %s", got)
	}
	if got := w.opInput("taxi"); got != `{"date":"2030-06-15","time":"18:30"}` {
		t.Errorf("the taxi was sent with %s", got)
	}
	if n, _ := w.rest.Counts(); n != 1 {
		t.Errorf("%d tables, want 1", n)
	}
	if n, _ := w.taxi.Counts(); n != 1 {
		t.Errorf("%d taxis, want 1", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'm%'`); n != 1 {
		t.Errorf("%d planning calls: the answer is not planned again", n)
	}
}

// The person answers one part now and the other later: the part that is answered is taken, the other is asked again, alone, and nothing is
// sent until the plan is complete, so that the person can still change their mind about any step.
func TestAPartOfTheQuestionCanBeAnsweredFirst(t *testing.T) {
	const request, first, second = "Book a table at 19:00 and a taxi", "four people", "the taxi at 18:30"
	w := plannerWorld(t, TwoOpen)
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("state:\n%s\nasked: %v", w.liveState(), w.askedFacts())
		}
	})
	w.interp.On(request, InterpretWork).On(first, InterpretValues("party_size", "4")).On(second, InterpretValues("time", "18:30"))
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(request, "Quick question")
	w.eventually("both steps to wait", func() bool { return w.openObligations() == 2 })

	if err := c.conv.Send(w.ctx, first); err != nil {
		t.Fatal(err)
	}
	w.eventually("the first part to be taken", func() bool { return w.openObligations() == 1 })
	time.Sleep(300 * time.Millisecond)
	if n, _ := w.rest.Counts(); n != 0 {
		t.Errorf("the table was reserved (%d) before the plan was complete", n)
	}
	if n, _ := w.taxi.Counts(); n != 0 {
		t.Errorf("the taxi was booked (%d) before its time was given", n)
	}
	w.eventually("the person to be asked for what is still missing", func() bool {
		facts := w.askedFacts()
		return len(facts) == 2 && slices.Equal(fieldsOf(facts[1]), []string{"time"})
	})

	if err := c.conv.Send(w.ctx, second); err != nil {
		t.Fatal(err)
	}
	w.achieved()
	if got := w.opInput("reserve"); got != `{"date":"2030-06-15","party_size":4,"time":"19:00"}` {
		t.Errorf("the table was sent with %s", got)
	}
	if n, _ := w.taxi.Counts(); n != 1 {
		t.Errorf("%d taxis, want 1", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_goals`); n != 1 {
		t.Errorf("%d goals, want 1", n)
	}
}

// Two steps of one capability that ask for the same field: the field name alone does not say which is meant, so the interpreter is
// told the step as well and the answer names it.
func TestTwoStepsThatAskForTheSameFieldAreToldApart(t *testing.T) {
	const request, answer = "Book tables at 19:00 and at 21:00", "two early, five late"
	w := plannerWorld(t, TwoTables)
	w.interp.On(request, InterpretWork).On(answer, InterpretValues("early.party_size", "2", "late.party_size", "5"))
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(request, "Quick question")
	w.eventually("both steps to wait", func() bool { return w.openObligations() == 2 })

	c.say(answer, "Done:")
	w.achieved()
	var told []string
	for _, fields := range w.interp.OpenFields() {
		for _, f := range fields {
			told = append(told, f.Field)
		}
	}
	for _, want := range []string{"early.party_size", "late.party_size"} {
		if !slices.Contains(told, want) {
			t.Errorf("the interpreter was told %v: it must name %s", told, want)
		}
	}
	if got := w.opInput("early"); got != `{"date":"2030-06-15","party_size":2,"time":"19:00"}` {
		t.Errorf("the early table was sent with %s", got)
	}
	if got := w.opInput("late"); got != `{"date":"2030-06-15","party_size":5,"time":"21:00"}` {
		t.Errorf("the late table was sent with %s", got)
	}
	if n, _ := w.rest.Counts(); n != 2 {
		t.Errorf("%d tables, want 2", n)
	}
}

// A value goes only to the step that asked for it, whichever order the steps are in. The tree runs the steps in the order of the plan, so
// a step whose own answer is in still waits behind the one before it: it is answered, and nothing is sent until its turn comes. (Steps
// that do not depend on each other do not run side by side: that is a feature the Behavior Tree does not have yet.)
func TestAnAnswerGoesOnlyToTheStepThatAskedForItAndTheStepsKeepTheirOrder(t *testing.T) {
	const request, answer, rest = "Book tables at 19:00 and at 21:00", "five for the late one", "two for the early one"
	w := plannerWorld(t, TwoTables)
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("state:\n%s\nasked: %v", w.liveState(), w.askedFacts())
		}
	})
	w.interp.On(request, InterpretWork).On(answer, InterpretValues("late.party_size", "5")).On(rest, InterpretValues("party_size", "2")) // one question is open now, so its field needs no step
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(request, "Quick question")
	w.eventually("both steps to wait", func() bool { return w.openObligations() == 2 })

	if err := c.conv.Send(w.ctx, answer); err != nil {
		t.Fatal(err)
	}
	w.eventually("the late step to be answered", func() bool { return w.openObligations() == 1 })
	if got := w.str(`SELECT task_key FROM robotelos_engine_waits WHERE kind = 'INPUT' AND status = 'OPEN'`); got != "early" {
		t.Errorf("the step that still waits is %q, want early", got)
	}
	time.Sleep(300 * time.Millisecond)
	if n, _ := w.rest.Counts(); n != 0 {
		t.Errorf("%d tables were reserved while the first step still waits: the steps keep the order of the plan", n)
	}

	if err := c.conv.Send(w.ctx, rest); err != nil {
		t.Fatal(err)
	}
	w.achieved()
	if got := w.opInput("early"); got != `{"date":"2030-06-15","party_size":2,"time":"19:00"}` {
		t.Errorf("the early table was sent with %s", got)
	}
	if got := w.opInput("late"); got != `{"date":"2030-06-15","party_size":5,"time":"21:00"}` {
		t.Errorf("the late table was sent with %s", got)
	}
}

// The plan itself says which step waits and for what: the tree holds the step back from what the plan says, and the answer is a plan in
// which nothing is open. What may not be sent is decided there, and not by a record beside the plan.
func TestThePlanSaysWhichStepWaitsAndTheAnswerClearsIt(t *testing.T) {
	const request, answer = "Book a table at 19:00 and a taxi", "four, and the taxi at 18:30"
	w := plannerWorld(t, TwoOpen)
	w.interp.On(request, InterpretWork).On(answer, InterpretValues("party_size", "4", "time", "18:30"))
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(request, "Quick question")
	w.eventually("both steps to wait", func() bool { return w.openObligations() == 2 })

	open := func() string {
		return w.str(`SELECT string_agg(s->>'key' || ':' || coalesce((s->'open')::text, 'none'), ',' ORDER BY s->>'key')
		                FROM robotelos_engine_runs, json_array_elements(plan->'steps') s`)
	}
	if got := open(); got != `reserve:["party_size"],taxi:["time"]` {
		t.Errorf("the adopted plan marks the steps that wait: %s", got)
	}
	c.say(answer, "Done:")
	w.achieved()
	if got := open(); got != `reserve:none,taxi:none` {
		t.Errorf("the plan after the answer has nothing open: %s", got)
	}
}

// An answer the engine refuses is not lost in silence: the person is told and asked again. The refusal comes after the agent has taken
// the turn (the engine decides what the capability's contract allows), so without this the person heard "on it" and nothing more, and the
// question stayed open until it lapsed.
func TestAnAnswerTheEngineRefusesIsReportedAndTheQuestionIsAskedAgain(t *testing.T) {
	const request, tooMany, change = "Book a table at 19:00 and a taxi at 19:00", "ninety nine people", "four, and the taxi at soon"
	w := plannerWorld(t, TableOpenTaxiKnown)
	w.interp.On(request, InterpretWork).On(tooMany, InterpretValues("party_size", "99")).On(change, InterpretValues("party_size", "4", "taxi.time", "soon"))
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(request, "Quick question")
	w.eventually("the table to wait", func() bool { return w.openObligations() == 1 })
	asked := len(w.askedFacts())

	for i, say := range []string{tooMany, change} {
		if err := c.conv.Send(w.ctx, say); err != nil {
			t.Fatal(err)
		}
		want := asked + 1
		w.eventually("the engine to refuse the answer and the person to be asked again", func() bool {
			return w.count(`SELECT count(*) FROM robotelos_engine_commands WHERE kind = 'ANSWER' AND status = 'REJECTED'`) == i+1 && len(w.askedFacts()) >= want
		})
		asked = len(w.askedFacts())
		if got := w.openObligations(); got != 1 {
			t.Errorf("after %q: %d open obligations, want 1: the person can answer again", say, got)
		}
	}
	if n, inv := w.rest.Counts(); n != 0 || inv != 0 {
		t.Errorf("the provider was called (%d, %d)", n, inv)
	}
}

// Found by the edge cases against a real model: "never mind" while a step waited for a value stopped the run and gave up the Goal, but the
// question stayed open, because stopping closed the approvals of the run and not the questions of its steps. The agent went on telling
// the interpreter that a question was open, for a run that did not exist.
func TestForgettingItWhileAQuestionIsOpenClosesTheQuestion(t *testing.T) {
	const request, forget = "Book a table for two at 19:00", "never mind, forget it"
	w := plannerWorld(t, GuessedParty)
	w.interp.On(forget, InterpretCancel)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(request, "Quick question")
	w.eventually("the step to wait", func() bool { return w.openObligations() == 1 })

	c.say(forget, "")
	w.eventually("the run to end as cancelled", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	if got := w.str(`SELECT status FROM robotelos_engine_waits WHERE kind = 'INPUT'`); got != "CANCELLED" {
		t.Errorf("the question is %s, want CANCELLED: nobody is waiting for an answer to it", got)
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ABANDONED" {
		t.Errorf("goal status %s, want ABANDONED", got)
	}
	account, conversation := w.str(`SELECT account_id FROM robotelos_engine_runs`), w.str(`SELECT conversation_id FROM robotelos_engine_runs`)
	if open, err := engine.OpenObligations(w.ctx, w.appDB(), account, conversation); err != nil || len(open) != 0 {
		t.Errorf("the agent still sees %d open questions: %v", len(open), err)
	}
	if n, inv := w.rest.Counts(); n != 0 || inv != 0 {
		t.Errorf("the provider was called (%d, %d)", n, inv)
	}
}

// A report that no model can write is given up after a few tries: it does not go on for ever, and it does not keep the model busy so that
// another conversation's request waits (found with a real model: a stop report rejected on every try was tried again every second, 126 times,
// and the next request never got its planner call). A report that asks does not pause the run (design-lost-question.md, L1b): the run
// sleeps on its question, which is marked untold and stays listed, so that the person's next message carries it.
func TestAReportThatCannotBeWrittenIsGivenUpAndDoesNotStarveOthers(t *testing.T) {
	const first, second = "Book a table for two at 19:00", "Book a table for two at 19:00 please, tonight"
	w := plannerWorld(t, GuessedParty, ReserveAnswer)
	w.narr.FailFor(narrator.KindPlanNeedsInput) // the question about the number of people can never be written
	w.interp.On(first, InterpretWork).On(second, InterpretWork)
	w.start(w.engine("engine-1", engine.Hooks{}))

	one := w.converse()
	if err := one.conv.Send(w.ctx, first); err != nil {
		t.Fatal(err)
	}
	w.eventually("the report to be given up", func() bool {
		return w.str(`SELECT coalesce(max(state), '') FROM robotelos_engine_operations WHERE op_key = 'r/ask/open'`) == "FAILED"
	})
	if n := w.count(`SELECT attempt FROM robotelos_engine_operations WHERE op_key = 'r/ask/open'`); n < 2 || n > engine.MaxReportAttempts {
		t.Errorf("the report was tried %d times, want from 2 to %d", n, engine.MaxReportAttempts)
	}
	if got := w.str(`SELECT error FROM robotelos_engine_operations WHERE op_key = 'r/ask/open'`); !strings.Contains(got, "given up after") {
		t.Errorf("the report failed with %q, want it given up", got)
	}
	w.wantUntold()

	other := w.converse()
	other.say(second, "Done:")
	w.achieved()
	// The first run still sleeps on its question: nothing paused it in the meantime, and nothing asked it twice.
	w.wantUntold()
}

// wantUntold asserts the state of a question whose report gave up (L1b): the run is RUNNING, the question OPEN and untold, the agent
// still lists it, and the engine made no second report that asks.
func (w *world) wantUntold() {
	w.t.Helper()
	// Give the engine a few passes after the report failed: a run that is paused in one of them is caught.
	time.Sleep(300 * time.Millisecond)
	run := w.str(`SELECT run_id FROM robotelos_engine_operations WHERE op_key = 'r/ask/open'`)
	if got := w.str(`SELECT status || ':' || coalesce(pause_reason, '') FROM robotelos_engine_runs WHERE run_id = $1`, run); got != "RUNNING:" {
		w.t.Errorf("the run is %q, want it RUNNING: a question that could not be told is no reason to stop", got)
	}
	if got := w.str(`SELECT status || ':' || (untold_since IS NOT NULL)::text FROM robotelos_engine_waits WHERE run_id = $1 AND kind = 'INPUT'`, run); got != "OPEN:true" {
		w.t.Errorf("the question is %q, want it OPEN and untold", got)
	}
	account, conversation := w.str(`SELECT account_id FROM robotelos_engine_runs WHERE run_id = $1`, run), w.str(`SELECT conversation_id FROM robotelos_engine_runs WHERE run_id = $1`, run)
	if open, err := engine.OpenObligations(w.ctx, w.appDB(), account, conversation); err != nil || len(open) != 1 || open[0].UntoldSince.IsZero() {
		w.t.Errorf("the agent sees %+v, %v; want the one question, untold", open, err)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE run_id = $1 AND op_key LIKE 'r/ask/%'`, run); n != 1 {
		w.t.Errorf("%d reports that ask, want 1: the question is not asked again by the engine", n)
	}
}
