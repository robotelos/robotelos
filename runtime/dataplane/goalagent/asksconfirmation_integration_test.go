//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/internal/scenarios"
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
		AccountID: "acct_1", ConversationID: "conv_b", TriggerEventID: "evt_b", Text: "book a taxi", Origin: engine.Origin{Subject: "par_owner"},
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
