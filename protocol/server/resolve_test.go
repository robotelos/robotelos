// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/transport"
)

// fixedReplyAgent answers every turn with one fixed turn.
type fixedReplyAgent struct {
	fuzzAgent
	turn protocol.AgentTurn
}

func (a fixedReplyAgent) Reply(context.Context, []protocol.Event) (protocol.AgentTurn, error) {
	return a.turn, nil
}

type resolveClient struct {
	t *testing.T
	c transport.Conn
}

func newResolveClient(t *testing.T, cfg Config) (*resolveClient, *memstore.Store) {
	t.Helper()
	ms := memstore.New()
	cfg.Store = ms
	cfg.Workers = 1
	cfg.TurnPoll = 10 * time.Millisecond
	srv, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	a, b := transport.Pipe()
	go func() { _ = srv.Serve(context.Background(), b, testPrincipal) }()
	rc := &resolveClient{t: t, c: a}
	rc.call(protocol.OpInitialize, protocol.InitializeRequest{ProtocolVersions: []string{"1"}})
	return rc, ms
}

func (rc *resolveClient) call(op string, body any) protocol.Envelope {
	rc.t.Helper()
	raw, _ := json.Marshal(body)
	req, _ := json.Marshal(protocol.Request{ID: op, Op: op, Body: raw})
	if err := rc.c.Send(context.Background(), req); err != nil {
		rc.t.Fatal(err)
	}
	return readUntil(rc.t, rc.c, op)
}

func (rc *resolveClient) command(id, typ, conv, content string) protocol.Receipt {
	rc.t.Helper()
	env := rc.call(protocol.OpCommand, protocol.Command{
		CommandID: id, Type: typ, ConversationID: conv, Content: json.RawMessage(content),
	})
	var rcp protocol.Receipt
	if err := json.Unmarshal(env.Result, &rcp); err != nil {
		rc.t.Fatalf("receipt: %v: %s", err, env.Result)
	}
	return rcp
}

// waitAgentText waits until an agent event of the type carries text, and returns the text and the
// outcome status (empty for a message).
func waitAgentText(t *testing.T, ms *memstore.Store, conv, typ string) (text, status string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_ = ms.View(store.AsSystem(context.Background()), conv, func(r store.Reader) error {
			for _, st := range r.Range(0, 100) {
				if st.Event.Type != typ {
					continue
				}
				var parts []protocol.Part
				if typ == protocol.TypeOutcome {
					var oc protocol.OutcomeContent
					if json.Unmarshal(st.Event.Content, &oc) == nil {
						parts, status = oc.Parts, oc.Status
					}
				} else {
					var mc protocol.MessageContent
					// The person's own message is a message too: only an agent's has an agent reference.
					if json.Unmarshal(st.Event.Content, &mc) == nil && mc.Agent != nil {
						parts = mc.Parts
					}
				}
				var sb strings.Builder
				for _, p := range parts {
					if p.Text != nil {
						sb.WriteString(*p.Text)
					}
				}
				if sb.Len() > 0 {
					text = sb.String()
				}
			}
			return nil
		})
		if text != "" {
			return text, status
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("no %s event with text arrived", typ)
	return "", ""
}

func replyAgent(id, text string) AgentSpec {
	return AgentSpec{ID: id, Version: "1", Display: id, Agent: fixedReplyAgent{turn: protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart(text)}}}}
}

func resolveOnly(spec AgentSpec) func(string) (AgentSpec, bool) {
	return func(id string) (AgentSpec, bool) { return spec, id == spec.ID }
}

// An agent that only the resolver knows can be added to a group, gets the turn, and its reply is committed.
func TestResolvedAgentIsAddedAndAnswers(t *testing.T) {
	rc, ms := newResolveClient(t, Config{
		Agents:  []AgentSpec{replyAgent("fixed", "from fixed")},
		Resolve: resolveOnly(replyAgent("rel-1", "from resolved")),
	})
	rcp := rc.command("c1", protocol.CmdCreateConversation, "", `{"kind":"group","participants":[{"agent_id":"fixed"}]}`)
	if rcp.ConversationID == "" {
		t.Fatalf("create: %+v", rcp)
	}
	add := rc.command("c2", protocol.CmdUpdateParticipant, rcp.ConversationID, `{"membership":"join","agent_id":"rel-1"}`)
	if add.Disposition == protocol.Rejected {
		t.Fatalf("add resolved agent: %+v", add.Error)
	}
	// In a group an agent answers only when it is mentioned: find its participant id.
	var parID string
	_ = ms.View(store.AsSystem(context.Background()), rcp.ConversationID, func(r store.Reader) error {
		for _, st := range r.Range(0, 100) {
			var pc protocol.ParticipantContent
			if st.Event.Type == protocol.TypeParticipant && st.Event.StateKey != nil &&
				json.Unmarshal(st.Event.Content, &pc) == nil && pc.Agent != nil && pc.Agent.AgentID == "rel-1" {
				parID = *st.Event.StateKey
			}
		}
		return nil
	})
	if parID == "" {
		t.Fatal("the resolved agent is not a participant")
	}
	rc.command("m1", protocol.CmdSubmitMessage, rcp.ConversationID, `{"parts":[{"text":"hi"}],"mentions":["`+parID+`"]}`)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var found bool
		_ = ms.View(store.AsSystem(context.Background()), rcp.ConversationID, func(r store.Reader) error {
			for _, st := range r.Range(0, 100) {
				if strings.Contains(string(st.Event.Content), "from resolved") {
					found = true
				}
			}
			return nil
		})
		if found {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the resolved agent's reply was not committed")
}

// A direct conversation can start with a resolved agent.
func TestResolvedAgentStartsADirectConversation(t *testing.T) {
	rc, ms := newResolveClient(t, Config{Resolve: resolveOnly(replyAgent("rel-1", "hello from rel"))})
	rcp := rc.command("c1", protocol.CmdCreateConversation, "", `{"kind":"direct","participants":[{"agent_id":"rel-1"}]}`)
	if rcp.ConversationID == "" {
		t.Fatalf("create: %+v", rcp)
	}
	rc.command("m1", protocol.CmdSubmitMessage, rcp.ConversationID, `{"parts":[{"text":"hi"}]}`)
	if text, _ := waitAgentText(t, ms, rcp.ConversationID, protocol.TypeMessage); text != "hello from rel" {
		t.Fatalf("reply = %q", text)
	}
}

// An id that is neither fixed nor resolved is still an unknown agent.
func TestUnresolvedAgentIsUnknown(t *testing.T) {
	rc, _ := newResolveClient(t, Config{
		Agents:  []AgentSpec{replyAgent("fixed", "x")},
		Resolve: resolveOnly(replyAgent("rel-1", "y")),
	})
	rcp := rc.command("c1", protocol.CmdCreateConversation, "", `{"kind":"direct","participants":[{"agent_id":"nobody"}]}`)
	if rcp.Disposition != protocol.Rejected || rcp.Error == nil || rcp.Error.Code != protocol.CodeUnknownTarget {
		t.Fatalf("create: %+v", rcp)
	}
	grp := rc.command("c2", protocol.CmdCreateConversation, "", `{"kind":"group","participants":[{"agent_id":"fixed"}]}`)
	add := rc.command("c3", protocol.CmdUpdateParticipant, grp.ConversationID, `{"membership":"join","agent_id":"nobody"}`)
	if add.Disposition != protocol.Rejected || add.Error == nil || add.Error.Code != protocol.CodeUnknownTarget {
		t.Fatalf("add: %+v", add)
	}
}

// A fixed agent wins over the resolver for the same id.
func TestFixedAgentWinsOverResolve(t *testing.T) {
	rc, ms := newResolveClient(t, Config{
		Agents:  []AgentSpec{replyAgent("same", "from fixed")},
		Resolve: resolveOnly(replyAgent("same", "from resolved")),
	})
	rcp := rc.command("c1", protocol.CmdCreateConversation, "", `{"kind":"direct","participants":[{"agent_id":"same"}]}`)
	rc.command("m1", protocol.CmdSubmitMessage, rcp.ConversationID, `{"parts":[{"text":"hi"}]}`)
	if text, _ := waitAgentText(t, ms, rcp.ConversationID, protocol.TypeMessage); text != "from fixed" {
		t.Fatalf("reply = %q", text)
	}
}

// An agent that returns a failed outcome with a message and no error shows that message to the person.
func TestFailedOutcomeDeliversTheAgentsMessage(t *testing.T) {
	const msg = "the model of this release is not served here"
	spec := AgentSpec{ID: "rel-1", Version: "1", Display: "rel", Agent: fixedReplyAgent{turn: protocol.AgentTurn{
		Parts: []protocol.Part{protocol.TextPart(msg)}, Outcome: "failed",
	}}}
	rc, ms := newResolveClient(t, Config{Resolve: resolveOnly(spec)})
	rcp := rc.command("c1", protocol.CmdCreateConversation, "", `{"kind":"direct","participants":[{"agent_id":"rel-1"}]}`)
	rc.command("m1", protocol.CmdSubmitMessage, rcp.ConversationID, `{"parts":[{"text":"hi"}]}`)
	text, status := waitAgentText(t, ms, rcp.ConversationID, protocol.TypeOutcome)
	if text != msg || status != "failed" {
		t.Fatalf("outcome = %q, %q", text, status)
	}
}
