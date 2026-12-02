//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport"
)

var alice = server.Principal{ID: "par_alice", Account: "acct_1", Display: "Alice"}

// newServer starts a protocol server on a store. Two servers on stores that
// share one database stand in for two replicas.
func newServer(t *testing.T, s *Store) *server.Server {
	t.Helper()
	srv, err := server.New(server.Config{
		Store:  s,
		Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return srv
}

func connect(t *testing.T, srv *server.Server) *client.Client {
	t.Helper()
	a, b := transport.Pipe()
	go func() { _ = srv.Serve(context.Background(), b, alice) }()
	c := client.New(a)
	t.Cleanup(func() { _ = c.Close() })
	if _, err := c.Initialize(context.Background(), protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "it"}}); err != nil {
		t.Fatal(err)
	}
	return c
}

func tctx(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func next(t *testing.T, sub *client.Subscription, want func(protocol.Event) bool) protocol.Event {
	t.Helper()
	for {
		f, err := sub.Next(tctx(t))
		if err != nil {
			t.Fatalf("next frame: %v", err)
		}
		if want(f.Event) {
			return f.Event
		}
	}
}

func textOf(t *testing.T, e protocol.Event) string {
	t.Helper()
	var mc protocol.MessageContent
	if json.Unmarshal(e.Content, &mc) != nil || len(mc.Parts) == 0 || mc.Parts[0].Text == nil {
		t.Fatalf("not a text message: %s", e.Content)
	}
	return *mc.Parts[0].Text
}

func isType(typ string) func(protocol.Event) bool {
	return func(e protocol.Event) bool { return e.Type == typ }
}

// The whole round trip works on PostgreSQL: a conversation, a reply from the
// mock agent, an idempotent retry, and a snapshot that has what was written.
func TestServerRoundTripOnPostgres(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	st := sd.newStore(t)
	srv := newServer(t, st)
	t.Cleanup(srv.Close)
	c := connect(t, srv)

	rcp, err := c.CreateConversation(tctx(t), "create-1", "mock", "pg")
	if err != nil || rcp.Disposition != protocol.Accepted {
		t.Fatalf("create: %+v, %v", rcp, err)
	}
	conv := rcp.ConversationID
	sub, err := c.Subscribe(tctx(t), conv, nil)
	if err != nil {
		t.Fatal(err)
	}
	first, err := c.SendText(tctx(t), conv, "msg-1", "hello")
	if err != nil || first.Disposition != protocol.Accepted {
		t.Fatalf("send: %+v, %v", first, err)
	}
	reply := next(t, sub, func(e protocol.Event) bool { return e.Type == protocol.TypeMessage && e.Sender != alice.ID })
	if textOf(t, reply) != "You said: hello" {
		t.Fatalf("reply: %s", reply.Content)
	}
	again, err := c.SendText(tctx(t), conv, "msg-1", "hello")
	if err != nil || again.ReceiptID != first.ReceiptID {
		t.Fatalf("a retry must return the original receipt: %+v vs %+v, %v", again, first, err)
	}
	conflict, err := c.SendText(tctx(t), conv, "msg-1", "something else")
	if err != nil || conflict.Disposition != protocol.Conflict {
		t.Fatalf("a reused command_id with another payload must conflict: %+v, %v", conflict, err)
	}
}

// Nothing is lost when the server process goes away: a new server on the same
// database serves the journal, and a pending approval raised by the first one
// can be answered through the second.
func TestJournalAndPendingApprovalSurviveARestart(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	st := sd.newStore(t)
	srv1 := newServer(t, st)
	c1 := connect(t, srv1)
	rcp, err := c1.CreateConversation(tctx(t), "create-r", "mock", "restart")
	if err != nil || rcp.Disposition != protocol.Accepted {
		t.Fatalf("create: %+v, %v", rcp, err)
	}
	conv := rcp.ConversationID
	sub1, err := c1.Subscribe(tctx(t), conv, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c1.SendText(tctx(t), conv, "m1", "run ls -la"); err != nil {
		t.Fatal(err)
	}
	obl := next(t, sub1, isType(protocol.TypeObligation))
	oblID := *obl.StateKey
	_ = c1.Close()
	srv1.Close() // the first process is gone

	srv2 := newServer(t, sd.newStore(t)) // a new process, the same database
	t.Cleanup(srv2.Close)
	c2 := connect(t, srv2)
	sub2, err := c2.Subscribe(tctx(t), conv, nil)
	if err != nil {
		t.Fatal(err)
	}
	view := sub2.View()
	oc, ok := view.Obligation(oblID)
	if !ok || oc.Status != protocol.ObligationOpen {
		t.Fatalf("the open obligation must survive the restart: %+v %v", oc, ok)
	}
	// The new process answers the old process's approval; the pending turn was
	// kept in the database, so the agent resumes and the action "runs".
	ans, err := c2.AnswerObligation(tctx(t), sub2, oblID, protocol.AnswerApprove)
	if err != nil || ans.Disposition != protocol.Accepted {
		t.Fatalf("answer after restart: %+v, %v", ans, err)
	}
	out := next(t, sub2, isType(protocol.TypeOutcome))
	if !strings.Contains(string(out.Content), "Done. Ran: ls -la") {
		t.Fatalf("outcome: %s", out.Content)
	}
}

// Two servers on one database behave as one: a command is idempotent across them
// and frames committed through one reach a client connected to the other.
func TestTwoReplicasShareOneJournal(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	st := sd.newStore(t)
	a, b := newServer(t, st), newServer(t, sd.newStore(t))
	t.Cleanup(a.Close)
	t.Cleanup(b.Close)
	ca, cb := connect(t, a), connect(t, b)

	rcp, err := ca.CreateConversation(tctx(t), "create-two", "mock", "two replicas")
	if err != nil || rcp.Disposition != protocol.Accepted {
		t.Fatalf("create: %+v, %v", rcp, err)
	}
	conv := rcp.ConversationID
	// The same create, retried through the other replica, finds the first answer.
	same, err := cb.CreateConversation(tctx(t), "create-two", "mock", "two replicas")
	if err != nil || same.ConversationID != conv || same.ReceiptID != rcp.ReceiptID {
		t.Fatalf("create retried on the other replica: %+v, %v", same, err)
	}

	subB, err := cb.Subscribe(tctx(t), conv, nil)
	if err != nil {
		t.Fatal(err)
	}
	sent, err := ca.SendText(tctx(t), conv, "via-a", "written through replica A")
	if err != nil || sent.Disposition != protocol.Accepted {
		t.Fatalf("send: %+v, %v", sent, err)
	}
	got := next(t, subB, func(e protocol.Event) bool { return e.Type == protocol.TypeMessage && e.Sender == alice.ID })
	if textOf(t, got) != "written through replica A" {
		t.Fatalf("replica B delivered %s", got.Content)
	}
	retry, err := cb.SendText(tctx(t), conv, "via-a", "written through replica A")
	if err != nil || retry.ReceiptID != sent.ReceiptID {
		t.Fatalf("the same command through replica B must return the original receipt: %+v, %v", retry, err)
	}
	// Frames are in order and contiguous, whichever replica produced them: the
	// agent's reply, committed through replica A, follows the message directly.
	at := subB.Checkpoint().Sequence
	f, err := subB.Next(tctx(t))
	if err != nil {
		t.Fatal(err)
	}
	if f.Cursor.Sequence != at+1 || f.Event.Sender == alice.ID {
		t.Fatalf("expected the agent's reply at %d, got %+v", at+1, f.Cursor)
	}
}
