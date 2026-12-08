// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package a2abinding_test

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2aclient/agentcard"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/a2abinding"
)

// What an external A2A client does first: it fetches the card with the client library of the A2A project, over a real HTTP
// connection, and reads it as typed data. A card the library cannot parse is a card no client can use.
func TestAnA2AClientResolvesTheCardOverHTTP(t *testing.T) {
	dir := &fakeDirectory{agents: map[string]a2abinding.Agent{"acct-a/invoice-extractor": structured()}}
	srv := httptest.NewServer(newBinding(t, dir))
	t.Cleanup(srv.Close)

	resolver := agentcard.NewResolver(srv.Client())
	resolve := func(agent, token string) (*a2a.AgentCard, error) {
		opts := []agentcard.ResolveOption{}
		if token != "" {
			opts = append(opts, agentcard.WithRequestHeader("Authorization", "Bearer "+token))
		}
		return resolver.Resolve(context.Background(), srv.URL+"/a2a/v1/agents/"+agent+"/.well-known/agent-card.json", opts...)
	}

	c, err := resolve("invoice-extractor", "tok-a")
	if err != nil {
		t.Fatalf("the client library cannot read the card: %v", err)
	}
	if c.Name != "invoice-extractor" || c.Description != "Extracts invoice fields." {
		t.Errorf("name and description: %q, %q", c.Name, c.Description)
	}
	if len(c.SupportedInterfaces) != 1 {
		t.Fatalf("interfaces: %+v", c.SupportedInterfaces)
	}
	i := c.SupportedInterfaces[0]
	if i.URL != publicURL+"/a2a/v1/agents/invoice-extractor" || i.ProtocolBinding != a2a.TransportProtocolJSONRPC || i.ProtocolVersion != a2a.Version {
		t.Errorf("the interface a client would call: %+v", i)
	}
	if len(c.DefaultInputModes) == 0 || len(c.DefaultOutputModes) == 0 {
		t.Errorf("modes: in %v, out %v", c.DefaultInputModes, c.DefaultOutputModes)
	}

	// Another account, an unknown name and a call without a token all end without a card.
	for name, tc := range map[string]struct{ agent, token string }{
		"foreign account": {"invoice-extractor", "tok-b"},
		"unknown name":    {"ghost", "tok-a"},
		"no token":        {"invoice-extractor", ""},
	} {
		if got, err := resolve(tc.agent, tc.token); err == nil {
			t.Errorf("%s: the client resolved a card: %+v", name, got)
		}
	}
}
