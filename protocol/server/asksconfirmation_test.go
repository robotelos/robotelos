// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// A message that asks the person to confirm a guessed value (issue #522, part 3a) carries asks_confirmation: one key per guess.
// Only an agent's plain reply carries it; the question of a choice, a re-ask and an acknowledgement drop it on purpose, and
// HeardInFull judges such a message like an approval question.

var confirmKeys = []string{"cfm_one", "cfm_two"}

// agentContent returns the content of the first agent message whose text starts with prefix.
func agentContent(t *testing.T, r *bindRefusalRig, prefix string) protocol.MessageContent {
	t.Helper()
	var out protocol.MessageContent
	found := false
	_ = r.st.View(store.AsSystem(context.Background()), r.conv, func(rd store.Reader) error {
		for _, m := range rd.Messages(rd.Head()) {
			var mc protocol.MessageContent
			if json.Unmarshal(m.Content, &mc) == nil && mc.Agent != nil && strings.HasPrefix(protocol.MessageText(mc.Parts), prefix) {
				out, found = mc, true
				return nil
			}
		}
		return nil
	})
	if !found {
		t.Fatalf("no agent message starts with %q", prefix)
	}
	return out
}

// A person cannot mark their own message as asking to confirm a guess: submit_message has no such field.
func TestAPersonCannotMarkAMessageAsAskingToConfirm(t *testing.T) {
	r := newHeardRig(t, memstore.New())
	head := r.head()
	raw := json.RawMessage(`{"parts":[{"text":"yes"}],"asks_confirmation":["cfm_one"]}`)
	rc, err := r.owner.Command(context.Background(), protocol.Command{CommandID: "s1", Type: protocol.CmdSubmitMessage, ConversationID: r.conv, Content: raw})
	if err != nil || rc.Disposition != protocol.Rejected || rc.Error == nil || rc.Error.Code != protocol.CodeInvalidCommand {
		t.Fatalf("want REJECTED invalid_command, got %+v %v", rc, err)
	}
	if r.head() != head {
		t.Fatal("a refused message changed the journal")
	}
}

// A plain reply of the agent carries the keys into its message.
func TestAPlainReplyCarriesAsksConfirmation(t *testing.T) {
	r := newReaskRig(t)
	r.agent.set(once("time?", func() protocol.AgentTurn {
		return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("Is 18:30 right?")}, AsksConfirmation: confirmKeys}
	}))
	r.say(r.voice, "time?")
	r.waitAgent("Is 18:30 right?", 1)
	if mc := agentContent(t, r.bindRefusalRig, "Is 18:30 right?"); !slices.Equal(mc.AsksConfirmation, confirmKeys) {
		t.Fatalf("asks_confirmation %v, want %v", mc.AsksConfirmation, confirmKeys)
	}
	// A reply without keys has none.
	r.agent.set(once("plain", func() protocol.AgentTurn {
		return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("No keys here.")}}
	}))
	r.say(r.voice, "plain")
	r.waitAgent("No keys here.", 1)
	if mc := agentContent(t, r.bindRefusalRig, "No keys here."); mc.AsksConfirmation != nil {
		t.Fatalf("a plain reply has asks_confirmation %v", mc.AsksConfirmation)
	}
}

// The question of a choice is the agent's words for the options: it asks to pick, not to confirm a guess, so the keys are dropped.
func TestAChoiceQuestionDropsAsksConfirmation(t *testing.T) {
	r := newReaskRig(t)
	r.agent.set(once("choose", func() protocol.AgentTurn {
		return protocol.AgentTurn{
			Parts:            []protocol.Part{protocol.TextPart("Tea or juice?")},
			Choice:           &protocol.ChoiceRequest{Options: []protocol.Option{{ID: "tea", Label: "Tea"}, {ID: "juice", Label: "Juice"}}},
			AsksConfirmation: confirmKeys,
		}
	}))
	r.say(r.voice, "choose")
	r.waitAgent("Tea or juice?", 1)
	if mc := agentContent(t, r.bindRefusalRig, "Tea or juice?"); mc.AsksConfirmation != nil {
		t.Fatalf("the choice question has asks_confirmation %v", mc.AsksConfirmation)
	}
}

// A re-ask writes the choice's question again: the keys are dropped.
func TestAReaskDropsAsksConfirmation(t *testing.T) {
	r := newReaskRig(t)
	r.agent.set(once("again", func() protocol.AgentTurn {
		turn := reaskOf(r.obl, 1)
		turn.AsksConfirmation = confirmKeys
		return turn
	}))
	r.say(r.voice, "again")
	r.waitAgent("Again: ", 1)
	if mc := agentContent(t, r.bindRefusalRig, "Again: "); mc.AsksConfirmation != nil {
		t.Fatalf("the re-asked question has asks_confirmation %v", mc.AsksConfirmation)
	}
}

// ackReasker acknowledges a bound answer with a turn that carries keys.
type ackReasker struct{ *reasker }

func (a ackReasker) Acknowledge(context.Context, []protocol.Event, protocol.AnswerEffect) (protocol.AgentTurn, error) {
	return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("Noted: tea.")}, AsksConfirmation: confirmKeys}, nil
}

// An acknowledgement says what was taken; it asks nothing, so the keys are dropped.
func TestAnAcknowledgementDropsAsksConfirmation(t *testing.T) {
	agent := ackReasker{&reasker{}}
	r := newChoiceRig(t, agent, func(c *Config) { c.Workers = 1 })
	r.mark(r.obligation().QuestionEventID, 1000)
	r.say(r.voice, "forge")
	r.waitAgent("Noted: tea.", 1)
	if mc := agentContent(t, r, "Noted: tea."); mc.AsksConfirmation != nil {
		t.Fatalf("the acknowledgement has asks_confirmation %v", mc.AsksConfirmation)
	}
}

// HeardInFull takes a question that asks to confirm a guess as it takes an approval question; empty keys are no such question.
func TestHeardInFullTakesAQuestionThatAsksToConfirm(t *testing.T) {
	for _, c := range []struct {
		name  string
		keys  []string
		heard bool
	}{
		{"keys", []string{"cfm_one"}, true},
		{"an empty list", []string{}, false},
		{"none", nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newHeardRig(t, memstore.New())
			q := r.appendEvent(r.conv, protocol.TypeMessage, r.agentPar, protocol.MessageContent{
				Parts: []protocol.Part{protocol.TextPart(heardQuestionText)}, Agent: &protocol.AgentRef{AgentID: "mock", Version: "1"}, AsksConfirmation: c.keys,
			})
			wantAccepted(t, r.mark(r.owner, "m1", q.EventID, fullNo(heardQuestionText)))
			y := r.yes()
			if got := r.heardInFull(q.EventID, y.EventID, testPrincipal.ID); got != c.heard {
				t.Fatalf("HeardInFull = %v, want %v", got, c.heard)
			}
		})
	}
}

// An outcome has no asks_confirmation: a turn that reports one drops the keys, and the sentence of a failed turn carries none.
func TestAnOutcomeCarriesNoAsksConfirmation(t *testing.T) {
	r := newReaskRig(t)
	r.agent.set(once("finish", func() protocol.AgentTurn {
		return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("Done.")}, Outcome: "succeeded", AsksConfirmation: confirmKeys}
	}))
	r.say(r.voice, "finish")
	r.waitFor(func(rd store.Reader) bool {
		for _, e := range rd.Range(0, 100000) {
			if e.Event.Type == protocol.TypeOutcome {
				if strings.Contains(string(e.Event.Content), "asks_confirmation") || strings.Contains(string(e.Event.Content), "cfm_") {
					t.Fatalf("the outcome carries the keys: %s", e.Event.Content)
				}
				return true
			}
		}
		return false
	})
}
