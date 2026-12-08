//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi_test

import (
	"strings"
	"testing"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

func skillSpec(name string) *controlplanev1.SkillSpec {
	return &controlplanev1.SkillSpec{Name: name, Instructions: "Explain refunds", Modality: "both", Channels: []string{"web", "phone"}, Examples: []string{"a", "b"}}
}

func (a *api) createSkill(t *testing.T, user string, spec *controlplanev1.SkillSpec) *controlplanev1.Skill {
	t.Helper()
	skill, err := a.skills.CreateSkill(as(user), &controlplanev1.CreateSkillRequest{AccountId: a.tn.Account.ID, Spec: spec})
	if err != nil {
		t.Fatalf("CreateSkill %s: %v", spec.GetName(), err)
	}
	return skill
}

func TestSkillsOverTheAPIFromCreateToDelete(t *testing.T) {
	a := newAPI(t)
	acct, owner, reporter := a.tn.Account.ID, a.tn.Owner.UserID, a.tn.Reporter.UserID
	s := a.createSkill(t, owner, skillSpec("refund-policy"))
	if s.GetVersion() != 1 || s.GetVersionCount() != 1 || s.GetScope() != "team" || s.GetVersionId() == "" || s.GetModality() != "both" || len(s.GetChannels()) != 2 {
		t.Fatalf("created = %v", s)
	}
	got, err := a.skills.GetSkill(as(reporter), &controlplanev1.GetSkillRequest{AccountId: acct, SkillId: s.GetId()})
	if err != nil || got.GetName() != "refund-policy" {
		t.Fatalf("a reporter reads: %v, %v", got, err)
	}
	list, err := a.skills.ListSkills(as(reporter), &controlplanev1.ListSkillsRequest{AccountId: acct, Query: "REFUND"})
	if err != nil || list.GetTotalSize() != 1 || list.GetSkills()[0].GetId() != s.GetId() {
		t.Fatalf("list = %v, %v", list, err)
	}

	next := skillSpec("refund-policy")
	next.Instructions = "Explain refunds briefly"
	saved, err := a.skills.UpdateSkill(as(owner), &controlplanev1.UpdateSkillRequest{AccountId: acct, SkillId: s.GetId(), Spec: next, ExpectedVersion: new(int32(1))})
	if err != nil || saved.GetVersion() != 2 {
		t.Fatalf("update = %v, %v", saved, err)
	}
	// A rename is saved and is no version: the lock number stays, so the delete below is still decided on version 2.
	renamed := skillSpec("refunds")
	renamed.Instructions = next.Instructions
	r, err := a.skills.UpdateSkill(as(owner), &controlplanev1.UpdateSkillRequest{AccountId: acct, SkillId: s.GetId(), Spec: renamed, ExpectedVersion: new(int32(2))})
	if err != nil || r.GetName() != "refunds" || r.GetVersion() != 2 || r.GetVersionCount() != 2 {
		t.Fatalf("a rename = %v, %v; want it saved without a new version", r, err)
	}
	versions, err := a.skills.ListSkillVersions(as(reporter), &controlplanev1.ListSkillVersionsRequest{AccountId: acct, SkillId: s.GetId()})
	if err != nil || len(versions.GetVersions()) != 2 || !versions.GetVersions()[0].GetIsCurrent() {
		t.Fatalf("versions = %v, %v", versions, err)
	}
	if v1, err := a.skills.GetSkill(as(reporter), &controlplanev1.GetSkillRequest{AccountId: acct, SkillId: s.GetId(), Version: 1}); err != nil || v1.GetInstructions() != "Explain refunds" {
		t.Fatalf("version 1 = %v, %v", v1, err)
	}
	copied, err := a.skills.DuplicateSkill(as(owner), &controlplanev1.DuplicateSkillRequest{AccountId: acct, SkillId: s.GetId()})
	if err != nil || copied.GetName() != "refunds-2" || copied.GetInstructions() != "Explain refunds briefly" {
		t.Fatalf("duplicate = %v, %v", copied, err)
	}
	if _, err := a.skills.DeleteSkill(as(owner), &controlplanev1.DeleteSkillRequest{AccountId: acct, SkillId: s.GetId(), ExpectedVersion: new(int32(2))}); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := a.skills.GetSkill(as(owner), &controlplanev1.GetSkillRequest{AccountId: acct, SkillId: s.GetId()}); code(err) != codes.NotFound {
		t.Fatalf("get after delete = %v, want NotFound", err)
	}
}

func TestSkillErrorsMapToTheirStatusCodes(t *testing.T) {
	a := newAPI(t)
	acct, owner, reporter := a.tn.Account.ID, a.tn.Owner.UserID, a.tn.Reporter.UserID
	s := a.createSkill(t, owner, skillSpec("refund-policy"))
	other := a.s.NewTenant()

	for name, c := range map[string]struct {
		err  error
		want codes.Code
	}{
		"a reporter writes": {func() error {
			_, err := a.skills.CreateSkill(as(reporter), &controlplanev1.CreateSkillRequest{AccountId: acct, Spec: skillSpec("x")})
			return err
		}(), codes.PermissionDenied},
		"a stranger reads": {func() error {
			_, err := a.skills.ListSkills(as(other.Owner.UserID), &controlplanev1.ListSkillsRequest{AccountId: acct})
			return err
		}(), codes.PermissionDenied},
		"no such skill": {func() error {
			_, err := a.skills.GetSkill(as(owner), &controlplanev1.GetSkillRequest{AccountId: acct, SkillId: "00000000-0000-0000-0000-000000000000"})
			return err
		}(), codes.NotFound},
		"a name that is taken": {func() error {
			_, err := a.skills.CreateSkill(as(owner), &controlplanev1.CreateSkillRequest{AccountId: acct, Spec: skillSpec("refund-policy")})
			return err
		}(), codes.Aborted},
		"an update that names no version and does not force": {func() error {
			_, err := a.skills.UpdateSkill(as(owner), &controlplanev1.UpdateSkillRequest{AccountId: acct, SkillId: s.GetId(), Spec: skillSpec("refund-policy")})
			return err
		}(), codes.InvalidArgument},
		"a delete that names no version and does not force": {func() error {
			_, err := a.skills.DeleteSkill(as(owner), &controlplanev1.DeleteSkillRequest{AccountId: acct, SkillId: s.GetId()})
			return err
		}(), codes.InvalidArgument},
		"a name that is not a name": {func() error {
			_, err := a.skills.CreateSkill(as(owner), &controlplanev1.CreateSkillRequest{AccountId: acct, Spec: skillSpec("Not A Name")})
			return err
		}(), codes.InvalidArgument},
	} {
		if got := code(c.err); got != c.want {
			t.Errorf("%s: code = %v (%v), want %v", name, got, c.err, c.want)
		}
	}
}

func TestAStaleSkillUpdateIsAbortedWithTheCurrentVersionInTheErrorInfo(t *testing.T) {
	a := newAPI(t)
	acct, owner := a.tn.Account.ID, a.tn.Owner.UserID
	s := a.createSkill(t, owner, skillSpec("refund-policy"))
	theirs := skillSpec("refund-policy")
	theirs.Instructions = "theirs"
	if _, err := a.skills.UpdateSkill(as(owner), &controlplanev1.UpdateSkillRequest{AccountId: acct, SkillId: s.GetId(), Spec: theirs, ExpectedVersion: new(int32(1))}); err != nil {
		t.Fatal(err)
	}
	mine := skillSpec("refund-policy")
	mine.Instructions = "mine"
	_, err := a.skills.UpdateSkill(as(a.tn.Maintainer.UserID), &controlplanev1.UpdateSkillRequest{AccountId: acct, SkillId: s.GetId(), Spec: mine, ExpectedVersion: new(int32(1))})
	st := status.Convert(err)
	if st.Code() != codes.Aborted {
		t.Fatalf("code = %v, want Aborted", st.Code())
	}
	var found bool
	for _, d := range st.Details() {
		if info, ok := d.(*errdetails.ErrorInfo); ok {
			found = true
			if info.GetReason() != "VERSION_CONFLICT" || info.GetMetadata()["current_version"] != "2" || info.GetMetadata()["attempted_version"] != "1" || info.GetMetadata()["resource"] != "skill" {
				t.Fatalf("details = %v", info)
			}
		}
	}
	if !found {
		t.Fatal("no ErrorInfo VERSION_CONFLICT in the details")
	}
	forced, err := a.skills.UpdateSkill(as(a.tn.Maintainer.UserID), &controlplanev1.UpdateSkillRequest{AccountId: acct, SkillId: s.GetId(), Spec: mine, Force: true})
	if err != nil || forced.GetVersion() != 3 {
		t.Fatalf("forced update = %v, %v", forced, err)
	}
	// A stale delete is refused the same way, and forcing removes the skill.
	_, err = a.skills.DeleteSkill(as(owner), &controlplanev1.DeleteSkillRequest{AccountId: acct, SkillId: s.GetId(), ExpectedVersion: new(int32(2))})
	if code(err) != codes.Aborted {
		t.Fatalf("a stale delete = %v, want Aborted", err)
	}
	if _, err := a.skills.DeleteSkill(as(owner), &controlplanev1.DeleteSkillRequest{AccountId: acct, SkillId: s.GetId(), Force: true}); err != nil {
		t.Fatalf("a forced delete = %v", err)
	}
}

func TestAPersonalSkillIsInvisibleToTheOtherMembersOverTheAPI(t *testing.T) {
	a := newAPI(t)
	acct, dev := a.tn.Account.ID, a.tn.Developer.UserID
	personal := skillSpec("my-notes")
	personal.Scope = "personal"
	s := a.createSkill(t, dev, personal)
	if s.GetScope() != "personal" || s.GetOwnerUserId() != dev {
		t.Fatalf("created = %v", s)
	}
	for _, user := range []string{a.tn.Owner.UserID, a.tn.Maintainer.UserID, a.tn.Reporter.UserID} {
		if _, err := a.skills.GetSkill(as(user), &controlplanev1.GetSkillRequest{AccountId: acct, SkillId: s.GetId()}); code(err) != codes.NotFound {
			t.Errorf("another member's Get = %v, want NotFound", err)
		}
		if list, err := a.skills.ListSkills(as(user), &controlplanev1.ListSkillsRequest{AccountId: acct, Scope: "personal"}); err != nil || list.GetTotalSize() != 0 {
			t.Errorf("another member's List = %v, %v", list, err)
		}
	}
	if list, err := a.skills.ListSkills(as(dev), &controlplanev1.ListSkillsRequest{AccountId: acct, Scope: "personal"}); err != nil || list.GetTotalSize() != 1 {
		t.Fatalf("the owner's List = %v, %v", list, err)
	}
}

func TestDeletingASkillAnAgentReleasePinsIsAFailedPrecondition(t *testing.T) {
	a := newAPI(t)
	acct, owner := a.tn.Account.ID, a.tn.Owner.UserID
	s := a.createSkill(t, owner, skillSpec("pinned"))
	if _, err := a.agents.CreateAgent(as(owner), &controlplanev1.CreateAgentRequest{
		AccountId: acct, Name: "pins-a-skill",
		Spec: &controlplanev1.AgentSpec{ModelVersionId: a.tn.Deps.ModelVersionID, PromptVersionId: a.tn.Deps.PromptVersionID, SkillVersionIds: []string{s.GetVersionId()}},
	}); err != nil {
		t.Fatalf("an agent that pins the skill: %v", err)
	}
	_, err := a.skills.DeleteSkill(as(owner), &controlplanev1.DeleteSkillRequest{AccountId: acct, SkillId: s.GetId(), Force: true})
	if code(err) != codes.FailedPrecondition || !strings.Contains(status.Convert(err).Message(), "agent") {
		t.Fatalf("delete of a pinned skill = %v, want FailedPrecondition that names the agent", err)
	}
}

// What a reader of the REST gateway sees: the paths the pages were written against, the spec and the lock in the body.
func TestTheSkillsRESTGatewayKeepsItsPathsAndTakesTheLockInTheBody(t *testing.T) {
	a := newAPI(t)
	acct, owner := a.tn.Account.ID, a.tn.Owner.UserID
	base := "/api/v1/accounts/" + acct + "/skills"
	spec := map[string]any{"name": "refund-policy", "instructions": "Explain refunds", "modality": "text", "channels": []string{"web"}}
	// The body of a create is {"spec": ...}, like every request of the Control API.
	status, created := a.rest(t, "POST", base, owner, map[string]any{"spec": spec})
	if status != 200 || created["id"] == nil {
		t.Fatalf("POST = %d %v", status, created)
	}
	id := created["id"].(string)
	if created["version"] != float64(1) {
		t.Fatalf("created = %v", created)
	}
	if status, got := a.rest(t, "GET", base+"/"+id, owner, nil); status != 200 || got["name"] != "refund-policy" {
		t.Fatalf("GET = %d %v", status, got)
	}
	spec["instructions"] = "Explain refunds briefly"
	if status, body := a.rest(t, "PUT", base+"/"+id, owner, map[string]any{"spec": spec}); status != 400 {
		t.Fatalf("PUT with no version = %d %v, want 400", status, body)
	}
	if status, body := a.rest(t, "PUT", base+"/"+id, owner, map[string]any{"spec": spec, "expectedVersion": 1}); status != 200 {
		t.Fatalf("PUT with the version = %d %v", status, body)
	}
	if status, body := a.rest(t, "PUT", base+"/"+id, owner, map[string]any{"spec": spec, "expectedVersion": 1}); status != 409 {
		t.Fatalf("a stale PUT = %d %v, want 409", status, body)
	} else if details, _ := body["details"].([]any); len(details) == 0 {
		t.Fatalf("the 409 carries no details: %v", body)
	} else if first, _ := details[0].(map[string]any); first["reason"] != "VERSION_CONFLICT" {
		t.Fatalf("details = %v", details)
	}
	if status, _ := a.rest(t, "POST", base+"/"+id+":duplicate", owner, nil); status != 200 {
		t.Fatalf("duplicate = %d", status)
	}
	if status, _ := a.rest(t, "DELETE", base+"/"+id, owner, nil); status != 400 {
		t.Fatalf("DELETE with no version = %d, want 400", status)
	}
	if status, _ := a.rest(t, "DELETE", base+"/"+id+"?expectedVersion=2", owner, nil); status != 200 {
		t.Fatalf("delete = %d", status)
	}
}

// A skill version allows MCP tools by id; the ids come from the tools service of the same API, and the tool, not one of
// its versions, is what the skill names.
func TestASkillAllowsTheToolsOfAnMcpServerAndTheSetIsPartOfItsVersion(t *testing.T) {
	a := newAPI(t)
	acct, owner, reporter := a.tn.Account.ID, a.tn.Owner.UserID, a.tn.Reporter.UserID
	server := a.createMcpServer(t, owner, "mock")
	if _, err := a.mcpServers.SyncMcpServerTools(as(owner), &controlplanev1.SyncMcpServerToolsRequest{AccountId: acct, ServerId: server.GetId()}); err != nil {
		t.Fatal(err)
	}
	echo, add := a.toolByName(t, owner, server.GetId(), "echo"), a.toolByName(t, owner, server.GetId(), "add")

	spec := skillSpec("calculator")
	spec.ToolIds = []string{echo.GetId(), add.GetId()}
	s := a.createSkill(t, owner, spec)
	if len(s.GetToolIds()) != 2 {
		t.Fatalf("created = %v", s)
	}
	got, err := a.skills.GetSkill(as(reporter), &controlplanev1.GetSkillRequest{AccountId: acct, SkillId: s.GetId()})
	if err != nil || len(got.GetToolIds()) != 2 {
		t.Fatalf("a reporter reads %v, %v", got, err)
	}
	// The same tools in another order are no change; fewer tools are a new version that allows fewer; the old one stays.
	same := skillSpec("calculator")
	same.ToolIds = []string{add.GetId(), echo.GetId()}
	if u, err := a.skills.UpdateSkill(as(owner), &controlplanev1.UpdateSkillRequest{AccountId: acct, SkillId: s.GetId(), Spec: same, ExpectedVersion: new(int32(1))}); err != nil || u.GetVersion() != 1 {
		t.Fatalf("the same set = %v, %v; want no new version", u, err)
	}
	fewer := skillSpec("calculator")
	fewer.ToolIds = []string{echo.GetId()}
	u, err := a.skills.UpdateSkill(as(owner), &controlplanev1.UpdateSkillRequest{AccountId: acct, SkillId: s.GetId(), Spec: fewer, ExpectedVersion: new(int32(1))})
	if err != nil || u.GetVersion() != 2 || len(u.GetToolIds()) != 1 {
		t.Fatalf("fewer tools = %v, %v; want version 2", u, err)
	}
	versions, err := a.skills.ListSkillVersions(as(reporter), &controlplanev1.ListSkillVersionsRequest{AccountId: acct, SkillId: s.GetId()})
	if err != nil || len(versions.GetVersions()) != 2 || len(versions.GetVersions()[0].GetToolIds()) != 1 || len(versions.GetVersions()[1].GetToolIds()) != 2 {
		t.Fatalf("versions = %v, %v", versions, err)
	}
	// A tool that is not a tool of the account is refused, and says so.
	bad := skillSpec("other")
	bad.ToolIds = []string{"00000000-0000-0000-0000-000000000000"}
	if _, err := a.skills.CreateSkill(as(owner), &controlplanev1.CreateSkillRequest{AccountId: acct, Spec: bad}); code(err) != codes.InvalidArgument {
		t.Fatalf("a tool that does not exist = %v, want InvalidArgument", err)
	}
	// The server cannot be deleted while a skill allows one of its tools: archive it instead.
	if _, err := a.mcpServers.DeleteMcpServer(as(owner), &controlplanev1.DeleteMcpServerRequest{AccountId: acct, ServerId: server.GetId(), Force: true}); code(err) != codes.FailedPrecondition {
		t.Fatalf("delete of a server whose tool a skill allows = %v, want FailedPrecondition", err)
	}
	// What the REST gateway shows to the pages.
	status, body := a.rest(t, "GET", "/api/v1/accounts/"+acct+"/skills/"+s.GetId(), reporter, nil)
	if ids, _ := body["toolIds"].([]any); status != 200 || len(ids) != 1 {
		t.Fatalf("GET = %d %v; want toolIds", status, body)
	}
}
