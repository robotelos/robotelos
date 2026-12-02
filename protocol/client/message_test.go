// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package client

import (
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
	if one := sub.Message(alice, spoken); one != got {
		t.Errorf("from the subscription: %+v, want %+v", one, got)
	}
	// A sender that is not in the state is named by its id.
	other := ev(protocol.TypeMessage, "par_gone", nil, protocol.MessageContent{})
	if one := sub.Message(alice, other); one.SenderName != "par_gone" || one.Mine {
		t.Errorf("unknown sender: %+v", one)
	}
}
