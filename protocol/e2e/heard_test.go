// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
)

func markHeard(t *testing.T, c *client.Client, conv, id, target string, in protocol.HeardContent) protocol.Receipt {
	t.Helper()
	tg, _ := json.Marshal(protocol.MarkHeardTarget{EventID: target})
	body, _ := json.Marshal(in)
	r, err := c.Command(ctx(t), protocol.Command{CommandID: id, Type: protocol.CmdMarkHeard, ConversationID: conv, Target: tg, Content: body})
	if err != nil {
		t.Fatalf("mark_heard %s: %v", id, err)
	}
	return r
}

// A person marks how much of an agent reply it heard, through the real server path (ADR 0038).
func TestMarkHeardThroughTheServer(t *testing.T) {
	st := memstore.New()
	srv, err := server.New(server.Config{
		MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1,
		Store:  st,
		Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	c := bindings[0].setup(t, srv)(t, alice)
	start(t, c)
	conv := newConversation(t, c, "mock")
	sub, err := c.Subscribe(ctx(t), conv, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.SendText(ctx(t), conv, "m1", "hello"); err != nil {
		t.Fatal(err)
	}
	mine := nextMessage(t, sub, isMessage)
	reply := nextMessage(t, sub, isMessage)
	var mc protocol.MessageContent
	if err := json.Unmarshal(reply.Content, &mc); err != nil || mc.Agent == nil {
		t.Fatalf("the reply carries no agent attribution: %s", reply.Content)
	}
	var before []byte
	read := func(fn func(store.Reader)) {
		t.Helper()
		if err := st.View(store.AsSystem(ctx(t)), conv, func(r store.Reader) error { fn(r); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	read(func(r store.Reader) { e, _ := r.Event(reply.EventID); before, _ = json.Marshal(e.Event) })

	first := protocol.HeardContent{Interrupted: true, PlayedMs: 1000, TotalMs: 5000, HeardText: "You said:", Method: protocol.HeardMethodEstimate}
	r1 := markHeard(t, c, conv, "h1", reply.EventID, first)
	if r1.Disposition != protocol.Accepted || len(r1.Events) != 1 {
		t.Fatalf("first marker: %+v", r1)
	}
	read(func(r store.Reader) {
		ms := r.HeardMarkers(reply.EventID)
		if len(ms) != 1 || ms[0].Event.EventID != r1.Events[0] || ms[0].Event.Sender != alice.ID {
			t.Fatalf("heard markers: %+v", ms)
		}
		rel := ms[0].Event.Relations
		if len(rel) != 1 || rel[0].EventID != reply.EventID || rel[0].RelType != protocol.RelAnnotation {
			t.Fatalf("relations: %+v", rel)
		}
	})

	second := protocol.HeardContent{Interrupted: false, PlayedMs: 3000, TotalMs: 3000, HeardText: "You said: hello", Method: protocol.HeardMethodEstimate}
	r2 := markHeard(t, c, conv, "h2", reply.EventID, second)
	if r2.Disposition != protocol.Accepted {
		t.Fatalf("second marker: %+v", r2)
	}
	read(func(r store.Reader) {
		ms := r.HeardMarkers(reply.EventID)
		if len(ms) != 1 || ms[0].Event.EventID != r2.Events[0] {
			t.Fatalf("the later marker must supersede: %+v", ms)
		}
		e, _ := r.Event(reply.EventID)
		after, _ := json.Marshal(e.Event)
		if !bytes.Equal(before, after) {
			t.Fatalf("the reply changed:\n%s\n%s", before, after)
		}
	})

	if r := markHeard(t, c, conv, "h3", mine.EventID, first); r.Disposition != protocol.Rejected {
		t.Fatalf("a marker on the person's own message must be refused: %+v", r)
	}

	// The heard events are in the timeline but are not messages for the client.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		heard := 0
		for _, e := range sub.View().Timeline {
			if e.Type == protocol.TypeHeard {
				heard++
			}
		}
		if heard == 2 {
			break
		}
		if _, err := sub.Next(ctx(t)); err != nil {
			t.Fatal(err)
		}
	}
	if pv := client.Project(conv, alice.ID, sub.View()); len(pv.Messages) != 2 {
		t.Fatalf("the projection has %d messages, want 2", len(pv.Messages))
	}
}
