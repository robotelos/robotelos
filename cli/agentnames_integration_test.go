//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/proto"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

func (h *cliHarness) connOf(user string) *grpc.ClientConn {
	h.t.Helper()
	conn, err := grpc.NewClient(h.addr, grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithPerRPCCredentials(bearerCreds{user}))
	if err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func TestAnAgentFileWithNamesStoresTheSameDraftAsTheFileWithIDsOnTheRealDatabase(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, owner := tn.Account.ID, tn.Owner.UserID
	ctx := t.Context()
	conn := h.connOf(owner)

	modelDoc := "apiVersion: robotelos.io/v1\nkind: Model\nmetadata:\n  name: smart\nspec:\n  type: chat\n  provider: openai\n  providerModelId: gpt-4.1\n  authStrategy: api_key\n"
	personality := strings.Replace(promptDoc("calm", "", "", "Stay calm", ""), "type: chat", "type: personality", 1)
	for _, doc := range []string{modelDoc, promptDoc("greeter", "", "", "Hello", ""), personality, skillDoc("triage", "", "", "Sort the tickets", "")} {
		if out, err := h.applyDoc(owner, acct, doc); err != nil {
			t.Fatalf("apply: %v\n%s", err, out)
		}
	}
	models, err := controlplanev1.NewModelsClient(conn).ListModels(ctx, &controlplanev1.ListModelsRequest{AccountId: acct, Query: "smart"})
	if err != nil || len(models.GetModels()) != 1 {
		t.Fatalf("list models: %v %v", err, models)
	}
	prompts, err := controlplanev1.NewPromptsClient(conn).ListPrompts(ctx, &controlplanev1.ListPromptsRequest{AccountId: acct})
	if err != nil {
		t.Fatal(err)
	}
	versionOf := map[string]string{}
	for _, p := range prompts.GetPrompts() {
		versionOf[p.GetName()] = p.GetVersionId()
	}
	skills, err := controlplanev1.NewSkillsClient(conn).ListSkills(ctx, &controlplanev1.ListSkillsRequest{AccountId: acct, Query: "triage"})
	if err != nil || len(skills.GetSkills()) != 1 {
		t.Fatalf("list skills: %v %v", err, skills)
	}
	modelID, skillID := models.GetModels()[0].GetVersionId(), skills.GetSkills()[0].GetVersionId()
	if modelID == "" || skillID == "" || versionOf["greeter"] == "" || versionOf["calm"] == "" {
		t.Fatalf("version ids: model %q skill %q prompts %v", modelID, skillID, versionOf)
	}

	agent := func(name, model, prompt, personality, skill string) string {
		return "apiVersion: robotelos.io/v1\nkind: Agent\nmetadata:\n  name: " + name + "\nspec:\n  model: " + model + "\n  prompt: " + prompt + "\n  personality: " + personality + "\n  skills: [" + skill + "]\n"
	}
	byIDs := agent("by-ids", modelID, versionOf["greeter"], versionOf["calm"], skillID)
	byNames := agent("by-names", "smart", "greeter", "calm", "triage")
	if out, err := h.applyDoc(owner, acct, byIDs); err != nil {
		t.Fatalf("apply by ids: %v\n%s", err, out)
	}
	out, err := h.applyDoc(owner, acct, byNames)
	if err != nil || !strings.Contains(out, "agent/by-names created") || !strings.Contains(out, "(model smart -> "+modelID+")") {
		t.Fatalf("apply by names: %v\n%s", err, out)
	}

	agents := controlplanev1.NewAgentsClient(conn)
	list, err := agents.ListAgents(ctx, &controlplanev1.ListAgentsRequest{AccountId: acct})
	if err != nil {
		t.Fatal(err)
	}
	drafts := map[string]*controlplanev1.AgentDraft{}
	for _, a := range list.GetAgents() {
		d, err := agents.GetAgentDraft(ctx, &controlplanev1.GetAgentDraftRequest{AccountId: acct, AgentId: a.GetId()})
		if err != nil {
			t.Fatal(err)
		}
		drafts[a.GetName()] = d
	}
	if drafts["by-ids"] == nil || drafts["by-names"] == nil || !proto.Equal(drafts["by-ids"].GetSpec(), drafts["by-names"].GetSpec()) {
		t.Fatalf("the draft of the names file differs from the ids file:\nids   %v\nnames %v", drafts["by-ids"].GetSpec(), drafts["by-names"].GetSpec())
	}

	out, err = h.applyDoc(owner, acct, byNames)
	if err != nil || !strings.Contains(out, "agent/by-names unchanged") {
		t.Fatalf("a second apply: %v\n%s", err, out)
	}
	again, err := agents.GetAgentDraft(ctx, &controlplanev1.GetAgentDraftRequest{AccountId: acct, AgentId: drafts["by-names"].GetAgentId()})
	if err != nil || again.GetRevision() != drafts["by-names"].GetRevision() {
		t.Fatalf("the draft revision moved: %v %d -> %d", err, drafts["by-names"].GetRevision(), again.GetRevision())
	}
}
