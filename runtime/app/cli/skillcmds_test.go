// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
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
	spec     *controlplanev1.SkillSpec
	expected *int32
	force    bool
}

func (f *fakeSkills) record(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

func (f *fakeSkills) snapshot() ([]string, *controlplanev1.SkillSpec, *int32, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...), f.spec, f.expected, f.force
}

func (f *fakeSkills) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls, f.spec, f.expected, f.force = nil, nil, nil, false
}

func storedSkill(id string) *controlplanev1.Skill {
	features, _ := structpb.NewStruct(map[string]any{"labels": map[string]any{"team": "a"}})
	return &controlplanev1.Skill{
		Id: id, Name: "refund-policy", Description: "explains refunds", Scope: "team", Version: 4, VersionCount: 4,
		Instructions: "Explain refunds", Modality: "both", Channels: []string{"web", "phone"}, Examples: []string{"a", "b"}, Features: features, ToolIds: []string{"t1", "t2"},
	}
}

func (f *fakeSkills) ListSkills(_ context.Context, r *controlplanev1.ListSkillsRequest) (*controlplanev1.ListSkillsResponse, error) {
	f.record(fmt.Sprintf("ListSkills:%s/%s/%s/%d/%s/%s", r.GetAccountId(), r.GetQuery(), r.GetScope(), r.GetPageSize(), r.GetPageToken(), r.GetOrderBy()))
	return &controlplanev1.ListSkillsResponse{Skills: []*controlplanev1.Skill{storedSkill("s1")}, TotalSize: 1}, nil
}

func (f *fakeSkills) GetSkill(_ context.Context, r *controlplanev1.GetSkillRequest) (*controlplanev1.Skill, error) {
	f.record(fmt.Sprintf("GetSkill:%s/%s/%d", r.GetAccountId(), r.GetSkillId(), r.GetVersion()))
	return storedSkill(r.GetSkillId()), nil
}

func (f *fakeSkills) ListSkillVersions(_ context.Context, r *controlplanev1.ListSkillVersionsRequest) (*controlplanev1.ListSkillVersionsResponse, error) {
	f.record("ListSkillVersions:" + r.GetAccountId() + "/" + r.GetSkillId())
	return &controlplanev1.ListSkillVersionsResponse{Versions: []*controlplanev1.SkillVersion{{Id: "v4", Version: 4, IsCurrent: true, Modality: "both"}, {Id: "v3", Version: 3, Modality: "text"}}}, nil
}

func (f *fakeSkills) CreateSkill(_ context.Context, r *controlplanev1.CreateSkillRequest) (*controlplanev1.Skill, error) {
	f.record("CreateSkill:" + r.GetAccountId())
	f.mu.Lock()
	f.spec = r.GetSpec()
	f.mu.Unlock()
	return storedSkill("new"), nil
}

func (f *fakeSkills) UpdateSkill(_ context.Context, r *controlplanev1.UpdateSkillRequest) (*controlplanev1.Skill, error) {
	f.record("UpdateSkill:" + r.GetAccountId() + "/" + r.GetSkillId())
	f.mu.Lock()
	f.spec, f.expected, f.force = r.GetSpec(), r.ExpectedVersion, r.GetForce()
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
		"Skills/CreateSkill": "skill create", "Skills/UpdateSkill": "skill update", "Skills/DuplicateSkill": "skill duplicate",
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
		"CreateSkill":       {[]string{"skill", "create", "a1", "--name", "refund-policy", "--instructions", "Explain"}, "CreateSkill:a1"},
		"UpdateSkill":       {[]string{"skill", "update", "a1", "s1", "--instructions", "Explain more"}, "GetSkill:a1/s1/0,UpdateSkill:a1/s1"},
		"DuplicateSkill":    {[]string{"skill", "duplicate", "a1", "s1"}, "DuplicateSkill:a1/s1"},
		"DeleteSkill":       {[]string{"skill", "delete", "a1", "s1", "--yes"}, "GetSkill:a1/s1/0,DeleteSkill:a1/s1"},
	} {
		e.skills.reset()
		if _, stderr, err := e.run(c.args...); err != nil {
			t.Fatalf("%s: %v (%s)", strings.Join(c.args, " "), err, stderr)
		}
		if calls, _, _, _ := e.skills.snapshot(); strings.Join(calls, ",") != c.want {
			t.Errorf("%s (%s) reached %v, want [%s]", strings.Join(c.args, " "), rpc, calls, c.want)
		}
	}
}

func TestSkillCreateSendsEveryFlagAndReadsTheLongPartsFromFiles(t *testing.T) {
	e := newCLIEnv(t)
	instructions := writeFile(t, "instructions.txt", "Explain refunds\nSecond line\n")
	examples := writeFile(t, "examples.json", `["refund my order","where is my money"]`)
	if _, stderr, err := e.run("skill", "create", "a1", "--name", "refund-policy", "--instructions-file", instructions, "--description", "explains", "--scope", "personal",
		"--modality", "voice", "--channel", "phone", "--channel", "web", "--examples-file", examples, "--features", `{"contextDependent":true}`); err != nil {
		t.Fatalf("create: %v (%s)", err, stderr)
	}
	_, spec, _, _ := e.skills.snapshot()
	if spec == nil || spec.GetName() != "refund-policy" || spec.GetInstructions() != "Explain refunds\nSecond line\n" || spec.GetDescription() != "explains" || spec.GetScope() != "personal" ||
		spec.GetModality() != "voice" || strings.Join(spec.GetChannels(), ",") != "phone,web" || len(spec.GetExamples()) != 2 || !isTrue(spec.GetFeatures().AsMap()["contextDependent"]) {
		t.Fatalf("spec = %v", spec)
	}
}

func TestSkillUpdateKeepsWhatItIsNotToldToChangeAndBuildsOnTheVersionItRead(t *testing.T) {
	e := newCLIEnv(t)
	if _, stderr, err := e.run("skill", "update", "a1", "s1", "--instructions", "Explain briefly"); err != nil {
		t.Fatalf("update: %v (%s)", err, stderr)
	}
	_, spec, expected, force := e.skills.snapshot()
	if spec.GetInstructions() != "Explain briefly" || spec.GetName() != "refund-policy" || spec.GetDescription() != "explains refunds" || spec.GetModality() != "both" ||
		len(spec.GetChannels()) != 2 || len(spec.GetExamples()) != 2 || spec.GetFeatures().AsMap()["labels"] == nil {
		t.Fatalf("an instructions only update sent %v", spec)
	}
	if expected == nil || *expected != 4 || force {
		t.Fatalf("expected version %v force %v, want 4 and no force", expected, force)
	}
	e.skills.reset()
	if _, _, err := e.run("skill", "update", "a1", "s1", "--name", "x", "--expected-version", "2", "--force"); err != nil {
		t.Fatal(err)
	}
	if _, _, expected, force := e.skills.snapshot(); expected == nil || *expected != 2 || !force {
		t.Fatalf("expected %v force %v, want 2 and force", expected, force)
	}
}

func TestSkillUpdateCanClear(t *testing.T) {
	e := newCLIEnv(t)
	if _, _, err := e.run("skill", "update", "a1", "s1", "--clear-examples", "--clear-features"); err != nil {
		t.Fatal(err)
	}
	_, spec, _, _ := e.skills.snapshot()
	if len(spec.GetExamples()) != 0 || len(spec.GetFeatures().AsMap()) != 0 {
		t.Fatalf("cleared spec = %v", spec)
	}
}

func TestSkillUsageErrorsReachNoRPC(t *testing.T) {
	e := newCLIEnv(t)
	e.skills.reset()
	badJSON := writeFile(t, "bad.json", "{not json")
	missing := filepath.Join(t.TempDir(), "none")
	for _, args := range [][]string{
		{"skill", "delete", "a1", "s1"},
		{"skill", "delete", "a1", "s1", "--yes", "--expected-version", "-1"},
		{"skill", "list"},
		{"skill", "show", "a1"},
		{"skill", "create", "a1"},
		{"skill", "create", "a1", "--name", "x"},
		{"skill", "create", "a1", "--instructions", "i"},
		{"skill", "create", "a1", "--name", "x", "--instructions", "i", "--instructions-file", "f"},
		{"skill", "create", "a1", "--name", "x", "--instructions", "i", "--features", "{not json"},
		{"skill", "create", "a1", "--name", "x", "--instructions", "i", "--examples-file", badJSON},
		{"skill", "create", "a1", "--name", "x", "--instructions-file", missing},
		{"skill", "update", "a1"},
		{"skill", "update", "a1", "s1", "--expected-version", "-1"},
		{"skill", "update", "a1", "s1", "--clear-examples", "--examples-file", "f"},
		{"skill", "show", "a1", "s1", "--version", "abc"},
		{"skill", "versions", "a1"},
		{"skill", "duplicate", "a1"},
		{"skill", "bogus", "a1"},
	} {
		if _, _, err := e.run(args...); err == nil {
			t.Errorf("%v: accepted invalid arguments", args)
		}
	}
	if calls, _, _, _ := e.skills.snapshot(); len(calls) != 0 {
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
		calls, _, expected, force := e.skills.snapshot()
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

func TestSkillCommandsTakeTheAllowedToolsAndAnUpdateKeepsThemUnlessNamed(t *testing.T) {
	e := newCLIEnv(t)
	if _, stderr, err := e.run("skill", "create", "a1", "--name", "refund-policy", "--instructions", "Explain", "--tool", "t8", "--tool", "t9"); err != nil {
		t.Fatalf("create: %v (%s)", err, stderr)
	}
	if _, spec, _, _ := e.skills.snapshot(); strings.Join(spec.GetToolIds(), ",") != "t8,t9" {
		t.Fatalf("create sent the tools %v", spec.GetToolIds())
	}
	e.skills.reset()
	if _, _, err := e.run("skill", "update", "a1", "s1", "--instructions", "Explain more"); err != nil {
		t.Fatal(err)
	}
	if _, spec, _, _ := e.skills.snapshot(); strings.Join(spec.GetToolIds(), ",") != "t1,t2" {
		t.Fatalf("an update that does not name the tools sent %v, want the stored ones", spec.GetToolIds())
	}
	e.skills.reset()
	if _, _, err := e.run("skill", "update", "a1", "s1", "--tool", "t3"); err != nil {
		t.Fatal(err)
	}
	if _, spec, _, _ := e.skills.snapshot(); strings.Join(spec.GetToolIds(), ",") != "t3" {
		t.Fatalf("an update that names a tool sent %v", spec.GetToolIds())
	}
	e.skills.reset()
	if _, _, err := e.run("skill", "update", "a1", "s1", "--clear-tools"); err != nil {
		t.Fatal(err)
	}
	if _, spec, _, _ := e.skills.snapshot(); len(spec.GetToolIds()) != 0 {
		t.Fatalf("--clear-tools sent %v", spec.GetToolIds())
	}
	if _, _, err := e.run("skill", "update", "a1", "s1", "--clear-tools", "--tool", "t3"); err == nil {
		t.Fatal("--clear-tools together with --tool was accepted")
	}
	text, _, err := e.run("skill", "show", "a1", "s1")
	if err != nil || !strings.Contains(text, "tools: t1,t2") {
		t.Fatalf("show = %q, %v; want the allowed tools", text, err)
	}
}
