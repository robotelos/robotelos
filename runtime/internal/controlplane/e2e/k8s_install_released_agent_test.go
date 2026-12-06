// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration && k8sinstall

package e2e_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client/dial"
)

// releasedAgentRefusals are the messages a person reads when the gateway's release agent refuses a turn. They are
// copied from runtime/internal/dataplane/releaseagent/agent.go (the msg* constants); keep them in step with it.
var releasedAgentRefusals = []string{
	"This agent is not deployed here.",
	"This release of the agent cannot run in this deployment.",
	"You are not allowed to talk to this agent.",
	"This conversation cannot be used with this agent.",
	"This release of the agent failed an integrity check and was not run.",
	"This release of the agent uses settings this deployment cannot read.",
	"The model of this release is not available in this deployment.",
	"This conversation has no account this agent can serve.",
	"This agent has no work to resume.",
}

// TestInstallReleasedAgentAnswersChatThroughTheGateway creates an agent in the control plane with a local Ollama model
// (no credential), releases it, rolls it out to dev, and talks to it by its control-plane id. A UUID, not a name, makes
// the gateway serve it as a released agent. The model writes the words, so none is checked: the reply is no refusal,
// and the data database holds the pin of the conversation to the digest of the release.
func TestInstallReleasedAgentAnswersChatThroughTheGateway(t *testing.T) {
	ui := requireInstall(t)
	if !engineInstalled(t) {
		// The install sets gateway.releasedAgents.environment=dev only with the engine, and the engine needs the Ollama model.
		t.Skip("the engine is not installed (no Deployment robotelos-engine), so the gateway serves no released agents")
	}
	s := signIn(t, ui, "admin@robotelos.ai")
	var accounts struct {
		Accounts []struct {
			ID string `json:"id"`
		} `json:"accounts"`
	}
	s.must(http.MethodGet, "/api/v1/accounts", nil, &accounts)
	if len(accounts.Accounts) == 0 {
		t.Fatal("the signed-in user has no account")
	}
	account := accounts.Accounts[0].ID
	base := "/api/v1/accounts/" + url.PathEscape(account)
	suffix := strconv.FormatInt(time.Now().UnixNano(), 10)

	var model struct {
		ID string `json:"id"`
	}
	s.must(http.MethodPost, base+"/models", map[string]any{"spec": map[string]any{
		"name": "released-" + suffix, "provider": "ollama", "provider_model_id": "qwen3:8b", "auth_strategy": "none",
	}}, &model)
	modelVersion := installSQL(t, fmt.Sprintf(`SELECT id FROM ai_model_versions WHERE ai_model_id = '%s' LIMIT 1`, model.ID))
	if modelVersion == "" {
		t.Fatal("the model has no version")
	}

	var prompt struct {
		Prompt struct {
			ID string `json:"id"`
		} `json:"prompt"`
	}
	s.must(http.MethodPost, base+"/prompts", map[string]any{"spec": map[string]any{
		"name": "released-" + suffix, "prompt_type": "chat", "content": "You are a short and friendly assistant.",
	}}, &prompt)
	promptVersion := installSQL(t, fmt.Sprintf(`SELECT id FROM prompt_versions WHERE prompt_id = '%s' ORDER BY version DESC LIMIT 1`, prompt.Prompt.ID))
	if promptVersion == "" {
		t.Fatal("the prompt has no version")
	}

	var created struct {
		Agent struct {
			ID string `json:"id"`
		} `json:"agent"`
	}
	s.must(http.MethodPost, base+"/agents", map[string]any{"name": "released-" + suffix, "spec": map[string]any{
		"model_version_id": modelVersion, "prompt_version_id": promptVersion,
	}}, &created)
	agentID := created.Agent.ID
	agent := base + "/agents/" + agentID
	s.must(http.MethodPost, agent+"/releases", map[string]any{"expected_revision": 0}, nil)
	rollout := agent + "/environments/dev/rollout"
	s.must(http.MethodPut, rollout, map[string]any{"spec": map[string]any{"version": 1}}, nil)
	installReady(s, rollout, "v1 of the released agent")

	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	c, err := dial.Client(ctx, dial.Options{Transport: dial.SSE, URL: ui + "/robocop", Token: installConversationToken(t, ui)})
	if err != nil {
		t.Fatalf("connect through the UI: %v", err)
	}
	defer func() { _ = c.Close() }()
	if _, err := c.Initialize(ctx, protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "install-test", Kind: "adapter"}}); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	conv, err := c.CreateConversation(ctx, protocol.NewID("cmd"), agentID, "released agent install test")
	if err != nil || conv.Disposition != protocol.Accepted {
		t.Fatalf("create a conversation with the released agent %s: %v %+v", agentID, err, conv)
	}
	sub, err := c.Subscribe(ctx, conv.ConversationID, nil)
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	const message = "hello released agent, please answer in one short sentence"
	if _, err := c.SendText(ctx, conv.ConversationID, protocol.NewID("cmd"), message); err != nil {
		t.Fatalf("send a message: %v", err)
	}

	// The person's own message comes first; the first message of another sender is the agent's reply. A failed turn
	// (a refusal) comes as an outcome event.
	var person protocol.Event
	var reply string
	for reply == "" {
		frame, err := sub.Next(ctx)
		if err != nil {
			t.Fatalf("no reply of the released agent: %v", err)
		}
		e := frame.Event
		switch e.Type {
		case protocol.TypeMessage:
			if person.Sender == "" && strings.Contains(string(e.Content), message) {
				person = e
				continue
			}
			if person.Sender == "" || e.Sender == person.Sender {
				continue
			}
			var content protocol.MessageContent
			if err := json.Unmarshal(e.Content, &content); err != nil {
				t.Fatalf("decode the reply: %v", err)
			}
			reply = joinParts(content.Parts)
			if reply == "" {
				t.Fatal("the reply of the released agent has no text")
			}
		case protocol.TypeOutcome:
			var out protocol.OutcomeContent
			if err := json.Unmarshal(e.Content, &out); err != nil {
				t.Fatalf("decode the outcome: %v", err)
			}
			if out.Status == "failed" {
				t.Fatalf("the turn failed: %q", joinParts(out.Parts))
			}
		}
	}
	if slices.Contains(releasedAgentRefusals, strings.TrimSpace(reply)) {
		t.Fatalf("the released agent refused the turn: %q", reply)
	}

	// The gateway pinned the conversation to the release it served, in the data database.
	digest := installSQL(t, fmt.Sprintf(`SELECT digest FROM agent_releases WHERE agent_id = '%s' AND version = 1`, agentID))
	if !strings.HasPrefix(digest, "sha256:") {
		t.Fatalf("the control plane holds no release digest of the agent: %q", digest)
	}
	pinned := installDataSQL(t, installControlContext, fmt.Sprintf(
		`SELECT digest FROM conversation_releases WHERE account_id = '%s' AND conversation_id = '%s' AND agent_id = '%s' AND environment = 'dev'`,
		account, strings.ReplaceAll(conv.ConversationID, "'", "''"), agentID))
	if pinned != digest {
		t.Fatalf("the conversation is pinned to %q, want the digest of the release %q", pinned, digest)
	}
}

func joinParts(parts []protocol.Part) string {
	var texts []string
	for _, p := range parts {
		if p.Text != nil && *p.Text != "" {
			texts = append(texts, *p.Text)
		}
	}
	return strings.TrimSpace(strings.Join(texts, "\n"))
}
