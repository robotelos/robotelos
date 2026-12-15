// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/transport"
)

// When a conversation reaches the end of its segment, a message is answered with
// conversation_ended and the successor. The successor has the members, links back,
// and is created once however often the message is sent.
func TestMessageToAnEndedSegmentIsAnsweredWithTheSuccessor(t *testing.T) {
	const window = 200 * time.Millisecond
	ms := memstore.New().WithSegmentCap(window)
	agents := []AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: answeringAgent{}}}
	front, err := New(Config{Store: ms, Agents: agents, Workers: -1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(front.Close)

	a, b := transport.Pipe()
	claimed := testPrincipal
	claimed.Claims = map[string]string{"tier": "beta"}
	go func() { _ = front.Serve(context.Background(), b, claimed) }()
	call := func(id string, cmd protocol.Command) protocol.Receipt {
		t.Helper()
		body, _ := json.Marshal(cmd)
		req, _ := json.Marshal(protocol.Request{ID: id, Op: protocol.OpCommand, Body: body})
		if err := a.Send(context.Background(), req); err != nil {
			t.Fatal(err)
		}
		for {
			m, err := a.Recv(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			var env protocol.Envelope
			if json.Unmarshal(m, &env) == nil && env.Kind() == "response" && env.ID == id {
				var rcp protocol.Receipt
				if err := json.Unmarshal(env.Result, &rcp); err != nil {
					t.Fatalf("%s: %v (%s)", id, err, env.Result)
				}
				return rcp
			}
		}
	}
	initBody, _ := json.Marshal(protocol.InitializeRequest{ProtocolVersions: []string{"1"}})
	req, _ := json.Marshal(protocol.Request{ID: "init", Op: protocol.OpInitialize, Body: initBody})
	if err := a.Send(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Recv(context.Background()); err != nil {
		t.Fatal(err)
	}

	created := call("create", protocol.Command{
		CommandID: "c1", Type: protocol.CmdCreateConversation,
		Content: json.RawMessage(`{"kind":"direct","participants":[{"agent_id":"mock"}]}`),
	})
	old := created.ConversationID
	if old == "" {
		t.Fatalf("create: %+v", created)
	}
	say := func(id, conv string) protocol.Receipt {
		return call(id, protocol.Command{
			CommandID: id, Type: protocol.CmdSubmitMessage, ConversationID: conv,
			Content: json.RawMessage(`{"parts":[{"text":"hi"}]}`),
		})
	}
	if r := say("m1", old); r.Disposition != protocol.Accepted {
		t.Fatalf("a message inside the segment: %+v", r)
	}

	time.Sleep(window + 50*time.Millisecond)
	ended := say("m2", old)
	if ended.Disposition != protocol.Rejected || ended.Error == nil || ended.Error.Code != protocol.CodeConversationEnded || ended.Error.Successor == "" {
		t.Fatalf("a message after the segment ended: %+v", ended)
	}
	next := ended.Error.Successor
	if again := say("m3", old); again.Error == nil || again.Error.Successor != next {
		t.Fatalf("a second message must get the same successor %q: %+v", next, again)
	}

	conversation := func(conv string) protocol.ConversationContent {
		var c protocol.ConversationContent
		err := ms.View(store.AsSystem(context.Background()), conv, func(r store.Reader) error {
			ev, ok := r.Latest(protocol.TypeConversation, "")
			if !ok {
				t.Fatalf("%s has no conversation event", conv)
			}
			return json.Unmarshal(ev.Event.Content, &c)
		})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if c := conversation(old); c.Successor != next {
		t.Errorf("the old conversation names successor %q, want %q", c.Successor, next)
	}
	if c := conversation(next); c.Predecessor != old || c.Successor != "" || c.Kind != "direct" || c.Labels["tier"] != "beta" {
		t.Errorf("the successor's conversation event: %+v", c)
	}
	var members map[string]store.Member
	var head uint64
	if err := ms.View(store.AsSystem(context.Background()), next, func(r store.Reader) error {
		members, head = r.Members(), r.Head()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	agents2, humans := 0, 0
	for id, m := range members {
		if m.Kind == "agent" {
			agents2++
		}
		if id == testPrincipal.ID && m.Membership == "join" {
			humans++
		}
	}
	if agents2 != 1 || humans != 1 {
		t.Errorf("the successor has members %+v, want the principal and one agent", members)
	}
	if head != 3 { // conversation event, owner, agent: created once, not once per message
		t.Errorf("the successor's head is %d, want 3", head)
	}

	// The successor takes the conversation on.
	if r := say("m4", next); r.Disposition != protocol.Accepted {
		t.Fatalf("a message to the successor: %+v", r)
	}
}
