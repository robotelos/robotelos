// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"encoding/json"
	"strings"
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

func heardFixture(t *testing.T, markers ...protocol.Event) Conversation {
	t.Helper()
	var v protocol.View
	msg := ev(protocol.TypeMessage, "par_agent", nil, protocol.MessageContent{Parts: []protocol.Part{protocol.TextPart("hello there")}, Agent: &protocol.AgentRef{AgentID: "a"}})
	other := ev(protocol.TypeMessage, "par_agent", nil, protocol.MessageContent{Parts: []protocol.Part{protocol.TextPart("second")}, Agent: &protocol.AgentRef{AgentID: "a"}})
	other.EventID = "evt_other"
	events := []protocol.Event{msg, other}
	events = append(events, markers...)
	v.ApplySnapshot(protocol.Snapshot{Cursor: protocol.Cursor{Sequence: uint64(len(events))}, Timeline: protocol.TimelinePage{Events: events}})
	return Project("conv_1", "par_alice", v)
}

func marker(id, sender, target string, h protocol.HeardContent) protocol.Event {
	m := ev(protocol.TypeHeard, sender, nil, h)
	m.EventID = id
	m.Relations = []protocol.Relation{{EventID: target, RelType: protocol.RelAnnotation}}
	return m
}

const msgID = "evt_" + protocol.TypeMessage + "par_agent"

func TestProjectJoinsTheReadersOwnHeardMarker(t *testing.T) {
	got := heardFixture(t, marker("h1", "par_alice", msgID, protocol.HeardContent{Interrupted: true, PlayedMs: 400, TotalMs: 900, HeardText: "hello", Method: protocol.HeardMethodEstimate}))
	if len(got.Messages) != 2 {
		t.Fatalf("messages: %+v", got.Messages)
	}
	m := got.Messages[0]
	if !m.Interrupted || m.PlayedMs != 400 || m.TotalMs != 900 || m.HeardText != "hello" {
		t.Fatalf("heard fields: %+v", m)
	}
	if o := got.Messages[1]; o.Interrupted || o.PlayedMs != 0 || o.TotalMs != 0 || o.HeardText != "" {
		t.Fatalf("other message changed: %+v", o)
	}
}

func TestProjectWithoutAMarkerHasZeroHeardFields(t *testing.T) {
	got := heardFixture(t)
	m := got.Messages[0]
	if m.Interrupted || m.PlayedMs != 0 || m.TotalMs != 0 || m.HeardText != "" {
		t.Fatalf("heard fields: %+v", m)
	}
	b, _ := json.Marshal(m)
	for _, k := range []string{"interrupted", "playedMs", "totalMs", "heardText"} {
		if strings.Contains(string(b), k) {
			t.Fatalf("%s not omitted: %s", k, b)
		}
	}
}

func TestProjectIgnoresAnotherSendersHeardMarker(t *testing.T) {
	got := heardFixture(t, marker("h1", "par_bob", msgID, protocol.HeardContent{PlayedMs: 400, TotalMs: 900, HeardText: "hello", Method: protocol.HeardMethodEstimate}))
	if m := got.Messages[0]; m.PlayedMs != 0 || m.HeardText != "" {
		t.Fatalf("another sender's marker applied: %+v", m)
	}
}

func TestProjectTakesTheLaterOfTwoOwnMarkers(t *testing.T) {
	first := marker("h9", "par_alice", msgID, protocol.HeardContent{PlayedMs: 700, TotalMs: 900, HeardText: "hello", Method: protocol.HeardMethodEstimate})
	second := marker("h1", "par_alice", msgID, protocol.HeardContent{PlayedMs: 100, TotalMs: 900, HeardText: "he", Method: protocol.HeardMethodEstimate})
	// Timeline order decides, not the event id: h1 comes second here and wins.
	got := heardFixture(t, first, second)
	if m := got.Messages[0]; m.PlayedMs != 100 || m.HeardText != "he" {
		t.Fatalf("later marker lost: %+v", m)
	}
}

func TestProjectIgnoresAnOrphanHeardMarker(t *testing.T) {
	got := heardFixture(t, marker("h1", "par_alice", "evt_missing", protocol.HeardContent{PlayedMs: 400, TotalMs: 900, HeardText: "hello", Method: protocol.HeardMethodEstimate}))
	if len(got.Messages) != 2 {
		t.Fatalf("messages: %+v", got.Messages)
	}
	for _, m := range got.Messages {
		if m.PlayedMs != 0 || m.HeardText != "" {
			t.Fatalf("orphan marker applied: %+v", m)
		}
	}
}

func TestProjectIgnoresAHeardMarkerWithoutAnnotationRelation(t *testing.T) {
	m := marker("h1", "par_alice", msgID, protocol.HeardContent{PlayedMs: 400, TotalMs: 900, Method: protocol.HeardMethodEstimate})
	m.Relations[0].RelType = "robotelos.other"
	if got := heardFixture(t, m); got.Messages[0].PlayedMs != 0 {
		t.Fatalf("marker applied through another relation: %+v", got.Messages[0])
	}
}

// A widget's action ids reach the projection, so an app knows which buttons it may press; an obligation's surface has none.
func TestTheProjectionCarriesAWidgetsActions(t *testing.T) {
	content, _ := json.Marshal(protocol.SurfaceContent{Format: protocol.SurfaceFormatA2UI, Revision: 2, Fallback: []protocol.Part{protocol.TextPart("one")}, Actions: []string{"a1", "a2"}})
	v := protocol.View{State: map[protocol.StateKey]protocol.Event{
		{Type: protocol.TypeSurface, Key: "srf_list"}: {Type: protocol.TypeSurface, Content: content},
	}}
	c := Project("conv_1", "par_a", v)
	if len(c.Surfaces) != 1 || c.Surfaces[0].ID != "srf_list" || len(c.Surfaces[0].Actions) != 2 || c.Surfaces[0].Revision != 2 {
		t.Errorf("surfaces %+v, want srf_list at revision 2 with two actions", c.Surfaces)
	}
}
