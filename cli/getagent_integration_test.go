//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// agentRoundTrip prints the agent with `get agent NAME -o yaml`, applies the output from standard input and checks that
// apply says unchanged and that neither the draft revision nor the stored spec moved. It returns the printed file.
func (h *cliHarness) agentRoundTrip(user, acct, name string) string {
	h.t.Helper()
	agents := controlplanev1.NewAgentsClient(h.connOf(user))
	before := h.draftOf(agents, acct, name)
	printed, err := h.runArgs(user, "get", "agent", name, "-o", "yaml", "--account", acct)
	if err != nil {
		h.t.Fatalf("get agent -o yaml: %v\n%s", err, printed)
	}
	out, err := h.runArgsIn(user, strings.NewReader(printed), "apply", "-f", "-", "--account", acct)
	if err != nil || !strings.Contains(out, "agent/"+name+" unchanged") {
		h.t.Fatalf("apply of the printed file: %v\n%s\n--- yaml:\n%s", err, out, printed)
	}
	after := h.draftOf(agents, acct, name)
	if after.GetRevision() != before.GetRevision() || !proto.Equal(after.GetSpec(), before.GetSpec()) {
		h.t.Fatalf("the draft moved:\nbefore %d %v\nafter  %d %v\n--- yaml:\n%s", before.GetRevision(), before.GetSpec(), after.GetRevision(), after.GetSpec(), printed)
	}
	return printed
}

func (h *cliHarness) draftOf(agents controlplanev1.AgentsClient, acct, name string) *controlplanev1.AgentDraft {
	h.t.Helper()
	list, err := agents.ListAgents(h.t.Context(), &controlplanev1.ListAgentsRequest{AccountId: acct, PageSize: 100})
	if err != nil {
		h.t.Fatal(err)
	}
	for _, a := range list.GetAgents() {
		if a.GetName() == name {
			d, err := agents.GetAgentDraft(h.t.Context(), &controlplanev1.GetAgentDraftRequest{AccountId: acct, AgentId: a.GetId()})
			if err != nil {
				h.t.Fatal(err)
			}
			return d
		}
	}
	h.t.Fatalf("agent %q not found", name)
	return nil
}

func TestGetAgentYAMLRoundTripsThroughApplyOnTheRealDatabase(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, owner := tn.Account.ID, tn.Owner.UserID
	ctx := t.Context()
	conn := h.connOf(owner)
	url := h.s.McpMock.URL + "/mcp"

	// The parts: a model with settings, a prompt, a personality, two MCP servers with their tools synced, a skill that
	// allows a tool of one of them, and a released helper agent to link as a sub-agent.
	modelDoc := "apiVersion: robotelos.io/v1\nkind: Model\nmetadata:\n  name: smart\nspec:\n  type: chat\n  provider: openai\n  providerModelId: gpt-4.1\n  authStrategy: api_key\n  authConfig:\n    baseURL: https://hidden.x.test\n"
	personality := strings.Replace(promptDoc("calm", "", "", "Stay calm", ""), "type: chat", "type: personality", 1)
	for _, doc := range []string{modelDoc, promptDoc("greeter", "", "", "Hello", ""), personality} {
		if out, err := h.applyDoc(owner, acct, doc); err != nil {
			t.Fatalf("apply: %v\n%s", err, out)
		}
	}
	for _, name := range []string{"mock", "tools", "gone"} {
		id := h.applyMcpServerID(owner, acct, mcpServerDoc(name, "none", [2]string{"dev", url}))
		if out, err := h.run(owner, "mcp-server sync-tools "+acct+" "+id); err != nil {
			t.Fatalf("sync-tools %s: %v\n%s", name, err, out)
		}
	}
	if out, err := h.applyDoc(owner, acct, skillDoc("caller", "", "", "Call tools", "  tools:\n    - {server: mock, tool: echo}\n")); err != nil {
		t.Fatalf("apply skill: %v\n%s", err, out)
	}
	helper := "apiVersion: robotelos.io/v1\nkind: Agent\nmetadata:\n  name: helper\nspec:\n  model: smart\n"
	if out, err := h.applyDoc(owner, acct, helper+"---\napiVersion: robotelos.io/v1\nkind: AgentRelease\nmetadata:\n  agent: helper\n"); err != nil {
		t.Fatalf("apply helper: %v\n%s", err, out)
	}

	versionOf := map[string]string{}
	models, err := controlplanev1.NewModelsClient(conn).ListModels(ctx, &controlplanev1.ListModelsRequest{AccountId: acct})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range models.GetModels() {
		versionOf["model/"+m.GetName()] = m.GetVersionId()
	}
	prompts, err := controlplanev1.NewPromptsClient(conn).ListPrompts(ctx, &controlplanev1.ListPromptsRequest{AccountId: acct})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range prompts.GetPrompts() {
		versionOf["prompt/"+p.GetName()] = p.GetVersionId()
	}
	skills, err := controlplanev1.NewSkillsClient(conn).ListSkills(ctx, &controlplanev1.ListSkillsRequest{AccountId: acct})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range skills.GetSkills() {
		versionOf["skill/"+s.GetName()] = s.GetVersionId()
	}
	servers, err := controlplanev1.NewMcpServersClient(conn).ListMcpServers(ctx, &controlplanev1.ListMcpServersRequest{AccountId: acct})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range servers.GetServers() {
		versionOf["server/"+s.GetName()], versionOf["id/"+s.GetName()] = s.GetVersionId(), s.GetId()
	}
	agents := controlplanev1.NewAgentsClient(conn)
	helperID, err := agentOf(ctx, platformClients{Agents: agents}, acct, "helper")
	if err != nil {
		t.Fatal(err)
	}
	releases, err := agents.ListAgentReleases(ctx, &controlplanev1.ListAgentReleasesRequest{AccountId: acct, AgentId: helperID})
	if err != nil || len(releases.GetReleases()) != 1 {
		t.Fatalf("helper releases: %v %v", err, releases)
	}
	versionOf["release/helper"] = releases.GetReleases()[0].GetId()
	for k, v := range versionOf {
		if v == "" {
			t.Fatalf("no id for %s: %v", k, versionOf)
		}
	}

	t.Run("minimal", func(t *testing.T) {
		if out, err := h.applyDoc(owner, acct, "apiVersion: robotelos.io/v1\nkind: Agent\nmetadata:\n  name: minimal\nspec:\n  model: smart\n"); err != nil {
			t.Fatalf("apply: %v\n%s", err, out)
		}
		printed := h.agentRoundTrip(owner, acct, "minimal")
		for _, absent := range []string{"temperature", "maxSteps", "maxOutputTokens", "interruptOn", "runtimeBehavior", "voiceSettings", "prompt:", "servers"} {
			if strings.Contains(printed, absent) {
				t.Errorf("the minimal file has %s:\n%s", absent, printed)
			}
		}
		if !strings.Contains(printed, "  model: "+versionOf["model/smart"]+"\n") {
			t.Errorf("the model is not its version id:\n%s", printed)
		}
	})

	full := "apiVersion: robotelos.io/v1\nkind: Agent\nmetadata:\n  name: full\n  description: every key\n  category: ops\nspec:\n" +
		"  model: smart\n  prompt: greeter\n  personality: calm\n  skills: [caller]\n  subAgents: [" + versionOf["release/helper"] + "]\n" +
		"  servers:\n    - {server: tools, version: " + versionOf["server/tools"] + ", tools: [echo]}\n" +
		"  temperature: 0\n  maxSteps: 7\n  maxOutputTokens: 256\n  executionType: standard\n  strategy: goal_task\n" +
		"  interruptOn:\n    tools: true\n  runtimeBehavior:\n    mode: careful\n  voiceSettings:\n    speed: 1.5\n"
	t.Run("full", func(t *testing.T) {
		if out, err := h.applyDoc(owner, acct, full); err != nil {
			t.Fatalf("apply: %v\n%s", err, out)
		}
		printed := h.agentRoundTrip(owner, acct, "full")
		for _, want := range []string{
			"  prompt: " + versionOf["prompt/greeter"], "  personality: " + versionOf["prompt/calm"], "    - " + versionOf["skill/caller"],
			"    - " + versionOf["release/helper"], "  temperature: 0\n", "  maxSteps: 7", "  strategy: goal_task", "    mode: careful", "    speed: 1.5",
			"    - server: " + versionOf["id/tools"] + "\n      version: " + versionOf["server/tools"] + "\n      tools:\n        - echo",
			"description: every key", "category: ops", "status:\n  revision: ",
		} {
			if !strings.Contains(printed, want) {
				t.Errorf("the file misses %q:\n%s", want, printed)
			}
		}
		// The pin the skill added is an explicit entry.
		if !strings.Contains(printed, "    - server: "+versionOf["id/mock"]+"\n      version: "+versionOf["server/mock"]+"\n") {
			t.Errorf("the pin of the skill is not printed:\n%s", printed)
		}
		// No auth value or secret of the model or the servers.
		for _, secret := range []string{"authConfig", "hidden.x.test", "secret", "token", "apiKey", "api_key"} {
			if strings.Contains(printed, secret) {
				t.Errorf("the file has %q:\n%s", secret, printed)
			}
		}
	})

	t.Run("skill pin only", func(t *testing.T) {
		if out, err := h.applyDoc(owner, acct, "apiVersion: robotelos.io/v1\nkind: Agent\nmetadata:\n  name: pinned\nspec:\n  model: smart\n  skills: [caller]\n"); err != nil {
			t.Fatalf("apply: %v\n%s", err, out)
		}
		printed := h.agentRoundTrip(owner, acct, "pinned")
		if !strings.Contains(printed, "  servers:\n    - server: "+versionOf["id/mock"]+"\n      version: "+versionOf["server/mock"]+"\n") {
			t.Errorf("the pin of the skill is not an explicit servers entry:\n%s", printed)
		}
	})

	t.Run("a newer prompt version does not move the agent", func(t *testing.T) {
		printed, err := h.runArgs(owner, "get", "agent", "full", "-o", "yaml", "--account", acct)
		if err != nil {
			t.Fatal(err)
		}
		before := h.draftOf(agents, acct, "full")
		if out, err := h.applyDoc(owner, acct, promptDoc("greeter", "", "", "Hello again", "")); err != nil || !strings.Contains(out, "version 2") {
			t.Fatalf("a newer prompt version: %v\n%s", err, out)
		}
		out, err := h.runArgsIn(owner, strings.NewReader(printed), "apply", "-f", "-", "--account", acct)
		if err != nil || !strings.Contains(out, "agent/full unchanged") {
			t.Fatalf("apply of the printed file: %v\n%s", err, out)
		}
		after := h.draftOf(agents, acct, "full")
		if after.GetRevision() != before.GetRevision() || after.GetSpec().GetPromptVersionId() != versionOf["prompt/greeter"] {
			t.Errorf("the agent moved: revision %d -> %d, prompt %s", before.GetRevision(), after.GetRevision(), after.GetSpec().GetPromptVersionId())
		}
	})

	t.Run("list", func(t *testing.T) {
		list, err := h.runArgs(owner, "get", "agents", "-o", "yaml", "--account", acct)
		if err != nil || strings.Count(list, "kind: Agent") != 4 || strings.Count(list, "\n---\n") != 3 {
			t.Fatalf("list: %v\n%s", err, list)
		}
		out, err := h.runArgsIn(owner, strings.NewReader(list), "apply", "-f", "-", "--account", acct)
		if err != nil || strings.Count(out, " unchanged") != 4 {
			t.Fatalf("apply of the list: %v\n%s", err, out)
		}
		names, err := h.runArgs(owner, "get", "agent", "full", "-o", "name", "--account", acct)
		if err != nil || names != "agent/full\n" {
			t.Errorf("name: %v %q", err, names)
		}
	})

	// A pin to a server that was archived afterwards still round trips: the file names the server by id, which apply
	// passes unchanged, while a name would only resolve among active servers.
	t.Run("archived server", func(t *testing.T) {
		doc := "apiVersion: robotelos.io/v1\nkind: Agent\nmetadata:\n  name: archived\nspec:\n  model: smart\n  servers:\n    - {server: gone, tools: [echo]}\n"
		if out, err := h.applyDoc(owner, acct, doc); err != nil {
			t.Fatalf("apply: %v\n%s", err, out)
		}
		if out, err := h.run(owner, "mcp-server archive "+acct+" "+versionOf["id/gone"]); err != nil {
			t.Fatalf("archive: %v\n%s", err, out)
		}
		printed := h.agentRoundTrip(owner, acct, "archived")
		if !strings.Contains(printed, "    - server: "+versionOf["id/gone"]+"\n      version: "+versionOf["server/gone"]+"\n") {
			t.Errorf("the archived server is not printed by id:\n%s", printed)
		}
	})
}
