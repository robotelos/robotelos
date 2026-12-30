//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/internal/suites/scenarios"
)

// Issue #522, part 3a, against the database: the goal agent's reply that asks a guessed value again carries the key of the guess only
// when the message asks for it (NEEDS_INPUT), both for the open question asked with any turn and for what a partial answer left open.

// guessWaiting seeds the conversation, a run of the owner, and the open question of its step "book": a guessed time to confirm and a
// missing name. It returns the world and the key of the guess.
func guessWaiting(t *testing.T) (*spokenWorld, string) {
	t.Helper()
	w := &spokenWorld{lineageWorld: newLineageWorld(t)}
	w.seed(t, "conv_b", "")
	runID, _, err := engine.Submit(t.Context(), w.app, engine.Request{
		AgentID: "agent", AccountID: "acct_1", ConversationID: "conv_b", TriggerEventID: "evt_b", Text: "book a taxi", Origin: engine.Origin{Principal: "par_owner"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.admin.ExecContext(t.Context(), `UPDATE robotelos_engine_runs SET status = 'RUNNING' WHERE run_id = $1`, runID); err != nil {
		t.Fatal(err)
	}
	const wait = "wait_guess"
	payload := `{"ask":[{"step":"book","capability":"taxi.book","field":"time","reason":"CONFIRM","assumed": "18:30 & later" },` +
		`{"step":"book","capability":"taxi.book","field":"name","reason":"MISSING"}],"round":1}`
	if _, err := w.admin.ExecContext(t.Context(), `
		INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at, task_key, version, responders)
		VALUES ($2, 'acct_1', 'conv_b', $1, 'INPUT', 'book a taxi', $3, 1, now() + interval '1 hour', 'book', 1, '{par_owner}')`, runID, wait, payload); err != nil {
		t.Fatal(err)
	}
	w.runID, w.waitID = runID, wait
	return w, engine.ConfirmationKey(wait, "time", json.RawMessage(`"18:30 \u0026 later"`))
}

func guessAgent(w *spokenWorld, interp *scenarios.ScriptedInterpreter, asks, quote bool) *Agent {
	return &Agent{
		Conversations: w.st, DB: w.app, AgentID: "concierge",
		Interpreter: &interaction.Interpreter{Model: interp},
		Narrator:    &narrator.Narrator{Model: askingModel{asks: asks, quoteAll: quote}},
	}
}

// (a) A turn that does not answer hears the open question again: the reply carries the key only when it asks for the values.
func TestTheOpenQuestionAskedAgainCarriesTheKeyOnlyWhenItAsks(t *testing.T) {
	for _, c := range []struct {
		name        string
		asks, quote bool
	}{{"the reply asks and states the guess", true, true}, {"the reply asks without the guess", true, false}, {"the reply does not ask", false, false}} {
		t.Run(c.name, func(t *testing.T) {
			w, key := guessWaiting(t)
			interp := scenarios.NewScriptedInterpreter().On("hello", scenarios.InterpretChat())
			turn, err := guessAgent(w, interp, c.asks, c.quote).Reply(t.Context(), w.say(t, message(t, "hello", "")))
			if err != nil {
				t.Fatalf("Reply: %v", err)
			}
			var want []string
			if c.asks && c.quote {
				want = []string{key}
			}
			if turn.Silent || !slices.Equal(turn.AsksConfirmation, want) {
				t.Fatalf("turn %+v, want keys %v", turn, want)
			}
		})
	}
}

// (b) A partial answer that gives the name leaves the guessed time open (fact n1): the reply carries its key only when it asks.
func TestThePartialAnswerReplyCarriesTheKeyOnlyWhenItAsks(t *testing.T) {
	for _, c := range []struct {
		name        string
		asks, quote bool
	}{{"the reply asks and states the guess", true, true}, {"the reply asks without the guess", true, false}, {"the reply does not ask", false, false}} {
		t.Run(c.name, func(t *testing.T) {
			w, key := guessWaiting(t)
			interp := scenarios.NewScriptedInterpreter().On("Anna", scenarios.InterpretValues("name", "Anna"))
			turn, err := guessAgent(w, interp, c.asks, c.quote).Reply(t.Context(), w.say(t, message(t, "Anna", protocol.ModalityVoice)))
			if err != nil {
				t.Fatalf("Reply: %v", err)
			}
			var want []string
			if c.asks && c.quote {
				want = []string{key}
			}
			if turn.Silent || !slices.Equal(turn.AsksConfirmation, want) {
				t.Fatalf("turn %+v, want keys %v", turn, want)
			}
		})
	}
}

// An answer that is not taken because the question moved on while the turn read it (design-lost-question.md, L3) asks what the question
// asks now: a guess still open there gets a ref and the reply carries its key when it states the guess. A question that was closed, or
// that the person may no longer answer, asks nothing, and no key is carried (fail closed).
func TestAnAnswerNotTakenAsksTheGuessOfTheQuestionAsItIsNow(t *testing.T) {
	for _, c := range []struct {
		name   string
		values string
		change string
		keyed  bool
	}{
		{"a partial answer to a question that moved on", scenarios.InterpretValues("name", "Anna"), `version = 2`, true},
		{"a whole answer to a question that moved on", scenarios.InterpretValues("name", "Anna", "time", "18:30 & later"), `version = 2`, true},
		{"a partial answer to a question that was closed", scenarios.InterpretValues("name", "Anna"), `status = 'RESOLVED'`, false},
		{"a partial answer to a question that is another person's now", scenarios.InterpretValues("name", "Anna"), `version = 2, responders = '{par_other}'`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, key := guessWaiting(t)
			interp := scenarios.NewScriptedInterpreter().On("Anna", c.values).OnceDuring("Anna", func(ctx context.Context) {
				if _, err := w.admin.ExecContext(ctx, `UPDATE robotelos_engine_waits SET `+c.change+` WHERE wait_id = $1`, w.waitID); err != nil {
					t.Error(err)
				}
			})
			turn, err := guessAgent(w, interp, true, true).Reply(t.Context(), w.say(t, message(t, "Anna", protocol.ModalityVoice)))
			if err != nil {
				t.Fatalf("Reply: %v", err)
			}
			var want []string
			if c.keyed {
				want = []string{key}
			}
			if !slices.Equal(turn.AsksConfirmation, want) {
				t.Fatalf("turn %+v, want keys %v", turn, want)
			}
		})
	}
}

// noQuestionModel cannot write a message that asks (it fails whenever a plan.needs_input fact is given); without one it writes a reply
// that names the guess and reports a ref for it all the same.
type noQuestionModel struct{}

func (noQuestionModel) Generate(_ context.Context, req narrator.Request) (json.RawMessage, error) {
	var asserts []narrator.Assertion
	for _, f := range req.Facts {
		if f.Kind == narrator.KindPlanNeedsInput {
			return nil, errors.New("no model for questions today")
		}
		if f.Kind == narrator.KindUserMessage {
			asserts = append(asserts, narrator.Assertion{Kind: narrator.AssertReply, Fact: f.ID})
		}
	}
	return json.Marshal(map[string]any{
		"text": "I would take 18:30 & later.", "asserts": asserts,
		"confirms": []narrator.Confirm{{Ref: "b1", Quote: "18:30 & later"}},
	})
}

// A turn that carries an untold question and cannot be written with it is written once more without it (design-lost-question.md): that
// reply asks nothing, so it carries no key, whatever ref the model names.
func TestTheReplyWrittenWithoutTheUntoldQuestionCarriesNoKey(t *testing.T) {
	w, _ := guessWaiting(t)
	if _, err := w.admin.ExecContext(t.Context(), `UPDATE robotelos_engine_waits SET untold_since = now() WHERE wait_id = $1`, w.waitID); err != nil {
		t.Fatal(err)
	}
	a := &Agent{
		Conversations: w.st, DB: w.app, AgentID: "concierge",
		Interpreter: &interaction.Interpreter{Model: scenarios.NewScriptedInterpreter().On("book a taxi too", scenarios.InterpretWork)},
		Narrator:    &narrator.Narrator{Model: noQuestionModel{}},
	}
	turn, err := a.Reply(t.Context(), w.say(t, message(t, "book a taxi too", "")))
	if err != nil {
		t.Fatalf("Reply: %v", err)
	}
	if turn.Silent || turn.AsksConfirmation != nil {
		t.Fatalf("turn %+v, want a reply without keys", turn)
	}
}
