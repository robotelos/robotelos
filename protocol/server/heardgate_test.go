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

// The foundation of approvals by voice (ADR 0038 M14, issue #522): the flag on an approval question, the
// spoke_before_end field of the heard marker and the feature that announces it.

// A person cannot mark their own message as asking for an approval: submit_message has no such field.
func TestAPersonCannotMarkAMessageAsAskingForApproval(t *testing.T) {
	r := newHeardRig(t, memstore.New())
	head := r.head()
	raw := json.RawMessage(`{"parts":[{"text":"yes"}],"asks_approval":true}`)
	rc, err := r.owner.Command(context.Background(), protocol.Command{CommandID: "s1", Type: protocol.CmdSubmitMessage, ConversationID: r.conv, Content: raw})
	if err != nil || rc.Disposition != protocol.Rejected || rc.Error == nil || rc.Error.Code != protocol.CodeInvalidCommand {
		t.Fatalf("want REJECTED invalid_command, got %+v %v", rc, err)
	}
	if r.head() != head {
		t.Fatal("a refused message changed the journal")
	}
}

// A marker of the old shape stays valid, and each value of the closed enum is taken and stored as sent.
func TestMarkHeardTakesSpokeBeforeEnd(t *testing.T) {
	r := newHeardRig(t, memstore.New())
	full := protocol.HeardContent{PlayedMs: 1000, TotalMs: 3000, HeardText: heardMessageText, Method: protocol.HeardMethodEstimate}
	for i, v := range []string{"", protocol.SpokeYes, protocol.SpokeNo, protocol.SpokeUnknown} {
		t.Run("value "+v, func(t *testing.T) {
			h := full
			h.SpokeBeforeEnd = v
			rc := r.mark(r.owner, "s"+string(rune('a'+i)), r.agentMsg.EventID, h)
			wantAccepted(t, rc)
			var got protocol.HeardContent
			if err := json.Unmarshal(r.event(rc.Events[0]).Event.Content, &got); err != nil || got != h {
				t.Fatalf("stored %+v (%v), want %+v", got, err, h)
			}
		})
	}
}

// Any other value is refused, and the journal stays as it was: the message has no marker from that command.
func TestMarkHeardRefusesAnUnknownSpokeBeforeEnd(t *testing.T) {
	r := newHeardRig(t, memstore.New())
	for i, raw := range []string{
		`{"played_ms":1,"total_ms":2,"heard_text":"","method":"estimate","spoke_before_end":"maybe"}`,
		`{"played_ms":1,"total_ms":2,"heard_text":"","method":"estimate","spoke_before_end":"YES"}`,
		`{"played_ms":1,"total_ms":2,"heard_text":"","method":"estimate","spoke_before_end":true}`,
	} {
		head := r.head()
		rc := r.mark(r.owner, "bad"+string(rune('a'+i)), r.agentMsg.EventID, json.RawMessage(raw))
		if rc.Disposition != protocol.Rejected || rc.Error == nil || rc.Error.Code != protocol.CodeInvalidCommand {
			t.Fatalf("%s: want REJECTED invalid_command, got %+v", raw, rc)
		}
		if strings.Contains(raw, `"maybe"`) && !strings.Contains(rc.Error.Message, "spoke_before_end") {
			t.Errorf("message %q does not name the field", rc.Error.Message)
		}
		if r.head() != head {
			t.Fatal("a refused marker changed the journal")
		}
	}
}

// Of one sender's markers of a message the first committed before the answer counts whole: a later one does
// not change its spoke_before_end, another sender's does not count, and one committed after the answer is not read.
func TestTheFirstMarkerOfASenderIsJudgedWhole(t *testing.T) {
	r := newHeardRig(t, memstore.New())
	r.addMember("par_guest", "member", "member", "join")
	guest := r.dial(Principal{ID: "par_guest", Account: "acct_t", Via: ViaDirect})
	h := func(v string) protocol.HeardContent {
		return protocol.HeardContent{PlayedMs: 1000, TotalMs: 3000, HeardText: heardMessageText, Method: protocol.HeardMethodEstimate, SpokeBeforeEnd: v}
	}
	wantAccepted(t, r.mark(guest, "g1", r.agentMsg.EventID, h(protocol.SpokeNo)))
	m1 := r.mark(r.owner, "m1", r.agentMsg.EventID, h(protocol.SpokeYes))
	wantAccepted(t, m1)
	wantAccepted(t, r.mark(r.owner, "m2", r.agentMsg.EventID, h(protocol.SpokeNo)))
	answer := r.appendEvent(r.conv, protocol.TypeMessage, testPrincipal.ID, protocol.MessageContent{Parts: []protocol.Part{protocol.TextPart("yes")}})
	wantAccepted(t, r.mark(guest, "g2", r.agentMsg.EventID, h(protocol.SpokeNo)))

	first := func(sender string) (protocol.HeardContent, bool) {
		var got protocol.HeardContent
		var ok bool
		if err := r.ms.View(store.AsSystem(context.Background()), r.conv, func(rd store.Reader) error {
			st, _ := rd.Event(answer.EventID)
			got, ok = firstHeardMarker(rd, r.agentMsg.EventID, sender, st.Seq)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return got, ok
	}
	if got, ok := first(testPrincipal.ID); !ok || got.SpokeBeforeEnd != protocol.SpokeYes {
		t.Errorf("the owner's first marker: %+v %v, want the one with yes", got, ok)
	}
	if got, ok := first("par_guest"); !ok || got.SpokeBeforeEnd != protocol.SpokeNo {
		t.Errorf("the guest's first marker: %+v %v, want the one with no", got, ok)
	}
	if _, ok := first("par_nobody"); ok {
		t.Error("a sender without a marker has none")
	}
	// A yes committed at the very sequence of the marker cannot have followed it: the marker does not count.
	if err := r.ms.View(store.AsSystem(context.Background()), r.conv, func(rd store.Reader) error {
		if _, ok := firstHeardMarker(rd, r.agentMsg.EventID, testPrincipal.ID, m1.Frames[0].Sequence); ok {
			t.Error("a marker at the bound was read")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// A marker that overtook nothing: before the first marker nothing counts.
	var before uint64
	if err := r.ms.View(store.AsSystem(context.Background()), r.conv, func(rd store.Reader) error {
		st, _ := rd.Event(r.agentMsg.EventID)
		before = st.Seq + 1
		_, ok := firstHeardMarker(rd, r.agentMsg.EventID, testPrincipal.ID, before)
		if ok {
			t.Error("a marker committed after the answer was read")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// The server says at initialize that it takes spoke_before_end.
func TestTheServerAdvertisesSpokeBeforeEnd(t *testing.T) {
	r := newHeardRig(t, memstore.New())
	c := dialKind(t, r.srv, Principal{ID: "par_x", Account: "acct_t", Via: ViaDirect}, "voice")
	if !slices.Contains(c.ServerFeatures(), protocol.FeatureHeardSpokeBeforeEnd) {
		t.Fatalf("features %q, want %q", c.ServerFeatures(), protocol.FeatureHeardSpokeBeforeEnd)
	}
}

// An unreadable first marker leaves no usable marker: a later valid one of the same sender does not stand in for it (fail closed).
func TestAnUnreadableFirstMarkerIsNoMarker(t *testing.T) {
	r := newHeardRig(t, memstore.New())
	bad := protocol.Event{
		EventID: protocol.NewID("evt"), ConversationID: r.conv, Type: protocol.TypeHeard, Sender: testPrincipal.ID,
		CreatedAt: "2026-01-01T00:00:00Z", Content: json.RawMessage(`{"played_ms":"a lot"}`),
		Relations: []protocol.Relation{{EventID: r.agentMsg.EventID, RelType: protocol.RelAnnotation}},
	}
	if err := r.ms.Update(store.AsSystem(context.Background()), r.conv, func(tx store.Tx) error {
		_, err := tx.Append(testPrincipal.ID, "x", []protocol.Event{bad})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	wantAccepted(t, r.mark(r.owner, "m1", r.agentMsg.EventID, protocol.HeardContent{
		PlayedMs: 1000, TotalMs: 3000, HeardText: heardMessageText, Method: protocol.HeardMethodEstimate, SpokeBeforeEnd: protocol.SpokeNo,
	}))
	if err := r.ms.View(store.AsSystem(context.Background()), r.conv, func(rd store.Reader) error {
		if got, ok := firstHeardMarker(rd, r.agentMsg.EventID, testPrincipal.ID, rd.Head()+1); ok {
			t.Errorf("first marker %+v, want none: the first one is unreadable", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
