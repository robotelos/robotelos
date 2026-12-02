//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi_test

import (
	"fmt"
	"strings"
	"testing"

	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/releases"
)

// A release is built from the versions an agent release pins. It carries what the web migration added: the
// output contract of the prompt, the modality and the allowed tools of the skill, and the MCP server of the tool with
// no address and no credential: where the server is and how it is reached in an environment arrive with the deployment.
func TestAReleaseCarriesTheOutputContractTheSkillFieldsAndTheServerOfTheToolButNeverACredential(t *testing.T) {
	a := newAPI(t)
	acct, owner := a.tn.Account.ID, a.tn.Owner.UserID
	const value = "mcp-key-that-must-not-leak"

	m := a.createModel(t, owner, "gpt")
	prompt := a.createPrompt(t, owner, &controlplanev1.PromptSpec{
		Name: "classifier", PromptType: "chat", Content: "Answer yes or no.", OutputMode: "enum", OutputEnumValues: []string{"yes", "no"},
	})

	keyed := a.mcpSpec("tools")
	keyed.AuthType, keyed.AuthConfig = "api_key", map[string]string{"header": "X-Key"}
	server, err := a.mcpServers.CreateMcpServer(as(owner), &controlplanev1.CreateMcpServerRequest{AccountId: acct, Spec: keyed, InitialBinding: a.mcpBinding("dev")})
	if err != nil {
		t.Fatal(err)
	}
	binding, err := a.mcpServers.GetMcpBinding(as(owner), &controlplanev1.GetMcpBindingRequest{AccountId: acct, ServerId: server.GetId(), Environment: "dev"})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.s.Secrets.Put(a.s.Env.Ctx(), acct, binding.GetSecretRef(), []byte(value)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.mcpServers.SyncMcpServerTools(as(owner), &controlplanev1.SyncMcpServerToolsRequest{AccountId: acct, ServerId: server.GetId()}); err != nil {
		t.Fatal(err)
	}
	echo := a.toolByName(t, owner, server.GetId(), "echo")

	skill := skillSpec("speaker")
	skill.Modality, skill.Channels, skill.Examples = "voice", []string{"phone"}, []string{"say hello"}
	skill.Features, _ = structpb.NewStruct(map[string]any{"contextDependent": true})
	skill.ToolIds = []string{echo.GetId()}
	sk := a.createSkill(t, owner, skill)

	created, err := a.agents.CreateAgent(as(owner), &controlplanev1.CreateAgentRequest{
		AccountId: acct, Name: "speaks",
		Spec: &controlplanev1.AgentSpec{
			ModelVersionId: m.GetVersionId(), PromptVersionId: prompt.GetVersionId(), SkillVersionIds: []string{sk.GetVersionId()},
			McpServers: []*controlplanev1.McpServerPin{{ServerId: server.GetId(), Tools: []string{"echo"}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	v, err := a.agents.CreateAgentRelease(as(owner), &controlplanev1.CreateAgentReleaseRequest{AccountId: acct, AgentId: created.GetAgent().GetId(), ExpectedRevision: created.GetDraft().GetRevision()})
	if err != nil {
		t.Fatal(err)
	}
	rel, err := a.agents.GetAgentRelease(as(owner), &controlplanev1.GetAgentReleaseRequest{AccountId: acct, AgentId: created.GetAgent().GetId(), Version: v.GetNumber()})
	if err != nil {
		t.Fatal(err)
	}
	artifact := string(rel.GetArtifact())
	for _, want := range []string{
		fmt.Sprintf(`"schemaVersion":%d`, releases.SchemaVersion),
		`"type":"chat"`, `"output":{"enumValues":["yes","no"],"mode":"enum","strict":true}`,
		`"modality":"voice"`, `"channels":["phone"]`, `"examples":["say hello"]`, `"features":{"contextDependent":true}`,
		`"tools":[{"name":"echo","server":"tools","toolId":"` + echo.GetId() + `"}]`,
		`"server":{"authConfig":{"header":"X-Key"},"authType":"api_key","forwardUserToken":false,"id":"` + server.GetId() + `"`,
		`"transport":"streamable_http"`,
	} {
		if !strings.Contains(artifact, want) {
			t.Errorf("the release lacks %s:\n%s", want, artifact)
		}
	}
	for _, never := range []string{value, binding.GetSecretRef(), a.s.McpMock.URL, `"secretRef":"secret://mcp`, `"url"`} {
		if strings.Contains(artifact, never) {
			t.Fatalf("the release holds %q: a release carries no address and no credential of a server", never)
		}
	}
	// A rotation is a new value at the same reference, and a new address is a binding version: the release, a frozen
	// document of the contract, is what it was.
	if _, err := a.mcpServers.UpdateMcpBinding(as(owner), &controlplanev1.UpdateMcpBindingRequest{AccountId: acct, ServerId: server.GetId(), Environment: "dev", Url: a.s.McpMock.URL + "/sse", Force: true}); err != nil {
		t.Fatal(err)
	}
	if err := a.s.Secrets.Put(a.s.Env.Ctx(), acct, binding.GetSecretRef(), []byte("rotated-"+value)); err != nil {
		t.Fatal(err)
	}
	again, err := a.agents.GetAgentRelease(as(owner), &controlplanev1.GetAgentReleaseRequest{AccountId: acct, AgentId: created.GetAgent().GetId(), Version: v.GetNumber()})
	if err != nil || again.GetDigest() != rel.GetDigest() {
		t.Fatalf("after a rotation: %v, %v", again, err)
	}
}
