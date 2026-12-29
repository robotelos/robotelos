// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package robotelos_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport"
)

var alice = server.Principal{ID: "par_alice", Account: "acct_1", Display: "Alice", Via: server.ViaDirect}

// connect returns a client wired to a fresh in-memory server.
func connect(tb testing.TB) *robotelos.Client {
	tb.Helper()
	srv, err := server.New(server.Config{Agents: []server.AgentSpec{
		{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}},
	}})
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(srv.Close)
	a, b := transport.Pipe()
	go func() { _ = srv.Serve(context.Background(), b, alice) }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	tb.Cleanup(cancel)
	c, err := robotelos.FromConn(ctx, a, "test")
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = c.Close() })
	return c
}

func TestAskReturnsTheAgentsAnswer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c := connect(t)
	conv, err := c.Start(ctx, "mock", "Demo")
	if err != nil {
		t.Fatal(err)
	}
	reply, err := conv.Ask(ctx, "hello")
	if err != nil {
		t.Fatal(err)
	}
	if reply.Mine || !strings.Contains(reply.Text, "hello") {
		t.Fatalf("reply: %+v", reply)
	}
}

func TestStartingWithAnUnknownAgentFails(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := connect(t).Start(ctx, "nobody", "x"); err == nil {
		t.Fatal("an unknown agent must be an error")
	}
}

func TestApproveRunsTheAction(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conv, err := connect(t).Start(ctx, "mock", "Approval")
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Send(ctx, "run ls -la"); err != nil {
		t.Fatal(err)
	}
	pending, err := conv.WaitApproval(ctx)
	if err != nil {
		t.Fatal(err)
	}
	id := pending.ID
	if err := conv.Approve(ctx, id); err != nil {
		t.Fatal(err)
	}
	// Answering again is stale, and says so.
	if err := conv.Approve(ctx, id); !robotelos.IsStale(err) {
		t.Fatalf("a second answer must be stale: %v", err)
	}
	for len(conv.Approvals()) != 0 {
		if _, err := conv.Subscription().Next(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

// The simplest program: connect, start, ask, print.
func Example() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	srv, _ := server.New(server.Config{Agents: []server.AgentSpec{
		{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}},
	}})
	defer srv.Close()
	a, b := transport.Pipe()
	go func() { _ = srv.Serve(context.Background(), b, alice) }()

	c, _ := robotelos.FromConn(ctx, a, "example") // robotelos.Connect(ctx, robotelos.Options{...}) over a network
	defer func() { _ = c.Close() }()
	conv, _ := c.Start(ctx, "mock", "Demo")
	reply, _ := conv.Ask(ctx, "hello")
	fmt.Println(strings.Contains(reply.Text, "hello"))
	// Output: true
}

// A client that wants to judge what the conversation holds (a test, a console) reads its
// projection: the obligations with their options and how they were answered, and the surfaces.
func TestTheProjectionShowsAChoiceItsSurfaceAndHowItWasAnswered(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conv, err := connect(t).Start(ctx, "mock", "Choice")
	if err != nil {
		t.Fatal(err)
	}
	until := func(what string, ok func() bool) {
		t.Helper()
		for !ok() {
			if _, err := conv.Subscription().Next(ctx); err != nil {
				t.Fatalf("waiting for %s: %v", what, err)
			}
		}
	}
	if err := conv.Send(ctx, "pick tea,coffee,water"); err != nil {
		t.Fatal(err)
	}
	until("the choice", func() bool { return len(conv.Choices()) == 1 && len(conv.Projection().Surfaces) == 1 })
	before := conv.Projection()
	if len(before.Obligations) != 1 || before.Obligations[0].Status != "open" || len(before.Obligations[0].Options) != 3 {
		t.Fatalf("before the answer: %+v", before)
	}
	if err := conv.Choose(ctx, conv.Choices()[0].ID, "coffee"); err != nil {
		t.Fatal(err)
	}
	until("the answer", func() bool { o := conv.Projection().Obligations; return len(o) == 1 && o[0].Status == "answered" })
	if o := conv.Projection().Obligations[0]; o.Selected != "coffee" || o.Source != "ui" {
		t.Errorf("after the answer: %+v", o)
	}
}
