// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server_test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/protocoltest"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/faulttest"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/transport"
)

// personal registers a personal agent "assistant": each person has one conversation with it (ADR 0063).
func personal() protocoltest.Option {
	return protocoltest.WithConfig(func(c *server.Config) {
		c.Agents = append(c.Agents, server.AgentSpec{ID: "assistant", Version: "1", Display: "Assistant", Agent: mockagent.Agent{}, Personal: true})
	})
}

// Two new devices of one person that start a conversation with their personal assistant at the same time get the same conversation, and
// so does a third one later: the address is the person's, not the device's (robotelos/robotelos#593).
func TestEveryDeviceOfOnePersonGetsTheSameConversationWithTheAssistant(t *testing.T) {
	env := protocoltest.Start(t, personal())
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
	env := protocoltest.Start(t, personal())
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
	env := protocoltest.Start(t, personal(), protocoltest.WithConfig(func(c *server.Config) {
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

// raw connects a low-level client as p, for tests that look at receipts.
func raw(t *testing.T, env *protocoltest.Env, p server.Principal) *client.Client {
	t.Helper()
	a, b := transport.Pipe()
	go func() { _ = env.Server().Serve(context.Background(), b, p) }()
	c := client.New(a)
	t.Cleanup(func() { _ = c.Close() })
	if _, err := c.Initialize(env.Context(), protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "test"}}); err != nil {
		t.Fatal(err)
	}
	return c
}

// A later device's create is answered like any command: its receipt is stored, so a retry and get_receipt return the same one, and the
// same command id with other content is a conflict.
func TestALaterCreateOfTheAssistantHasAReceiptLikeAnyCommand(t *testing.T) {
	env := protocoltest.Start(t, personal())
	alice := protocoltest.NewPrincipal("alice", "acct_1")
	first, err := raw(t, env, alice).CreateConversation(env.Context(), "phone-1", "assistant", "x")
	if err != nil || first.Disposition != protocol.Accepted {
		t.Fatalf("first: %+v %v", first, err)
	}
	laptop := raw(t, env, alice)
	later, err := laptop.CreateConversation(env.Context(), "laptop-1", "assistant", "y")
	if err != nil || later.Disposition != protocol.Accepted || later.ConversationID != first.ConversationID {
		t.Fatalf("later: %+v %v; want %s", later, err, first.ConversationID)
	}
	again, err := laptop.CreateConversation(env.Context(), "laptop-1", "assistant", "y")
	if err != nil || again.ReceiptID != later.ReceiptID {
		t.Errorf("a retry got %+v, %v; want the receipt %s", again, err, later.ReceiptID)
	}
	content, _ := json.Marshal(protocol.CreateConversationContent{Kind: "direct", Title: "y", Participants: []protocol.ParticipantRef{{AgentID: "assistant"}}})
	recovered, err := laptop.GetReceipt(env.Context(), protocol.Command{CommandID: "laptop-1", Type: protocol.CmdCreateConversation, Content: content})
	if err != nil || recovered.ReceiptID != later.ReceiptID {
		t.Errorf("get_receipt got %+v, %v; want the receipt %s", recovered, err, later.ReceiptID)
	}
	if other, err := laptop.CreateGroup(env.Context(), "laptop-1", "group"); err != nil || other.Disposition != protocol.Conflict {
		t.Errorf("the same command id with other content got %+v, %v; want a conflict", other, err)
	}
}

// A conversation the agent is no longer in does not serve the person: the next start gives them a new one, and every device after that
// the new one. A direct conversation does not let anyone leave today, so the test writes the leave into the store itself.
func TestAnAssistantsConversationTheAgentLeftIsReplaced(t *testing.T) {
	ms := memstore.New()
	env := protocoltest.Start(t, personal(), protocoltest.WithConfig(func(c *server.Config) { c.Store = ms }))
	alice := protocoltest.NewPrincipal("alice", "acct_1")
	old, err := env.Connect(alice).Start(env.Context(), "assistant", "x")
	if err != nil {
		t.Fatal(err)
	}
	agent := ""
	for _, p := range old.Participants() {
		if p.Kind == "agent" {
			agent = p.ID
		}
	}
	content, _ := json.Marshal(protocol.ParticipantContent{Kind: "agent", Role: "participant", Membership: "leave", Agent: &protocol.AgentRef{AgentID: "assistant", Version: "1"}})
	err = ms.Update(store.WithAccount(env.Context(), alice.Account), old.ID(), func(tx store.Tx) error {
		_, err := tx.Append(agent, "leave-1", []protocol.Event{{
			EventID: protocol.NewID("evt"), ConversationID: old.ID(), Type: protocol.TypeParticipant,
			Sender: agent, StateKey: &agent, Content: content, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		}})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := env.Connect(alice).Start(env.Context(), "assistant", "x")
	if err != nil || fresh.ID() == old.ID() {
		t.Fatalf("after the agent left got %v, %v; want a new conversation", fresh, err)
	}
	if again, err := env.Connect(alice).Start(env.Context(), "assistant", "x"); err != nil || again.ID() != fresh.ID() {
		t.Fatalf("the next device got %v, %v; want %s", again, err, fresh.ID())
	}
}

// A connection whose credential is a gateway's, acting for its end users, cannot reach a personal agent: all of them would share one
// conversation. An ordinary agent stays reachable that way.
func TestAGatewayCredentialCannotStartTheAssistant(t *testing.T) {
	env := protocoltest.Start(t, personal())
	gw := protocoltest.NewPrincipal("gateway-subject", "acct_1")
	gw.CallerClass = server.CallerGateway
	c := raw(t, env, gw)
	if r, err := c.CreateConversation(env.Context(), "c1", "assistant", "x"); err != nil || r.Disposition != protocol.Rejected || r.Error == nil || r.Error.Code != protocol.CodeNotAuthorized {
		t.Errorf("got %+v, %v; want not_authorized", r, err)
	}
	if r, err := c.CreateConversation(env.Context(), "c2", "mock", "x"); err != nil || r.Disposition != protocol.Accepted {
		t.Errorf("an ordinary agent got %+v, %v", r, err)
	}
}

// The environment is part of the assistant: two servers of two environments on one store give one person two conversations.
func TestTheEnvironmentIsPartOfTheAssistant(t *testing.T) {
	shared := memstore.New()
	start := func(envName string) string {
		env := protocoltest.Start(t, personal(), protocoltest.WithConfig(func(c *server.Config) { c.Store, c.Environment = shared, envName }))
		conv, err := env.Connect(protocoltest.NewPrincipal("alice", "acct_1")).Start(env.Context(), "assistant", "x")
		if err != nil {
			t.Fatal(err)
		}
		return conv.ID()
	}
	stg, prod, prodAgain := start("stg"), start("prod"), start("prod")
	if stg == prod || prod != prodAgain {
		t.Errorf("staging %s, production %s and %s; want staging apart and production one", stg, prod, prodAgain)
	}
}

// A store that wraps one without primary conversations refuses the create as invalid, not as a failure to commit.
func TestAStoreWithoutPrimariesRefusesTheAssistant(t *testing.T) {
	env := protocoltest.Start(t, personal(), protocoltest.WithConfig(func(c *server.Config) { c.Store = faulttest.New(withoutPrimaries{memstore.New()}) }))
	r, err := raw(t, env, protocoltest.NewPrincipal("alice", "acct_1")).CreateConversation(env.Context(), "c1", "assistant", "x")
	if err != nil || r.Disposition != protocol.Rejected || r.Error == nil || r.Error.Code != protocol.CodeInvalidCommand {
		t.Errorf("got %+v, %v; want invalid_command", r, err)
	}
}

// withoutPrimaries hides the store's primary conversations.
type withoutPrimaries struct{ store.Store }

// A successor that no longer exists (retention removed it before its predecessor) ends the walk at the last segment that does, instead
// of failing every start.
func TestAMissingSuccessorEndsTheWalkAtTheLastSegment(t *testing.T) {
	ms := memstore.New()
	env := protocoltest.Start(t, personal(), protocoltest.WithConfig(func(c *server.Config) { c.Store = ms }))
	alice := protocoltest.NewPrincipal("alice", "acct_1")
	first, err := env.Connect(alice).Start(env.Context(), "assistant", "x")
	if err != nil {
		t.Fatal(err)
	}
	content, _ := json.Marshal(protocol.ConversationContent{Kind: "direct", ConversationVersion: protocol.ConversationVersion, HomeAccount: alice.Account, Successor: "conv_gone"})
	empty := ""
	err = ms.Update(store.WithAccount(env.Context(), alice.Account), first.ID(), func(tx store.Tx) error {
		_, err := tx.Append(alice.ID, "rollover-1", []protocol.Event{{
			EventID: protocol.NewID("evt"), ConversationID: first.ID(), Type: protocol.TypeConversation,
			Sender: alice.ID, StateKey: &empty, Content: content, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		}})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if again, err := env.Connect(alice).Start(env.Context(), "assistant", "x"); err != nil || again.ID() != first.ID() {
		t.Fatalf("got %v, %v; want the last segment that exists, %s", again, err, first.ID())
	}
}
