// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"encoding/json"
	"testing"

	"github.com/robotelos/robotelos/protocol"
)

func ev(typ, sender string, stateKey *string, content any) protocol.Event {
	b, _ := json.Marshal(content)
	return protocol.Event{EventID: "evt_" + typ + sender, Type: typ, Sender: sender, StateKey: stateKey, Content: b, CreatedAt: "2026-01-01T00:00:00Z"}
}

func TestProjectEmptyViewHasNonNilLists(t *testing.T) {
	c := Project("conv_1", "par_a", protocol.View{})
	b, _ := json.Marshal(c)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	for _, k := range []string{"participants", "messages", "surfaces", "obligations"} {
		if m[k] == nil {
			t.Errorf("%s serialized as null", k)
		}
	}
}

func TestProjectNamesMarksOwnMessagesAndObligations(t *testing.T) {
	alice, agent, obl := "par_alice", "par_agent", "obl_1"
	var v protocol.View
	v.ApplySnapshot(protocol.Snapshot{
		Cursor: protocol.Cursor{Sequence: 4},
		State: []protocol.Event{
			ev(protocol.TypeParticipant, alice, &alice, protocol.ParticipantContent{Kind: "member", Role: "owner", Display: "Alice"}),
			ev(protocol.TypeParticipant, alice, &agent, protocol.ParticipantContent{Kind: "agent", Role: "participant", Display: "Mock"}),
			ev(protocol.TypeObligation, agent, &obl, protocol.ObligationContent{
				Status: protocol.ObligationAnswered, Version: 2, Answer: &protocol.Answer{Kind: protocol.AnswerApprove},
				Target: &protocol.ObligationTarget{Summary: "Run command: ls"},
			}),
		},
		Timeline: protocol.TimelinePage{Events: []protocol.Event{
			ev(protocol.TypeMessage, alice, nil, protocol.MessageContent{Parts: []protocol.Part{protocol.TextPart("hi")}}),
			ev(protocol.TypeOutcome, agent, nil, protocol.OutcomeContent{Status: "succeeded", Parts: []protocol.Part{protocol.TextPart("done")}}),
		}},
	})
	c := Project("conv_1", alice, v)
	if c.Cursor != 4 || len(c.Participants) != 2 || len(c.Messages) != 2 || len(c.Obligations) != 1 {
		t.Fatalf("projection: %+v", c)
	}
	if !c.Messages[0].Mine || c.Messages[0].SenderName != "Alice" || c.Messages[0].Text != "hi" {
		t.Errorf("own message: %+v", c.Messages[0])
	}
	if c.Messages[1].Mine || c.Messages[1].SenderName != "Mock" || c.Messages[1].Text != "outcome (succeeded): done" {
		t.Errorf("agent outcome: %+v", c.Messages[1])
	}
	if o := c.Obligations[0]; o.Status != "answered" || o.Answer != "approve" || o.Summary != "Run command: ls" {
		t.Errorf("obligation: %+v", o)
	}
}

// How an answer came in is a fact of the conversation: a tap in a widget (ui), a spoken or typed
// phrase bound by the agent (voice, text), or a command. A client shows it and tests judge it.
func TestProjectCarriesHowAChoiceWasAnswered(t *testing.T) {
	alice, agent, obl := "par_alice", "par_agent", "obl_1"
	var v protocol.View
	v.ApplySnapshot(protocol.Snapshot{
		Cursor: protocol.Cursor{Sequence: 2},
		State: []protocol.Event{
			ev(protocol.TypeParticipant, alice, &alice, protocol.ParticipantContent{Kind: "member", Role: "owner", Display: "Alice"}),
			ev(protocol.TypeObligation, agent, &obl, protocol.ObligationContent{
				Kind: protocol.ObligationKindChoice, Status: protocol.ObligationAnswered, Version: 2,
				Options: []protocol.Option{{ID: "tea", Label: "Tea"}, {ID: "coffee", Label: "Coffee"}},
				Answer:  &protocol.Answer{Kind: protocol.AnswerSelect, OptionID: "coffee", Source: "voice", ViaEvent: "evt_1"},
			}),
		},
	})
	got := Project("conv_1", alice, v).Obligations
	if len(got) != 1 || got[0].Selected != "coffee" || got[0].Source != "voice" {
		t.Errorf("obligations = %+v", got)
	}
}

func TestProjectCarriesTheQuestionOfAChoice(t *testing.T) {
	alice, agent, obl := "par_alice", "par_agent", "obl_1"
	var v protocol.View
	v.ApplySnapshot(protocol.Snapshot{
		Cursor: protocol.Cursor{Sequence: 2},
		State: []protocol.Event{
			ev(protocol.TypeObligation, agent, &obl, protocol.ObligationContent{
				Kind: protocol.ObligationKindChoice, Status: protocol.ObligationOpen, Version: 1, QuestionEventID: "evt_q",
			}),
		},
	})
	got := Project("conv_1", alice, v).Obligations
	if len(got) != 1 || got[0].QuestionEventID != "evt_q" {
		t.Errorf("obligations = %+v", got)
	}
}

// A heard marker is a fact for the model and the bind rule, not a line of the conversation: a text
// client shows no difference in its messages.
func TestProjectLeavesHeardMarkersOutOfTheMessages(t *testing.T) {
	var v protocol.View
	msg := ev(protocol.TypeMessage, "par_agent", nil, protocol.MessageContent{Parts: []protocol.Part{protocol.TextPart("hello")}, Agent: &protocol.AgentRef{AgentID: "a"}})
	marker := ev(protocol.TypeHeard, "par_alice", nil, protocol.HeardContent{PlayedMs: 1, TotalMs: 2, Method: protocol.HeardMethodEstimate})
	marker.Relations = []protocol.Relation{{EventID: msg.EventID, RelType: protocol.RelAnnotation}}
	v.ApplySnapshot(protocol.Snapshot{Cursor: protocol.Cursor{Sequence: 2}, Timeline: protocol.TimelinePage{Events: []protocol.Event{msg, marker}}})
	got := Project("conv_1", "par_alice", v)
	if len(got.Messages) != 1 || got.Messages[0].EventID != msg.EventID {
		t.Fatalf("messages: %+v", got.Messages)
	}
}
