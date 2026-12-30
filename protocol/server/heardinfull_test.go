// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// A spoken yes approves only a question the person heard in full (ADR 0038 M14, issue #522). HeardInFull is the one rule.

const heardQuestionText = "May I book the taxi for 18:30?"

// question appends an agent message that asks for an approval, with the given text.
func (r *heardRig) question(text string, asks bool) protocol.Event {
	return r.appendEvent(r.conv, protocol.TypeMessage, r.agentPar, protocol.MessageContent{
		Parts: []protocol.Part{protocol.TextPart(text)}, Agent: &protocol.AgentRef{AgentID: "mock", Version: "1"}, AsksApproval: asks,
	})
}

func (r *heardRig) yes() protocol.Event {
	return r.appendEvent(r.conv, protocol.TypeMessage, testPrincipal.ID, protocol.MessageContent{Parts: []protocol.Part{protocol.TextPart("yes")}})
}

// heardInFull runs the rule in a view of the conversation.
func (r *heardRig) heardInFull(question, yes, sender string) bool {
	r.t.Helper()
	var got bool
	if err := r.ms.View(store.AsSystem(context.Background()), r.conv, func(rd store.Reader) error {
		got = HeardInFull(rd, question, yes, sender)
		return nil
	}); err != nil {
		r.t.Fatal(err)
	}
	return got
}

// fullNo is a marker that says the whole question was played, not cut, and the person did not speak before its end.
func fullNo(text string) protocol.HeardContent {
	return protocol.HeardContent{PlayedMs: 2000, TotalMs: 2000, HeardText: text, Method: protocol.HeardMethodEstimate, SpokeBeforeEnd: protocol.SpokeNo}
}

func TestHeardInFull(t *testing.T) {
	with := func(f func(*protocol.HeardContent)) protocol.HeardContent {
		c := fullNo(heardQuestionText)
		f(&c)
		return c
	}
	cases := []struct {
		name string
		// text and asks make the question; marker is the owner's marker before the yes, if any
		text   string
		asks   bool
		marker *protocol.HeardContent
		heard  bool
	}{
		{"the whole question, not cut, nobody spoke", heardQuestionText, true, new(fullNo(heardQuestionText)), true},
		{"the whole question with other spacing", heardQuestionText, true, new(fullNo("May I  book the\ntaxi for 18:30?")), true},
		{"the person spoke before the end", heardQuestionText, true, new(with(func(c *protocol.HeardContent) { c.SpokeBeforeEnd = protocol.SpokeYes })), false},
		{"whether the person spoke is unknown", heardQuestionText, true, new(with(func(c *protocol.HeardContent) { c.SpokeBeforeEnd = protocol.SpokeUnknown })), false},
		{"a marker of the old shape", heardQuestionText, true, new(with(func(c *protocol.HeardContent) { c.SpokeBeforeEnd = "" })), false},
		{"the playback was cut", heardQuestionText, true, new(with(func(c *protocol.HeardContent) { c.Interrupted = true })), false},
		{"only a part was heard", heardQuestionText, true, new(with(func(c *protocol.HeardContent) { c.HeardText = "May I book the taxi" })), false},
		{"no heard text", heardQuestionText, true, new(with(func(c *protocol.HeardContent) { c.HeardText = "" })), false},
		{"nothing was played", heardQuestionText, true, new(with(func(c *protocol.HeardContent) { c.PlayedMs = 0 })), false},
		{"no marker", heardQuestionText, true, nil, false},
		{"the message does not ask for an approval", heardQuestionText, false, new(fullNo(heardQuestionText)), false},
		{"the question has no text", "", true, new(fullNo("")), false},
	}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newHeardRig(t, memstore.New())
			q := r.question(c.text, c.asks)
			if c.marker != nil {
				wantAccepted(t, r.mark(r.owner, "m"+string(rune('a'+i)), q.EventID, *c.marker))
			}
			y := r.yes()
			if got := r.heardInFull(q.EventID, y.EventID, testPrincipal.ID); got != c.heard {
				t.Errorf("heard in full = %t, want %t", got, c.heard)
			}
		})
	}
}

// Only the sender's own first marker before the yes counts.
func TestHeardInFullReadsOnlyTheSendersFirstMarkerBeforeTheYes(t *testing.T) {
	t.Run("another member heard it", func(t *testing.T) {
		r := newHeardRig(t, memstore.New())
		r.addMember("par_guest", "member", "member", "join")
		guest := r.dial(Principal{ID: "par_guest", Account: "acct_t", Via: ViaDirect})
		q := r.question(heardQuestionText, true)
		wantAccepted(t, r.mark(guest, "g1", q.EventID, fullNo(heardQuestionText)))
		y := r.yes()
		if r.heardInFull(q.EventID, y.EventID, testPrincipal.ID) {
			t.Error("another member's marker counted for the person who said yes")
		}
		if !r.heardInFull(q.EventID, y.EventID, "par_guest") {
			t.Error("the guest's own full marker did not count for the guest")
		}
	})
	t.Run("the marker came after the yes", func(t *testing.T) {
		r := newHeardRig(t, memstore.New())
		q := r.question(heardQuestionText, true)
		y := r.yes()
		wantAccepted(t, r.mark(r.owner, "m1", q.EventID, fullNo(heardQuestionText)))
		if r.heardInFull(q.EventID, y.EventID, testPrincipal.ID) {
			t.Error("a marker committed after the yes counted")
		}
	})
	t.Run("a later full marker does not change the first", func(t *testing.T) {
		r := newHeardRig(t, memstore.New())
		q := r.question(heardQuestionText, true)
		spoke := fullNo(heardQuestionText)
		spoke.SpokeBeforeEnd = protocol.SpokeYes
		wantAccepted(t, r.mark(r.owner, "m1", q.EventID, spoke))
		wantAccepted(t, r.mark(r.owner, "m2", q.EventID, fullNo(heardQuestionText)))
		y := r.yes()
		if r.heardInFull(q.EventID, y.EventID, testPrincipal.ID) {
			t.Error("a later marker stood in for the first one")
		}
	})
	t.Run("an unreadable first marker", func(t *testing.T) {
		r := newHeardRig(t, memstore.New())
		q := r.question(heardQuestionText, true)
		r.appendRaw(protocol.Event{
			EventID: protocol.NewID("evt"), ConversationID: r.conv, Type: protocol.TypeHeard, Sender: testPrincipal.ID,
			CreatedAt: "2026-01-01T00:00:00Z", Content: json.RawMessage(`{"played_ms":"all of it"}`),
			Relations: []protocol.Relation{{EventID: q.EventID, RelType: protocol.RelAnnotation}},
		})
		wantAccepted(t, r.mark(r.owner, "m1", q.EventID, fullNo(heardQuestionText)))
		y := r.yes()
		if r.heardInFull(q.EventID, y.EventID, testPrincipal.ID) {
			t.Error("a valid marker after an unreadable first one counted")
		}
	})
}

// What the rule cannot find is not heard.
func TestHeardInFullFailsClosedOnWhatItCannotFind(t *testing.T) {
	r := newHeardRig(t, memstore.New())
	q := r.question(heardQuestionText, true)
	wantAccepted(t, r.mark(r.owner, "m1", q.EventID, fullNo(heardQuestionText)))
	y := r.yes()
	if !r.heardInFull(q.EventID, y.EventID, testPrincipal.ID) {
		t.Fatal("the control case is not heard")
	}
	// A person's message that carries the flag, written around submit_message (which refuses it).
	person := r.appendEvent(r.conv, protocol.TypeMessage, testPrincipal.ID, protocol.MessageContent{Parts: []protocol.Part{protocol.TextPart(heardQuestionText)}, AsksApproval: true})
	// A question with a marker written around mark_heard whose heard text runs past the question.
	longer := r.question(heardQuestionText, true)
	past, _ := json.Marshal(fullNo(heardQuestionText + " Then more"))
	r.appendRaw(protocol.Event{
		EventID: protocol.NewID("evt"), ConversationID: r.conv, Type: protocol.TypeHeard, Sender: testPrincipal.ID, CreatedAt: "2026-01-01T00:00:00Z",
		Content: past, Relations: []protocol.Relation{{EventID: longer.EventID, RelType: protocol.RelAnnotation}},
	})
	// An event of another type with the content of a question, and a full marker of it written around mark_heard.
	notMessage := r.appendEvent(r.conv, "robotelos.note", r.agentPar, protocol.MessageContent{
		Parts: []protocol.Part{protocol.TextPart(heardQuestionText)}, Agent: &protocol.AgentRef{AgentID: "mock", Version: "1"}, AsksApproval: true,
	})
	full, _ := json.Marshal(fullNo(heardQuestionText))
	for _, target := range []string{notMessage.EventID, person.EventID} {
		r.appendRaw(protocol.Event{
			EventID: protocol.NewID("evt"), ConversationID: r.conv, Type: protocol.TypeHeard, Sender: testPrincipal.ID, CreatedAt: "2026-01-01T00:00:00Z",
			Content: full, Relations: []protocol.Relation{{EventID: target, RelType: protocol.RelAnnotation}},
		})
	}
	y2 := r.yes()
	later := r.question(heardQuestionText, true)
	for name, ids := range map[string][2]string{
		"an unknown question":          {"evt_nope", y.EventID},
		"an empty question id":         {"", y.EventID},
		"an unknown yes":               {q.EventID, "evt_nope"},
		"an empty yes id":              {q.EventID, ""},
		"a person's message":           {person.EventID, y2.EventID},
		"an event that is no message":  {notMessage.EventID, y2.EventID},
		"heard text past the question": {longer.EventID, y2.EventID},
		"a question after the yes":     {later.EventID, y.EventID},
		"the yes asked about as such":  {y.EventID, y.EventID},
	} {
		if r.heardInFull(ids[0], ids[1], testPrincipal.ID) {
			t.Errorf("%s: heard in full", name)
		}
	}
}

func (r *heardRig) appendRaw(e protocol.Event) {
	r.t.Helper()
	if err := r.ms.Update(store.AsSystem(context.Background()), r.conv, func(tx store.Tx) error {
		_, err := tx.Append(e.Sender, e.EventID, []protocol.Event{e})
		return err
	}); err != nil {
		r.t.Fatal(err)
	}
}
