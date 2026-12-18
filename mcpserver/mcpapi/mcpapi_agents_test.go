// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/controlplane/bearerauth"
)

// fakeAgents records which RPC the tool reached and with what.
type fakeAgents struct {
	controlplanev1.UnimplementedAgentsServer
	mu               sync.Mutex
	calls            []string
	user             string
	spec             *controlplanev1.AgentSpec
	expectedRevision int64
	expectedVersion  *int32
	force            bool
	update           *controlplanev1.UpdateAgentRequest
	commandID        string
	// draft, when set, replaces storedDraft() as what GetAgentDraft answers.
	draft *controlplanev1.AgentDraft
}

func (f *fakeAgents) called(ctx context.Context, call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	principal, _ := bearerauth.CallerFromContext(ctx)
	f.user = principal.UserID
	f.calls = append(f.calls, call)
}

// storedDraft is the draft the fake holds: a model, a prompt, and one server pin with a tool.
func storedDraft() *controlplanev1.AgentDraft {
	temperature := 0.7
	return &controlplanev1.AgentDraft{
		AgentId: "x1", Revision: 6, Spec: &controlplanev1.AgentSpec{
			ModelVersionId: "mv1", PromptVersionId: "pv1", Temperature: &temperature, SkillVersionIds: []string{"sv1"},
			McpServers: []*controlplanev1.McpServerPin{{ServerId: "srv1", ServerVersionId: "svv1", Tools: []string{"lookup"}, ServerName: "weather", ServerVersion: 2}},
		},
	}
}

func storedAgent(id string) *controlplanev1.Agent {
	return &controlplanev1.Agent{Id: id, Name: "support", Description: "first line", Category: "ops", Scope: "team", Version: 5}
}

func (f *fakeAgents) ListAgents(ctx context.Context, r *controlplanev1.ListAgentsRequest) (*controlplanev1.ListAgentsResponse, error) {
	f.called(ctx, fmt.Sprintf("ListAgents:%s/%s/%s/%s/%d/%s/%s", r.GetAccountId(), r.GetQuery(), r.GetScope(), r.GetCategory(), r.GetPageSize(), r.GetPageToken(), r.GetOrderBy()))
	return &controlplanev1.ListAgentsResponse{Agents: []*controlplanev1.Agent{storedAgent("x1")}}, nil
}

func (f *fakeAgents) GetAgent(ctx context.Context, r *controlplanev1.GetAgentRequest) (*controlplanev1.Agent, error) {
	f.called(ctx, "GetAgent:"+r.GetAccountId()+"/"+r.GetAgentId())
	return storedAgent(r.GetAgentId()), nil
}

func (f *fakeAgents) GetAgentDraft(ctx context.Context, r *controlplanev1.GetAgentDraftRequest) (*controlplanev1.AgentDraft, error) {
	f.called(ctx, "GetAgentDraft:"+r.GetAccountId()+"/"+r.GetAgentId())
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.draft != nil {
		return f.draft, nil
	}
	return storedDraft(), nil
}

func (f *fakeAgents) CreateAgent(ctx context.Context, r *controlplanev1.CreateAgentRequest) (*controlplanev1.CreateAgentResponse, error) {
	f.called(ctx, fmt.Sprintf("CreateAgent:%s/%s/%s", r.GetAccountId(), r.GetName(), r.GetScope()))
	f.mu.Lock()
	f.spec, f.commandID = r.GetSpec(), r.GetCommandId()
	f.mu.Unlock()
	return &controlplanev1.CreateAgentResponse{Agent: storedAgent("new"), Draft: storedDraft()}, nil
}

func (f *fakeAgents) UpdateAgentDraft(ctx context.Context, r *controlplanev1.UpdateAgentDraftRequest) (*controlplanev1.AgentDraft, error) {
	f.called(ctx, "UpdateAgentDraft:"+r.GetAccountId()+"/"+r.GetAgentId())
	f.mu.Lock()
	f.spec, f.expectedRevision, f.force = r.GetSpec(), r.GetExpectedRevision(), r.GetForce()
	f.mu.Unlock()
	return storedDraft(), nil
}

func (f *fakeAgents) CreateAgentRelease(ctx context.Context, r *controlplanev1.CreateAgentReleaseRequest) (*controlplanev1.AgentRelease, error) {
	f.called(ctx, fmt.Sprintf("CreateAgentRelease:%s/%s/%t", r.GetAccountId(), r.GetAgentId(), r.GetPreview()))
	f.mu.Lock()
	f.expectedRevision = r.GetExpectedRevision()
	f.mu.Unlock()
	return &controlplanev1.AgentRelease{Id: "v1", AgentId: r.GetAgentId(), Number: 1, Status: "published"}, nil
}

func (f *fakeAgents) ListAgentReleases(ctx context.Context, r *controlplanev1.ListAgentReleasesRequest) (*controlplanev1.ListAgentReleasesResponse, error) {
	f.called(ctx, "ListAgentReleases:"+r.GetAccountId()+"/"+r.GetAgentId())
	return &controlplanev1.ListAgentReleasesResponse{Releases: []*controlplanev1.AgentRelease{{Id: "v1", Number: 1}}}, nil
}

func (f *fakeAgents) GetAgentRelease(ctx context.Context, r *controlplanev1.GetAgentReleaseRequest) (*controlplanev1.AgentRelease, error) {
	f.called(ctx, fmt.Sprintf("GetAgentRelease:%s/%s/%d", r.GetAccountId(), r.GetAgentId(), r.GetVersion()))
	return &controlplanev1.AgentRelease{Id: "v1", Number: r.GetVersion(), Artifact: "{}"}, nil
}

func (f *fakeAgents) UpdateAgent(ctx context.Context, r *controlplanev1.UpdateAgentRequest) (*controlplanev1.Agent, error) {
	f.called(ctx, "UpdateAgent:"+r.GetAccountId()+"/"+r.GetAgentId())
	f.mu.Lock()
	f.update, f.expectedVersion, f.force = r, r.ExpectedVersion, r.GetForce()
	f.mu.Unlock()
	return storedAgent(r.GetAgentId()), nil
}

func (f *fakeAgents) DuplicateAgent(ctx context.Context, r *controlplanev1.DuplicateAgentRequest) (*controlplanev1.CreateAgentResponse, error) {
	f.called(ctx, fmt.Sprintf("DuplicateAgent:%s/%s/%t", r.GetAccountId(), r.GetAgentId(), r.GetPersonal()))
	return &controlplanev1.CreateAgentResponse{Agent: storedAgent("copy"), Draft: storedDraft()}, nil
}

func (f *fakeAgents) DeleteAgent(ctx context.Context, r *controlplanev1.DeleteAgentRequest) (*emptypb.Empty, error) {
	f.called(ctx, "DeleteAgent:"+r.GetAccountId()+"/"+r.GetAgentId())
	f.mu.Lock()
	f.expectedVersion, f.force = r.ExpectedVersion, r.GetForce()
	f.mu.Unlock()
	return &emptypb.Empty{}, nil
}

func callAgentTool(t *testing.T, h *harness, rpc string, arguments map[string]any) (*mcp.CallToolResult, []string) {
	t.Helper()
	h.agents.mu.Lock()
	h.agents.calls, h.agents.spec, h.agents.update, h.agents.expectedVersion, h.agents.force, h.agents.commandID = nil, nil, nil, nil, false, ""
	h.agents.mu.Unlock()
	result, err := h.connect(t, h.token(nil)).CallTool(context.Background(), &mcp.CallToolParams{Name: AuthoringToolForMethod["Agents/"+rpc], Arguments: arguments})
	if err != nil {
		t.Fatalf("%s: %v", rpc, err)
	}
	h.agents.mu.Lock()
	defer h.agents.mu.Unlock()
	return result, append([]string(nil), h.agents.calls...)
}

func TestEveryAgentToolCallsItsOwnRPCAsTheCaller(t *testing.T) {
	h := newHarness(t)
	for rpc, c := range map[string]struct {
		arguments map[string]any
		want      string
	}{
		"ListAgents":         {map[string]any{"account_id": "a1", "query": "sup", "scope": "team", "category": "ops", "page_size": 5, "page_token": "alpha", "order_by": "name desc"}, "ListAgents:a1/sup/team/ops/5/alpha/name desc"},
		"GetAgent":           {map[string]any{"account_id": "a1", "agent_id": "x1"}, "GetAgent:a1/x1"},
		"GetAgentDraft":      {map[string]any{"account_id": "a1", "agent_id": "x1"}, "GetAgentDraft:a1/x1"},
		"CreateAgent":        {map[string]any{"account_id": "a1", "name": "support", "scope": "personal", "model_version_id": "mv1"}, "CreateAgent:a1/support/personal"},
		"UpdateAgentDraft":   {map[string]any{"account_id": "a1", "agent_id": "x1", "temperature": 0.2}, "GetAgentDraft:a1/x1,UpdateAgentDraft:a1/x1"},
		"CreateAgentRelease": {map[string]any{"account_id": "a1", "agent_id": "x1", "preview": true}, "GetAgentDraft:a1/x1,CreateAgentRelease:a1/x1/true"},
		"ListAgentReleases":  {map[string]any{"account_id": "a1", "agent_id": "x1"}, "ListAgentReleases:a1/x1"},
		"GetAgentRelease":    {map[string]any{"account_id": "a1", "agent_id": "x1", "version": 3}, "GetAgentRelease:a1/x1/3"},
		"UpdateAgent":        {map[string]any{"account_id": "a1", "agent_id": "x1", "description": "second line"}, "GetAgent:a1/x1,UpdateAgent:a1/x1"},
		"DuplicateAgent":     {map[string]any{"account_id": "a1", "agent_id": "x1", "personal": true}, "DuplicateAgent:a1/x1/true"},
		"DeleteAgent":        {map[string]any{"account_id": "a1", "agent_id": "x1"}, "GetAgent:a1/x1,DeleteAgent:a1/x1"},
	} {
		result, calls := callAgentTool(t, h, rpc, c.arguments)
		if result.IsError {
			t.Errorf("%s: the tool reported an error: %+v", rpc, result.Content)
		}
		if strings.Join(calls, ",") != c.want || h.agents.user != "user-1" {
			t.Errorf("%s reached %v as %q, want [%s] as user-1", rpc, calls, h.agents.user, c.want)
		}
	}
}

func TestCreateAgentToolSendsTheServerPinsAsGiven(t *testing.T) {
	h := newHarness(t)
	callAgentTool(t, h, "CreateAgent", map[string]any{
		"account_id": "a1", "name": "support", "model_version_id": "mv1", "skill_version_ids": []string{"sv1"},
		"mcp_servers": []map[string]any{{"server_id": "srv1", "tools": []string{"lookup", "alert"}}, {"server_id": "srv2", "server_version_id": "svv9"}},
	})
	spec := h.agents.spec
	if spec.GetModelVersionId() != "mv1" || len(spec.GetMcpServers()) != 2 || spec.GetMcpServers()[0].GetServerId() != "srv1" || len(spec.GetMcpServers()[0].GetTools()) != 2 ||
		spec.GetMcpServers()[1].GetServerVersionId() != "svv9" {
		t.Fatalf("the spec sent = %+v", spec)
	}
}

func TestUpdateAgentDraftToolKeepsTheStrategyAndGuardrails(t *testing.T) {
	h := newHarness(t)
	draft := storedDraft()
	draft.Spec.Strategy = new(controlplanev1.AgentStrategy_AGENT_STRATEGY_REACT)
	draft.Spec.GuardrailsInput = []*structpb.Value{structpb.NewStringValue("pii")}
	draft.Spec.GuardrailsOutput = []*structpb.Value{structpb.NewStringValue("tone")}
	h.agents.draft = draft
	callAgentTool(t, h, "UpdateAgentDraft", map[string]any{"account_id": "a1", "agent_id": "x1", "max_steps": 9})
	spec := h.agents.spec
	if spec.GetStrategy() != controlplanev1.AgentStrategy_AGENT_STRATEGY_REACT || len(spec.GetGuardrailsInput()) != 1 || spec.GetGuardrailsInput()[0].GetStringValue() != "pii" ||
		len(spec.GetGuardrailsOutput()) != 1 || spec.GetGuardrailsOutput()[0].GetStringValue() != "tone" {
		t.Fatalf("the spec sent = %+v: it lost the strategy or the guardrails", spec)
	}
}

func TestUpdateAgentDraftToolKeepsWhatItIsNotToldToChange(t *testing.T) {
	h := newHarness(t)
	callAgentTool(t, h, "UpdateAgentDraft", map[string]any{"account_id": "a1", "agent_id": "x1", "max_steps": 9})
	spec := h.agents.spec
	if spec.GetModelVersionId() != "mv1" || spec.GetPromptVersionId() != "pv1" || spec.GetTemperature() != 0.7 || len(spec.GetSkillVersionIds()) != 1 ||
		len(spec.GetMcpServers()) != 1 || spec.GetMcpServers()[0].GetServerVersionId() != "svv1" || spec.GetMaxSteps() != 9 {
		t.Fatalf("the spec sent = %+v: it changed more than it was told to", spec)
	}
	if h.agents.expectedRevision != 6 || h.agents.force {
		t.Fatalf("the change was built on revision %d (force %v), want the revision it read, 6", h.agents.expectedRevision, h.agents.force)
	}
	// A list that is given replaces the stored one, an empty list clears it.
	callAgentTool(t, h, "UpdateAgentDraft", map[string]any{"account_id": "a1", "agent_id": "x1", "mcp_servers": []map[string]any{}, "skill_version_ids": []string{"sv2"}})
	if spec := h.agents.spec; len(spec.GetMcpServers()) != 0 || len(spec.GetSkillVersionIds()) != 1 || spec.GetSkillVersionIds()[0] != "sv2" {
		t.Fatalf("a given list did not replace the stored one: %+v", spec)
	}
	callAgentTool(t, h, "UpdateAgentDraft", map[string]any{"account_id": "a1", "agent_id": "x1", "expected_revision": 2, "force": true, "max_steps": 3})
	if h.agents.expectedRevision != 2 || !h.agents.force {
		t.Fatalf("a named revision and force = %d, %v", h.agents.expectedRevision, h.agents.force)
	}
}

func TestUpdateAgentToolChangesOnlyWhatItIsToldTo(t *testing.T) {
	h := newHarness(t)
	callAgentTool(t, h, "UpdateAgent", map[string]any{"account_id": "a1", "agent_id": "x1", "description": ""})
	u := h.agents.update
	if u.GetName() != "support" || u.GetDescription() != "" || u.GetCategory() != "ops" || u.ExpectedVersion == nil || *u.ExpectedVersion != 5 || u.GetForce() {
		t.Fatalf("the update sent = %+v: it should keep the name and the category, clear the description and be built on version 5", u)
	}
	callAgentTool(t, h, "UpdateAgent", map[string]any{"account_id": "a1", "agent_id": "x1", "expected_version": 2, "category": "billing"})
	if h.agents.update.GetCategory() != "billing" || *h.agents.expectedVersion != 2 {
		t.Fatalf("a named version and a new category = %+v", h.agents.update)
	}
	_, calls := callAgentTool(t, h, "UpdateAgent", map[string]any{"account_id": "a1", "agent_id": "x1", "force": true, "description": "other"})
	if h.agents.expectedVersion != nil || !h.agents.force || strings.Join(calls, ",") != "GetAgent:a1/x1,UpdateAgent:a1/x1" {
		t.Fatalf("a forced update names no version: %v, force %v", h.agents.expectedVersion, h.agents.force)
	}
}

func TestUpdateAgentToolSendsVisibilityOnlyWhenGiven(t *testing.T) {
	h := newHarness(t)
	callAgentTool(t, h, "UpdateAgent", map[string]any{"account_id": "a1", "agent_id": "x1", "visibility": "public"})
	if got := h.agents.update.GetVisibility(); got != "public" {
		t.Fatalf("visibility sent = %q, want public", got)
	}
	callAgentTool(t, h, "UpdateAgent", map[string]any{"account_id": "a1", "agent_id": "x1", "description": "x"})
	if got := h.agents.update.GetVisibility(); got != "" {
		t.Fatalf("an update that names no visibility sent %q, want empty so the server keeps it", got)
	}
}

func TestDeleteAgentToolIsDestructiveAndNamesTheVersionItReadOrTheOneGivenOrForces(t *testing.T) {
	h := newHarness(t)
	listed, err := h.connect(t, h.token(nil)).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range listed.Tools {
		if tool.Name == AuthoringToolForMethod["Agents/DeleteAgent"] && (tool.Annotations == nil || tool.Annotations.DestructiveHint == nil || !*tool.Annotations.DestructiveHint) {
			t.Error("delete_agent is not marked destructive")
		}
	}
	callAgentTool(t, h, "DeleteAgent", map[string]any{"account_id": "a1", "agent_id": "x1"})
	if h.agents.expectedVersion == nil || *h.agents.expectedVersion != 5 || h.agents.force {
		t.Fatalf("a delete that names nothing: %v, force %v; want the version it read", h.agents.expectedVersion, h.agents.force)
	}
	callAgentTool(t, h, "DeleteAgent", map[string]any{"account_id": "a1", "agent_id": "x1", "expected_version": 2})
	if h.agents.expectedVersion == nil || *h.agents.expectedVersion != 2 {
		t.Fatalf("a delete that names version 2: %v", h.agents.expectedVersion)
	}
	_, calls := callAgentTool(t, h, "DeleteAgent", map[string]any{"account_id": "a1", "agent_id": "x1", "force": true})
	if !h.agents.force || h.agents.expectedVersion != nil || strings.Join(calls, ",") != "DeleteAgent:a1/x1" {
		t.Fatalf("a forced delete reached %v with force %v: it needs no read", calls, h.agents.force)
	}
}

func TestCreateAgentReleaseToolBuildsOnTheRevisionItReadOrTheOneGiven(t *testing.T) {
	h := newHarness(t)
	callAgentTool(t, h, "CreateAgentRelease", map[string]any{"account_id": "a1", "agent_id": "x1"})
	if h.agents.expectedRevision != 6 {
		t.Fatalf("a version made from the draft it read: revision %d, want 6", h.agents.expectedRevision)
	}
	_, calls := callAgentTool(t, h, "CreateAgentRelease", map[string]any{"account_id": "a1", "agent_id": "x1", "expected_revision": 3})
	if h.agents.expectedRevision != 3 || strings.Join(calls, ",") != "CreateAgentRelease:a1/x1/false" {
		t.Fatalf("a named revision = %d, calls %v", h.agents.expectedRevision, calls)
	}
}

// An agent has no credential: its tools hold references to the credentials of others, never a value. No tool of the
// Agents service takes anything that looks like one.
func TestNoAgentToolTakesACredential(t *testing.T) {
	h := newHarness(t)
	listed, err := h.connect(t, h.token(nil)).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	mine := map[string]bool{}
	for rpc, tool := range AuthoringToolForMethod {
		if strings.HasPrefix(rpc, "Agents/") {
			mine[tool] = true
		}
	}
	if len(mine) != 11 {
		t.Fatalf("%d agent tools are mapped, want 11", len(mine))
	}
	for _, tool := range listed.Tools {
		if !mine[tool.Name] {
			continue
		}
		raw, _ := json.Marshal(tool.InputSchema)
		for _, bad := range []string{"credential", "secret", "password", "api_key", "authorization"} {
			if strings.Contains(strings.ToLower(string(raw)), bad) {
				t.Errorf("%s takes %q: an agent has no credential", tool.Name, bad)
			}
		}
	}
}

const (
	strategyGoalTask = controlplanev1.AgentStrategy_AGENT_STRATEGY_GOAL_TASK
	strategyReact    = controlplanev1.AgentStrategy_AGENT_STRATEGY_REACT
)

func TestTheCreateAgentToolSendsStrategyAndCommandId(t *testing.T) {
	h := newHarness(t)
	const command = "6f1a0d3e-2f4b-4f0a-9c53-1d2b7a8e4c11"
	for name, want := range map[string]controlplanev1.AgentStrategy{"react": strategyReact, "goal_task": strategyGoalTask} {
		result, _ := callAgentTool(t, h, "CreateAgent", map[string]any{"account_id": "a1", "name": "support", "model_version_id": "mv1", "strategy": name, "command_id": command})
		if result.IsError {
			t.Fatalf("%s: %+v", name, result.Content[0])
		}
		if spec := h.agents.spec; spec == nil || spec.Strategy == nil || spec.GetStrategy() != want || h.agents.commandID != command {
			t.Fatalf("%s: sent spec %+v and command id %q, want %v and %q", name, spec, h.agents.commandID, want, command)
		}
	}
	// Neither is made up: the server resolves an omitted strategy, and only the caller knows what it retries.
	callAgentTool(t, h, "CreateAgent", map[string]any{"account_id": "a1", "name": "support", "model_version_id": "mv1"})
	if spec := h.agents.spec; spec == nil || spec.Strategy != nil || h.agents.commandID != "" {
		t.Fatalf("a create that names neither sent %+v and command id %q", spec, h.agents.commandID)
	}

	listed, err := h.connect(t, h.token(nil)).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	properties := map[string]map[string]any{}
	for _, tool := range listed.Tools {
		schema, ok := tool.InputSchema.(map[string]any)
		if !ok {
			t.Fatalf("the input schema of %s is a %T", tool.Name, tool.InputSchema)
		}
		properties[tool.Name], _ = schema["properties"].(map[string]any)
	}
	for rpc, want := range map[string]struct{ strategy, commandID bool }{
		"CreateAgent": {true, true}, "UpdateAgentDraft": {true, false}, "UpdateAgent": {false, false},
	} {
		got := properties[AuthoringToolForMethod["Agents/"+rpc]]
		if _, ok := got["strategy"]; ok != want.strategy {
			t.Errorf("%s offers strategy = %v, want %v", rpc, ok, want.strategy)
		}
		if _, ok := got["command_id"]; ok != want.commandID {
			t.Errorf("%s offers command_id = %v, want %v", rpc, ok, want.commandID)
		}
	}
	property, _ := properties[AuthoringToolForMethod["Agents/CreateAgent"]]["command_id"].(map[string]any)
	if text, _ := property["description"].(string); !strings.Contains(text, "UUID") || !strings.Contains(text, "idempotent") {
		t.Errorf("command_id is described as %q, want that it is a UUID and makes a retried create idempotent", text)
	}
}

func TestUpdateAgentDraftToolSendsTheStrategyItIsGivenOrKeepsTheStoredOne(t *testing.T) {
	h := newHarness(t)
	for name, c := range map[string]struct {
		stored *controlplanev1.AgentStrategy
		change map[string]any
		want   *controlplanev1.AgentStrategy
	}{
		"given over goal_task": {new(strategyGoalTask), map[string]any{"strategy": "react"}, new(strategyReact)},
		"given over react":     {new(strategyReact), map[string]any{"strategy": "goal_task"}, new(strategyGoalTask)},
		// The server would default an omitted strategy to goal_task, so the stored one is sent again.
		"omitted keeps the stored":            {new(strategyReact), map[string]any{"max_steps": 9}, new(strategyReact)},
		"standard keeps the stored":           {new(strategyReact), map[string]any{"execution_type": "standard"}, new(strategyReact)},
		"state_machine clears the stored":     {new(strategyGoalTask), map[string]any{"execution_type": "state_machine"}, nil},
		"state_machine with a given strategy": {new(strategyGoalTask), map[string]any{"execution_type": "state_machine", "strategy": "react"}, new(strategyReact)},
	} {
		draft := storedDraft()
		draft.Spec.Strategy = c.stored
		h.agents.draft = draft
		arguments := map[string]any{"account_id": "a1", "agent_id": "x1"}
		maps.Copy(arguments, c.change)
		result, _ := callAgentTool(t, h, "UpdateAgentDraft", arguments)
		spec := h.agents.spec
		switch {
		case result.IsError || spec == nil:
			t.Errorf("%s: no update was sent: %+v", name, result.Content[0])
		case c.want == nil && spec.Strategy != nil:
			t.Errorf("%s: strategy sent = %v, want none", name, spec.GetStrategy())
		case c.want != nil && (spec.Strategy == nil || spec.GetStrategy() != *c.want):
			t.Errorf("%s: strategy sent = %v, want %v", name, spec.Strategy, *c.want)
		}
	}
}

func TestTheAgentToolsRefuseAnUnknownStrategy(t *testing.T) {
	h := newHarness(t)
	for rpc, arguments := range map[string]map[string]any{
		"CreateAgent":      {"account_id": "a1", "name": "support", "model_version_id": "mv1", "strategy": "planner"},
		"UpdateAgentDraft": {"account_id": "a1", "agent_id": "x1", "strategy": "planner"},
	} {
		result, calls := callAgentTool(t, h, rpc, arguments)
		if !result.IsError {
			t.Errorf("%s: an unknown strategy was accepted", rpc)
			continue
		}
		content, ok := result.Content[0].(*mcp.TextContent)
		if !ok || !strings.Contains(content.Text, "InvalidArgument") || !strings.Contains(content.Text, "goal_task") || !strings.Contains(content.Text, "react") {
			t.Errorf("%s: refusal = %+v, want InvalidArgument naming goal_task and react", rpc, result.Content[0])
		}
		for _, call := range calls {
			if strings.HasPrefix(call, "CreateAgent:") || strings.HasPrefix(call, "UpdateAgentDraft:") {
				t.Errorf("%s: a refused strategy reached %s", rpc, call)
			}
		}
	}
}
