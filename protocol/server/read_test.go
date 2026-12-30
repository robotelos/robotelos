// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// markRead sends robotelos.mark_read with the given target and raw content.
func (r *heardRig) markRead(c *client.Client, conv, commandID, target string, content json.RawMessage) protocol.Receipt {
	r.t.Helper()
	cmd := protocol.Command{CommandID: commandID, Type: protocol.CmdMarkRead, ConversationID: conv, Content: content}
	if target != "" {
		cmd.Target, _ = json.Marshal(protocol.MarkReadTarget{EventID: target})
	}
	rc, err := c.Command(context.Background(), cmd)
	if err != nil {
		r.t.Fatalf("mark_read %s: %v", commandID, err)
	}
	return rc
}

// readOf is the read state of a member: the event it names and its sequence, and whether there is one.
func (r *heardRig) readOf(member string) (protocol.ReadContent, bool) {
	r.t.Helper()
	var rc protocol.ReadContent
	var ok bool
	err := r.ms.View(store.AsSystem(context.Background()), r.conv, func(rd store.Reader) error {
		st, found := rd.Latest(protocol.TypeRead, member)
		ok = found && json.Unmarshal(st.Event.Content, &rc) == nil
		return nil
	})
	if err != nil {
		r.t.Fatal(err)
	}
	return rc, ok
}

// ADR 0053: a member's read state moves forward only, one state per member; an older or equal mark is accepted and writes nothing; a
// repeat of a command is idempotent; another member's read state is its own.
func TestMarkReadMovesForwardOnlyAndIsPerMember(t *testing.T) {
	r := newHeardRig(t, memstore.New())
	r.addMember("par_obs", "member", "observer", "join")
	later := r.appendAgentMessage(r.conv, r.agentPar, "A later answer.")

	wantAccepted(t, r.markRead(r.owner, r.conv, "read-1", r.agentMsg.EventID, nil))
	got, ok := r.readOf(testPrincipal.ID)
	if !ok || got.EventID != r.agentMsg.EventID || got.Seq != r.event(r.agentMsg.EventID).Seq {
		t.Fatalf("read state %+v %v, want the first answer with its sequence", got, ok)
	}
	wantAccepted(t, r.markRead(r.owner, r.conv, "read-2", later.EventID, nil))
	head := r.head()
	for i, target := range []string{r.agentMsg.EventID, later.EventID} { // older, then equal
		if rc := r.markRead(r.owner, r.conv, "behind-"+string(rune('a'+i)), target, nil); rc.Disposition != protocol.Accepted || len(rc.Events) != 0 {
			t.Fatalf("a mark that does not move forward: %+v, want accepted with no event", rc)
		}
	}
	wantAccepted(t, r.markRead(r.owner, r.conv, "read-2", later.EventID, nil)) // the same command again: the same receipt
	if r.head() != head {
		t.Fatal("a mark that does not move forward, or a repeat, wrote to the journal")
	}
	if got, _ := r.readOf(testPrincipal.ID); got.EventID != later.EventID {
		t.Fatalf("read state %+v, want the later answer", got)
	}
	// An observer reads for itself; the owner's read state is not changed by it.
	wantAccepted(t, r.markRead(r.dial(Principal{ID: "par_obs", Account: "acct_t", Via: ViaDirect}), r.conv, "obs-1", r.agentMsg.EventID, nil))
	if o, ok := r.readOf("par_obs"); !ok || o.EventID != r.agentMsg.EventID {
		t.Fatalf("observer read state %+v %v", o, ok)
	}
	if got, _ := r.readOf(testPrincipal.ID); got.EventID != later.EventID {
		t.Fatalf("the observer's mark changed the owner's read state: %+v", got)
	}
}

// Every refusal leaves the journal as it was. An agent never marks.
func TestMarkReadRefusals(t *testing.T) {
	r := newHeardRig(t, memstore.New())
	other := newHeardRigOnSameServer(t, r)
	r.addMember("par_gone", "member", "member", "leave")
	var stateEvent string // the owner's participant state: an event of the conversation that is no line of it
	if err := r.ms.View(store.AsSystem(context.Background()), r.conv, func(rd store.Reader) error {
		if e, ok := rd.Latest(protocol.TypeParticipant, testPrincipal.ID); ok {
			stateEvent = e.Event.EventID
		}
		return nil
	}); err != nil || stateEvent == "" {
		t.Fatalf("no participant state event: %v", err)
	}
	cases := []struct {
		name    string
		sender  *client.Client
		conv    string
		target  string
		content json.RawMessage
		code    string
		reason  string
	}{
		{"not a member", r.dial(Principal{ID: "par_stranger", Account: "acct_t", Via: ViaDirect}), r.conv, r.agentMsg.EventID, nil, protocol.CodeUnknownConversation, ""},
		{"a member who left", r.dial(Principal{ID: "par_gone", Account: "acct_t", Via: ViaDirect}), r.conv, r.agentMsg.EventID, nil, protocol.CodeUnknownConversation, ""},
		{"an agent participant", r.dial(Principal{ID: r.agentPar, Account: "acct_t", Via: ViaDirect}), r.conv, r.agentMsg.EventID, nil, protocol.CodeNotAuthorized, "member"},
		{"unknown conversation", r.owner, "conv_nope", r.agentMsg.EventID, nil, protocol.CodeUnknownConversation, ""},
		{"unknown event", r.owner, r.conv, "evt_nope", nil, protocol.CodeUnknownTarget, "target"},
		{"event of another conversation", r.owner, r.conv, other.agentMsg.EventID, nil, protocol.CodeUnknownTarget, "target"},
		{"a state event", r.owner, r.conv, stateEvent, nil, protocol.CodeInvalidCommand, "state event"},
		{"no target", r.owner, r.conv, "", nil, protocol.CodeInvalidCommand, "event_id"},
		{"content", r.owner, r.conv, r.agentMsg.EventID, json.RawMessage(`{"seq":1}`), protocol.CodeInvalidCommand, "content"},
	}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			head, otherHead := r.head(), other.head()
			rc := r.markRead(c.sender, c.conv, "bad"+string(rune('a'+i)), c.target, c.content)
			if rc.Disposition != protocol.Rejected || rc.Error == nil || rc.Error.Code != c.code {
				t.Fatalf("want REJECTED %s, got %+v", c.code, rc)
			}
			if !strings.Contains(rc.Error.Message, c.reason) {
				t.Fatalf("message %q does not say %q", rc.Error.Message, c.reason)
			}
			if r.head() != head || other.head() != otherHead {
				t.Fatal("a refused mark changed the journal")
			}
		})
	}
}
