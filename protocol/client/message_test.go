// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"reflect"
	"slices"
	"testing"

	"github.com/robotelos/robotelos/protocol"
)

// A voice gateway reacts to what its person types, not to what it sent for them, so a message
// says how it came in. A subscription builds the same message from one event as Project does.
func TestMessagesCarryTheirModalityAndASubscriptionBuildsTheSameMessage(t *testing.T) {
	alice := "par_alice"
	spoken := ev(protocol.TypeMessage, alice, nil, protocol.MessageContent{Parts: []protocol.Part{protocol.TextPart("hi")}, Modality: protocol.ModalityVoice})
	spoken.Relations = []protocol.Relation{{EventID: "evt_0", RelType: protocol.RelReply}}
	var v protocol.View
	v.ApplySnapshot(protocol.Snapshot{
		State:    []protocol.Event{ev(protocol.TypeParticipant, alice, &alice, protocol.ParticipantContent{Display: "Alice"})},
		Timeline: protocol.TimelinePage{Events: []protocol.Event{spoken}},
	})
	got := Project("conv_1", alice, v).Messages[0]
	if got.Modality != "voice" {
		t.Errorf("modality = %q", got.Modality)
	}
	sub := &Subscription{view: v}
	if one := sub.Message(alice, spoken); !reflect.DeepEqual(one, got) {
		t.Errorf("from the subscription: %+v, want %+v", one, got)
	}
	// A sender that is not in the state is named by its id.
	other := ev(protocol.TypeMessage, "par_gone", nil, protocol.MessageContent{})
	if one := sub.Message(alice, other); one.SenderName != "par_gone" || one.Mine {
		t.Errorf("unknown sender: %+v", one)
	}
}

// An agent message that asks for an approval says so to the gateway, through Project and a subscription alike.
func TestAMessageCarriesItsApprovalFlag(t *testing.T) {
	agent := ev(protocol.TypeMessage, "par_agent", nil, protocol.MessageContent{
		Parts: []protocol.Part{protocol.TextPart("May I book it?")}, Agent: &protocol.AgentRef{AgentID: "a"}, AsksApproval: true,
	})
	plain := ev(protocol.TypeMessage, "par_agent", nil, protocol.MessageContent{Parts: []protocol.Part{protocol.TextPart("Hello")}})
	plain.EventID = "evt_plain"
	var v protocol.View
	v.ApplySnapshot(protocol.Snapshot{Timeline: protocol.TimelinePage{Events: []protocol.Event{agent, plain}}})
	msgs := Project("conv_1", "par_alice", v).Messages
	if len(msgs) != 2 || !msgs[0].AsksApproval || msgs[1].AsksApproval {
		t.Fatalf("messages %+v, want only the first asking for an approval", msgs)
	}
	sub := &Subscription{view: v}
	if one := sub.Message("par_alice", agent); !one.AsksApproval {
		t.Errorf("from the subscription: %+v", one)
	}
}

// An agent message that asks to confirm guessed values carries their keys to the gateway, through Project and a subscription alike.
func TestAMessageCarriesItsConfirmationKeys(t *testing.T) {
	keys := []string{"cfm_one", "cfm_two"}
	agent := ev(protocol.TypeMessage, "par_agent", nil, protocol.MessageContent{
		Parts: []protocol.Part{protocol.TextPart("Is 18:30 right?")}, Agent: &protocol.AgentRef{AgentID: "a"}, AsksConfirmation: keys,
	})
	plain := ev(protocol.TypeMessage, "par_agent", nil, protocol.MessageContent{Parts: []protocol.Part{protocol.TextPart("Hello")}})
	plain.EventID = "evt_plain"
	var v protocol.View
	v.ApplySnapshot(protocol.Snapshot{Timeline: protocol.TimelinePage{Events: []protocol.Event{agent, plain}}})
	msgs := Project("conv_1", "par_alice", v).Messages
	if len(msgs) != 2 || !slices.Equal(msgs[0].AsksConfirmation, keys) || msgs[1].AsksConfirmation != nil {
		t.Fatalf("messages %+v, want only the first with keys", msgs)
	}
	sub := &Subscription{view: v}
	if one := sub.Message("par_alice", agent); !slices.Equal(one.AsksConfirmation, keys) {
		t.Errorf("from the subscription: %+v", one)
	}
}
