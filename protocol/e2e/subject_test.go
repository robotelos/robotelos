// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"testing"

	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/memstore"
)

// A message a principal sends queues a turn for the agent that records the principal as its subject: the engine admits
// the run against that subject, so a personal agent answers its owner only.
func TestAMessageQueuesATurnWithTheSubjectOfItsSender(t *testing.T) {
	st := memstore.New()
	srv, err := server.New(server.Config{
		Store: st, Workers: -1, MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1,
		Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	dial := bindings[0].setup(t, srv)
	c := dial(t, alice)
	start(t, c)
	conv := newConversation(t, c, "mock")
	if _, err := c.SendText(ctx(t), conv, "msg-subject", "hello"); err != nil {
		t.Fatal(err)
	}
	turns := st.EnqueuedTurns()
	if len(turns) != 1 {
		t.Fatalf("a message queues %d turns, want 1", len(turns))
	}
	if turns[0].Principal != alice.ID {
		t.Fatalf("the turn's subject = %q, want the sender %q", turns[0].Principal, alice.ID)
	}
}
