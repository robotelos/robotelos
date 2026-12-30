// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/transport"
)

type viaRig struct {
	t   *testing.T
	ctx context.Context
	ms  *memstore.Store
	srv *server.Server
}

func newViaRig(t *testing.T, ms *memstore.Store) viaRig {
	t.Helper()
	srv, err := server.New(server.Config{Store: ms, Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(cancel)
	return viaRig{t: t, ctx: ctx, ms: ms, srv: srv}
}

// connect returns the client of the person id who comes by the path via, and every byte the server sends them.
func (r viaRig) connect(id, via string) (*robotelos.Client, *recorded) {
	r.t.Helper()
	a, b := transport.Pipe()
	go func() { _ = r.srv.Serve(r.ctx, b, server.Principal{ID: id, Account: "acct_1", Display: id, Via: via}) }()
	rec := &recorded{Conn: a, seen: make(chan string, 1000)}
	c, err := robotelos.FromConn(r.ctx, rec, "via-test")
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { _ = c.Close() })
	return c, rec
}

type recorded struct {
	transport.Conn
	seen chan string
}

func (c *recorded) Recv(ctx context.Context) ([]byte, error) {
	m, err := c.Conn.Recv(ctx)
	c.seen <- string(m)
	return m, err //nolint:wrapcheck // a pass-through of the connection under test
}

func (r viaRig) events(conversationID string) []protocol.Event {
	r.t.Helper()
	var out []protocol.Event
	if err := r.ms.View(store.AsSystem(r.ctx), conversationID, func(rd store.Reader) error {
		for _, st := range rd.Range(0, 1000) {
			out = append(out, st.Event)
		}
		return nil
	}); err != nil {
		r.t.Fatal(err)
	}
	return out
}

func participantOf(t *testing.T, ev protocol.Event) protocol.ParticipantContent {
	t.Helper()
	var pc protocol.ParticipantContent
	if err := json.Unmarshal(ev.Content, &pc); err != nil {
		t.Fatal(err)
	}
	return pc
}

// Every event a person causes says by which path they came, and an agent says by which path its owner added it. The two
// sources are a gateway and a direct login. No client is told: the path names the operator's credential.
func TestThePathIsStoredWithEveryEventOfAPersonAndNeverSent(t *testing.T) {
	r := newViaRig(t, memstore.New())
	for _, via := range []string{server.ViaDirect, server.ViaGateway("par_gw-shop")} {
		c, wire := r.connect("par_xuna", via)
		conv, err := c.StartGroup(r.ctx, "group", "mock")
		if err != nil {
			t.Fatal(err)
		}
		if err := conv.AddAgent(r.ctx, "mock"); err != nil {
			t.Fatal(err)
		}
		if err := conv.Send(r.ctx, "hello"); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Open(r.ctx, conv.ID()); err != nil { // a snapshot, beside the frames so far
			t.Fatal(err)
		}
		agents, messages := 0, 0
		for _, ev := range r.events(conv.ID()) {
			if ev.Sender == "par_xuna" && ev.Via != via {
				t.Errorf("%s: %s is stored with via %q", via, ev.Type, ev.Via)
			}
			if ev.Sender != "par_xuna" && ev.Via != "" {
				t.Errorf("%s: an event of the agent is stored with via %q", via, ev.Via)
			}
			switch ev.Type {
			case protocol.TypeMessage:
				messages++
			case protocol.TypeParticipant:
				pc := participantOf(t, ev)
				want := ""
				if pc.Kind == "agent" {
					agents++
					want = via
				}
				if pc.OwnerVia != want {
					t.Errorf("%s: a participant of kind %s is stored with owner_via %q, want %q", via, pc.Kind, pc.OwnerVia, want)
				}
			}
		}
		if agents != 2 || messages == 0 {
			t.Fatalf("%s: %d agents and %d messages stored", via, agents, messages)
		}
		_ = c.Close()
		var all strings.Builder
		for len(wire.seen) > 0 {
			all.WriteString(<-wire.seen)
		}
		sent := all.String()
		if !strings.Contains(sent, `"agent_id":"mock"`) || !strings.Contains(sent, `"owner":"par_xuna"`) {
			t.Fatalf("%s: the client was not sent the agent: %s", via, sent)
		}
		if strings.Contains(sent, `via"`) || strings.Contains(sent, "par_gw-shop") {
			t.Errorf("%s: the path was sent to a client", via)
		}
	}
}

// Every kind of command a person sends leaves its path in the events it writes, also the last one, with which they leave
// together with the agents they added.
func TestThePathIsStoredWithEveryKindOfCommandAPersonSends(t *testing.T) {
	r := newViaRig(t, memstore.New())
	path := map[string]string{"par_xuna": server.ViaGateway("par_gw-shop"), "par_bob": server.ViaDirect}
	owner, _ := r.connect("par_xuna", path["par_xuna"])
	bob, _ := r.connect("par_bob", path["par_bob"])
	conv, err := owner.StartGroup(r.ctx, "group")
	if err != nil {
		t.Fatal(err)
	}
	must := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	must("invite", conv.Invite(r.ctx, "par_bob", "member"))
	joined, err := bob.Join(r.ctx, conv.ID())
	must("join", err)
	must("role", conv.SetRole(r.ctx, "par_bob", "owner"))
	must("add the agent", conv.AddAgent(r.ctx, "mock"))
	agent := ""
	for _, ev := range r.events(conv.ID()) {
		if ev.Type == protocol.TypeParticipant && participantOf(t, ev).Kind == "agent" {
			agent = *ev.StateKey
		}
	}
	answer, err := conv.Ask(r.ctx, "hello", robotelos.Mention(agent))
	must("ask", err)
	must("ask for an approval", conv.Send(r.ctx, "run ls", robotelos.Mention(agent)))
	approval, err := conv.WaitApproval(r.ctx)
	must("wait for the approval", err)
	must("approve", conv.Approve(r.ctx, approval.ID))
	must("read", conv.MarkRead(r.ctx, answer.EventID))
	must("heard", conv.MarkHeard(r.ctx, answer.EventID, protocol.HeardContent{HeardText: "You said"}))
	must("leave", conv.Leave(r.ctx))
	must("speak after the owner left", joined.Send(r.ctx, "bye"))

	seen := map[string]int{}
	var last protocol.ParticipantContent // the agent, as it was written last
	for _, ev := range r.events(conv.ID()) {
		if ev.Via != path[ev.Sender] {
			t.Errorf("%s of %s is stored with via %q", ev.Type, ev.Sender, ev.Via)
		}
		if ev.Via != "" {
			seen[ev.Type]++
		}
		if ev.Type == protocol.TypeParticipant {
			if pc := participantOf(t, ev); pc.Kind == "agent" {
				last = pc
			}
		}
	}
	for _, typ := range []string{protocol.TypeConversation, protocol.TypeParticipant, protocol.TypeMessage, protocol.TypeObligation, protocol.TypeSurface, protocol.TypeRead, protocol.TypeHeard} {
		if seen[typ] == 0 {
			t.Errorf("no %s of a person was stored: %v", typ, seen)
		}
	}
	if last.Membership != "leave" || last.OwnerVia != path["par_xuna"] {
		t.Errorf("the agent that left with its owner: %+v", last)
	}
}

// The path by which an agent was added stays when another person's command writes its state again.
func TestThePathOfAnAgentsOwnerSurvivesARollover(t *testing.T) {
	const window = 200 * time.Millisecond
	r := newViaRig(t, memstore.New().WithSegmentCap(window))
	owner, _ := r.connect("par_xuna", server.ViaGateway("par_gw-shop"))
	conv, err := owner.StartGroup(r.ctx, "group", "mock")
	if err != nil {
		t.Fatal(err)
	}
	first := conv.ID()
	if err := conv.Invite(r.ctx, "par_bob", "member"); err != nil {
		t.Fatal(err)
	}
	bob, _ := r.connect("par_bob", server.ViaDirect)
	joined, err := bob.Join(r.ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(window)
	if err := joined.Send(r.ctx, "hello"); err != nil {
		t.Fatal(err)
	}
	if joined.ID() == first {
		t.Fatal("the segment did not roll over")
	}
	agents := 0
	for _, ev := range r.events(joined.ID()) {
		if ev.Type != protocol.TypeParticipant {
			continue
		}
		if ev.Via != server.ViaDirect {
			t.Errorf("the state bob's message carried over is stored with via %q", ev.Via)
		}
		if pc := participantOf(t, ev); pc.Kind == "agent" {
			agents++
			if pc.OwnerVia != server.ViaGateway("par_gw-shop") {
				t.Errorf("owner_via = %q after the rollover", pc.OwnerVia)
			}
		}
	}
	if agents != 1 {
		t.Fatalf("%d agents carried over", agents)
	}
}

// Without a known path nobody could tell later who may answer the agent, so it is not added.
func TestAnAgentIsNotAddedOnAnUnknownPath(t *testing.T) {
	r := newViaRig(t, memstore.New())
	c, _ := r.connect("par_una", "")
	if _, err := c.Start(r.ctx, "mock", "direct"); err == nil {
		t.Error("a direct conversation with an agent was started")
	}
	if _, err := c.StartGroup(r.ctx, "group", "mock"); err == nil {
		t.Error("a group with an agent was started")
	}
	conv, err := c.StartGroup(r.ctx, "group")
	if err != nil {
		t.Fatalf("a group without an agent: %v", err)
	}
	if err := conv.AddAgent(r.ctx, "mock"); err == nil {
		t.Error("an agent was added")
	}
}

func TestTheSamePersonByAnotherPathIsAnotherIdentity(t *testing.T) {
	direct := server.Principal{ID: "par_una", Account: "acct_1", Via: server.ViaDirect}
	for name, via := range map[string]string{"a gateway": server.ViaGateway("par_gw"), "a gateway called direct": server.ViaGateway(server.ViaDirect), "unknown": ""} {
		other := direct
		other.Via = via
		if direct.SameIdentity(other) {
			t.Errorf("%s: the same identity as a direct login", name)
		}
	}
	if !direct.SameIdentity(direct) {
		t.Error("not the same identity as itself")
	}
}

// During a deploy two versions run side by side. A participant with a field this version does not know is carried over.
func TestARolloverKeepsAParticipantWithAnUnknownField(t *testing.T) {
	const window = 200 * time.Millisecond
	ms := memstore.New().WithSegmentCap(window)
	r := newViaRig(t, ms)
	c, _ := r.connect("par_una", server.ViaDirect)
	conv, err := c.StartGroup(r.ctx, "group")
	if err != nil {
		t.Fatal(err)
	}
	key := "par_agent"
	newer := protocol.Event{
		EventID: protocol.NewID("evt"), ConversationID: conv.ID(), Type: protocol.TypeParticipant, Sender: "par_una", StateKey: &key, CreatedAt: "2026-01-01T00:00:00Z",
		Content: json.RawMessage(`{"kind":"agent","role":"participant","membership":"join","display":"Mock","owner":"par_una","agent":{"agent_id":"mock","version":"1"},"verification":"authenticated","of_a_newer_version":1}`),
	}
	if err := ms.Update(store.AsSystem(r.ctx), conv.ID(), func(tx store.Tx) error {
		_, err := tx.Append("par_una", "newer", []protocol.Event{newer})
		return err //nolint:wrapcheck // a test
	}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(window)
	if err := conv.Send(r.ctx, "hello"); err != nil {
		t.Fatal(err)
	}
	for _, ev := range r.events(conv.ID()) {
		if ev.Type == protocol.TypeParticipant && *ev.StateKey == key {
			return
		}
	}
	t.Fatal("the agent is missing in the successor")
}
