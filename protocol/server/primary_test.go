// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server_test

import (
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/protocoltest"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/memstore"
)

// personal registers a personal agent: each person has one conversation with it (ADR 0063).
func personal(id string) protocoltest.Option {
	return protocoltest.WithConfig(func(c *server.Config) {
		c.Agents = append(c.Agents, server.AgentSpec{ID: id, Version: "1", Display: id, Agent: mockagent.Agent{}, Personal: true})
	})
}

// Two new devices of one person that start a conversation with their personal assistant at the same time get the same conversation, and
// so does a third one later: the address is the person's, not the device's (robotelos/robotelos#593).
func TestEveryDeviceOfOnePersonGetsTheSameConversationWithTheAssistant(t *testing.T) {
	env := protocoltest.Start(t, personal("assistant"))
	alice := protocoltest.NewPrincipal("alice", "acct_1")
	ids := make([]string, 8)
	var wg sync.WaitGroup
	for i := range ids {
		wg.Go(func() {
			conv, err := env.Connect(alice).Start(env.Context(), "assistant", "Assistant")
			if err != nil {
				t.Error(err)
				return
			}
			ids[i] = conv.ID()
		})
	}
	wg.Wait()
	for _, id := range ids {
		if id == "" || id != ids[0] {
			t.Fatalf("the devices got different conversations: %v", ids)
		}
	}
	later, err := env.Connect(alice).Start(env.Context(), "assistant", "Another title")
	if err != nil || later.ID() != ids[0] {
		t.Fatalf("a later device got %v, %v; want %s", later, err, ids[0])
	}
}

// Another person of the same account, a person of another account and the same person with an ordinary agent each get a conversation of
// their own: the assistant is one per person and agent, and an ordinary agent keeps a new conversation per start.
func TestTheConversationWithTheAssistantIsThePersonsOwn(t *testing.T) {
	env := protocoltest.Start(t, personal("assistant"))
	start := func(p server.Principal, agent string) string {
		t.Helper()
		conv, err := env.Connect(p).Start(env.Context(), agent, "x")
		if err != nil {
			t.Fatal(err)
		}
		return conv.ID()
	}
	alice := start(protocoltest.NewPrincipal("alice", "acct_1"), "assistant")
	bob := start(protocoltest.NewPrincipal("bob", "acct_1"), "assistant")
	other := start(protocoltest.NewPrincipal("alice", "acct_2"), "assistant")
	if alice == bob || alice == other || bob == other {
		t.Errorf("people share a conversation: alice %s, bob %s, other account %s", alice, bob, other)
	}
	first, second := start(protocoltest.NewPrincipal("alice", "acct_1"), "mock"), start(protocoltest.NewPrincipal("alice", "acct_1"), "mock")
	if first == second || first == alice {
		t.Errorf("an ordinary agent did not get a new conversation per start: %s, %s (assistant %s)", first, second, alice)
	}
	// Bob cannot open Alice's conversation: it is not his.
	if _, err := env.Connect(protocoltest.NewPrincipal("bob", "acct_1")).Open(env.Context(), alice); err == nil {
		t.Error("another person of the account opened the assistant's conversation")
	}
}

// Once the conversation's segment has ended (ADR 0004), a device that starts the conversation with the assistant gets the latest
// segment, not the ended one.
func TestTheAssistantsConversationIsFoundAfterItsSegmentEnded(t *testing.T) {
	const window = 200 * time.Millisecond
	env := protocoltest.Start(t, personal("assistant"), protocoltest.WithConfig(func(c *server.Config) {
		c.Store = memstore.New().WithSegmentCap(window)
	}))
	alice := protocoltest.NewPrincipal("alice", "acct_1")
	first, err := env.Connect(alice).Start(env.Context(), "assistant", "x")
	if err != nil {
		t.Fatal(err)
	}
	ended := first.ID()
	if err := first.Send(env.Context(), "first"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(window + 50*time.Millisecond)
	// A message to the ended segment creates its successor; the client moves on to it.
	if err := first.Send(env.Context(), "hello"); err != nil {
		t.Fatal(err)
	}
	again, err := env.Connect(alice).Start(env.Context(), "assistant", "x")
	if err != nil {
		t.Fatal(err)
	}
	if again.ID() == ended || again.ID() != first.ID() {
		t.Fatalf("a device got %s; the ended segment is %s, its successor %s", again.ID(), ended, first.ID())
	}
	if third, err := env.Connect(alice).Start(env.Context(), "assistant", "x"); err != nil || third.ID() != again.ID() {
		t.Fatalf("a third device got %v, %v; want the successor %s", third, err, again.ID())
	}
}
