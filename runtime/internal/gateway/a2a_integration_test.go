//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	cpmodels "github.com/robotelos/robotelos/runtime/internal/controlplane/models"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/releases"
)

func compileNamed(t *testing.T, agentID, name, visibility string) releases.Artifact {
	t.Helper()
	a, err := releases.Compile(releases.Source{
		Agent: releases.AgentInfo{ID: agentID, Name: name, Visibility: visibility, Description: "Does " + name},
		Model: releases.ModelRef{VersionID: uuid.NewString(), Provider: "ollama", Model: "fake", SecretRef: cpmodels.SecretRefOf(uuid.NewString())},
		Prompt: &releases.PromptRef{
			VersionID: uuid.NewString(), Content: "TEMPLATE-TEXT-MUST-NOT-LEAVE {{topic}}",
			Args:   []any{map[string]any{"name": "topic", "description": "What to summarize", "required": true}},
			Output: &releases.OutputContract{Mode: "object", Strict: true, Schema: map[string]any{"type": "object"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func get(t *testing.T, url, token string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx(t), http.MethodGet, url, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

// The whole chain: a token, the binding, the directory over the data database, a public release.
func TestTheGatewayServesTheCardOfAPublicAgentToItsOwnAccountOnly(t *testing.T) {
	acctA, acctB := uuid.NewString(), uuid.NewString()
	alice := releaseUser{token: "alice-a2a-token", id: "par_alice", account: acctA}
	bob := releaseUser{token: "bob-a2a-token", id: "par_bob", account: acctB}
	r := newReleaseRigWith(t, func(c *Config) { c.A2A = true; c.PublicURL = "https://gw.example.test" }, false, alice, bob)
	r.activate(t, acctA, uuid.NewString(), 1, compileNamed(t, uuid.NewString(), "summarizer", "public"))
	r.activate(t, acctA, uuid.NewString(), 1, compileNamed(t, uuid.NewString(), "hidden", "internal"))

	base := r.g.SSEURL + "/a2a/v1/agents/"
	status, body := get(t, base+"summarizer/.well-known/agent-card.json", alice.token)
	if status != http.StatusOK {
		t.Fatalf("own public agent: %d %s", status, body)
	}
	var card struct {
		Name                string `json:"name"`
		SupportedInterfaces []struct {
			URL string `json:"url"`
		} `json:"supportedInterfaces"`
	}
	if err := json.Unmarshal([]byte(body), &card); err != nil {
		t.Fatal(err)
	}
	if card.Name != "summarizer" || len(card.SupportedInterfaces) != 1 || card.SupportedInterfaces[0].URL != "https://gw.example.test/a2a/v1/agents/summarizer" {
		t.Errorf("card: %s", body)
	}
	for _, want := range []string{`"topic"`, `"required":true`, `"application/json"`} {
		if !strings.Contains(body, want) {
			t.Errorf("the card lacks %s: %s", want, body)
		}
	}
	if strings.Contains(body, "TEMPLATE-TEXT-MUST-NOT-LEAVE") {
		t.Errorf("the prompt template left through the card: %s", body)
	}

	_, foreign := get(t, base+"summarizer/.well-known/agent-card.json", bob.token)
	status, unknown := get(t, base+"ghost/.well-known/agent-card.json", bob.token)
	if status != http.StatusNotFound || foreign != unknown {
		t.Errorf("another account's agent must look like an unknown one: %d %q vs %q", status, foreign, unknown)
	}
	if status, _ := get(t, base+"hidden/.well-known/agent-card.json", alice.token); status != http.StatusNotFound {
		t.Errorf("an internal agent must not be served: %d", status)
	}
	if status, _ := get(t, base+"summarizer/.well-known/agent-card.json", ""); status != http.StatusUnauthorized {
		t.Errorf("no token: %d", status)
	}
}

func TestTheGatewayDoesNotServeA2AUnlessAsked(t *testing.T) {
	acct := uuid.NewString()
	alice := releaseUser{token: "alice-a2a-token", id: "par_alice", account: acct}
	r := newReleaseRigWith(t, nil, false, alice)
	r.activate(t, acct, uuid.NewString(), 1, compileNamed(t, uuid.NewString(), "summarizer", "public"))
	if status, _ := get(t, r.g.SSEURL+"/a2a/v1/agents/summarizer/.well-known/agent-card.json", alice.token); status == http.StatusOK {
		t.Errorf("A2A is off by default, got %d", status)
	}
}
