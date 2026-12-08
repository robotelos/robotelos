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
	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

func promptSpec(name string) *controlplanev1.PromptSpec {
	return &controlplanev1.PromptSpec{Name: name, PromptType: "chat", Content: "Hello {{name}}"}
}

func (a *api) createPrompt(t *testing.T, user string, spec *controlplanev1.PromptSpec) *controlplanev1.Prompt {
	t.Helper()
	saved, err := a.prompts.CreatePrompt(as(user), &controlplanev1.CreatePromptRequest{AccountId: a.tn.Account.ID, Spec: spec})
	if err != nil {
		t.Fatalf("CreatePrompt %s: %v", spec.GetName(), err)
	}
	return saved.GetPrompt()
}

func TestPromptsOverTheAPIFromCreateToDelete(t *testing.T) {
	a := newAPI(t)
	acct, owner, reporter := a.tn.Account.ID, a.tn.Owner.UserID, a.tn.Reporter.UserID
	p := a.createPrompt(t, owner, promptSpec("greeter"))
	if p.GetVersion() != 1 || p.GetVersionCount() != 1 || p.GetScope() != "team" || p.GetVersionId() == "" || p.GetOutputMode() != "text" || !p.GetOutputStrict() {
		t.Fatalf("created = %v", p)
	}
	got, err := a.prompts.GetPrompt(as(reporter), &controlplanev1.GetPromptRequest{AccountId: acct, PromptId: p.GetId()})
	if err != nil || got.GetName() != "greeter" {
		t.Fatalf("a reporter reads: %v, %v", got, err)
	}
	list, err := a.prompts.ListPrompts(as(reporter), &controlplanev1.ListPromptsRequest{AccountId: acct, Query: "GREET"})
	if err != nil || list.GetTotalSize() != 1 || list.GetPrompts()[0].GetId() != p.GetId() {
		t.Fatalf("list = %v, %v", list, err)
	}

	next := promptSpec("greeter")
	next.Content = "Hi {{name}}"
	saved, err := a.prompts.UpdatePrompt(as(owner), &controlplanev1.UpdatePromptRequest{AccountId: acct, PromptId: p.GetId(), Spec: next, ExpectedVersion: new(int32(1))})
	if err != nil || saved.GetPrompt().GetVersion() != 2 {
		t.Fatalf("update = %v, %v", saved, err)
	}
	// A rename is saved and is no version: the lock number stays, so the delete below is still decided on version 2.
	renamed := promptSpec("greeter-renamed")
	renamed.Content = next.Content
	r, err := a.prompts.UpdatePrompt(as(owner), &controlplanev1.UpdatePromptRequest{AccountId: acct, PromptId: p.GetId(), Spec: renamed, ExpectedVersion: new(int32(2))})
	if err != nil || r.GetPrompt().GetName() != "greeter-renamed" || r.GetPrompt().GetVersion() != 2 || r.GetPrompt().GetVersionCount() != 2 {
		t.Fatalf("a rename = %v, %v; want it saved without a new version", r, err)
	}
	versions, err := a.prompts.ListPromptVersions(as(reporter), &controlplanev1.ListPromptVersionsRequest{AccountId: acct, PromptId: p.GetId()})
	if err != nil || len(versions.GetVersions()) != 2 || !versions.GetVersions()[0].GetIsCurrent() {
		t.Fatalf("versions = %v, %v", versions, err)
	}
	if v1, err := a.prompts.GetPrompt(as(reporter), &controlplanev1.GetPromptRequest{AccountId: acct, PromptId: p.GetId(), Version: 1}); err != nil || v1.GetContent() != "Hello {{name}}" {
		t.Fatalf("version 1 = %v, %v", v1, err)
	}
	copied, err := a.prompts.DuplicatePrompt(as(owner), &controlplanev1.DuplicatePromptRequest{AccountId: acct, PromptId: p.GetId()})
	if err != nil || copied.GetName() != "greeter-renamed-2" || copied.GetContent() != "Hi {{name}}" {
		t.Fatalf("duplicate = %v, %v", copied, err)
	}
	if _, err := a.prompts.DeletePrompt(as(owner), &controlplanev1.DeletePromptRequest{AccountId: acct, PromptId: p.GetId(), ExpectedVersion: new(int32(2))}); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := a.prompts.GetPrompt(as(owner), &controlplanev1.GetPromptRequest{AccountId: acct, PromptId: p.GetId()}); code(err) != codes.NotFound {
		t.Fatalf("get after delete = %v, want NotFound", err)
	}
}

func TestPromptErrorsMapToTheirStatusCodes(t *testing.T) {
	a := newAPI(t)
	acct, owner, reporter := a.tn.Account.ID, a.tn.Owner.UserID, a.tn.Reporter.UserID
	p := a.createPrompt(t, owner, promptSpec("greeter"))
	other := a.s.NewTenant()
	brokenEnum := promptSpec("enum")
	brokenEnum.OutputMode = "enum"

	for name, c := range map[string]struct {
		err  error
		want codes.Code
	}{
		"a reporter writes": {func() error {
			_, err := a.prompts.CreatePrompt(as(reporter), &controlplanev1.CreatePromptRequest{AccountId: acct, Spec: promptSpec("x")})
			return err
		}(), codes.PermissionDenied},
		"a stranger reads": {func() error {
			_, err := a.prompts.ListPrompts(as(other.Owner.UserID), &controlplanev1.ListPromptsRequest{AccountId: acct})
			return err
		}(), codes.PermissionDenied},
		"no such prompt": {func() error {
			_, err := a.prompts.GetPrompt(as(owner), &controlplanev1.GetPromptRequest{AccountId: acct, PromptId: "00000000-0000-0000-0000-000000000000"})
			return err
		}(), codes.NotFound},
		"a name that is taken": {func() error {
			_, err := a.prompts.CreatePrompt(as(owner), &controlplanev1.CreatePromptRequest{AccountId: acct, Spec: promptSpec("greeter")})
			return err
		}(), codes.Aborted},
		"a contract no answer can satisfy": {func() error {
			_, err := a.prompts.CreatePrompt(as(owner), &controlplanev1.CreatePromptRequest{AccountId: acct, Spec: brokenEnum})
			return err
		}(), codes.InvalidArgument},
		"an update that names no version and does not force": {func() error {
			_, err := a.prompts.UpdatePrompt(as(owner), &controlplanev1.UpdatePromptRequest{AccountId: acct, PromptId: p.GetId(), Spec: promptSpec("greeter")})
			return err
		}(), codes.InvalidArgument},
		"a delete that names no version and does not force": {func() error {
			_, err := a.prompts.DeletePrompt(as(owner), &controlplanev1.DeletePromptRequest{AccountId: acct, PromptId: p.GetId()})
			return err
		}(), codes.InvalidArgument},
		"a name that is not a name": {func() error {
			_, err := a.prompts.CreatePrompt(as(owner), &controlplanev1.CreatePromptRequest{AccountId: acct, Spec: promptSpec("Not A Name")})
			return err
		}(), codes.InvalidArgument},
	} {
		if got := code(c.err); got != c.want {
			t.Errorf("%s: code = %v (%v), want %v", name, got, c.err, c.want)
		}
	}
}

func TestABrokenContractNamesTheNodesInTheErrorDetails(t *testing.T) {
	a := newAPI(t)
	bad := promptSpec("bad-contract")
	bad.OutputMode = "object"
	schema := map[string]any{"type": "object", "required": []any{"n"}, "properties": map[string]any{"n": map[string]any{"type": "number", "minimum": 5.0, "maximum": 3.0}}}
	bad.OutputSchema, _ = structpb.NewStruct(schema)
	_, err := a.prompts.CreatePrompt(as(a.tn.Owner.UserID), &controlplanev1.CreatePromptRequest{AccountId: a.tn.Account.ID, Spec: bad})
	st := status.Convert(err)
	if st.Code() != codes.InvalidArgument {
		t.Fatalf("code = %v, want InvalidArgument", st.Code())
	}
	var fields []string
	for _, d := range st.Details() {
		if br, ok := d.(*errdetails.BadRequest); ok {
			for _, v := range br.GetFieldViolations() {
				fields = append(fields, v.GetField())
			}
		}
	}
	if len(fields) != 1 || fields[0] != "spec.output_schema/properties/n" {
		t.Fatalf("field violations = %v, want the node named", fields)
	}
}

func TestAStalePromptUpdateIsAbortedWithTheCurrentVersionInTheErrorInfo(t *testing.T) {
	a := newAPI(t)
	acct, owner := a.tn.Account.ID, a.tn.Owner.UserID
	p := a.createPrompt(t, owner, promptSpec("greeter"))
	theirs := promptSpec("greeter")
	theirs.Content = "theirs"
	if _, err := a.prompts.UpdatePrompt(as(owner), &controlplanev1.UpdatePromptRequest{AccountId: acct, PromptId: p.GetId(), Spec: theirs, ExpectedVersion: new(int32(1))}); err != nil {
		t.Fatal(err)
	}
	mine := promptSpec("greeter")
	mine.Content = "mine"
	_, err := a.prompts.UpdatePrompt(as(a.tn.Maintainer.UserID), &controlplanev1.UpdatePromptRequest{AccountId: acct, PromptId: p.GetId(), Spec: mine, ExpectedVersion: new(int32(1))})
	st := status.Convert(err)
	if st.Code() != codes.Aborted {
		t.Fatalf("code = %v, want Aborted", st.Code())
	}
	var found bool
	for _, d := range st.Details() {
		if info, ok := d.(*errdetails.ErrorInfo); ok {
			found = true
			if info.GetReason() != "VERSION_CONFLICT" || info.GetMetadata()["current_version"] != "2" || info.GetMetadata()["attempted_version"] != "1" || info.GetMetadata()["resource"] != "prompt" {
				t.Fatalf("details = %v", info)
			}
		}
	}
	if !found {
		t.Fatal("no ErrorInfo VERSION_CONFLICT in the details")
	}
	forced, err := a.prompts.UpdatePrompt(as(a.tn.Maintainer.UserID), &controlplanev1.UpdatePromptRequest{AccountId: acct, PromptId: p.GetId(), Spec: mine, Force: true})
	if err != nil || forced.GetPrompt().GetVersion() != 3 {
		t.Fatalf("forced update = %v, %v", forced, err)
	}
	// A stale delete is refused the same way, and forcing removes the prompt.
	_, err = a.prompts.DeletePrompt(as(owner), &controlplanev1.DeletePromptRequest{AccountId: acct, PromptId: p.GetId(), ExpectedVersion: new(int32(2))})
	if code(err) != codes.Aborted {
		t.Fatalf("a stale delete = %v, want Aborted", err)
	}
	if _, err := a.prompts.DeletePrompt(as(owner), &controlplanev1.DeletePromptRequest{AccountId: acct, PromptId: p.GetId(), Force: true}); err != nil {
		t.Fatalf("a forced delete = %v", err)
	}
}

func TestAPersonalPromptIsInvisibleToTheOtherMembersOverTheAPI(t *testing.T) {
	a := newAPI(t)
	acct, dev := a.tn.Account.ID, a.tn.Developer.UserID
	personal := promptSpec("my-notes")
	personal.Scope = "personal"
	p := a.createPrompt(t, dev, personal)
	if p.GetScope() != "personal" || p.GetOwnerUserId() != dev {
		t.Fatalf("created = %v", p)
	}
	for _, user := range []string{a.tn.Owner.UserID, a.tn.Maintainer.UserID, a.tn.Reporter.UserID} {
		if _, err := a.prompts.GetPrompt(as(user), &controlplanev1.GetPromptRequest{AccountId: acct, PromptId: p.GetId()}); code(err) != codes.NotFound {
			t.Errorf("another member's Get = %v, want NotFound", err)
		}
		if list, err := a.prompts.ListPrompts(as(user), &controlplanev1.ListPromptsRequest{AccountId: acct, Scope: "personal"}); err != nil || list.GetTotalSize() != 0 {
			t.Errorf("another member's List = %v, %v", list, err)
		}
	}
	if list, err := a.prompts.ListPrompts(as(dev), &controlplanev1.ListPromptsRequest{AccountId: acct, Scope: "personal"}); err != nil || list.GetTotalSize() != 1 {
		t.Fatalf("the owner's List = %v, %v", list, err)
	}
}

func TestDeletingAPromptAnAgentReleasePinsIsAFailedPrecondition(t *testing.T) {
	a := newAPI(t)
	acct, owner := a.tn.Account.ID, a.tn.Owner.UserID
	p := a.createPrompt(t, owner, promptSpec("pinned"))
	if _, err := a.agents.CreateAgent(as(owner), &controlplanev1.CreateAgentRequest{
		AccountId: acct, Name: "pins-a-prompt",
		Spec: &controlplanev1.AgentSpec{ModelVersionId: a.tn.Deps.ModelVersionID, PromptVersionId: p.GetVersionId()},
	}); err != nil {
		t.Fatalf("an agent that pins the prompt: %v", err)
	}
	_, err := a.prompts.DeletePrompt(as(owner), &controlplanev1.DeletePromptRequest{AccountId: acct, PromptId: p.GetId(), Force: true})
	if code(err) != codes.FailedPrecondition || !strings.Contains(status.Convert(err).Message(), "agent") {
		t.Fatalf("delete of a pinned prompt = %v, want FailedPrecondition that names the agent", err)
	}
}

// What a reader of the REST gateway sees: the paths the pages were written against, the spec and the lock in the body.
func TestThePromptsRESTGatewayKeepsItsPathsAndTakesTheLockInTheBody(t *testing.T) {
	a := newAPI(t)
	acct, owner := a.tn.Account.ID, a.tn.Owner.UserID
	base := "/api/v1/accounts/" + acct + "/prompts"
	spec := map[string]any{"name": "greeter", "promptType": "chat", "content": "Hello {{name}}"}
	// The body of a create is {"spec": ...}, like every request of the Control API.
	status, created := a.rest(t, "POST", base, owner, map[string]any{"spec": spec})
	if status != 200 || created["prompt"] == nil {
		t.Fatalf("POST = %d %v", status, created)
	}
	prompt := created["prompt"].(map[string]any)
	id := prompt["id"].(string)
	if prompt["version"] != float64(1) {
		t.Fatalf("created = %v", prompt)
	}
	if status, got := a.rest(t, "GET", base+"/"+id, owner, nil); status != 200 || got["name"] != "greeter" {
		t.Fatalf("GET = %d %v", status, got)
	}
	spec["content"] = "Hi {{name}}"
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
