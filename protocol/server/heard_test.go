// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/transport"
)

const heardMessageText = "Hello there, this is the agent speaking now."

// heardRig is a conversation of the principal "par_t" with the mock agent. It holds a message the
// agent wrote and one the person wrote. Both are appended to the store directly, because no worker runs.
type heardRig struct {
	t        *testing.T
	ms       *memstore.Store
	srv      *Server
	owner    *client.Client
	conv     string
	agentPar string
	agentMsg protocol.Event
	userMsg  protocol.Event
}

func newHeardRig(t *testing.T, ms *memstore.Store) *heardRig {
	t.Helper()
	srv, err := New(Config{Store: ms, Workers: -1, CommandRate: -1, Agents: []AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: answeringAgent{}}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	r := &heardRig{t: t, ms: ms, srv: srv}
	r.owner = r.dial(testPrincipal)
	rc, err := r.owner.CreateConversation(context.Background(), "create", "mock", "heard")
	if err != nil || rc.ConversationID == "" {
		t.Fatalf("create: %+v %v", rc, err)
	}
	r.conv = rc.ConversationID
	r.agentPar = r.participantOfKind("agent")
	r.agentMsg = r.appendAgentMessage(r.conv, r.agentPar, heardMessageText)
	r.userMsg = r.appendEvent(r.conv, protocol.TypeMessage, testPrincipal.ID, protocol.MessageContent{Parts: []protocol.Part{protocol.TextPart("a question")}})
	return r
}

func (r *heardRig) dial(p Principal) *client.Client {
	r.t.Helper()
	c, err := dial(r.t, r.srv, p)
	if err != nil {
		r.t.Fatal(err)
	}
	return c
}

func (r *heardRig) participantOfKind(kind string) string {
	r.t.Helper()
	var id string
	err := r.ms.View(store.AsSystem(context.Background()), r.conv, func(rd store.Reader) error {
		for pid, m := range rd.Members() {
			if m.Kind == kind {
				id = pid
			}
		}
		return nil
	})
	if err != nil || id == "" {
		r.t.Fatalf("no participant of kind %s: %v", kind, err)
	}
	return id
}

func (r *heardRig) appendEvent(conv, typ, sender string, content any) protocol.Event {
	r.t.Helper()
	raw, _ := json.Marshal(content)
	e := protocol.Event{EventID: protocol.NewID("evt"), ConversationID: conv, Type: typ, Sender: sender, CreatedAt: "2026-01-01T00:00:00Z", Content: raw}
	if err := r.ms.Update(store.AsSystem(context.Background()), conv, func(tx store.Tx) error { _, err := tx.Append(sender, "x", []protocol.Event{e}); return err }); err != nil {
		r.t.Fatal(err)
	}
	return e
}

func (r *heardRig) appendAgentMessage(conv, agentPar, text string) protocol.Event {
	return r.appendEvent(conv, protocol.TypeMessage, agentPar, protocol.MessageContent{
		Parts: []protocol.Part{protocol.TextPart(text)}, Agent: &protocol.AgentRef{AgentID: "mock", Version: "1"},
	})
}

// addMember puts a participant into the conversation by writing the state event.
func (r *heardRig) addMember(id, kind, role, membership string) {
	r.t.Helper()
	e := protocol.Event{EventID: protocol.NewID("evt"), ConversationID: r.conv, Type: protocol.TypeParticipant, Sender: testPrincipal.ID, CreatedAt: "2026-01-01T00:00:00Z", StateKey: &id}
	e.Content, _ = json.Marshal(protocol.ParticipantContent{Kind: kind, Role: role, Membership: membership, Verification: "authenticated"})
	if err := r.ms.Update(store.AsSystem(context.Background()), r.conv, func(tx store.Tx) error { _, err := tx.Append(testPrincipal.ID, "x", []protocol.Event{e}); return err }); err != nil {
		r.t.Fatal(err)
	}
}

func goodHeard(text string) protocol.HeardContent {
	return protocol.HeardContent{Interrupted: true, PlayedMs: 1500, TotalMs: 3000, HeardText: text, Method: protocol.HeardMethodEstimate}
}

// mark sends robotelos.mark_heard. content is a protocol.HeardContent or a json.RawMessage.
func (r *heardRig) mark(c *client.Client, commandID, target string, content any) protocol.Receipt {
	r.t.Helper()
	return r.markIn(c, r.conv, commandID, target, content)
}

func (r *heardRig) markIn(c *client.Client, conv, commandID, target string, content any) protocol.Receipt {
	r.t.Helper()
	cmd := protocol.Command{CommandID: commandID, Type: protocol.CmdMarkHeard, ConversationID: conv}
	if target != "" {
		cmd.Target, _ = json.Marshal(protocol.MarkHeardTarget{EventID: target})
	}
	if raw, ok := content.(json.RawMessage); ok {
		cmd.Content = raw
	} else {
		cmd.Content, _ = json.Marshal(content)
	}
	rc, err := c.Command(context.Background(), cmd)
	if err != nil {
		r.t.Fatalf("mark_heard %s: %v", commandID, err)
	}
	return rc
}

func (r *heardRig) head() uint64 {
	r.t.Helper()
	var h uint64
	if err := r.ms.View(store.AsSystem(context.Background()), r.conv, func(rd store.Reader) error { h = rd.Head(); return nil }); err != nil {
		r.t.Fatal(err)
	}
	return h
}

func (r *heardRig) event(id string) store.StoredEvent {
	r.t.Helper()
	var st store.StoredEvent
	var ok bool
	if err := r.ms.View(store.AsSystem(context.Background()), r.conv, func(rd store.Reader) error { st, ok = rd.Event(id); return nil }); err != nil || !ok {
		r.t.Fatalf("event %s: %v %v", id, ok, err)
	}
	return st
}

func (r *heardRig) markers(msg string) []store.StoredEvent {
	r.t.Helper()
	var out []store.StoredEvent
	if err := r.ms.View(store.AsSystem(context.Background()), r.conv, func(rd store.Reader) error { out = rd.HeardMarkers(msg); return nil }); err != nil {
		r.t.Fatal(err)
	}
	return out
}

func wantAccepted(t *testing.T, rc protocol.Receipt) {
	t.Helper()
	if rc.Disposition != protocol.Accepted || len(rc.Events) != 1 {
		t.Fatalf("want an accepted receipt with one event, got %+v", rc)
	}
}

// A member who listened records how much was heard. The marker is one event, related to the agent
// message by the annotation relation, written by the sender; the message itself is untouched.
func TestMarkHeardWritesOneMarkerAndLeavesTheMessageUntouched(t *testing.T) {
	r := newHeardRig(t, memstore.New())
	before := r.event(r.agentMsg.EventID)
	head := r.head()

	rc := r.mark(r.owner, "m1", r.agentMsg.EventID, goodHeard("Hello there, this is"))
	wantAccepted(t, rc)

	if r.head() != head+1 {
		t.Fatalf("head %d, want %d", r.head(), head+1)
	}
	got := r.event(rc.Events[0])
	if got.Event.Type != protocol.TypeHeard || got.Event.Sender != testPrincipal.ID || got.Event.StateKey != nil {
		t.Fatalf("marker: %+v", got.Event)
	}
	if want := []protocol.Relation{{EventID: r.agentMsg.EventID, RelType: protocol.RelAnnotation}}; !reflect.DeepEqual(got.Event.Relations, want) {
		t.Fatalf("relations %+v, want %+v", got.Event.Relations, want)
	}
	var hc protocol.HeardContent
	if err := json.Unmarshal(got.Event.Content, &hc); err != nil || hc != goodHeard("Hello there, this is") {
		t.Fatalf("content %+v (%v)", hc, err)
	}
	after := r.event(r.agentMsg.EventID)
	b1, _ := json.Marshal(before)
	b2, _ := json.Marshal(after)
	if !bytes.Equal(b1, b2) || before.Seq != after.Seq {
		t.Fatalf("the message changed:\n%s\n%s", b1, b2)
	}
}

// The sender of the marker is the principal. Nothing in the content can name another one, and a
// client of any kind may send it: the declared kind is a hint, not an authority (INV-22).
func TestMarkHeardTakesTheSenderFromThePrincipalAndNotFromTheKind(t *testing.T) {
	r := newHeardRig(t, memstore.New())
	r.addMember("par_guest", "member", "member", "join")
	b := dialKind(t, r.srv, Principal{ID: "par_guest", Account: "acct_t", Via: ViaDirect}, "text")
	rc := r.markIn(b, r.conv, "m1", r.agentMsg.EventID, goodHeard("Hello"))
	wantAccepted(t, rc)
	if got := r.event(rc.Events[0]).Event.Sender; got != "par_guest" {
		t.Fatalf("sender %q", got)
	}
	raw := json.RawMessage(`{"interrupted":false,"played_ms":1,"total_ms":2,"heard_text":"","method":"estimate","sender":"par_t"}`)
	if rc := r.mark(b, "m2", r.agentMsg.EventID, raw); rc.Disposition != protocol.Rejected || rc.Error.Code != protocol.CodeInvalidCommand {
		t.Fatalf("a sender in the content must be refused: %+v", rc)
	}
}

func dialKind(t *testing.T, srv *Server, p Principal, kind string) *client.Client {
	t.Helper()
	a, b := transport.Pipe()
	go func() { _ = srv.Serve(context.Background(), b, p) }()
	c := client.New(a)
	t.Cleanup(func() { _ = c.Close() })
	if _, err := c.Initialize(context.Background(), protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "t", Kind: kind}}); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestMarkHeardAllowsAnObserverAnEmptyHeardTextAndTheLimitsThemselves(t *testing.T) {
	r := newHeardRig(t, memstore.New())
	r.addMember("par_watch", "member", "observer", "join")
	obs := r.dial(Principal{ID: "par_watch", Account: "acct_t", Via: ViaDirect})
	capMs := protocol.HeardTotalCapMs(heardMessageText)
	cases := []struct {
		name    string
		content protocol.HeardContent
	}{
		{"an observer may mark", goodHeard("Hello")},
		{"empty heard text with played audio", protocol.HeardContent{PlayedMs: 900, TotalMs: 1000, Method: protocol.HeardMethodEstimate}},
		{"nothing played", protocol.HeardContent{TotalMs: 1000, Method: protocol.HeardMethodEstimate}},
		{"played equals total", protocol.HeardContent{PlayedMs: 2000, TotalMs: 2000, HeardText: heardMessageText, Method: protocol.HeardMethodEstimate}},
		{"total at the cap", protocol.HeardContent{PlayedMs: 10, TotalMs: capMs, Method: protocol.HeardMethodEstimate}},
		{"spacing and newlines lost in the heard text", protocol.HeardContent{PlayedMs: 10, TotalMs: 20, HeardText: "Hello\nthere,  this", Method: protocol.HeardMethodEstimate}},
	}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			wantAccepted(t, r.mark(obs, "ok"+string(rune('a'+i)), r.agentMsg.EventID, c.content))
		})
	}
}

// Every refusal leaves the journal as it was.
func TestMarkHeardRefusals(t *testing.T) {
	r := newHeardRig(t, memstore.New())
	other := newHeardRigOnSameServer(t, r)
	r.addMember("par_agent2", "agent", "participant", "join")
	r.addMember("par_gone", "member", "member", "leave")
	capMs := protocol.HeardTotalCapMs(heardMessageText)
	stateEvent := func() string { // the id of the participant state event: exists, but is no message
		var id string
		_ = r.ms.View(store.AsSystem(context.Background()), r.conv, func(rd store.Reader) error {
			st, _ := rd.Latest(protocol.TypeParticipant, testPrincipal.ID)
			id = st.Event.EventID
			return nil
		})
		return id
	}()
	ok := goodHeard("Hello")
	with := func(f func(*protocol.HeardContent)) protocol.HeardContent { c := ok; f(&c); return c }

	cases := []struct {
		name    string
		sender  *client.Client
		conv    string
		target  string
		content any
		code    string
		reason  string
	}{
		{"not a member", r.dial(Principal{ID: "par_stranger", Account: "acct_t", Via: ViaDirect}), r.conv, r.agentMsg.EventID, ok, protocol.CodeUnknownConversation, ""},
		{"a member who left", r.dial(Principal{ID: "par_gone", Account: "acct_t", Via: ViaDirect}), r.conv, r.agentMsg.EventID, ok, protocol.CodeUnknownConversation, ""},
		{"an agent participant", r.dial(Principal{ID: r.agentPar, Account: "acct_t", Via: ViaDirect}), r.conv, r.agentMsg.EventID, ok, protocol.CodeNotAuthorized, "member"},
		{"another agent participant", r.dial(Principal{ID: "par_agent2", Account: "acct_t", Via: ViaDirect}), r.conv, r.agentMsg.EventID, ok, protocol.CodeNotAuthorized, "member"},
		{"unknown conversation", r.owner, "conv_nope", r.agentMsg.EventID, ok, protocol.CodeUnknownConversation, ""},
		{"unknown event", r.owner, r.conv, "evt_nope", ok, protocol.CodeUnknownTarget, "target"},
		{"event of another conversation", r.owner, r.conv, other.agentMsg.EventID, ok, protocol.CodeUnknownTarget, "target"},
		{"no target", r.owner, r.conv, "", ok, protocol.CodeInvalidCommand, "event_id"},
		{"a person's message", r.owner, r.conv, r.userMsg.EventID, ok, protocol.CodeInvalidCommand, "agent message"},
		{"an event that is no message", r.owner, r.conv, stateEvent, ok, protocol.CodeInvalidCommand, "agent message"},
		{"played above total", r.owner, r.conv, r.agentMsg.EventID, with(func(c *protocol.HeardContent) { c.PlayedMs = c.TotalMs + 1 }), protocol.CodeInvalidCommand, "played_ms"},
		{"negative played", r.owner, r.conv, r.agentMsg.EventID, with(func(c *protocol.HeardContent) { c.PlayedMs = -1 }), protocol.CodeInvalidCommand, "played_ms"},
		{"total over the cap", r.owner, r.conv, r.agentMsg.EventID, with(func(c *protocol.HeardContent) { c.PlayedMs, c.TotalMs = 1, capMs+1 }), protocol.CodeInvalidCommand, "total_ms"},
		{"heard text that is no prefix", r.owner, r.conv, r.agentMsg.EventID, with(func(c *protocol.HeardContent) { c.HeardText = "Goodbye" }), protocol.CodeInvalidCommand, "heard_text"},
		{"heard text ends inside a word", r.owner, r.conv, r.agentMsg.EventID, with(func(c *protocol.HeardContent) { c.HeardText = "Hello the" }), protocol.CodeInvalidCommand, "heard_text"},
		{"heard text longer than the message", r.owner, r.conv, r.agentMsg.EventID, with(func(c *protocol.HeardContent) { c.HeardText = heardMessageText + " more" }), protocol.CodeInvalidCommand, "heard_text"},
		{"invalid UTF-8", r.owner, r.conv, r.agentMsg.EventID, json.RawMessage("{\"interrupted\":false,\"played_ms\":1,\"total_ms\":2,\"heard_text\":\"Hello\xff\",\"method\":\"estimate\"}"), protocol.CodeInvalidCommand, "heard_text"},
		{"method aligned", r.owner, r.conv, r.agentMsg.EventID, with(func(c *protocol.HeardContent) { c.Method = "aligned" }), protocol.CodeInvalidCommand, "method"},
		{"no method", r.owner, r.conv, r.agentMsg.EventID, with(func(c *protocol.HeardContent) { c.Method = "" }), protocol.CodeInvalidCommand, "method"},
		{"unknown field", r.owner, r.conv, r.agentMsg.EventID, json.RawMessage(`{"played_ms":1,"total_ms":2,"method":"estimate","extra":1}`), protocol.CodeInvalidCommand, "content"},
		{"no content", r.owner, r.conv, r.agentMsg.EventID, json.RawMessage(``), protocol.CodeInvalidCommand, "content"},
	}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			head, otherHead := r.head(), other.head()
			rc := r.markIn(c.sender, c.conv, "bad"+string(rune('a'+i)), c.target, c.content)
			if rc.Disposition != protocol.Rejected || rc.Error == nil || rc.Error.Code != c.code {
				t.Fatalf("want REJECTED %s, got %+v", c.code, rc)
			}
			if !strings.Contains(rc.Error.Message, c.reason) {
				t.Fatalf("message %q does not say %q", rc.Error.Message, c.reason)
			}
			if r.head() != head || other.head() != otherHead {
				t.Fatal("a refused marker changed the journal")
			}
		})
	}
}

func newHeardRigOnSameServer(t *testing.T, first *heardRig) *heardRig {
	t.Helper()
	r := &heardRig{t: t, ms: first.ms, srv: first.srv, owner: first.owner}
	rc, err := r.owner.CreateConversation(context.Background(), "create-other", "mock", "other")
	if err != nil || rc.ConversationID == "" {
		t.Fatalf("create: %+v %v", rc, err)
	}
	r.conv = rc.ConversationID
	r.agentPar = r.participantOfKind("agent")
	r.agentMsg = r.appendAgentMessage(r.conv, r.agentPar, heardMessageText)
	return r
}

// A marker is a command like any other: the same command_id with the same payload answers with the
// saved receipt and writes nothing; the same command_id with another target or content is a conflict.
func TestMarkHeardIsIdempotentByCommandID(t *testing.T) {
	r := newHeardRig(t, memstore.New())
	second := r.appendAgentMessage(r.conv, r.agentPar, "Another message from the agent")
	first := r.mark(r.owner, "same", r.agentMsg.EventID, goodHeard("Hello"))
	wantAccepted(t, first)
	head := r.head()

	again := r.mark(r.owner, "same", r.agentMsg.EventID, goodHeard("Hello"))
	if !reflect.DeepEqual(again, first) || r.head() != head {
		t.Fatalf("a replay must return the saved receipt and write nothing: %+v vs %+v, head %d vs %d", again, first, r.head(), head)
	}
	if rc := r.mark(r.owner, "same", second.EventID, goodHeard("Hello")); rc.Disposition != protocol.Conflict || rc.Error.Code != protocol.CodeCommandConflict {
		t.Fatalf("another target under the same command_id: %+v", rc)
	}
	if rc := r.mark(r.owner, "same", r.agentMsg.EventID, goodHeard("Hello there,")); rc.Disposition != protocol.Conflict {
		t.Fatalf("other content under the same command_id: %+v", rc)
	}
	if r.head() != head {
		t.Fatal("a conflict changed the journal")
	}
}

// A second marker of the same sender for the same message is a new event; the latest counts.
// Another sender's marker is kept apart.
func TestMarkHeardLatestMarkerPerSenderCounts(t *testing.T) {
	r := newHeardRig(t, memstore.New())
	r.addMember("par_guest", "member", "member", "join")
	guest := r.dial(Principal{ID: "par_guest", Account: "acct_t", Via: ViaDirect})
	m1 := r.mark(r.owner, "m1", r.agentMsg.EventID, protocol.HeardContent{PlayedMs: 100, TotalMs: 1000, Method: protocol.HeardMethodEstimate})
	g1 := r.mark(guest, "g1", r.agentMsg.EventID, protocol.HeardContent{PlayedMs: 200, TotalMs: 1000, Method: protocol.HeardMethodEstimate})
	m2 := r.mark(r.owner, "m2", r.agentMsg.EventID, protocol.HeardContent{PlayedMs: 300, TotalMs: 1000, Method: protocol.HeardMethodEstimate})
	for _, rc := range []protocol.Receipt{m1, g1, m2} {
		wantAccepted(t, rc)
	}
	if m1.Events[0] == m2.Events[0] {
		t.Fatal("a second marker is a new event")
	}
	_ = r.event(m1.Events[0]) // both events are stored
	got := r.markers(r.agentMsg.EventID)
	if len(got) != 2 || got[0].Event.EventID != g1.Events[0] || got[1].Event.EventID != m2.Events[0] {
		t.Fatalf("markers: %+v", got)
	}
}

// A marker also works on an ended segment: only submit_message is diverted to the successor.
func TestMarkHeardIsAllowedOnAnEndedSegment(t *testing.T) {
	r := newHeardRig(t, memstore.New().WithSegmentCap(50*time.Millisecond))
	time.Sleep(120 * time.Millisecond)
	wantAccepted(t, r.mark(r.owner, "m1", r.agentMsg.EventID, goodHeard("Hello")))
}

// The annotation relation is written by the server: a person's message cannot carry it.
func TestSubmitMessageRefusesTheAnnotationRelation(t *testing.T) {
	r := newHeardRig(t, memstore.New())
	head := r.head()
	content, _ := json.Marshal(protocol.SubmitMessageContent{
		Parts:     []protocol.Part{protocol.TextPart("sneaky")},
		Relations: []protocol.Relation{{EventID: r.agentMsg.EventID, RelType: protocol.RelAnnotation}},
	})
	rc, err := r.owner.Command(context.Background(), protocol.Command{CommandID: "s1", Type: protocol.CmdSubmitMessage, ConversationID: r.conv, Content: content})
	if err != nil || rc.Disposition != protocol.Rejected || rc.Error.Code != protocol.CodeInvalidCommand || !strings.Contains(rc.Error.Message, "annotation") {
		t.Fatalf("want REJECTED invalid_command naming the annotation: %+v %v", rc, err)
	}
	if r.head() != head {
		t.Fatal("the refused message changed the journal")
	}
	// Another relation type is still accepted.
	content, _ = json.Marshal(protocol.SubmitMessageContent{
		Parts:     []protocol.Part{protocol.TextPart("a reply")},
		Relations: []protocol.Relation{{EventID: r.agentMsg.EventID, RelType: protocol.RelReply}},
	})
	rc, err = r.owner.Command(context.Background(), protocol.Command{CommandID: "s2", Type: protocol.CmdSubmitMessage, ConversationID: r.conv, Content: content})
	if err != nil || rc.Disposition != protocol.Accepted {
		t.Fatalf("a reply relation must still work: %+v %v", rc, err)
	}
}
