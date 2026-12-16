// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// fakeAgents records which RPC a command reached and with what.
type fakeAgents struct {
	controlplanev1.UnimplementedAgentsServer
	mu      sync.Mutex
	calls   []string
	update  *controlplanev1.UpdateAgentRequest
	delete  *controlplanev1.DeleteAgentRequest
	created *controlplanev1.CreateAgentRequest
	draft   *controlplanev1.UpdateAgentDraftRequest
	// storedSpec, when set, is the spec of the draft the fake holds; an update that sends the same changes nothing.
	storedSpec *controlplanev1.AgentSpec
	// listErr, when set, is what ListAgents returns; listNone makes it return no agent.
	listErr  error
	listNone bool
	// storedScope is the scope GetAgent answers with; empty means the one of storedAgentOf.
	storedScope string
	// others are further agents ListAgents returns after "support" (the sub-agents of the name tests).
	others []*controlplanev1.Agent
}

func (f *fakeAgents) record(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

func (f *fakeAgents) snapshot() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *fakeAgents) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls, f.update, f.delete, f.created, f.draft = nil, nil, nil, nil, nil
}

func storedAgentOf(id string) *controlplanev1.Agent {
	return &controlplanev1.Agent{Id: id, Name: "support", Description: "first line", Category: "ops", Scope: "team", Version: 5}
}

const agentID = "00000000-0000-0000-0000-0000000000a1"

func (f *fakeAgents) ListAgents(_ context.Context, r *controlplanev1.ListAgentsRequest) (*controlplanev1.ListAgentsResponse, error) {
	f.record("ListAgents:" + r.GetAccountId())
	f.mu.Lock()
	listErr, listNone := f.listErr, f.listNone
	f.mu.Unlock()
	if listErr != nil {
		return nil, listErr
	}
	if listNone {
		return &controlplanev1.ListAgentsResponse{}, nil
	}
	return &controlplanev1.ListAgentsResponse{Agents: append([]*controlplanev1.Agent{storedAgentOf(agentID)}, f.others...)}, nil
}

func (f *fakeAgents) GetAgent(_ context.Context, r *controlplanev1.GetAgentRequest) (*controlplanev1.Agent, error) {
	f.record("GetAgent:" + r.GetAccountId() + "/" + r.GetAgentId())
	agent := storedAgentOf(r.GetAgentId())
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.storedScope != "" {
		agent.Scope = f.storedScope
	}
	return agent, nil
}

func (f *fakeAgents) GetAgentDraft(_ context.Context, r *controlplanev1.GetAgentDraftRequest) (*controlplanev1.AgentDraft, error) {
	f.record("GetAgentDraft:" + r.GetAccountId() + "/" + r.GetAgentId())
	f.mu.Lock()
	defer f.mu.Unlock()
	spec := f.storedSpec
	if spec == nil {
		spec = &controlplanev1.AgentSpec{ModelVersionId: "00000000-0000-0000-0000-0000000000f1"}
	}
	return &controlplanev1.AgentDraft{AgentId: r.GetAgentId(), Revision: 3, Spec: spec}, nil
}

func (f *fakeAgents) CreateAgent(_ context.Context, r *controlplanev1.CreateAgentRequest) (*controlplanev1.CreateAgentResponse, error) {
	f.record(fmt.Sprintf("CreateAgent:%s/%s", r.GetAccountId(), r.GetName()))
	f.mu.Lock()
	f.created = r
	f.mu.Unlock()
	return &controlplanev1.CreateAgentResponse{Agent: storedAgentOf("new"), Draft: &controlplanev1.AgentDraft{Revision: 1}}, nil
}

func (f *fakeAgents) UpdateAgentDraft(_ context.Context, r *controlplanev1.UpdateAgentDraftRequest) (*controlplanev1.AgentDraft, error) {
	f.record("UpdateAgentDraft:" + r.GetAccountId() + "/" + r.GetAgentId())
	f.mu.Lock()
	f.draft = r
	revision := int64(4)
	if f.storedSpec != nil && proto.Equal(f.storedSpec, r.GetSpec()) {
		revision = 3
	}
	f.mu.Unlock()
	return &controlplanev1.AgentDraft{AgentId: r.GetAgentId(), Revision: revision}, nil
}

func TestApplyKeepsTheStrategyAndGuardrailsOfAnExistingAgent(t *testing.T) {
	e := newCLIEnv(t)
	guardrail := structpb.NewStringValue("pii")
	e.agents.storedSpec = &controlplanev1.AgentSpec{
		ModelVersionId:   "00000000-0000-0000-0000-0000000000f1",
		Strategy:         new(controlplanev1.AgentStrategy_AGENT_STRATEGY_REACT),
		GuardrailsInput:  []*structpb.Value{guardrail},
		GuardrailsOutput: []*structpb.Value{structpb.NewStringValue("tone")},
	}
	const head = "apiVersion: robotelos.io/v1\nkind: Agent\nmetadata:\n  name: support\n  description: first line\n  category: ops\nspec:\n  model: 00000000-0000-0000-0000-0000000000f1\n"

	stdout, stderr, err := e.run("apply", "-f", writeFile(t, "agent.yaml", head), "--account", "a1")
	if err != nil {
		t.Fatalf("%v (%s)", err, stderr)
	}
	if sent := e.agents.draft.GetSpec(); !proto.Equal(sent, e.agents.storedSpec) {
		t.Errorf("the spec sent = %v, want the stored strategy and guardrails: %v", sent, e.agents.storedSpec)
	}
	if !strings.Contains(stdout, "agent/support unchanged (draft revision 3)") {
		t.Errorf("applying what the draft holds = %q, want unchanged", stdout)
	}

	// A state_machine agent has no strategy; the guardrails stay.
	e.agents.reset()
	if _, stderr, err := e.run("apply", "-f", writeFile(t, "sm.yaml", head+"  executionType: state_machine\n"), "--account", "a1"); err != nil {
		t.Fatalf("%v (%s)", err, stderr)
	}
	sent := e.agents.draft.GetSpec()
	if sent.GetStrategy() != controlplanev1.AgentStrategy_AGENT_STRATEGY_UNSPECIFIED || len(sent.GetGuardrailsInput()) != 1 || len(sent.GetGuardrailsOutput()) != 1 {
		t.Errorf("the state_machine spec sent = %v, want no strategy and both guardrails", sent)
	}
}

func (f *fakeAgents) UpdateAgent(_ context.Context, r *controlplanev1.UpdateAgentRequest) (*controlplanev1.Agent, error) {
	f.record("UpdateAgent:" + r.GetAccountId() + "/" + r.GetAgentId())
	f.mu.Lock()
	f.update = r
	f.mu.Unlock()
	return storedAgentOf(r.GetAgentId()), nil
}

func (f *fakeAgents) DuplicateAgent(_ context.Context, r *controlplanev1.DuplicateAgentRequest) (*controlplanev1.CreateAgentResponse, error) {
	f.record(fmt.Sprintf("DuplicateAgent:%s/%s/%t", r.GetAccountId(), r.GetAgentId(), r.GetPersonal()))
	return &controlplanev1.CreateAgentResponse{Agent: storedAgentOf("copy"), Draft: &controlplanev1.AgentDraft{}}, nil
}

func (f *fakeAgents) DeleteAgent(_ context.Context, r *controlplanev1.DeleteAgentRequest) (*emptypb.Empty, error) {
	f.record("DeleteAgent:" + r.GetAccountId() + "/" + r.GetAgentId())
	f.mu.Lock()
	f.delete = r
	f.mu.Unlock()
	return &emptypb.Empty{}, nil
}

func TestTheAgentCommandsCallTheirOwnRPC(t *testing.T) {
	e := newCLIEnv(t)
	for rpc, c := range map[string]struct {
		args []string
		want string
	}{
		"Agents/UpdateAgent":    {[]string{"agent", "update", "a1", agentID, "--description", "second line"}, "GetAgent:a1/" + agentID + ",UpdateAgent:a1/" + agentID},
		"Agents/DuplicateAgent": {[]string{"agent", "duplicate", "a1", agentID, "--personal"}, "DuplicateAgent:a1/" + agentID + "/true"},
		"Agents/DeleteAgent":    {[]string{"agent", "delete", "a1", agentID, "--yes"}, "GetAgent:a1/" + agentID + ",DeleteAgent:a1/" + agentID},
	} {
		e.agents.reset()
		if _, stderr, err := e.run(c.args...); err != nil {
			t.Fatalf("%s: %v (%s)", strings.Join(c.args, " "), err, stderr)
		}
		if got := strings.Join(e.agents.snapshot(), ","); got != c.want {
			t.Errorf("%s reached %s, want %s", strings.Join(c.args, " "), got, c.want)
		}
		if want := platformCommandForMethod[rpc]; !strings.HasPrefix(strings.Join(c.args, " "), want+" ") {
			t.Errorf("platformCommandForMethod[%s] = %q, but the test runs %v", rpc, want, c.args)
		}
	}
}

func TestAnAgentIsGivenByNameToo(t *testing.T) {
	e := newCLIEnv(t)
	if _, stderr, err := e.run("agent", "duplicate", "a1", "support"); err != nil {
		t.Fatalf("%v (%s)", err, stderr)
	}
	if got := strings.Join(e.agents.snapshot(), ","); got != "ListAgents:a1,DuplicateAgent:a1/"+agentID+"/false" {
		t.Fatalf("a name was not resolved to its id: %s", got)
	}
}

func TestAgentUpdateKeepsWhatItIsNotToldAndBuildsOnTheVersionItReadOrTheGivenOrForces(t *testing.T) {
	e := newCLIEnv(t)
	for name, c := range map[string]struct {
		extra   []string
		version *int32
		force   bool
	}{
		"nothing named": {nil, new(int32(5)), false},
		"a version":     {[]string{"--expected-version", "2"}, new(int32(2)), false},
		"force":         {[]string{"--force"}, nil, true},
	} {
		e.agents.reset()
		args := append([]string{"agent", "update", "a1", agentID, "--description", "new text"}, c.extra...)
		if _, stderr, err := e.run(args...); err != nil {
			t.Fatalf("%s: %v (%s)", name, err, stderr)
		}
		u := e.agents.update
		if u.GetName() != "support" || u.GetCategory() != "ops" || u.GetDescription() != "new text" {
			t.Errorf("%s: the update sent %+v: it should change the description and keep the rest", name, u)
		}
		if (u.ExpectedVersion == nil) != (c.version == nil) || (c.version != nil && *u.ExpectedVersion != *c.version) || u.GetForce() != c.force {
			t.Errorf("%s: locked on %v, force %v; want %v, %v", name, u.ExpectedVersion, u.GetForce(), c.version, c.force)
		}
	}
	if _, _, err := e.run("agent", "update", "a1", agentID); err == nil || !strings.Contains(err.Error(), "what changes") {
		t.Fatalf("an update that changes nothing is a usage error: %v", err)
	}
}

func TestAgentUpdateVisibilityIsSentOnlyWhenNamedAndOnlyAsInternalOrPublic(t *testing.T) {
	e := newCLIEnv(t)
	e.agents.reset()
	if _, stderr, err := e.run("agent", "update", "a1", agentID, "--visibility", "public"); err != nil {
		t.Fatalf("--visibility alone is a valid update: %v (%s)", err, stderr)
	}
	u := e.agents.update
	if u.GetVisibility() != "public" || u.GetName() != "support" || u.GetDescription() != "first line" {
		t.Errorf("the update sent %+v: it should make the agent public and keep the rest", u)
	}
	e.agents.reset()
	if _, stderr, err := e.run("agent", "update", "a1", agentID, "--description", "new text"); err != nil {
		t.Fatalf("%v (%s)", err, stderr)
	}
	if got := e.agents.update.GetVisibility(); got != "" {
		t.Errorf("an update that names no visibility sent %q: it must leave it to the server to keep it", got)
	}
	for _, bad := range []string{"secret", "Public", "", "private"} {
		e.agents.reset()
		_, _, err := e.run("agent", "update", "a1", agentID, "--visibility", bad)
		if err == nil || !strings.Contains(err.Error(), "internal or public") {
			t.Errorf("--visibility %q = %v, want a usage error naming internal or public", bad, err)
		}
		if e.agents.update != nil {
			t.Errorf("--visibility %q reached the server", bad)
		}
	}
}

func TestAgentDetailShowsTheVisibility(t *testing.T) {
	var out strings.Builder
	if err := agentDetail(&out, &controlplanev1.Agent{Id: "x", Name: "n", Scope: "team", Visibility: "public", Version: 2}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "visibility: public") {
		t.Errorf("agent detail = %q, want the visibility", out.String())
	}
}

func TestAgentDeleteNeedsYesAndNamesTheVersion(t *testing.T) {
	e := newCLIEnv(t)
	if _, _, err := e.run("agent", "delete", "a1", agentID); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("a delete without --yes = %v", err)
	}
	if got := e.agents.snapshot(); len(got) != 0 {
		t.Fatalf("a refused delete reached the API: %v", got)
	}
	if _, stderr, err := e.run("agent", "delete", "a1", agentID, "--yes", "--expected-version", "9"); err != nil {
		t.Fatalf("%v (%s)", err, stderr)
	}
	if d := e.agents.delete; d.ExpectedVersion == nil || *d.ExpectedVersion != 9 || d.GetForce() {
		t.Fatalf("the delete = %+v, want version 9 and no force", d)
	}
	if _, stderr, err := e.run("agent", "delete", "a1", agentID, "--yes", "--force"); err != nil {
		t.Fatalf("%v (%s)", err, stderr)
	}
	if d := e.agents.delete; d.ExpectedVersion != nil || !d.GetForce() {
		t.Fatalf("a forced delete = %+v", d)
	}
}

func TestAnAgentFileNamesItsServersByNameOrIDAndTheCLIResolvesTheNames(t *testing.T) {
	e := newCLIEnv(t)
	file := writeFile(t, "agent.yaml", `apiVersion: robotelos.io/v1
kind: Agent
metadata:
  name: support
  category: ops
spec:
  model: 00000000-0000-0000-0000-0000000000f1
  servers:
    - server: weather
      tools: [forecast]
    - server: 00000000-0000-0000-0000-0000000000b2
      version: 00000000-0000-0000-0000-0000000000b3
`)
	if _, stderr, err := e.run("apply", "-f", file, "--account", "a1"); err != nil {
		// The agent is found by name in the fake, so this is an update of its draft.
		t.Fatalf("%v (%s)", err, stderr)
	}
	d := e.agents.draft
	if d == nil || len(d.GetSpec().GetMcpServers()) != 2 {
		t.Fatalf("the draft sent = %+v", d)
	}
	if got := d.GetSpec().GetMcpServers()[0]; got.GetServerId() != "s1" || len(got.GetTools()) != 1 {
		t.Fatalf("the server named by name = %+v, want the id the API lists for it", got)
	}
	if got := d.GetSpec().GetMcpServers()[1]; got.GetServerId() != "00000000-0000-0000-0000-0000000000b2" || got.GetServerVersionId() != "00000000-0000-0000-0000-0000000000b3" {
		t.Fatalf("the server named by id = %+v", got)
	}

	// The old way to pin a tool (a list of tool versions) is gone, and says so.
	old := writeFile(t, "old.yaml", "apiVersion: robotelos.io/v1\nkind: Agent\nmetadata:\n  name: support\nspec:\n  model: 00000000-0000-0000-0000-0000000000f1\n  tools: [t1]\n")
	if _, _, err := e.run("apply", "-f", old, "--account", "a1"); err == nil || !strings.Contains(err.Error(), "tools") {
		t.Fatalf("a file with the old tools list = %v, want a refusal naming the field", err)
	}
	// A pin without a server is refused before anything is sent.
	bad := writeFile(t, "bad.yaml", "apiVersion: robotelos.io/v1\nkind: Agent\nmetadata:\n  name: support\nspec:\n  model: 00000000-0000-0000-0000-0000000000f1\n  servers:\n    - tools: [x]\n")
	e.agents.reset()
	if _, _, err := e.run("apply", "-f", bad, "--account", "a1"); err == nil || !strings.Contains(err.Error(), "names a server") {
		t.Fatalf("a pin that names no server = %v", err)
	}
	if got := e.agents.snapshot(); len(got) != 0 {
		t.Fatalf("a refused file reached the API: %v", got)
	}
}

func TestApplyAgentSendsTheStrategyOfTheManifest(t *testing.T) {
	const (
		goalTask = controlplanev1.AgentStrategy_AGENT_STRATEGY_GOAL_TASK
		react    = controlplanev1.AgentStrategy_AGENT_STRATEGY_REACT
	)
	manifest := func(name, extra string) string {
		return "apiVersion: robotelos.io/v1\nkind: Agent\nmetadata:\n  name: " + name + "\n  description: first line\n  category: ops\nspec:\n  model: 00000000-0000-0000-0000-0000000000f1\n" + extra
	}
	// The fake lists "support" only: applying that name updates it, any other name creates it.
	for name, c := range map[string]struct {
		agent  string
		stored *controlplanev1.AgentStrategy
		extra  string
		want   *controlplanev1.AgentStrategy
	}{
		"create with react":                  {"billing", nil, "  strategy: react\n", new(react)},
		"create with goal_task":              {"billing", nil, "  strategy: goal_task\n", new(goalTask)},
		"create without a strategy":          {"billing", nil, "", nil},
		"update: the manifest wins, react":   {"support", new(goalTask), "  strategy: react\n", new(react)},
		"update: the manifest wins, goal":    {"support", new(react), "  strategy: goal_task\n", new(goalTask)},
		"update: omitted keeps the stored":   {"support", new(react), "", new(react)},
		"update: state_machine drops stored": {"support", new(react), "  executionType: state_machine\n", nil},
		// The server refuses this pair; the CLI passes it on as written.
		"update: state_machine with a strategy": {"support", nil, "  executionType: state_machine\n  strategy: react\n", new(react)},
	} {
		t.Run(name, func(t *testing.T) {
			e := newCLIEnv(t)
			e.agents.storedSpec = &controlplanev1.AgentSpec{ModelVersionId: "00000000-0000-0000-0000-0000000000f1", Strategy: c.stored}
			if _, stderr, err := e.run("apply", "-f", writeFile(t, "agent.yaml", manifest(c.agent, c.extra)), "--account", "a1"); err != nil {
				t.Fatalf("%v (%s)", err, stderr)
			}
			var sent *controlplanev1.AgentSpec
			switch {
			case c.agent == "support" && e.agents.draft != nil:
				sent = e.agents.draft.GetSpec()
			case c.agent != "support" && e.agents.created != nil:
				sent = e.agents.created.GetSpec()
			default:
				t.Fatalf("the spec was not sent: %v", e.agents.snapshot())
			}
			switch {
			case c.want == nil && sent.Strategy != nil:
				t.Errorf("strategy sent = %v, want none", sent.GetStrategy())
			case c.want != nil && (sent.Strategy == nil || sent.GetStrategy() != *c.want):
				t.Errorf("strategy sent = %v, want %v", sent.Strategy, *c.want)
			}
		})
	}

	for name, extra := range map[string]string{
		"an unknown value": "  strategy: planner\n",
		"an empty string":  "  strategy: \"\"\n",
		"the enum name":    "  strategy: AGENT_STRATEGY_REACT\n",
	} {
		t.Run("refused: "+name, func(t *testing.T) {
			e := newCLIEnv(t)
			_, _, err := e.run("apply", "-f", writeFile(t, "agent.yaml", manifest("billing", extra)), "--account", "a1")
			if err == nil || !strings.Contains(err.Error(), "spec.strategy") || !strings.Contains(err.Error(), "goal_task") || !strings.Contains(err.Error(), "react") {
				t.Fatalf("err = %v, want a refusal of spec.strategy that names goal_task and react", err)
			}
			if got := e.agents.snapshot(); len(got) != 0 {
				t.Fatalf("a refused file reached the API: %v", got)
			}
		})
	}
}

func TestApplyRefusesAnUnknownApiVersion(t *testing.T) {
	const good = "apiVersion: robotelos.io/v1\nkind: Agent\nmetadata:\n  name: billing\nspec:\n  model: 00000000-0000-0000-0000-0000000000f1\n"
	bodies := map[string]string{
		"Agent":        "kind: Agent\nmetadata:\n  name: billing\nspec:\n  model: 00000000-0000-0000-0000-0000000000f1\n",
		"AgentRelease": "kind: AgentRelease\nmetadata:\n  agent: support\n",
		"AgentRollout": "kind: AgentRollout\nmetadata:\n  agent: support\n  environment: dev\nspec:\n  version: 1\n",
		"Evaluation":   "kind: Evaluation\nspec:\n  agent: support\n  version: 1\n  environment: dev\n  name: smoke\n  passed: true\n",
		"Environment":  "kind: Environment\nmetadata:\n  name: stg\nspec:\n  enabled: true\n",
		"McpServer":    "kind: McpServer\nmetadata:\n  name: weather\nspec:\n  bindings:\n    - {environment: dev, url: \"https://x.test/mcp\"}\n",
		"Prompt":       "kind: Prompt\nmetadata:\n  name: greeter\nspec:\n  content: Hi\n",
		"Model":        "kind: Model\nmetadata:\n  name: gpt\nspec:\n  type: chat\n",
		"Skill":        "kind: Skill\nmetadata:\n  name: refunds\nspec:\n  instructions: Help\n",
	}
	if len(bodies) != len(applyKinds()) {
		t.Fatalf("the test covers %d kinds, apply knows %v", len(bodies), applyKinds())
	}
	files := map[string]string{
		"a later document is unknown": good + "---\napiVersion: robotelos.io/v2\n" + bodies["Environment"],
		"a later document has none":   good + "---\n" + bodies["Environment"],
	}
	for _, kind := range applyKinds() {
		files[kind+" with an unknown one"] = "apiVersion: robotelos.io/v2\n" + bodies[kind]
		files[kind+" without one"] = bodies[kind]
	}
	for name, content := range files {
		t.Run(name, func(t *testing.T) {
			e := newCLIEnv(t)
			_, _, err := e.run("apply", "-f", writeFile(t, "r.yaml", content), "--account", "a1")
			if err == nil || !strings.Contains(err.Error(), "apiVersion") || !strings.Contains(err.Error(), "robotelos.io/v1") {
				t.Errorf("err = %v, want a refusal that names apiVersion robotelos.io/v1", err)
			}
			if got := append(e.agents.snapshot(), e.api.lastCalls()...); len(got) != 0 {
				t.Errorf("a refused file reached the API: %v", got)
			}
		})
	}
}

func createCalls(calls []string) (n int) {
	for _, c := range calls {
		if strings.HasPrefix(c, "CreateAgent:") {
			n++
		}
	}
	return n
}

func TestApplyAgentCreatesOnlyWhenTheAgentIsAbsent(t *testing.T) {
	const manifest = "apiVersion: robotelos.io/v1\nkind: Agent\nmetadata:\n  name: support\n  description: first line\n  category: ops\nspec:\n  model: 00000000-0000-0000-0000-0000000000f1\n"
	for name, c := range map[string]struct {
		listErr     error
		listNone    bool
		wantCreates int
		wantErr     string
		wantOut     string
	}{
		"an unrelated error that says was not found": {listErr: status.Error(codes.Internal, "the model was not found upstream"), wantErr: "the model was not found upstream"},
		"an unrelated error without the phrase":      {listErr: status.Error(codes.Unavailable, "backend down"), wantErr: "backend down"},
		"no agent of that name":                      {listNone: true, wantCreates: 1, wantOut: "agent/support created"},
		"the agent exists":                           {},
	} {
		t.Run(name, func(t *testing.T) {
			e := newCLIEnv(t)
			e.agents.listErr, e.agents.listNone = c.listErr, c.listNone
			stdout, stderr, err := e.run("apply", "-f", writeFile(t, "agent.yaml", manifest), "--account", "a1")
			switch {
			case c.wantErr == "" && err != nil:
				t.Fatalf("%v (%s)", err, stderr)
			case c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)):
				t.Fatalf("err = %v, want it to contain %q", err, c.wantErr)
			}
			if c.wantOut != "" && !strings.Contains(stdout, c.wantOut) {
				t.Errorf("output = %q, want it to contain %q", stdout, c.wantOut)
			}
			if got := createCalls(e.agents.snapshot()); got != c.wantCreates {
				t.Errorf("CreateAgent calls = %d, want %d: %v", got, c.wantCreates, e.agents.snapshot())
			}
		})
	}
}

// emptyAgentsClient lists no agent.
type emptyAgentsClient struct{ controlplanev1.AgentsClient }

func (emptyAgentsClient) ListAgents(context.Context, *controlplanev1.ListAgentsRequest, ...grpc.CallOption) (*controlplanev1.ListAgentsResponse, error) {
	return &controlplanev1.ListAgentsResponse{}, nil
}

func TestAgentOfReportsAnAbsentAgentWithTheSentinel(t *testing.T) {
	_, err := agentOf(context.Background(), platformClients{Agents: emptyAgentsClient{}}, "a1", "billing")
	if err == nil {
		t.Fatal("agentOf found an agent in an empty list")
	}
	if want := `agent "billing" was not found in this account`; err.Error() != want {
		t.Errorf("error text = %q, want %q", err.Error(), want)
	}
	if !errors.Is(err, errAgentNotFound) {
		t.Errorf("errors.Is(%v, errAgentNotFound) = false", err)
	}
}

// The name of an agent is its address in A2A and never changes: the command has no way to send another.
func TestAgentUpdateHasNoNameOption(t *testing.T) {
	e := newCLIEnv(t)
	if _, _, err := e.run("agent", "update", "a1", agentID, "--name", "support-two"); err == nil {
		t.Fatal("agent update accepted --name")
	}
	if e.agents.update != nil {
		t.Fatalf("an update was sent: %+v", e.agents.update)
	}
}

// The scope of an agent is set when it is created and never changes: a file that states another one is refused
// before anything is written.
func TestApplyAgentRefusesAnotherScopeAndWritesNothing(t *testing.T) {
	const head = "apiVersion: robotelos.io/v1\nkind: Agent\nmetadata:\n  name: support\n  category: ops\n"
	const spec = "spec:\n  model: 00000000-0000-0000-0000-0000000000f1\n"
	manifest := func(description, scope string) string {
		if scope != "" {
			scope = "  scope: " + scope + "\n"
		}
		return head + "  description: " + description + "\n" + scope + spec
	}
	for name, c := range map[string]struct {
		stored, file, description string
		wantErr                   []string
		wantNoErrText             string
	}{
		"team stored, personal in the file": {
			stored: "team", file: "personal", description: "first line",
			wantErr: []string{`agent "support"`, "is team", "says personal", "the scope of an agent cannot change", "robotelos agent duplicate <account-id> support --personal"},
		},
		"personal stored, team in the file": {
			stored: "personal", file: "team", description: "first line",
			wantErr:       []string{`agent "support"`, "is personal", "says team", "the scope of an agent cannot change", "robotelos agent duplicate <account-id> support"},
			wantNoErrText: "--personal",
		},
		"a new description with another scope": {
			stored: "team", file: "personal", description: "second line",
			wantErr: []string{"the scope of an agent cannot change"},
		},
		"the same team scope":                   {stored: "team", file: "team", description: "first line"},
		"the same personal scope":               {stored: "personal", file: "personal", description: "first line"},
		"no scope for a team agent":             {stored: "team", description: "first line"},
		"no scope for a personal agent":         {stored: "personal", description: "first line"},
		"the same scope with a new description": {stored: "personal", file: "personal", description: "second line"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newCLIEnv(t)
			e.agents.storedScope = c.stored
			_, _, err := e.run("apply", "-f", writeFile(t, "agent.yaml", manifest(c.description, c.file)), "--account", "a1")
			calls := strings.Join(e.agents.snapshot(), ",")
			if len(c.wantErr) == 0 {
				if err != nil {
					t.Fatal(err)
				}
				if e.agents.draft == nil {
					t.Fatalf("the draft was not sent: %s", calls)
				}
				if changed := c.description != "first line"; changed != (e.agents.update != nil) {
					t.Errorf("record update sent = %v, want %v: %s", e.agents.update != nil, changed, calls)
				}
				return
			}
			if err == nil {
				t.Fatalf("the file was applied: %s", calls)
			}
			for _, want := range c.wantErr {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error = %q, want it to contain %q", err, want)
				}
			}
			if c.wantNoErrText != "" && strings.Contains(err.Error(), c.wantNoErrText) {
				t.Errorf("error = %q, want it without %q", err, c.wantNoErrText)
			}
			if e.agents.draft != nil || e.agents.update != nil {
				t.Errorf("a refused file wrote something: %s", calls)
			}
		})
	}
}

func TestApplyAgentCreatesWithTheScopeOfTheFileAndRefusesAnyOtherValue(t *testing.T) {
	manifest := func(scope string) string {
		return "apiVersion: robotelos.io/v1\nkind: Agent\nmetadata:\n  name: support\n  scope: " + scope + "\nspec:\n  model: 00000000-0000-0000-0000-0000000000f1\n"
	}
	e := newCLIEnv(t)
	e.agents.listNone = true
	if _, stderr, err := e.run("apply", "-f", writeFile(t, "new.yaml", manifest("personal")), "--account", "a1"); err != nil {
		t.Fatalf("%v (%s)", err, stderr)
	}
	if got := e.agents.created.GetScope(); got != "personal" {
		t.Errorf("CreateAgent scope = %q, want personal", got)
	}
	for _, bad := range []string{"everyone", "Personal"} {
		for _, absent := range []bool{true, false} {
			e.agents.reset()
			e.agents.listNone = absent
			_, _, err := e.run("apply", "-f", writeFile(t, "bad.yaml", manifest(bad)), "--account", "a1")
			if err == nil || !strings.Contains(err.Error(), "metadata.scope must be team or personal") {
				t.Errorf("scope %q = %v, want a refusal naming the two values", bad, err)
			}
			if got := e.agents.snapshot(); len(got) != 0 {
				t.Errorf("scope %q reached the API: %v", bad, got)
			}
		}
	}
}
