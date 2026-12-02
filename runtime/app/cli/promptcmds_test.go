// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// fakePrompts records which RPC a command reached and with what.
type fakePrompts struct {
	controlplanev1.UnimplementedPromptsServer
	mu       sync.Mutex
	calls    []string
	spec     *controlplanev1.PromptSpec
	expected *int32
	force    bool
}

func (f *fakePrompts) record(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

func (f *fakePrompts) snapshot() ([]string, *controlplanev1.PromptSpec, *int32, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...), f.spec, f.expected, f.force
}

func (f *fakePrompts) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls, f.spec, f.expected, f.force = nil, nil, nil, false
}

func storedPrompt(id string) *controlplanev1.Prompt {
	args, _ := structpb.NewStruct(map[string]any{"name": "who"})
	schema, _ := structpb.NewStruct(map[string]any{"type": "object"})
	return &controlplanev1.Prompt{
		Id: id, Name: "greeter", Description: "says hi", PromptType: "chat", Scope: "team", Content: "Hi {{who}}", Version: 4, VersionCount: 4,
		Args: []*structpb.Struct{args}, OutputMode: "object", OutputSchema: schema, OutputStrict: true,
	}
}

func (f *fakePrompts) ListPrompts(_ context.Context, r *controlplanev1.ListPromptsRequest) (*controlplanev1.ListPromptsResponse, error) {
	f.record(fmt.Sprintf("ListPrompts:%s/%s/%s/%s/%d/%s/%s", r.GetAccountId(), r.GetQuery(), r.GetScope(), r.GetPromptType(), r.GetPageSize(), r.GetPageToken(), r.GetOrderBy()))
	if r.GetQuery() == "chain" { // three pages of one prompt, each with the token of the next, the last with none
		next := map[string]string{"": "t2", "t2": "t3", "t3": ""}[r.GetPageToken()]
		id := map[string]string{"": "p1", "t2": "p2", "t3": "p3"}[r.GetPageToken()]
		return &controlplanev1.ListPromptsResponse{Prompts: []*controlplanev1.Prompt{storedPrompt(id)}, NextPageToken: next, TotalSize: 3}, nil
	}
	if r.GetQuery() == "endless" { // a list that never ends
		return &controlplanev1.ListPromptsResponse{Prompts: []*controlplanev1.Prompt{storedPrompt("p")}, NextPageToken: "more", TotalSize: 1 << 20}, nil
	}
	return &controlplanev1.ListPromptsResponse{Prompts: []*controlplanev1.Prompt{storedPrompt("p1")}, TotalSize: 1}, nil
}

func (f *fakePrompts) GetPrompt(_ context.Context, r *controlplanev1.GetPromptRequest) (*controlplanev1.Prompt, error) {
	f.record(fmt.Sprintf("GetPrompt:%s/%s/%d", r.GetAccountId(), r.GetPromptId(), r.GetVersion()))
	return storedPrompt(r.GetPromptId()), nil
}

func (f *fakePrompts) ListPromptVersions(_ context.Context, r *controlplanev1.ListPromptVersionsRequest) (*controlplanev1.ListPromptVersionsResponse, error) {
	f.record("ListPromptVersions:" + r.GetAccountId() + "/" + r.GetPromptId())
	return &controlplanev1.ListPromptVersionsResponse{Versions: []*controlplanev1.PromptVersion{{Id: "v4", Version: 4, IsCurrent: true}, {Id: "v3", Version: 3}}}, nil
}

func (f *fakePrompts) CreatePrompt(_ context.Context, r *controlplanev1.CreatePromptRequest) (*controlplanev1.SavedPrompt, error) {
	f.record("CreatePrompt:" + r.GetAccountId())
	f.mu.Lock()
	f.spec = r.GetSpec()
	f.mu.Unlock()
	return &controlplanev1.SavedPrompt{Prompt: storedPrompt("new"), Warnings: []*controlplanev1.ContractProblem{{Pointer: "/a", Message: "advisory"}}}, nil
}

func (f *fakePrompts) UpdatePrompt(_ context.Context, r *controlplanev1.UpdatePromptRequest) (*controlplanev1.SavedPrompt, error) {
	f.record("UpdatePrompt:" + r.GetAccountId() + "/" + r.GetPromptId())
	f.mu.Lock()
	f.spec, f.expected, f.force = r.GetSpec(), r.ExpectedVersion, r.GetForce()
	f.mu.Unlock()
	return &controlplanev1.SavedPrompt{Prompt: storedPrompt(r.GetPromptId())}, nil
}

func (f *fakePrompts) DuplicatePrompt(_ context.Context, r *controlplanev1.DuplicatePromptRequest) (*controlplanev1.Prompt, error) {
	f.record("DuplicatePrompt:" + r.GetAccountId() + "/" + r.GetPromptId())
	return storedPrompt("copy"), nil
}

func (f *fakePrompts) DeletePrompt(_ context.Context, r *controlplanev1.DeletePromptRequest) (*emptypb.Empty, error) {
	f.record("DeletePrompt:" + r.GetAccountId() + "/" + r.GetPromptId())
	f.mu.Lock()
	f.expected, f.force = r.ExpectedVersion, r.GetForce()
	f.mu.Unlock()
	return &emptypb.Empty{}, nil
}

func writeFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// The parity of every authoring RPC is checked once for all of them in TestEveryAuthoringRPCHasExactlyOneCLICommand
// (modelcmds_test.go); this one pins the prompt commands by name.
func TestThePromptCommandsAreTheOnesTheRegistryNames(t *testing.T) {
	want := map[string]string{
		"Prompts/ListPrompts": "prompt list", "Prompts/GetPrompt": "prompt show", "Prompts/ListPromptVersions": "prompt versions",
		"Prompts/CreatePrompt": "prompt create", "Prompts/UpdatePrompt": "prompt update", "Prompts/DuplicatePrompt": "prompt duplicate",
		"Prompts/DeletePrompt": "prompt delete",
	}
	for rpc, path := range want {
		if got := platformCommandForMethod[rpc]; got != path {
			t.Errorf("platformCommandForMethod[%s] = %q, want %q", rpc, got, path)
		}
	}
}

func TestEveryPromptCommandCallsItsOwnRPC(t *testing.T) {
	e := newCLIEnv(t)
	create := []string{"prompt", "create", "a1", "--name", "greeter", "--content", "Hi"}
	for rpc, c := range map[string]struct {
		args []string
		want string
	}{
		"ListPrompts":        {[]string{"prompt", "list", "a1", "--query", "gre", "--scope", "team", "--type", "chat", "--page-size", "5", "--page-token", "tok", "--order-by", "name desc"}, "ListPrompts:a1/gre/team/chat/5/tok/name desc"},
		"GetPrompt":          {[]string{"prompt", "show", "a1", "p1", "--version", "3"}, "GetPrompt:a1/p1/3"},
		"ListPromptVersions": {[]string{"prompt", "versions", "a1", "p1"}, "ListPromptVersions:a1/p1"},
		"CreatePrompt":       {create, "CreatePrompt:a1"},
		"UpdatePrompt":       {[]string{"prompt", "update", "a1", "p1", "--content", "Hello"}, "GetPrompt:a1/p1/0,UpdatePrompt:a1/p1"},
		"DuplicatePrompt":    {[]string{"prompt", "duplicate", "a1", "p1"}, "DuplicatePrompt:a1/p1"},
		"DeletePrompt":       {[]string{"prompt", "delete", "a1", "p1", "--yes"}, "GetPrompt:a1/p1/0,DeletePrompt:a1/p1"},
	} {
		e.prompts.reset()
		if _, stderr, err := e.run(c.args...); err != nil {
			t.Fatalf("%s: %v (%s)", strings.Join(c.args, " "), err, stderr)
		}
		if calls, _, _, _ := e.prompts.snapshot(); strings.Join(calls, ",") != c.want {
			t.Errorf("%s (%s) reached %v, want [%s]", strings.Join(c.args, " "), rpc, calls, c.want)
		}
	}
}

func TestCreateSendsEveryFlagAndReadsTheLongPartsFromFiles(t *testing.T) {
	e := newCLIEnv(t)
	content := writeFile(t, "content.txt", "Hello {{who}}\nSecond line\n")
	args := writeFile(t, "args.json", `[{"name":"who","required":true}]`)
	messages := writeFile(t, "messages.json", `[{"role":"system","content":[{"type":"text","text":"Be kind"}]}]`)
	schema := writeFile(t, "schema.json", `{"type":"object","required":["score"]}`)
	examples := writeFile(t, "examples.json", `[{"score":3}]`)
	if _, stderr, err := e.run("prompt", "create", "a1", "--name", "scorer", "--content-file", content, "--description", "scores", "--type", "chat", "--scope", "personal",
		"--args-file", args, "--messages-file", messages, "--features", `{"hasRequestContext":true}`, "--output-mode", "object", "--output-schema-file", schema,
		"--output-examples-file", examples, "--no-strict"); err != nil {
		t.Fatalf("create: %v (%s)", err, stderr)
	}
	_, spec, _, _ := e.prompts.snapshot()
	if spec == nil || spec.GetName() != "scorer" || spec.GetContent() != "Hello {{who}}\nSecond line\n" || spec.GetDescription() != "scores" || spec.GetPromptType() != "chat" ||
		spec.GetScope() != "personal" || len(spec.GetArgs()) != 1 || len(spec.GetMessages().GetValues()) != 1 || spec.GetFeatures().AsMap()["hasRequestContext"] == nil ||
		spec.GetOutputMode() != "object" || spec.GetOutputSchema().AsMap()["type"] != "object" || len(spec.GetOutputExamples().GetValues()) != 1 || spec.OutputStrict == nil || spec.GetOutputStrict() {
		t.Fatalf("spec = %v", spec)
	}
}

func TestCreateWithEnumValues(t *testing.T) {
	e := newCLIEnv(t)
	if _, stderr, err := e.run("prompt", "create", "a1", "--name", "choice", "--content", "Pick", "--output-mode", "enum", "--output-enum", "yes", "--output-enum", "no"); err != nil {
		t.Fatalf("create: %v (%s)", err, stderr)
	}
	_, spec, _, _ := e.prompts.snapshot()
	if spec.GetOutputMode() != "enum" || strings.Join(spec.GetOutputEnumValues(), ",") != "yes,no" || spec.OutputStrict == nil || !spec.GetOutputStrict() {
		t.Fatalf("spec = %v; want strict by default", spec)
	}
}

func TestUpdateKeepsWhatItIsNotToldToChangeAndBuildsOnTheVersionItRead(t *testing.T) {
	e := newCLIEnv(t)
	if _, stderr, err := e.run("prompt", "update", "a1", "p1", "--content", "Hello {{who}}"); err != nil {
		t.Fatalf("update: %v (%s)", err, stderr)
	}
	_, spec, expected, force := e.prompts.snapshot()
	if spec.GetContent() != "Hello {{who}}" || spec.GetName() != "greeter" || spec.GetDescription() != "says hi" || len(spec.GetArgs()) != 1 ||
		spec.GetOutputMode() != "object" || spec.GetOutputSchema() == nil || !spec.GetOutputStrict() {
		t.Fatalf("a content only update sent %v", spec)
	}
	if expected == nil || *expected != 4 || force {
		t.Fatalf("expected version %v force %v, want 4 and no force", expected, force)
	}
	e.prompts.reset()
	if _, _, err := e.run("prompt", "update", "a1", "p1", "--name", "x", "--expected-version", "2", "--force"); err != nil {
		t.Fatal(err)
	}
	if _, _, expected, force := e.prompts.snapshot(); expected == nil || *expected != 2 || !force {
		t.Fatalf("expected %v force %v, want 2 and force", expected, force)
	}
}

func TestUpdateCanClearAndRefusesAModeSwitchWithoutASchema(t *testing.T) {
	e := newCLIEnv(t)
	if _, _, err := e.run("prompt", "update", "a1", "p1", "--clear-args", "--clear-examples", "--output-mode", "text"); err != nil {
		t.Fatal(err)
	}
	_, spec, _, _ := e.prompts.snapshot()
	if len(spec.GetArgs()) != 0 || spec.GetOutputMode() != "text" || spec.GetOutputSchema() != nil {
		t.Fatalf("cleared spec = %v", spec)
	}
	e.prompts.reset()
	_, _, err := e.run("prompt", "update", "a1", "p1", "--output-mode", "array")
	if err == nil || !strings.Contains(err.Error(), "output_schema") {
		t.Fatalf("object -> array without a schema = %v, want a refusal naming output_schema", err)
	}
	if calls, _, _, _ := e.prompts.snapshot(); strings.Contains(strings.Join(calls, ","), "UpdatePrompt") {
		t.Fatalf("a refused update reached the service: %v", calls)
	}
}

func TestPromptUsageErrorsReachNoRPC(t *testing.T) {
	e := newCLIEnv(t)
	e.prompts.reset()
	badJSON := writeFile(t, "bad.json", "{not json")
	missing := filepath.Join(t.TempDir(), "none")
	for _, args := range [][]string{
		{"prompt", "delete", "a1", "p1"},
		{"prompt", "delete", "a1", "p1", "--yes", "--expected-version", "-1"},
		{"prompt", "list"},
		{"prompt", "show", "a1"},
		{"prompt", "create", "a1"},
		{"prompt", "create", "a1", "--name", "x"},
		{"prompt", "create", "a1", "--content", "c"},
		{"prompt", "create", "a1", "--name", "x", "--content", "c", "--content-file", "f"},
		{"prompt", "create", "a1", "--name", "x", "--content", "c", "--features", "{not json"},
		{"prompt", "create", "a1", "--name", "x", "--content", "c", "--args-file", badJSON},
		{"prompt", "create", "a1", "--name", "x", "--content-file", missing},
		{"prompt", "update", "a1"},
		{"prompt", "update", "a1", "p1", "--expected-version", "-1"},
		{"prompt", "show", "a1", "p1", "--version", "abc"},
		{"prompt", "versions", "a1"},
		{"prompt", "duplicate", "a1"},
		{"prompt", "bogus", "a1"},
	} {
		if _, _, err := e.run(args...); err == nil {
			t.Errorf("%v: accepted invalid arguments", args)
		}
	}
	if calls, _, _, _ := e.prompts.snapshot(); len(calls) != 0 {
		t.Fatalf("invalid commands reached the API: %v", calls)
	}
}

func TestPromptOutputIsATableOrTheRESTJSONShape(t *testing.T) {
	e := newCLIEnv(t)
	list, _, err := e.run("prompt", "list", "a1")
	if err != nil || !strings.Contains(list, "greeter") || !strings.Contains(list, "chat") {
		t.Fatalf("list = %q, err = %v", list, err)
	}
	raw, _, err := e.run("prompt", "show", "a1", "p1", "-o", "json")
	var body map[string]any
	if err != nil || json.Unmarshal([]byte(raw), &body) != nil || body["promptType"] != "chat" || body["versionCount"] == nil {
		t.Fatalf("json = %s, err = %v; want the camelCase shape of the REST gateway", raw, err)
	}
	text, _, err := e.run("prompt", "show", "a1", "p1")
	if err != nil || !strings.Contains(text, "Hi {{who}}") || !strings.Contains(text, "version: 4") {
		t.Fatalf("show = %q, err = %v", text, err)
	}
	versions, _, err := e.run("prompt", "versions", "a1", "p1")
	if err != nil || !strings.Contains(versions, "v4") || !strings.Contains(versions, "current") {
		t.Fatalf("versions = %q, err = %v", versions, err)
	}
	created, _, err := e.run("prompt", "create", "a1", "--name", "greeter", "--content", "Hi")
	if err != nil || !strings.Contains(created, "advisory") {
		t.Fatalf("create = %q, err = %v; the warnings must be shown", created, err)
	}
}

func TestADeleteNamesTheVersionItReadTheOneGivenOrForces(t *testing.T) {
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
		e.prompts.reset()
		if _, stderr, err := e.run(append([]string{"prompt", "delete", "a1", "p1", "--yes"}, c.extra...)...); err != nil {
			t.Fatalf("delete %s: %v (%s)", name, err, stderr)
		}
		calls, _, expected, force := e.prompts.snapshot()
		if reads := len(calls) == 2; reads != c.reads {
			t.Errorf("delete with %s: calls %v", name, calls)
		}
		if force != c.force || (!c.force && (expected == nil || *expected != c.expect)) {
			t.Errorf("delete with %s locked on %v, force %v", name, expected, force)
		}
	}
}

func TestAListPrintsOnePageAndTheTokenOfTheNextOne(t *testing.T) {
	e := newCLIEnv(t)
	e.prompts.reset()
	stdout, stderr, err := e.run("prompt", "list", "a1", "--query", "chain")
	if err != nil {
		t.Fatalf("list: %v (%s)", err, stderr)
	}
	if calls, _, _, _ := e.prompts.snapshot(); len(calls) != 1 {
		t.Fatalf("a list without --all made %d calls, want 1: %v", len(calls), calls)
	}
	if !strings.Contains(stdout, "1 of 3 shown") || !strings.Contains(stdout, "next page: --page-token t2") {
		t.Fatalf("the footer of a page that has a next one = %q", stdout)
	}
	stdout, _, err = e.run("prompt", "list", "a1", "--query", "chain", "--page-token", "t3")
	if err != nil || strings.Contains(stdout, "next page") {
		t.Fatalf("the last page = %q, %v: it names no next page", stdout, err)
	}
}

func TestAllFollowsTheTokensToTheEndAndPrintsEveryRow(t *testing.T) {
	e := newCLIEnv(t)
	e.prompts.reset()
	stdout, stderr, err := e.run("prompt", "list", "a1", "--query", "chain", "--all", "-o", "json")
	if err != nil {
		t.Fatalf("list --all: %v (%s)", err, stderr)
	}
	calls, _, _, _ := e.prompts.snapshot()
	if len(calls) != 3 || !strings.HasSuffix(calls[1], "/t2/") || !strings.HasSuffix(calls[2], "/t3/") {
		t.Fatalf("calls = %v, want three, each with the token of the one before", calls)
	}
	var out struct {
		Prompts       []map[string]any `json:"prompts"`
		NextPageToken string           `json:"nextPageToken"`
		TotalSize     int              `json:"totalSize"`
	}
	if err := json.Unmarshal([]byte(stdout), &out); err != nil || len(out.Prompts) != 3 || out.NextPageToken != "" || out.TotalSize != 3 {
		t.Fatalf("output = %q (%v): want three prompts, no token and a total of 3", stdout, err)
	}
}

func TestAllRefusesAListThatNeverEnds(t *testing.T) {
	e := newCLIEnv(t)
	_, _, err := e.run("prompt", "list", "a1", "--query", "endless", "--all")
	if err == nil || !strings.Contains(err.Error(), "more than 100 pages") {
		t.Fatalf("--all on a list without an end = %v, want the bound named", err)
	}
}

func TestAPageSizeThatIsNotANumberIsRefusedBeforeAnythingIsSent(t *testing.T) {
	e := newCLIEnv(t)
	e.prompts.reset()
	for _, size := range []string{"-1", "x", "1.5"} {
		if _, _, err := e.run("prompt", "list", "a1", "--page-size", size); err == nil || !strings.Contains(err.Error(), "--page-size") {
			t.Errorf("--page-size %s = %v, want a refusal naming the flag", size, err)
		}
	}
	if calls, _, _, _ := e.prompts.snapshot(); len(calls) != 0 {
		t.Fatalf("a bad flag reached the server: %v", calls)
	}
}
