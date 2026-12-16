//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// Slice 1, step C (docs/architecture/robotelos-agent/DESIGN-TASK-CONTRACT.md, section 3): a plan with a value the person did not
// give is adopted, with the Goal, and the step waits for its input. The old behaviour (a question before any plan) is the
// default and is covered by planner_test.go.

func TestAPlanWithAnOpenSlotIsAdoptedAndTheStepWaitsForItsInput(t *testing.T) {
	w := plannerWorld(t, GuessedParty)
	w.start(w.engine("engine-1", engine.Hooks{}))
	said := w.ask("Book a table for two at 19:00", "Quick question")
	if !strings.Contains(said[len(said)-1], "party") && !strings.Contains(said[len(said)-1], "Quick question") {
		t.Errorf("the person is asked about the open value: %q", said)
	}

	w.eventually("the Goal exists and the step waits", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACTIVE'`) == 1 &&
			w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'INPUT' AND status = 'OPEN'`) == 1
	})
	if got := w.str(`SELECT status FROM robotelos_engine_runs`); got != "RUNNING" {
		t.Errorf("the run is %s: it waits for the answer and does not end", got)
	}
	if got := w.str(`SELECT task_key FROM robotelos_engine_waits WHERE kind = 'INPUT'`); got != "reserve" {
		t.Errorf("the question belongs to the step %q, want reserve", got)
	}
	if got := w.count(`SELECT version FROM robotelos_engine_waits WHERE kind = 'INPUT'`); got != 1 {
		t.Errorf("the question starts at version %d, want 1", got)
	}
	if n, inv := w.rest.Counts(); n != 0 || inv != 0 {
		t.Errorf("the provider was called (%d, %d): a step with an open slot sends nothing", n, inv)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`); n != 0 {
		t.Errorf("%d operations of the plan exist: none may be made for a step that waits", n)
	}
	asks, _ := w.needsInput()["ask"].([]any)
	if len(asks) != 1 {
		t.Fatalf("the narrator is told what is asked: %v", asks)
	}
	if a, _ := asks[0].(map[string]any); a["field"] != "party_size" || a["capability"] != "restaurant.reserve" {
		t.Errorf("the narrator is given the field and the capability: %v", a)
	}
	// The step is the engine's business, not the narrator's: it is in the obligation itself.
	payload := w.str(`SELECT payload::text FROM robotelos_engine_waits WHERE kind = 'INPUT'`)
	if !strings.Contains(payload, `"step":"reserve"`) || !strings.Contains(payload, `"field":"party_size"`) {
		t.Errorf("the obligation records the step and the field it waits for: %s", payload)
	}
}

// waiting returns the account, the conversation and the starter of the one run, and its one open obligation.
func (w *world) waiting() (account, conversation, starter string, o engine.Obligation) {
	w.t.Helper()
	w.eventually("the step to wait for its input", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'INPUT' AND status = 'OPEN' AND task_key <> ''`) == 1
	})
	account = w.str(`SELECT account_id FROM robotelos_engine_runs`)
	conversation = w.str(`SELECT conversation_id FROM robotelos_engine_runs`)
	starter = w.str(`SELECT request->'origin'->>'Subject' FROM robotelos_engine_runs`)
	obs, err := engine.OpenObligations(w.ctx, w.appDB(), account, conversation)
	if err != nil || len(obs) != 1 {
		w.t.Fatalf("open obligations = %v, %v", obs, err)
	}
	return account, conversation, starter, obs[0]
}

func (w *world) answer(account, conversation string, o engine.Obligation, by, event string, version int, values map[string]string) (engine.ObligationAnswerReceipt, error) {
	w.t.Helper()
	vals := map[string]json.RawMessage{}
	for k, v := range values {
		vals[k] = json.RawMessage(v)
	}
	return engine.AnswerObligation(w.ctx, w.appDB(), engine.ObligationAnswerRequest{
		AccountID: account, ConversationID: conversation, TriggerEventID: event, ObligationID: o.ID, Version: version, By: by, Values: vals,
	})
}

// D1: the answer fills the step, the same Goal goes on, and what was asked is sent once, with the person's value.
func TestAnAnswerFillsTheStepAndTheSameGoalGoesOn(t *testing.T) {
	w := plannerWorld(t, GuessedParty)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask("Book a table for two at 19:00", "Quick question")
	account, conversation, starter, o := w.waiting()
	goal := w.str(`SELECT goal_id FROM robotelos_engine_runs`)

	if _, err := w.answer(account, conversation, o, starter, "evt_answer_1", o.Version, map[string]string{"party_size": "4"}); err != nil {
		t.Fatalf("the answer was refused: %v", err)
	}
	w.eventually("the Goal to be achieved", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 1
	})
	if n := w.count(`SELECT count(*) FROM robotelos_goals`); n != 1 || w.str(`SELECT goal_id FROM robotelos_engine_runs`) != goal {
		t.Errorf("%d goals: the answer must go on with the Goal that was adopted, %s", n, goal)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_runs`); n != 1 {
		t.Errorf("%d runs: the answer does not start another planning run", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'm%'`); n != 1 {
		t.Errorf("%d planning calls: the answer is not planned again", n)
	}
	input := w.str(`SELECT input::text FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`)
	if !strings.Contains(input, `"party_size":4`) || strings.Contains(input, `"party_size":1`) {
		t.Errorf("the step was sent with %s: it must carry the person's value and not the planner's placeholder", input)
	}
	if n, _ := w.rest.Counts(); n != 1 {
		t.Errorf("%d reservations took effect, want exactly 1", n)
	}
	if got := w.str(`SELECT status FROM robotelos_engine_waits WHERE kind = 'INPUT'`); got != "RESOLVED" {
		t.Errorf("the obligation is %s, want RESOLVED", got)
	}
	if got := w.str(`SELECT status || ':' || outcome FROM robotelos_engine_commands WHERE kind = 'ANSWER'`); got != "APPLIED:ANSWERED" {
		t.Errorf("the command ended as %s", got)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_plan_revisions WHERE revision = 2`); n != 1 {
		t.Errorf("%d plan revisions with the filled step, want 1", n)
	}
}

// D2, in the fixture lane: the person answers in the conversation, the interpreter is told which value is asked for and proposes
// the value, and the step goes on with the same Goal. The words-to-value step is measured against a real model in
// models/live_interpreter_test.go, because a fixture can only show that the code reads what a fixture says.
func TestAnAnswerInTheConversationFillsTheStep(t *testing.T) {
	w := plannerWorld(t, GuessedParty)
	w.interp.On("four people please", InterpretAnswerFour)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two at 19:00", "Quick question")
	said := c.say("four people please", "Done:")
	if len(said) == 0 {
		t.Fatal("the agent said nothing")
	}
	w.eventually("the Goal to be achieved", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 1
	})
	if n := w.count(`SELECT count(*) FROM robotelos_goals`); n != 1 {
		t.Errorf("%d goals, want 1", n)
	}
	if got := w.model.Calls(); got != 1 {
		t.Errorf("the planner was asked %d times: an answer is not planned again", got)
	}
	if input := w.str(`SELECT input::text FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`); !strings.Contains(input, `"party_size":4`) {
		t.Errorf("the step was sent with %s, want the person's 4 as a number", input)
	}
	if n, _ := w.rest.Counts(); n != 1 {
		t.Errorf("%d reservations took effect, want exactly 1", n)
	}
	var told []string
	for _, fields := range w.interp.OpenFields() {
		for _, f := range fields {
			told = append(told, f.Field+": "+f.Description)
		}
	}
	if !slices.Contains(told, "party_size: How many people come.") {
		t.Errorf("the interpreter was told %v: it must name the field and what it means", told)
	}
}

// Measured against a real model: qwen3:8b took a short refusal of a guess for an acknowledgement, whatever the prompt said, and the
// question stayed open without anyone asking again. No word list in the code decides this: a turn that is not an answer, a request, a
// change or a stop leaves the question open and the person hears it again with the reply. The interpreter here is scripted to make the
// same mistake.
func TestATurnThatIsNoAnswerLeavesTheQuestionOpenAndItIsAskedAgain(t *testing.T) {
	w := plannerWorld(t, MaybeTwo)
	w.interp.On("no", `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ACKNOWLEDGEMENT"}]}`)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two at 19:00", "Quick question")
	_, _, _, o := w.waiting()
	if len(o.Asks) != 1 || o.Asks[0].Reason != "CONFIRM" || string(o.Asks[0].Assumed) != "2" {
		t.Fatalf("the question offers a guess to confirm: %+v", o.Asks)
	}
	asked := func() int {
		n := 0
		for _, r := range w.narr.Requests() {
			for _, f := range r.Facts {
				if f.Kind == "plan.needs_input" {
					n++
				}
			}
		}
		return n
	}
	before := asked()
	c.say("no", "Quick question")
	if after := asked(); after != before+1 {
		t.Errorf("the narrator was given %d questions after the refusal, want %d: the person is asked again", after, before+1)
	}
	if got := w.str(`SELECT status FROM robotelos_engine_waits WHERE kind = 'INPUT'`); got != "OPEN" {
		t.Errorf("the obligation is %s, want OPEN", got)
	}
	if n, inv := w.rest.Counts(); n != 0 || inv != 0 {
		t.Errorf("the provider was called (%d, %d): a no sends nothing", n, inv)
	}
}

// A question that is not answered in time ends the run, as an approval does, and the person is told that nothing was sent. The step
// must not go on with the planner's placeholder because its question lapsed.
func TestAQuestionThatLapsesEndsTheRunAndSendsNothing(t *testing.T) {
	w := plannerWorld(t, GuessedParty)
	w.inputTTL = time.Second
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask("Book a table for two at 19:00", "Quick question")
	account, conversation, starter, o := w.waiting()

	w.eventually("the run to end as cancelled", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	if got := w.str(`SELECT status FROM robotelos_engine_waits WHERE kind = 'INPUT'`); got != "EXPIRED" {
		t.Errorf("the obligation is %s, want EXPIRED", got)
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ABANDONED" {
		t.Errorf("goal status %s, want ABANDONED", got)
	}
	if n, inv := w.rest.Counts(); n != 0 || inv != 0 {
		t.Errorf("the provider was called (%d, %d): a lapsed question sends nothing, least of all a placeholder", n, inv)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`); n != 0 {
		t.Errorf("%d operations of the plan exist", n)
	}
	told := false
	for _, r := range w.narr.Requests() {
		for _, f := range r.Facts {
			if f.Kind == "work.stopped" && f.Data["reason"] == "EXPIRED" {
				told = true
			}
		}
	}
	if !told {
		t.Error("the person was not told that the work stopped because the question was not answered")
	}
	if _, err := w.answer(account, conversation, o, starter, "evt_late", o.Version, map[string]string{"party_size": "4"}); !errors.Is(err, engine.ErrObligationExpired) && !errors.Is(err, engine.ErrObligationClosed) {
		t.Errorf("a late answer = %v, want it refused as expired or closed", err)
	}
}

// The same message delivered twice is one answer and one effect.
func TestTheSameAnswerDeliveredTwiceIsOneAnswerAndOneEffect(t *testing.T) {
	w := plannerWorld(t, GuessedParty)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask("Book a table for two at 19:00", "Quick question")
	account, conversation, starter, o := w.waiting()

	first, err := w.answer(account, conversation, o, starter, "evt_answer_1", o.Version, map[string]string{"party_size": "4"})
	if err != nil || !first.Created {
		t.Fatalf("first delivery: %+v, %v", first, err)
	}
	second, err := w.answer(account, conversation, o, starter, "evt_answer_1", o.Version, map[string]string{"party_size": "4"})
	if err != nil || second.Created || second.CommandID != first.CommandID {
		t.Fatalf("second delivery must name the same command and create nothing: %+v, %v", second, err)
	}
	w.eventually("the Goal to be achieved", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 1
	})
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands WHERE kind = 'ANSWER'`); n != 1 {
		t.Errorf("%d answer commands, want 1", n)
	}
	if n, _ := w.rest.Counts(); n != 1 {
		t.Errorf("%d reservations took effect, want exactly 1", n)
	}
}

// The engine dies after it sent the step the person filled and before it recorded the result: another process goes on, and the
// reservation took effect once.
func TestACrashAfterTheFilledStepWasSentStillGivesOneEffect(t *testing.T) {
	w := plannerWorld(t, GuessedParty)
	var once sync.Once
	crashed := w.start(w.engine("engine-A", engine.Hooks{AfterDispatch: func(key string) error {
		var err error
		if strings.HasPrefix(key, "c/") {
			once.Do(func() { err = engine.ErrCrash })
		}
		return err
	}}))
	w.ask("Book a table for two at 19:00", "Quick question")
	account, conversation, starter, o := w.waiting()
	if _, err := w.answer(account, conversation, o, starter, "evt_answer_1", o.Version, map[string]string{"party_size": "4"}); err != nil {
		t.Fatalf("the answer was refused: %v", err)
	}
	if err := <-crashed; !errors.Is(err, engine.ErrCrash) {
		t.Fatalf("engine A stopped with %v", err)
	}
	w.start(w.engine("engine-B", engine.Hooks{}))
	w.eventually("the Goal to be achieved", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 1
	})
	if n, _ := w.rest.Counts(); n != 1 {
		t.Errorf("%d reservations took effect, want exactly 1", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands WHERE kind = 'ANSWER' AND status = 'APPLIED'`); n != 1 {
		t.Errorf("%d answers applied, want 1", n)
	}
}

// An answer that cannot advance the work changes nothing: the step goes on waiting and nothing is sent.
func TestAnAnswerThatCannotAdvanceTheWorkLeavesTheStepWaiting(t *testing.T) {
	cases := []struct {
		name    string
		by      func(starter string) string
		version int // 0 means the current one
		values  map[string]string
		want    error
		engine  string // the outcome the engine records when the application let the command through
	}{
		{"an older version of the question", func(s string) string { return s }, 99, map[string]string{"party_size": "4"}, engine.ErrObligationStale, ""},
		{"someone who may not answer", func(string) string { return "par_someone_else" }, 0, map[string]string{"party_size": "4"}, engine.ErrWrongResponder, ""},
		{"no value for the asked field", func(s string) string { return s }, 0, map[string]string{}, engine.ErrAnswerIncomplete, ""},
		{"a value outside the capability's contract", func(s string) string { return s }, 0, map[string]string{"party_size": "99"}, nil, "ANSWER_INVALID"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := plannerWorld(t, GuessedParty)
			w.start(w.engine("engine-1", engine.Hooks{}))
			w.ask("Book a table for two at 19:00", "Quick question")
			account, conversation, starter, o := w.waiting()
			version := tc.version
			if version == 0 {
				version = o.Version
			}
			_, err := w.answer(account, conversation, o, tc.by(starter), "evt_bad", version, tc.values)
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("the answer gave %v, want %v", err, tc.want)
			}
			if tc.engine != "" {
				if err != nil {
					t.Fatalf("the application cannot know the capability's contract and lets the command through: %v", err)
				}
				w.eventually("the engine to refuse the command", func() bool {
					return w.str(`SELECT status || ':' || outcome FROM robotelos_engine_commands WHERE kind = 'ANSWER'`) == "REJECTED:"+tc.engine
				})
			} else if n := w.count(`SELECT count(*) FROM robotelos_engine_commands WHERE kind = 'ANSWER'`); n != 0 {
				t.Errorf("%d commands recorded: a refused answer leaves no command", n)
			}
			if got := w.str(`SELECT status FROM robotelos_engine_waits WHERE kind = 'INPUT'`); got != "OPEN" {
				t.Errorf("the obligation is %s, want OPEN", got)
			}
			if n, inv := w.rest.Counts(); n != 0 || inv != 0 {
				t.Errorf("the provider was called (%d, %d)", n, inv)
			}
			if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`); n != 0 {
				t.Errorf("%d operations of the plan exist", n)
			}
		})
	}
}

// The old answer path knows only the questions that end a run. A question of a task is not its to resolve: that would
// let the step run with the planner's placeholder.
func TestTheOldAnswerPathDoesNotSeeTheQuestionOfATask(t *testing.T) {
	w := plannerWorld(t, GuessedParty)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask("Book a table for two at 19:00", "Quick question")
	account, conversation, _, _ := w.waiting()
	open, err := engine.OpenInput(w.ctx, w.appDB(), account, conversation, alice.ID)
	if err != nil || open != nil {
		t.Fatalf("OpenInput = %+v, %v: the question of a task is not an open question of the conversation", open, err)
	}
}
