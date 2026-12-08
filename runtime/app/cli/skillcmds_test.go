// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// fakeSkills records which RPC a command reached and with what.
type fakeSkills struct {
	controlplanev1.UnimplementedSkillsServer
	mu       sync.Mutex
	calls    []string
	expected *int32
	force    bool
	// hook, when set, answers the four RPCs that apply uses (skillapply_test.go).
	hook controlplanev1.SkillsServer
}

func (f *fakeSkills) record(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

func (f *fakeSkills) snapshot() ([]string, *int32, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...), f.expected, f.force
}

func (f *fakeSkills) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls, f.expected, f.force = nil, nil, false
}

func storedSkill(id string) *controlplanev1.Skill {
	features, _ := structpb.NewStruct(map[string]any{"labels": map[string]any{"team": "a"}})
	return &controlplanev1.Skill{
		Id: id, Name: "refund-policy", Description: "explains refunds", Scope: "team", Version: 4, VersionCount: 4,
		Instructions: "Explain refunds", Modality: "both", Channels: []string{"web", "phone"}, Examples: []string{"a", "b"}, Features: features, ToolIds: []string{"t1", "t2"},
	}
}

func (f *fakeSkills) ListSkills(ctx context.Context, r *controlplanev1.ListSkillsRequest) (*controlplanev1.ListSkillsResponse, error) {
	if f.hook != nil {
		return f.hook.ListSkills(ctx, r)
	}
	f.record(fmt.Sprintf("ListSkills:%s/%s/%s/%d/%s/%s", r.GetAccountId(), r.GetQuery(), r.GetScope(), r.GetPageSize(), r.GetPageToken(), r.GetOrderBy()))
	return &controlplanev1.ListSkillsResponse{Skills: []*controlplanev1.Skill{storedSkill("s1")}, TotalSize: 1}, nil
}

func (f *fakeSkills) GetSkill(ctx context.Context, r *controlplanev1.GetSkillRequest) (*controlplanev1.Skill, error) {
	if f.hook != nil {
		return f.hook.GetSkill(ctx, r)
	}
	f.record(fmt.Sprintf("GetSkill:%s/%s/%d", r.GetAccountId(), r.GetSkillId(), r.GetVersion()))
	return storedSkill(r.GetSkillId()), nil
}

func (f *fakeSkills) ListSkillVersions(_ context.Context, r *controlplanev1.ListSkillVersionsRequest) (*controlplanev1.ListSkillVersionsResponse, error) {
	f.record("ListSkillVersions:" + r.GetAccountId() + "/" + r.GetSkillId())
	return &controlplanev1.ListSkillVersionsResponse{Versions: []*controlplanev1.SkillVersion{{Id: "v4", Version: 4, IsCurrent: true, Modality: "both"}, {Id: "v3", Version: 3, Modality: "text"}}}, nil
}

func (f *fakeSkills) CreateSkill(ctx context.Context, r *controlplanev1.CreateSkillRequest) (*controlplanev1.Skill, error) {
	if f.hook != nil {
		return f.hook.CreateSkill(ctx, r)
	}
	f.record("CreateSkill:" + r.GetAccountId())
	return storedSkill("new"), nil
}

func (f *fakeSkills) UpdateSkill(ctx context.Context, r *controlplanev1.UpdateSkillRequest) (*controlplanev1.Skill, error) {
	if f.hook != nil {
		return f.hook.UpdateSkill(ctx, r)
	}
	f.record("UpdateSkill:" + r.GetAccountId() + "/" + r.GetSkillId())
	f.mu.Lock()
	f.expected, f.force = r.ExpectedVersion, r.GetForce()
	f.mu.Unlock()
	return storedSkill(r.GetSkillId()), nil
}

func (f *fakeSkills) DuplicateSkill(_ context.Context, r *controlplanev1.DuplicateSkillRequest) (*controlplanev1.Skill, error) {
	f.record("DuplicateSkill:" + r.GetAccountId() + "/" + r.GetSkillId())
	return storedSkill("copy"), nil
}

func (f *fakeSkills) DeleteSkill(_ context.Context, r *controlplanev1.DeleteSkillRequest) (*emptypb.Empty, error) {
	f.record("DeleteSkill:" + r.GetAccountId() + "/" + r.GetSkillId())
	f.mu.Lock()
	f.expected, f.force = r.ExpectedVersion, r.GetForce()
	f.mu.Unlock()
	return &emptypb.Empty{}, nil
}

// The parity of every authoring RPC is checked once for all of them in TestEveryAuthoringRPCHasExactlyOneCLICommand
// (modelcmds_test.go); this one pins the skill commands by name.
func TestTheSkillCommandsAreTheOnesTheRegistryNames(t *testing.T) {
	want := map[string]string{
		"Skills/ListSkills": "skill list", "Skills/GetSkill": "skill show", "Skills/ListSkillVersions": "skill versions",
		"Skills/CreateSkill": "apply Skill", "Skills/UpdateSkill": "apply Skill", "Skills/DuplicateSkill": "skill duplicate",
		"Skills/DeleteSkill": "skill delete",
	}
	for rpc, path := range want {
		if got := platformCommandForMethod[rpc]; got != path {
			t.Errorf("platformCommandForMethod[%s] = %q, want %q", rpc, got, path)
		}
	}
}

func TestEverySkillCommandCallsItsOwnRPC(t *testing.T) {
	e := newCLIEnv(t)
	for rpc, c := range map[string]struct {
		args []string
		want string
	}{
		"ListSkills":        {[]string{"skill", "list", "a1", "--query", "ref", "--scope", "team", "--page-size", "5", "--page-token", "tok", "--order-by", "name desc"}, "ListSkills:a1/ref/team/5/tok/name desc"},
		"GetSkill":          {[]string{"skill", "show", "a1", "s1", "--version", "3"}, "GetSkill:a1/s1/3"},
		"ListSkillVersions": {[]string{"skill", "versions", "a1", "s1"}, "ListSkillVersions:a1/s1"},
		"DuplicateSkill":    {[]string{"skill", "duplicate", "a1", "s1"}, "DuplicateSkill:a1/s1"},
		"DeleteSkill":       {[]string{"skill", "delete", "a1", "s1", "--yes"}, "GetSkill:a1/s1/0,DeleteSkill:a1/s1"},
	} {
		e.skills.reset()
		if _, stderr, err := e.run(c.args...); err != nil {
			t.Fatalf("%s: %v (%s)", strings.Join(c.args, " "), err, stderr)
		}
		if calls, _, _ := e.skills.snapshot(); strings.Join(calls, ",") != c.want {
			t.Errorf("%s (%s) reached %v, want [%s]", strings.Join(c.args, " "), rpc, calls, c.want)
		}
	}
}

func TestSkillUsageErrorsReachNoRPC(t *testing.T) {
	e := newCLIEnv(t)
	e.skills.reset()
	for _, args := range [][]string{
		{"skill", "delete", "a1", "s1"},
		{"skill", "delete", "a1", "s1", "--yes", "--expected-version", "-1"},
		{"skill", "list"},
		{"skill", "show", "a1"},
		{"skill", "show", "a1", "s1", "--version", "abc"},
		{"skill", "versions", "a1"},
		{"skill", "duplicate", "a1"},
		{"skill", "bogus", "a1"},
	} {
		if _, _, err := e.run(args...); err == nil {
			t.Errorf("%v: accepted invalid arguments", args)
		}
	}
	if calls, _, _ := e.skills.snapshot(); len(calls) != 0 {
		t.Fatalf("invalid commands reached the API: %v", calls)
	}
}

func TestSkillOutputIsATableOrTheRESTJSONShape(t *testing.T) {
	e := newCLIEnv(t)
	list, _, err := e.run("skill", "list", "a1")
	if err != nil || !strings.Contains(list, "refund-policy") || !strings.Contains(list, "both") {
		t.Fatalf("list = %q, err = %v", list, err)
	}
	raw, _, err := e.run("skill", "show", "a1", "s1", "-o", "json")
	var body map[string]any
	if err != nil || json.Unmarshal([]byte(raw), &body) != nil || body["versionCount"] == nil || body["instructions"] != "Explain refunds" {
		t.Fatalf("json = %s, err = %v; want the camelCase shape of the REST gateway", raw, err)
	}
	text, _, err := e.run("skill", "show", "a1", "s1")
	if err != nil || !strings.Contains(text, "Explain refunds") || !strings.Contains(text, "version: 4") {
		t.Fatalf("show = %q, err = %v", text, err)
	}
	versions, _, err := e.run("skill", "versions", "a1", "s1")
	if err != nil || !strings.Contains(versions, "v4") || !strings.Contains(versions, "current") {
		t.Fatalf("versions = %q, err = %v", versions, err)
	}
}

func TestASkillDeleteNamesTheVersionItReadTheOneGivenOrForces(t *testing.T) {
	e := newCLIEnv(t)
	for name, c := range map[string]struct {
		extra  []string
		expect int32
		force  bool
		reads  bool
	}{
		"nothing named": {nil, 4, false, true},
		"a version":     {[]string{"--expected-version", "7"}, 7, false, false},
		"force":         {[]string{"--force"}, 0, true, false},
	} {
		e.skills.reset()
		if _, stderr, err := e.run(append([]string{"skill", "delete", "a1", "s1", "--yes"}, c.extra...)...); err != nil {
			t.Fatalf("delete %s: %v (%s)", name, err, stderr)
		}
		calls, expected, force := e.skills.snapshot()
		if reads := len(calls) == 2; reads != c.reads {
			t.Errorf("delete with %s: calls %v", name, calls)
		}
		if force != c.force || (!c.force && (expected == nil || *expected != c.expect)) {
			t.Errorf("delete with %s locked on %v, force %v", name, expected, force)
		}
	}
}

// isTrue reads a JSON value that must be the boolean true.
func isTrue(v any) bool {
	b, ok := v.(bool)
	return ok && b
}

func TestSkillShowPrintsTheAllowedTools(t *testing.T) {
	e := newCLIEnv(t)
	text, _, err := e.run("skill", "show", "a1", "s1")
	if err != nil || !strings.Contains(text, "tools: t1,t2") {
		t.Fatalf("show = %q, %v; want the allowed tools", text, err)
	}
}

func TestSkillGroupStillRefusesAnUnknownFlag(t *testing.T) {
	e := newCLIEnv(t)
	e.skills.reset()
	_, _, err := e.run("skill", "--bogus")
	if err == nil || !strings.Contains(err.Error(), "bogus") {
		t.Fatalf("skill --bogus: err = %v, want an unknown flag error naming it", err)
	}
}

func TestSkillCreateAndUpdateAreGone(t *testing.T) {
	e := newCLIEnv(t)
	e.skills.reset()
	for _, args := range [][]string{
		{"skill", "create", "a1", "--name", "x", "--instructions", "i"},
		{"skill", "update", "a1", "s1", "--instructions", "i"},
	} {
		_, _, err := e.run(args...)
		if err == nil {
			t.Fatalf("%v: accepted", args)
		}
		if !strings.Contains(err.Error(), "unknown command") || !strings.Contains(err.Error(), "apply -f") || !strings.Contains(err.Error(), "Skill file") {
			t.Errorf("%v: err = %q, want an unknown command that points to apply -f with a Skill file", args, err)
		}
	}
	if calls, _, _ := e.skills.snapshot(); len(calls) != 0 {
		t.Fatalf("a removed command reached the API: %v", calls)
	}
}
