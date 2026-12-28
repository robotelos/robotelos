//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"
)

// For each of the four kinds: delete --yes removes the resource by name, and get reports it missing afterwards.
func TestDeleteRemovesEachKindOnTheRealDatabase(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, owner := tn.Account.ID, tn.Owner.UserID
	url := h.s.McpMock.URL + "/mcp"
	docs := map[string]string{
		"prompt":     promptDoc("greeter", "", "", "Hello", ""),
		"model":      "apiVersion: robotelos.io/v1\nkind: Model\nmetadata:\n  name: smart\nspec:\n  type: chat\n  provider: openai\n  providerModelId: gpt-4.1\n  authStrategy: api_key\n",
		"skill":      skillDoc("refunds", "", "", "Explain", ""),
		"mcp-server": "apiVersion: robotelos.io/v1\nkind: McpServer\nmetadata:\n  name: tools\nspec:\n  bindings:\n    - {environment: dev, url: " + url + "}\n",
	}
	names := map[string]string{"prompt": "greeter", "model": "smart", "skill": "refunds", "mcp-server": "tools"}
	for kind, doc := range docs {
		if out, err := h.applyDoc(owner, acct, doc); err != nil {
			t.Fatalf("apply %s: %v\n%s", kind, err, out)
		}
		name := names[kind]
		out, err := h.runArgs(owner, "delete", kind, name, "--yes", "--account", acct)
		if err != nil || out != kind+"/"+name+" deleted\n" {
			t.Fatalf("delete %s %s: %v\n%s", kind, name, err, out)
		}
		if _, err := h.runArgs(owner, "get", kind, name, "--account", acct); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Errorf("get %s after delete = %v, want not found", kind, err)
		}
		if _, err := h.runArgs(owner, "delete", kind, name, "--yes", "--account", acct); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Errorf("a second delete of %s = %v, want not found", kind, err)
		}
		if out, err := h.runArgs(owner, "delete", kind, name, "--yes", "--ignore-not-found", "--account", acct); err != nil || !strings.Contains(out, "nothing was deleted") {
			t.Errorf("delete %s --ignore-not-found = %v\n%s", kind, err, out)
		}
	}
}

// Without --yes the invocation has nobody to ask: it refuses and the model stays.
func TestDeleteWithoutYesKeepsTheModelOnTheRealDatabase(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, owner := tn.Account.ID, tn.Owner.UserID
	if out, err := h.applyDoc(owner, acct, "apiVersion: robotelos.io/v1\nkind: Model\nmetadata:\n  name: smart\nspec:\n  type: chat\n  provider: openai\n  providerModelId: gpt-4.1\n  authStrategy: api_key\n"); err != nil {
		t.Fatalf("apply: %v\n%s", err, out)
	}
	if _, err := h.runArgs(owner, "delete", "model", "smart", "--account", acct); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("delete without --yes = %v, want a refusal naming --yes", err)
	}
	if _, err := h.runArgs(owner, "get", "model", "smart", "--account", acct); err != nil {
		t.Fatalf("the model is gone after a refused delete: %v", err)
	}
}

// A model and a skill that an agent uses are refused by the server, the refusal is shown, and both stay stored.
func TestDeleteOfAModelOrSkillInUseIsRefusedOnTheRealDatabase(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, owner := tn.Account.ID, tn.Owner.UserID
	model := "apiVersion: robotelos.io/v1\nkind: Model\nmetadata:\n  name: smart\nspec:\n  type: chat\n  provider: openai\n  providerModelId: gpt-4.1\n  authStrategy: api_key\n"
	agent := "apiVersion: robotelos.io/v1\nkind: Agent\nmetadata:\n  name: helper\nspec:\n  model: smart\n  skills: [refunds]\n"
	for _, doc := range []string{model, skillDoc("refunds", "", "", "Explain", ""), agent + "---\napiVersion: robotelos.io/v1\nkind: AgentRelease\nmetadata:\n  agent: helper\n"} {
		if out, err := h.applyDoc(owner, acct, doc); err != nil {
			t.Fatalf("apply: %v\n%s", err, out)
		}
	}
	_, err := h.runArgs(owner, "delete", "model", "smart", "--yes", "--account", acct)
	if err == nil || !strings.Contains(err.Error(), "FailedPrecondition") || !strings.Contains(err.Error(), "archive") {
		t.Errorf("delete of a model in use = %v, want the refusal that says to archive", err)
	}
	if _, err := h.runArgs(owner, "delete", "skill", "refunds", "--yes", "--account", acct); err == nil || !strings.Contains(err.Error(), "FailedPrecondition") {
		t.Errorf("delete of a skill in use = %v, want the refusal of the server", err)
	}
	for _, kind := range []string{"model smart", "skill refunds"} {
		k, name, _ := strings.Cut(kind, " ")
		if _, err := h.runArgs(owner, "get", k, name, "--account", acct); err != nil {
			t.Errorf("the refused delete removed the %s: %v", k, err)
		}
	}
}

// delete agent removes a team agent and an own personal agent by name; get reports each missing afterwards.
func TestDeleteAgentRemovesATeamAndAPersonalAgentOnTheRealDatabase(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, owner := tn.Account.ID, tn.Owner.UserID
	model := "apiVersion: robotelos.io/v1\nkind: Model\nmetadata:\n  name: smart\nspec:\n  type: chat\n  provider: openai\n  providerModelId: gpt-4.1\n  authStrategy: api_key\n"
	if out, err := h.applyDoc(owner, acct, model); err != nil {
		t.Fatalf("apply model: %v\n%s", err, out)
	}
	for name, scope := range map[string]string{"team-bot": "team", "my-bot": "personal"} {
		doc := "apiVersion: robotelos.io/v1\nkind: Agent\nmetadata:\n  name: " + name + "\n  scope: " + scope + "\nspec:\n  model: smart\n"
		if out, err := h.applyDoc(owner, acct, doc+"---\napiVersion: robotelos.io/v1\nkind: AgentRelease\nmetadata:\n  agent: "+name+"\n"); err != nil {
			t.Fatalf("apply %s agent: %v\n%s", scope, err, out)
		}
		out, err := h.runArgs(owner, "delete", "agent", name, "--yes", "--account", acct)
		if err != nil || out != "agent/"+name+" deleted\n" {
			t.Fatalf("delete %s agent %s: %v\n%s", scope, name, err, out)
		}
		if _, err := h.runArgs(owner, "get", "agent", name, "--account", acct); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Errorf("get agent %s after delete = %v, want not found", name, err)
		}
	}
}

// An agent whose release another agent's release links as a sub-agent is refused by the server (the sub-agent link
// pins it, not a rollout); the refusal is shown and the agent is still there.
func TestDeleteAgentInUseIsRefusedOnTheRealDatabase(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, owner := tn.Account.ID, tn.Owner.UserID
	model := "apiVersion: robotelos.io/v1\nkind: Model\nmetadata:\n  name: smart\nspec:\n  type: chat\n  provider: openai\n  providerModelId: gpt-4.1\n  authStrategy: api_key\n"
	helper := "apiVersion: robotelos.io/v1\nkind: Agent\nmetadata:\n  name: helper\nspec:\n  model: smart\n---\napiVersion: robotelos.io/v1\nkind: AgentRelease\nmetadata:\n  agent: helper\n"
	lead := "apiVersion: robotelos.io/v1\nkind: Agent\nmetadata:\n  name: lead\nspec:\n  model: smart\n  subAgents: [helper]\n---\napiVersion: robotelos.io/v1\nkind: AgentRelease\nmetadata:\n  agent: lead\n"
	for _, doc := range []string{model, helper, lead} {
		if out, err := h.applyDoc(owner, acct, doc); err != nil {
			t.Fatalf("apply: %v\n%s", err, out)
		}
	}
	_, err := h.runArgs(owner, "delete", "agent", "helper", "--yes", "--account", acct)
	if err == nil || !strings.Contains(err.Error(), "FailedPrecondition") || !strings.Contains(err.Error(), "sub-agent link") {
		t.Errorf("delete of an agent in use = %v, want the refusal of the server with its reason", err)
	}
	if _, err := h.runArgs(owner, "get", "agent", "helper", "--account", acct); err != nil {
		t.Errorf("the refused delete removed the agent: %v", err)
	}
}
