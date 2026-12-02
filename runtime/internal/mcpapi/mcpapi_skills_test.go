// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiidentity"
)

// fakeSkills records which RPC the tool reached and with what.
type fakeSkills struct {
	controlplanev1.UnimplementedSkillsServer
	mu       sync.Mutex
	calls    []string
	spec     *controlplanev1.SkillSpec
	expected *int32
	force    bool
	user     string
	version  int32 // the version the stored skill has; 4 when zero
}

func (f *fakeSkills) called(ctx context.Context, call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	principal, _ := apiidentity.FromContext(ctx)
	f.user = principal.UserID
	f.calls = append(f.calls, call)
}

func (f *fakeSkills) storedVersion() int32 {
	if f.version == 0 {
		return 4
	}
	return f.version
}

func (f *fakeSkills) storedSkill(id string) *controlplanev1.Skill {
	features, _ := structpb.NewStruct(map[string]any{"labels": map[string]any{"team": "a"}})
	return &controlplanev1.Skill{
		Id: id, Name: "refund-policy", Description: "explains refunds", Scope: "team", Version: f.storedVersion(), VersionCount: f.storedVersion(),
		Instructions: "Explain refunds", Modality: "both", Channels: []string{"web", "phone"}, Examples: []string{"a", "b"}, Features: features, ToolIds: []string{"t1", "t2"},
	}
}

func (f *fakeSkills) ListSkills(ctx context.Context, r *controlplanev1.ListSkillsRequest) (*controlplanev1.ListSkillsResponse, error) {
	f.called(ctx, fmt.Sprintf("ListSkills:%s/%s/%s/%d/%s/%s", r.GetAccountId(), r.GetQuery(), r.GetScope(), r.GetPageSize(), r.GetPageToken(), r.GetOrderBy()))
	return &controlplanev1.ListSkillsResponse{Skills: []*controlplanev1.Skill{f.storedSkill("s1")}, TotalSize: 1}, nil
}

func (f *fakeSkills) GetSkill(ctx context.Context, r *controlplanev1.GetSkillRequest) (*controlplanev1.Skill, error) {
	f.called(ctx, fmt.Sprintf("GetSkill:%s/%s/%d", r.GetAccountId(), r.GetSkillId(), r.GetVersion()))
	return f.storedSkill(r.GetSkillId()), nil
}

func (f *fakeSkills) ListSkillVersions(ctx context.Context, r *controlplanev1.ListSkillVersionsRequest) (*controlplanev1.ListSkillVersionsResponse, error) {
	f.called(ctx, "ListSkillVersions:"+r.GetAccountId()+"/"+r.GetSkillId())
	return &controlplanev1.ListSkillVersionsResponse{Versions: []*controlplanev1.SkillVersion{{Id: "v4", Version: 4, IsCurrent: true}}}, nil
}

func (f *fakeSkills) CreateSkill(ctx context.Context, r *controlplanev1.CreateSkillRequest) (*controlplanev1.Skill, error) {
	f.called(ctx, "CreateSkill:"+r.GetAccountId())
	f.mu.Lock()
	f.spec = r.GetSpec()
	f.mu.Unlock()
	return f.storedSkill("new"), nil
}

func (f *fakeSkills) UpdateSkill(ctx context.Context, r *controlplanev1.UpdateSkillRequest) (*controlplanev1.Skill, error) {
	f.called(ctx, "UpdateSkill:"+r.GetAccountId()+"/"+r.GetSkillId())
	f.mu.Lock()
	f.spec, f.expected, f.force = r.GetSpec(), r.ExpectedVersion, r.GetForce()
	f.mu.Unlock()
	return f.storedSkill(r.GetSkillId()), nil
}

func (f *fakeSkills) DuplicateSkill(ctx context.Context, r *controlplanev1.DuplicateSkillRequest) (*controlplanev1.Skill, error) {
	f.called(ctx, "DuplicateSkill:"+r.GetAccountId()+"/"+r.GetSkillId())
	return f.storedSkill("copy"), nil
}

func (f *fakeSkills) DeleteSkill(ctx context.Context, r *controlplanev1.DeleteSkillRequest) (*emptypb.Empty, error) {
	f.called(ctx, "DeleteSkill:"+r.GetAccountId()+"/"+r.GetSkillId())
	f.mu.Lock()
	f.expected, f.force = r.ExpectedVersion, r.GetForce()
	f.mu.Unlock()
	return &emptypb.Empty{}, nil
}

func callSkillTool(t *testing.T, h *harness, rpc string, arguments map[string]any) (*mcp.CallToolResult, []string, *controlplanev1.SkillSpec) {
	t.Helper()
	h.skills.mu.Lock()
	h.skills.calls, h.skills.spec = nil, nil
	h.skills.mu.Unlock()
	result, err := h.connect(t, h.token(nil)).CallTool(context.Background(), &mcp.CallToolParams{Name: AuthoringToolForMethod["Skills/"+rpc], Arguments: arguments})
	if err != nil {
		t.Fatalf("%s: %v", rpc, err)
	}
	h.skills.mu.Lock()
	defer h.skills.mu.Unlock()
	return result, append([]string(nil), h.skills.calls...), h.skills.spec
}

func TestEverySkillToolCallsItsOwnRPCAsTheCaller(t *testing.T) {
	h := newHarness(t)
	for rpc, c := range map[string]struct {
		arguments map[string]any
		want      string
	}{
		"ListSkills":        {map[string]any{"account_id": "a1", "query": "ref", "scope": "team", "page_size": 5, "page_token": "tok", "order_by": "name desc"}, "ListSkills:a1/ref/team/5/tok/name desc"},
		"GetSkill":          {map[string]any{"account_id": "a1", "skill_id": "s1", "version": 3}, "GetSkill:a1/s1/3"},
		"ListSkillVersions": {map[string]any{"account_id": "a1", "skill_id": "s1"}, "ListSkillVersions:a1/s1"},
		"CreateSkill":       {map[string]any{"account_id": "a1", "name": "refund-policy", "instructions": "Explain"}, "CreateSkill:a1"},
		"UpdateSkill":       {map[string]any{"account_id": "a1", "skill_id": "s1", "instructions": "Explain more"}, "GetSkill:a1/s1/0,UpdateSkill:a1/s1"},
		"DuplicateSkill":    {map[string]any{"account_id": "a1", "skill_id": "s1"}, "DuplicateSkill:a1/s1"},
		"DeleteSkill":       {map[string]any{"account_id": "a1", "skill_id": "s1"}, "GetSkill:a1/s1/0,DeleteSkill:a1/s1"},
	} {
		result, calls, _ := callSkillTool(t, h, rpc, c.arguments)
		if result.IsError {
			t.Errorf("%s: the tool reported an error: %+v", rpc, result.Content)
		}
		if strings.Join(calls, ",") != c.want || h.skills.user != "user-1" {
			t.Errorf("%s reached %v as %q, want [%s] as user-1", rpc, calls, h.skills.user, c.want)
		}
	}
}

func TestCreateSkillToolSendsTheWholeSpec(t *testing.T) {
	h := newHarness(t)
	result, _, spec := callSkillTool(t, h, "CreateSkill", map[string]any{
		"account_id": "a1", "name": "refund-policy", "description": "d", "scope": "personal", "instructions": "Explain refunds",
		"modality": "voice", "channels": []any{"phone"}, "examples": []any{"x", "y"}, "features": map[string]any{"contextDependent": true},
	})
	if result.IsError {
		t.Fatalf("create_skill: %+v", result.Content)
	}
	if spec == nil || spec.GetName() != "refund-policy" || spec.GetScope() != "personal" || spec.GetInstructions() != "Explain refunds" || spec.GetModality() != "voice" ||
		len(spec.GetChannels()) != 1 || len(spec.GetExamples()) != 2 || !isTrue(spec.GetFeatures().AsMap()["contextDependent"]) {
		t.Fatalf("spec sent = %v", spec)
	}
}

// The prototype's update-skill changes what it is told to and keeps the rest; the REST body is a full spec, so the tool
// reads the skill first.
func TestUpdateSkillToolKeepsWhatItIsNotToldToChange(t *testing.T) {
	h := newHarness(t)
	_, _, spec := callSkillTool(t, h, "UpdateSkill", map[string]any{"account_id": "a1", "skill_id": "s1", "instructions": "Explain refunds briefly"})
	if spec == nil || spec.GetInstructions() != "Explain refunds briefly" || spec.GetName() != "refund-policy" || spec.GetDescription() != "explains refunds" ||
		spec.GetModality() != "both" || len(spec.GetChannels()) != 2 || len(spec.GetExamples()) != 2 || spec.GetFeatures().AsMap()["labels"] == nil {
		t.Fatalf("an instructions only update sent %v", spec)
	}
	if h.skills.expected == nil || *h.skills.expected != 4 || h.skills.force {
		t.Fatalf("the update was built on version %v, force %v; want the version just read (4) and no force", h.skills.expected, h.skills.force)
	}
}

func TestUpdateSkillToolTakesAnExpectedVersionAndForce(t *testing.T) {
	h := newHarness(t)
	callSkillTool(t, h, "UpdateSkill", map[string]any{"account_id": "a1", "skill_id": "s1", "name": "refunds", "expected_version": 2})
	if h.skills.expected == nil || *h.skills.expected != 2 || h.skills.force {
		t.Fatalf("expected %v force %v, want the version the caller named", h.skills.expected, h.skills.force)
	}
	callSkillTool(t, h, "UpdateSkill", map[string]any{"account_id": "a1", "skill_id": "s1", "name": "refunds", "force": true})
	if !h.skills.force {
		t.Fatal("force was not passed")
	}
}

func TestDeleteSkillToolIsMarkedDestructive(t *testing.T) {
	h := newHarness(t)
	listed, err := h.connect(t, h.token(nil)).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, tool := range listed.Tools {
		if tool.Name == AuthoringToolForMethod["Skills/DeleteSkill"] {
			found = true
			if tool.Annotations == nil || tool.Annotations.DestructiveHint == nil || !*tool.Annotations.DestructiveHint {
				t.Error("delete_skill is not marked destructive")
			}
		}
	}
	if !found {
		t.Error("delete_skill is not offered")
	}
}

func TestDeleteSkillToolNamesTheVersionItReadOrTheOneGivenOrForces(t *testing.T) {
	h := newHarness(t)
	callSkillTool(t, h, "DeleteSkill", map[string]any{"account_id": "a1", "skill_id": "s1"})
	if h.skills.expected == nil || *h.skills.expected != 4 || h.skills.force {
		t.Fatalf("a delete that names nothing: expected = %v, force = %v; want the version it read", h.skills.expected, h.skills.force)
	}
	callSkillTool(t, h, "DeleteSkill", map[string]any{"account_id": "a1", "skill_id": "s1", "expected_version": 2})
	if h.skills.expected == nil || *h.skills.expected != 2 {
		t.Fatalf("a delete that names version 2: expected = %v", h.skills.expected)
	}
	_, calls, _ := callSkillTool(t, h, "DeleteSkill", map[string]any{"account_id": "a1", "skill_id": "s1", "force": true})
	if !h.skills.force || strings.Join(calls, ",") != "DeleteSkill:a1/s1" {
		t.Fatalf("a forced delete reached %v with force %v: it needs no read", calls, h.skills.force)
	}
}

// A skill has no credential: no tool of the Skills service takes anything that looks like one.
func TestNoSkillToolTakesACredential(t *testing.T) {
	h := newHarness(t)
	listed, err := h.connect(t, h.token(nil)).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	mine := map[string]bool{}
	for rpc, tool := range AuthoringToolForMethod {
		if strings.HasPrefix(rpc, "Skills/") {
			mine[tool] = true
		}
	}
	if len(mine) != 7 {
		t.Fatalf("%d skill tools in the table, want 7", len(mine))
	}
	for _, tool := range listed.Tools {
		if !mine[tool.Name] {
			continue
		}
		raw, _ := json.Marshal(tool.InputSchema)
		// A page token names a position in a list; it is no credential.
		text := strings.ReplaceAll(strings.ToLower(string(raw)), "page_token", "")
		for _, bad := range []string{"credential", "secret", "password", "token", "api_key"} {
			if strings.Contains(text, bad) {
				t.Errorf("%s takes %q: a skill has no credential", tool.Name, bad)
			}
		}
	}
}

// isTrue reads a JSON value that must be the boolean true.
func isTrue(v any) bool {
	b, ok := v.(bool)
	return ok && b
}

func TestTheSkillToolsTakeTheAllowedToolsAndAnUpdateKeepsThemUnlessNamed(t *testing.T) {
	h := newHarness(t)
	_, _, spec := callSkillTool(t, h, "CreateSkill", map[string]any{"account_id": "a1", "name": "refund-policy", "instructions": "Explain", "tool_ids": []any{"t9"}})
	if spec == nil || len(spec.GetToolIds()) != 1 || spec.GetToolIds()[0] != "t9" {
		t.Fatalf("create sent the tools %v", spec.GetToolIds())
	}
	_, _, spec = callSkillTool(t, h, "UpdateSkill", map[string]any{"account_id": "a1", "skill_id": "s1", "instructions": "Explain more"})
	if len(spec.GetToolIds()) != 2 {
		t.Fatalf("an update that does not name the tools sent %v, want the stored ones", spec.GetToolIds())
	}
	_, _, spec = callSkillTool(t, h, "UpdateSkill", map[string]any{"account_id": "a1", "skill_id": "s1", "tool_ids": []any{"t3"}})
	if len(spec.GetToolIds()) != 1 || spec.GetToolIds()[0] != "t3" {
		t.Fatalf("an update that names the tools sent %v", spec.GetToolIds())
	}
	_, _, spec = callSkillTool(t, h, "UpdateSkill", map[string]any{"account_id": "a1", "skill_id": "s1", "tool_ids": []any{}})
	if len(spec.GetToolIds()) != 0 {
		t.Fatalf("an empty list must clear the tools, sent %v", spec.GetToolIds())
	}
}
