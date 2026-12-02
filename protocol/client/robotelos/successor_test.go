// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package robotelos_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/transport"
)

// When a conversation has reached the end of its segment, sending carries on in the
// successor without the caller doing anything, and the agent answers there.
func TestSendFollowsTheSuccessorOfAnEndedConversation(t *testing.T) {
	const segment = 300 * time.Millisecond
	srv, err := server.New(server.Config{
		Store:  memstore.New().WithSegmentCap(segment),
		Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	a, b := transport.Pipe()
	go func() { _ = srv.Serve(context.Background(), b, alice) }()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c, err := robotelos.FromConn(ctx, a, "test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })

	conv, err := c.Start(ctx, "mock", "Long")
	if err != nil {
		t.Fatal(err)
	}
	first := conv.ID()
	if _, err := conv.Ask(ctx, "one"); err != nil {
		t.Fatal(err)
	}
	if conv.ID() != first {
		t.Fatal("the conversation must not move while its segment lasts")
	}

	time.Sleep(segment + 100*time.Millisecond)
	reply, err := conv.Ask(ctx, "two")
	if err != nil {
		t.Fatal(err)
	}
	if conv.ID() == first {
		t.Fatal("the conversation did not follow its successor")
	}
	if reply.Mine || !strings.Contains(reply.Text, "two") {
		t.Fatalf("the reply in the successor: %+v", reply)
	}
}

func TestSuccessorReadsTheEndedReceiptOnly(t *testing.T) {
	ended := protocol.Receipt{Disposition: protocol.Rejected, Error: &protocol.Error{Code: protocol.CodeConversationEnded, Successor: "conv_next"}}
	if next, ok := client.Successor(ended); !ok || next != "conv_next" {
		t.Fatalf("ended receipt: %q %v", next, ok)
	}
	for _, r := range []protocol.Receipt{
		{Disposition: protocol.Accepted},
		{Disposition: protocol.Rejected, Error: &protocol.Error{Code: protocol.CodeNotAuthorized}},
		{Disposition: protocol.Rejected, Error: &protocol.Error{Code: protocol.CodeConversationEnded}}, // no successor named
	} {
		if next, ok := client.Successor(r); ok {
			t.Errorf("%+v is not a pointer to a successor, got %q", r, next)
		}
	}
}
