//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/internal/scenarios"
)

// A yes approves an engine approval only when it was typed (robotelos/robotelos#522, interim): a spoken yes, a message of a modality
// this agent does not know, and content that cannot be read approve nothing, and the person is told. A typed yes and any no are recorded.

// approvalWaiting seeds a conversation of the owner with one run that waits for the owner's yes.
func approvalWaiting(t *testing.T) *lineageWorld {
	t.Helper()
	w := newLineageWorld(t)
	w.seed(t, "conv_b", "")
	runID, _, err := engine.Submit(t.Context(), w.app, engine.Request{
		AccountID: "acct_1", ConversationID: "conv_b", TriggerEventID: "evt_b", Text: "book a taxi", Origin: engine.Origin{Subject: "par_owner"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.admin.ExecContext(t.Context(), `
		INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at)
		VALUES ('wait_ap', 'acct_1', 'conv_b', $1, 'APPROVAL', 'book a taxi', '{"what":"Book a taxi"}', 1, now() + interval '1 hour')`, runID); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *lineageWorld) decisions(t *testing.T, kind string) int {
	t.Helper()
	var n int
	if err := w.admin.QueryRowContext(t.Context(), `SELECT count(*) FROM robotelos_engine_commands WHERE kind = $1`, kind).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// turn is one message of the owner with the given raw content.
func turn(content json.RawMessage) []protocol.Event {
	return []protocol.Event{{EventID: "evt_turn", ConversationID: "conv_b", Type: protocol.TypeMessage, Sender: "par_owner", CreatedAt: "2026-01-01T00:01:00Z", Content: content}}
}

func message(t *testing.T, text, modality string) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(protocol.MessageContent{Parts: []protocol.Part{protocol.TextPart(text)}, Modality: modality})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func spokenAgent(w *lineageWorld, narr *scenarios.ScriptedNarrator) *Agent {
	interp := scenarios.NewScriptedInterpreter().On("yes", scenarios.InterpretApprove).On("no", scenarios.InterpretReject).On("", scenarios.InterpretApprove)
	return &Agent{
		Conversations: w.st, DB: w.app, AgentID: "concierge",
		Interpreter: &interaction.Interpreter{Model: interp},
		Narrator:    &narrator.Narrator{Model: narr},
	}
}

func toldRefused(narr *scenarios.ScriptedNarrator) bool {
	return narr.CallsWithKind(narrator.KindSpokenYesRefused) > 0
}

func TestAYesThatWasNotTypedApprovesNothingAndIsTold(t *testing.T) {
	for name, content := range map[string]func(t *testing.T) json.RawMessage{
		"spoken":           func(t *testing.T) json.RawMessage { return message(t, "yes", protocol.ModalityVoice) },
		"unknown modality": func(t *testing.T) json.RawMessage { return message(t, "yes", "phone") },
		"unreadable":       func(*testing.T) json.RawMessage { return json.RawMessage(`["yes"]`) },
	} {
		t.Run(name, func(t *testing.T) {
			w := approvalWaiting(t)
			narr := scenarios.NewScriptedNarrator()
			turnOut, err := spokenAgent(w, narr).Reply(t.Context(), turn(content(t)))
			if err != nil {
				t.Fatalf("Reply: %v", err)
			}
			if n := w.decisions(t, engine.DecisionApprove); n != 0 {
				t.Errorf("%d approvals were recorded for a yes that was not typed", n)
			}
			if turnOut.Silent || len(turnOut.Parts) == 0 {
				t.Errorf("the person is not told that nothing was approved: %+v", turnOut)
			}
			if !toldRefused(narr) {
				t.Error("the narrator was not given the fact that a spoken yes approves nothing")
			}
		})
	}
}

func TestATypedYesIsRecorded(t *testing.T) {
	w := approvalWaiting(t)
	narr := scenarios.NewScriptedNarrator()
	if _, err := spokenAgent(w, narr).Reply(t.Context(), turn(message(t, "yes", ""))); err != nil {
		t.Fatalf("Reply: %v", err)
	}
	if n := w.decisions(t, engine.DecisionApprove); n != 1 {
		t.Errorf("%d approvals were recorded for a typed yes, want 1", n)
	}
	if toldRefused(narr) {
		t.Error("a typed yes was told it approves nothing")
	}
}

func TestASpokenNoIsRecorded(t *testing.T) {
	w := approvalWaiting(t)
	narr := scenarios.NewScriptedNarrator()
	if _, err := spokenAgent(w, narr).Reply(t.Context(), turn(message(t, "no", protocol.ModalityVoice))); err != nil {
		t.Fatalf("Reply: %v", err)
	}
	if n := w.decisions(t, engine.DecisionReject); n != 1 {
		t.Errorf("%d rejections were recorded for a spoken no, want 1", n)
	}
	if toldRefused(narr) {
		t.Error("a spoken no was told that nothing was approved")
	}
}

// A refused spoken yes leaves the turn undecided, so a question that could not be told goes with the refusal: the narrator is given both,
// the reply tells both, and the question is marked told by this turn.
func TestARefusedSpokenYesCarriesAnUntoldQuestion(t *testing.T) {
	w := approvalWaiting(t)
	runID, _, err := engine.Submit(t.Context(), w.app, engine.Request{
		AccountID: "acct_1", ConversationID: "conv_b", TriggerEventID: "evt_q", Text: "book a table", Origin: engine.Origin{Subject: "par_owner"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.admin.ExecContext(t.Context(), `
		INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, task_key, request, payload, asked, expires_at, untold_since)
		VALUES ('wait_q', 'acct_1', 'conv_b', $1, 'INPUT', 'ask', 'book a table', '{"ask":[{"field":"party_size","description":"how many people"}]}', 1,
		        now() + interval '1 hour', now())`, runID); err != nil {
		t.Fatal(err)
	}
	narr := scenarios.NewScriptedNarrator()
	turnOut, err := spokenAgent(w, narr).Reply(t.Context(), turn(message(t, "yes", protocol.ModalityVoice)))
	if err != nil {
		t.Fatalf("Reply: %v", err)
	}
	if n := w.decisions(t, engine.DecisionApprove); n != 0 {
		t.Errorf("%d approvals were recorded for a spoken yes", n)
	}
	both := false
	for _, req := range narr.Requests() {
		kinds := map[string]bool{}
		for _, f := range req.Facts {
			kinds[f.Kind] = true
		}
		both = both || (kinds[narrator.KindSpokenYesRefused] && kinds[narrator.KindPlanNeedsInput])
	}
	if !both {
		t.Error("the narrator was not given the refusal and the untold question in one call")
	}
	if turnOut.Silent || len(turnOut.Parts) == 0 {
		t.Fatalf("the person is not told: %+v", turnOut)
	}
	text, _ := json.Marshal(turnOut.Parts)
	if !strings.Contains(string(text), "Nothing was approved") || !strings.Contains(string(text), "question is still open") {
		t.Errorf("the reply does not tell both the refusal and the question: %s", text)
	}
	var state string
	if err := w.admin.QueryRowContext(t.Context(),
		`SELECT (untold_since IS NOT NULL)::text || ':' || coalesce(untold_trigger, '') FROM robotelos_engine_waits WHERE wait_id = 'wait_q'`).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "false:evt_turn" {
		t.Errorf("the question's marks are %s, want told by evt_turn", state)
	}
}
