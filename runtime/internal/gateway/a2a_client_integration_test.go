//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"net/http"
	"testing"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2aclient/agentcard"
	"github.com/google/uuid"
)

// What an external A2A client does first: fetch the card of an agent with the client library of the A2A project and read it
// as typed data. The library parses the card the way a client would, so a card it cannot read is a card no client can use.
func TestAnA2AClientResolvesTheCardOfAPublicAgent(t *testing.T) {
	acctA, acctB := uuid.NewString(), uuid.NewString()
	alice := releaseUser{token: "alice-a2a-client-token", id: "par_alice", account: acctA}
	bob := releaseUser{token: "bob-a2a-client-token", id: "par_bob", account: acctB}
	r := newReleaseRigWith(t, func(c *Config) { c.A2A = true; c.PublicURL = "https://gw.example.test" }, false, alice, bob)
	r.activate(t, acctA, uuid.NewString(), 1, compileNamed(t, uuid.NewString(), "summarizer", "public"))
	r.activate(t, acctA, uuid.NewString(), 1, compileNamed(t, uuid.NewString(), "hidden", "internal"))

	resolver := agentcard.NewResolver(http.DefaultClient)
	cardURL := func(agent string) string {
		return r.g.SSEURL + "/a2a/v1/agents/" + agent + "/.well-known/agent-card.json"
	}
	resolve := func(agent string, user releaseUser) (*a2a.AgentCard, error) {
		return resolver.Resolve(ctx(t), cardURL(agent), agentcard.WithRequestHeader("Authorization", "Bearer "+user.token))
	}

	card, err := resolve("summarizer", alice)
	if err != nil {
		t.Fatalf("the client library cannot read the card: %v", err)
	}
	if card.Name != "summarizer" || card.Description != "Does summarizer" {
		t.Errorf("name and description: %q, %q", card.Name, card.Description)
	}
	if len(card.SupportedInterfaces) != 1 {
		t.Fatalf("interfaces: %+v", card.SupportedInterfaces)
	}
	iface := card.SupportedInterfaces[0]
	if iface.URL != "https://gw.example.test/a2a/v1/agents/summarizer" || iface.ProtocolBinding != a2a.TransportProtocolJSONRPC || iface.ProtocolVersion != a2a.Version {
		t.Errorf("the interface a client would call: %+v", iface)
	}
	if len(card.DefaultInputModes) == 0 || len(card.DefaultOutputModes) == 0 {
		t.Errorf("modes: in %v, out %v", card.DefaultInputModes, card.DefaultOutputModes)
	}

	// Another account, an unknown name and an internal agent end the same way for a client: no card.
	for name, c := range map[string]struct {
		agent string
		user  releaseUser
	}{"foreign": {"summarizer", bob}, "unknown": {"ghost", alice}, "internal": {"hidden", alice}} {
		if got, err := resolve(c.agent, c.user); err == nil {
			t.Errorf("%s agent: the client resolved a card: %+v", name, got)
		}
	}
	if got, err := resolver.Resolve(ctx(t), cardURL("summarizer")); err == nil {
		t.Errorf("without a token the client resolved a card: %+v", got)
	}
}
