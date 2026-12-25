//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
)

// An answer and a change in one sentence (docs/architecture/robotelos-agent/DESIGN-TASK-CONTRACT.md): "four people, and make the taxi
// 18:30". The answer fills the open value; the change is a value of a step that has not started, and it goes the same checked way: in the
// same decision and the same plan revision, against the capability's contract, and if any part is refused nothing is applied.

// answerWithChanges is the answer of a person together with changes, named "step.field".
func (w *world) answerWithChanges(account, conversation string, o engine.Obligation, by, event string, values, changes map[string]string) (engine.ObligationAnswerReceipt, error) {
	w.t.Helper()
	vals, chg := map[string]json.RawMessage{}, map[string]json.RawMessage{}
	for k, v := range values {
		vals[k] = json.RawMessage(v)
	}
	for k, v := range changes {
		chg[k] = json.RawMessage(v)
	}
	return engine.AnswerObligation(w.ctx, w.appDB(), engine.ObligationAnswerRequest{
		AccountID: account, ConversationID: conversation, TriggerEventID: event, ObligationID: o.ID, Version: o.Version, By: by, Values: vals, Changes: chg,
	})
}

func TestAnAnswerCanCarryAChangeToAStepThatHasNotStarted(t *testing.T) {
	const request, answer = "Book a table at 19:00 and a taxi at 19:00", "four people, and make the taxi 18:30"
	w := plannerWorld(t, TableOpenTaxiKnown)
	w.interp.On(request, InterpretWork).On(answer, InterpretValues("party_size", "4", "taxi.time", "18:30"))
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(request, "Quick question")
	w.eventually("the table to wait", func() bool { return w.openObligations() == 1 })

	c.say(answer, "Done:")
	w.achieved()
	var known []interaction.KnownField
	for _, ks := range w.interp.OpenKnown() {
		known = append(known, ks...)
	}
	if !slices.ContainsFunc(known, func(k interaction.KnownField) bool { return k.Field == "taxi.time" && k.Now == "19:00" }) {
		t.Errorf("the interpreter was told %+v: it must offer the taxi's time, as it is now", known)
	}
	if got := w.opInput("reserve"); got != `{"date":"2030-06-15","party_size":4,"time":"19:00"}` {
		t.Errorf("the table was sent with %s", got)
	}
	if got := w.opInput("taxi"); got != `{"date":"2030-06-15","time":"18:30"}` {
		t.Errorf("the taxi was sent with %s: the change must reach it", got)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_plan_revisions WHERE revision = 2`); n != 1 {
		t.Errorf("%d plan revisions for the answer and the change, want 1: they are one decision", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'm%'`); n != 1 {
		t.Errorf("%d planning calls: a change is not planned again", n)
	}
}

func TestAChangeThatIsRefusedRefusesTheWholeAnswerAndChangesNothing(t *testing.T) {
	cases := []struct {
		name    string
		changes map[string]string
		outcome string
	}{
		{"a value outside the capability's contract", map[string]string{"taxi.time": `"soon"`}, "ANSWER_INVALID"},
		{"a step that does not exist", map[string]string{"ghost.time": `"18:30"`}, "ANSWER_CHANGE_REFUSED"},
		{"a field the step does not have", map[string]string{"taxi.colour": `"red"`}, "ANSWER_CHANGE_REFUSED"},
		{"a name without a step", map[string]string{"time": `"18:30"`}, "ANSWER_CHANGE_REFUSED"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := plannerWorld(t, TableOpenTaxiKnown)
			w.interp.On("Book a table at 19:00 and a taxi at 19:00", InterpretWork)
			w.start(w.engine("engine-1", engine.Hooks{}))
			c := w.converse()
			c.say("Book a table at 19:00 and a taxi at 19:00", "Quick question")
			account, conversation, starter, o := w.waiting()

			_, err := w.answerWithChanges(account, conversation, o, starter, "evt_c2", map[string]string{"party_size": "4"}, tc.changes)
			if errors.Is(err, engine.ErrChangeRefused) {
				// The application refuses what it can see without the plan, such as a name without a step: nothing is recorded.
				if n := w.count(`SELECT count(*) FROM robotelos_engine_commands WHERE kind = 'ANSWER'`); n != 0 {
					t.Errorf("%d commands recorded for a refused change", n)
				}
			} else {
				if err != nil {
					t.Fatalf("the answer gave %v", err)
				}
				w.eventually("the engine to refuse the command", func() bool {
					return w.str(`SELECT status || ':' || outcome FROM robotelos_engine_commands WHERE kind = 'ANSWER'`) == "REJECTED:"+tc.outcome
				})
			}
			if got := w.str(`SELECT status FROM robotelos_engine_waits WHERE kind = 'INPUT'`); got != "OPEN" {
				t.Errorf("the obligation is %s, want OPEN: the answer is refused with the change", got)
			}
			if n := w.count(`SELECT count(*) FROM robotelos_engine_plan_revisions`); n != 0 {
				t.Errorf("%d plan revisions: a refused answer changes nothing", n)
			}
			if n, inv := w.rest.Counts(); n != 0 || inv != 0 {
				t.Errorf("the provider was called (%d, %d)", n, inv)
			}
		})
	}
}

func TestAValueNobodyAskedAboutIsDropped(t *testing.T) {
	const request, answer = "Book a table at 19:00 and a taxi at 19:00", "four people, and a ghost at 18:30"
	w := plannerWorld(t, TableOpenTaxiKnown)
	w.interp.On(request, InterpretWork).On(answer, InterpretValues("party_size", "4", "ghost.time", "18:30"))
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(request, "Quick question")
	w.eventually("the table to wait", func() bool { return w.openObligations() == 1 })

	c.say(answer, "Done:")
	w.achieved()
	if got := w.opInput("taxi"); got != `{"date":"2030-06-15","time":"19:00"}` {
		t.Errorf("the taxi was sent with %s: a value for a step that does not exist changes nothing", got)
	}
}

// Found by the edge cases against a real model: "four people, but make it 20:00". The table that waits for its number is also the step whose
// time is to change, and the interpreter was not offered that time, because steps that wait were left out. It wrote a change of the work
// instead, and the table went out at 19:00.
func TestAnAnswerCanChangeAnotherValueOfTheStepItAnswers(t *testing.T) {
	const request, answer = "Book a table at 19:00 and a taxi at 19:00", "four people, but make it 20:00"
	w := plannerWorld(t, TableOpenTaxiKnown)
	w.interp.On(request, InterpretWork).On(answer, InterpretValues("party_size", "4", "reserve.time", "20:00"))
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(request, "Quick question")
	w.eventually("the table to wait", func() bool { return w.openObligations() == 1 })

	c.say(answer, "Done:")
	w.achieved()
	var known []string
	for _, ks := range w.interp.OpenKnown() {
		for _, k := range ks {
			known = append(known, k.Field+"="+k.Now)
		}
	}
	for _, want := range []string{"reserve.time=19:00", "taxi.time=19:00"} {
		if !slices.Contains(known, want) {
			t.Errorf("the interpreter was offered %v: it must include %s", known, want)
		}
	}
	if slices.Contains(known, "reserve.party_size=1") {
		t.Errorf("the open value was offered for change: %v", known)
	}
	if got := w.opInput("reserve"); got != `{"date":"2030-06-15","party_size":4,"time":"20:00"}` {
		t.Errorf("the table was sent with %s", got)
	}
}

// Found by the edge cases against a real model: "the taxi at 18:15" while the plan waits for the number of people changes a value and
// answers nothing. It is made at once, the question stays open, and nothing is sent until the plan is complete; the person then answers.
func TestAChangeWithoutAnAnswerIsMadeAndTheQuestionStaysOpen(t *testing.T) {
	const request, change, answer = "Book a table at 19:00 and a taxi at 19:00", "make the taxi 18:30", "four people"
	w := plannerWorld(t, TableOpenTaxiKnown)
	w.interp.On(request, InterpretWork).On(change, InterpretValues("taxi.time", "18:30")).On(answer, InterpretValues("party_size", "4"))
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(request, "Quick question")
	w.eventually("the table to wait", func() bool { return w.openObligations() == 1 })

	if err := c.conv.Send(w.ctx, change); err != nil {
		t.Fatal(err)
	}
	w.eventually("the change to be made", func() bool {
		return w.str(`SELECT coalesce(max(status || ':' || outcome), '') FROM robotelos_engine_commands WHERE kind = 'CHANGE'`) == "APPLIED:CHANGED"
	})
	if got := w.openObligations(); got != 1 {
		t.Errorf("%d open obligations, want 1: a change does not answer the question", got)
	}
	if n, inv := w.rest.Counts(); n != 0 || inv != 0 {
		t.Errorf("the provider was called (%d, %d) before the plan was complete", n, inv)
	}

	c.say(answer, "Done:")
	w.achieved()
	if got := w.opInput("taxi"); got != `{"date":"2030-06-15","time":"18:30"}` {
		t.Errorf("the taxi was sent with %s: the change must have reached it", got)
	}
	if got := w.opInput("reserve"); got != `{"date":"2030-06-15","party_size":4,"time":"19:00"}` {
		t.Errorf("the table was sent with %s", got)
	}
}

// A change that cannot be made is told to the person, who is asked again; nothing is changed.
func TestAChangeThatCannotBeMadeIsReportedAndChangesNothing(t *testing.T) {
	const request, change = "Book a table at 19:00 and a taxi at 19:00", "make the taxi soon"
	w := plannerWorld(t, TableOpenTaxiKnown)
	w.interp.On(request, InterpretWork).On(change, InterpretValues("taxi.time", "soon"))
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(request, "Quick question")
	w.eventually("the table to wait", func() bool { return w.openObligations() == 1 })
	asked := len(w.askedFacts())

	if err := c.conv.Send(w.ctx, change); err != nil {
		t.Fatal(err)
	}
	w.eventually("the engine to refuse the change and the person to be asked again", func() bool {
		return w.str(`SELECT coalesce(max(status || ':' || outcome), '') FROM robotelos_engine_commands WHERE kind = 'CHANGE'`) == "REJECTED:ANSWER_INVALID" && len(w.askedFacts()) > asked
	})
	if n := w.count(`SELECT count(*) FROM robotelos_engine_plan_revisions`); n != 0 {
		t.Errorf("%d plan revisions: a refused change changes nothing", n)
	}
}

// While a question is open a change of the work is not planned again: the plan waits as a whole, and the values are changed by name.
// A model that writes AMEND_WORK for such a turn (measured: qwen3:8b, for "four people" itself) is not obeyed; the question is asked again.
func TestAChangeOfTheWorkWhileAQuestionIsOpenIsNotPlannedAgain(t *testing.T) {
	const request, vague = "Book a table at 19:00 and a taxi at 19:00", "actually something different"
	w := plannerWorld(t, TableOpenTaxiKnown)
	w.interp.On(request, InterpretWork).On(vague, InterpretAmend)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(request, "Quick question")
	w.eventually("the table to wait", func() bool { return w.openObligations() == 1 })
	asked := len(w.askedFacts())

	c.say(vague, "Quick question")
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands WHERE kind = 'REPLAN'`); n != 0 {
		t.Errorf("%d replan commands: the plan waits as a whole and is not planned again", n)
	}
	if after := len(w.askedFacts()); after != asked+1 {
		t.Errorf("the person was asked %d times after it, want %d", after, asked+1)
	}
}

// Found by the edge cases against a real model: for "four, no wait, five" qwen3:8b wrote AMEND_WORK and put the value on it. While a
// question is open those values are the person's answer; the plan is not planned again.
func TestValuesWrittenOnAnAmendmentAnswerTheQuestion(t *testing.T) {
	const request, answer = "Book a table at 19:00 and a taxi at 19:00", "four, no wait, five"
	const amendWithValues = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"AMEND_WORK","values":[{"field":"party_size","value":"5"}]}]}`
	w := plannerWorld(t, TableOpenTaxiKnown)
	w.interp.On(request, InterpretWork).On(answer, amendWithValues)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(request, "Quick question")
	w.eventually("the table to wait", func() bool { return w.openObligations() == 1 })

	c.say(answer, "Done:")
	w.achieved()
	if got := w.opInput("reserve"); got != `{"date":"2030-06-15","party_size":5,"time":"19:00"}` {
		t.Errorf("the table was sent with %s", got)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands WHERE kind = 'REPLAN'`); n != 0 {
		t.Errorf("%d replan commands: the plan was planned again", n)
	}
}
