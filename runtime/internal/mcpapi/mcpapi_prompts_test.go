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

// fakePrompts records which RPC the tool reached and with what.
type fakePrompts struct {
	controlplanev1.UnimplementedPromptsServer
	mu       sync.Mutex
	calls    []string
	spec     *controlplanev1.PromptSpec
	expected *int32
	force    bool
	user     string
	version  int32 // the version the stored prompt has; 4 when zero
}

func (f *fakePrompts) called(ctx context.Context, call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	principal, _ := apiidentity.FromContext(ctx)
	f.user = principal.UserID
	f.calls = append(f.calls, call)
}

func (f *fakePrompts) storedVersion() int32 {
	if f.version == 0 {
		return 4
	}
	return f.version
}

func (f *fakePrompts) storedPrompt(id string) *controlplanev1.Prompt {
	args, _ := structpb.NewStruct(map[string]any{"name": "who"})
	schema, _ := structpb.NewStruct(map[string]any{"type": "object"})
	return &controlplanev1.Prompt{
		Id: id, Name: "greeter", Description: "says hi", PromptType: "chat", Scope: "team", Content: "Hi {{who}}", Version: f.storedVersion(), VersionCount: f.storedVersion(),
		Args: []*structpb.Struct{args}, OutputMode: "object", OutputSchema: schema, OutputStrict: true,
	}
}

func (f *fakePrompts) ListPrompts(ctx context.Context, r *controlplanev1.ListPromptsRequest) (*controlplanev1.ListPromptsResponse, error) {
	f.called(ctx, fmt.Sprintf("ListPrompts:%s/%s/%s/%s/%d/%s/%s", r.GetAccountId(), r.GetQuery(), r.GetScope(), r.GetPromptType(), r.GetPageSize(), r.GetPageToken(), r.GetOrderBy()))
	return &controlplanev1.ListPromptsResponse{Prompts: []*controlplanev1.Prompt{f.storedPrompt("p1")}, TotalSize: 1}, nil
}

func (f *fakePrompts) GetPrompt(ctx context.Context, r *controlplanev1.GetPromptRequest) (*controlplanev1.Prompt, error) {
	f.called(ctx, fmt.Sprintf("GetPrompt:%s/%s/%d", r.GetAccountId(), r.GetPromptId(), r.GetVersion()))
	return f.storedPrompt(r.GetPromptId()), nil
}

func (f *fakePrompts) ListPromptVersions(ctx context.Context, r *controlplanev1.ListPromptVersionsRequest) (*controlplanev1.ListPromptVersionsResponse, error) {
	f.called(ctx, "ListPromptVersions:"+r.GetAccountId()+"/"+r.GetPromptId())
	return &controlplanev1.ListPromptVersionsResponse{Versions: []*controlplanev1.PromptVersion{{Id: "v4", Version: 4, IsCurrent: true}}}, nil
}

func (f *fakePrompts) CreatePrompt(ctx context.Context, r *controlplanev1.CreatePromptRequest) (*controlplanev1.SavedPrompt, error) {
	f.called(ctx, "CreatePrompt:"+r.GetAccountId())
	f.mu.Lock()
	f.spec = r.GetSpec()
	f.mu.Unlock()
	return &controlplanev1.SavedPrompt{Prompt: f.storedPrompt("new"), Warnings: []*controlplanev1.ContractProblem{{Pointer: "/a", Message: "w"}}}, nil
}

func (f *fakePrompts) UpdatePrompt(ctx context.Context, r *controlplanev1.UpdatePromptRequest) (*controlplanev1.SavedPrompt, error) {
	f.called(ctx, "UpdatePrompt:"+r.GetAccountId()+"/"+r.GetPromptId())
	f.mu.Lock()
	f.spec, f.expected, f.force = r.GetSpec(), r.ExpectedVersion, r.GetForce()
	f.mu.Unlock()
	return &controlplanev1.SavedPrompt{Prompt: f.storedPrompt(r.GetPromptId())}, nil
}

func (f *fakePrompts) DuplicatePrompt(ctx context.Context, r *controlplanev1.DuplicatePromptRequest) (*controlplanev1.Prompt, error) {
	f.called(ctx, "DuplicatePrompt:"+r.GetAccountId()+"/"+r.GetPromptId())
	return f.storedPrompt("copy"), nil
}

func (f *fakePrompts) DeletePrompt(ctx context.Context, r *controlplanev1.DeletePromptRequest) (*emptypb.Empty, error) {
	f.called(ctx, "DeletePrompt:"+r.GetAccountId()+"/"+r.GetPromptId())
	f.mu.Lock()
	f.expected, f.force = r.ExpectedVersion, r.GetForce()
	f.mu.Unlock()
	return &emptypb.Empty{}, nil
}

func callPromptTool(t *testing.T, h *harness, rpc string, arguments map[string]any) (*mcp.CallToolResult, []string, *controlplanev1.PromptSpec) {
	t.Helper()
	h.prompts.mu.Lock()
	h.prompts.calls, h.prompts.spec = nil, nil
	h.prompts.mu.Unlock()
	result, err := h.connect(t, h.token(nil)).CallTool(context.Background(), &mcp.CallToolParams{Name: AuthoringToolForMethod["Prompts/"+rpc], Arguments: arguments})
	if err != nil {
		t.Fatalf("%s: %v", rpc, err)
	}
	h.prompts.mu.Lock()
	defer h.prompts.mu.Unlock()
	return result, append([]string(nil), h.prompts.calls...), h.prompts.spec
}

func TestEveryPromptToolCallsItsOwnRPCAsTheCaller(t *testing.T) {
	h := newHarness(t)
	for rpc, c := range map[string]struct {
		arguments map[string]any
		want      string
	}{
		"ListPrompts":        {map[string]any{"account_id": "a1", "query": "gre", "scope": "team", "prompt_type": "chat", "page_size": 5, "page_token": "tok", "order_by": "name desc"}, "ListPrompts:a1/gre/team/chat/5/tok/name desc"},
		"GetPrompt":          {map[string]any{"account_id": "a1", "prompt_id": "p1", "version": 3}, "GetPrompt:a1/p1/3"},
		"ListPromptVersions": {map[string]any{"account_id": "a1", "prompt_id": "p1"}, "ListPromptVersions:a1/p1"},
		"CreatePrompt":       {map[string]any{"account_id": "a1", "name": "greeter", "content": "Hi"}, "CreatePrompt:a1"},
		"UpdatePrompt":       {map[string]any{"account_id": "a1", "prompt_id": "p1", "content": "Hello"}, "GetPrompt:a1/p1/0,UpdatePrompt:a1/p1"},
		"DuplicatePrompt":    {map[string]any{"account_id": "a1", "prompt_id": "p1"}, "DuplicatePrompt:a1/p1"},
		"DeletePrompt":       {map[string]any{"account_id": "a1", "prompt_id": "p1"}, "GetPrompt:a1/p1/0,DeletePrompt:a1/p1"},
	} {
		result, calls, _ := callPromptTool(t, h, rpc, c.arguments)
		if result.IsError {
			t.Errorf("%s: the tool reported an error: %+v", rpc, result.Content)
		}
		if strings.Join(calls, ",") != c.want || h.prompts.user != "user-1" {
			t.Errorf("%s reached %v as %q, want [%s] as user-1", rpc, calls, h.prompts.user, c.want)
		}
	}
}

func TestCreatePromptToolSendsTheWholeSpecAndReturnsTheWarnings(t *testing.T) {
	h := newHarness(t)
	result, _, spec := callPromptTool(t, h, "CreatePrompt", map[string]any{
		"account_id": "a1", "name": "greeter", "description": "d", "prompt_type": "chat", "scope": "personal", "content": "Hi {{who}}",
		"args":        []any{map[string]any{"name": "who", "required": true}},
		"messages":    []any{map[string]any{"role": "system"}},
		"features":    map[string]any{"hasRequestContext": true},
		"output_mode": "object", "output_schema": map[string]any{"type": "object"}, "output_enum_values": []any{"a"},
		"output_examples": []any{map[string]any{"x": 1}}, "output_strict": false,
	})
	if result.IsError {
		t.Fatalf("create_prompt: %+v", result.Content)
	}
	if spec == nil || spec.GetName() != "greeter" || spec.GetScope() != "personal" || spec.GetPromptType() != "chat" || len(spec.GetArgs()) != 1 ||
		len(spec.GetMessages().GetValues()) != 1 || spec.GetFeatures().AsMap()["hasRequestContext"] == nil || spec.GetOutputMode() != "object" ||
		spec.GetOutputSchema().AsMap()["type"] != "object" || len(spec.GetOutputExamples().GetValues()) != 1 || spec.OutputStrict == nil || spec.GetOutputStrict() {
		t.Fatalf("spec sent = %v", spec)
	}
	if text := fmt.Sprint(result.StructuredContent); !strings.Contains(text, "warnings") {
		t.Fatalf("the result does not carry the warnings: %s", text)
	}
}

// The prototype's update-prompt changes what it is told to and keeps the rest, including the stored output
// contract; the REST body is a full spec, so the tool reads the prompt first.
func TestUpdatePromptToolKeepsWhatItIsNotToldToChange(t *testing.T) {
	h := newHarness(t)
	_, _, spec := callPromptTool(t, h, "UpdatePrompt", map[string]any{"account_id": "a1", "prompt_id": "p1", "content": "Hello {{who}}"})
	if spec == nil || spec.GetContent() != "Hello {{who}}" || spec.GetName() != "greeter" || spec.GetDescription() != "says hi" || spec.GetPromptType() != "chat" ||
		len(spec.GetArgs()) != 1 || spec.GetOutputMode() != "object" || spec.GetOutputSchema().AsMap()["type"] != "object" || !spec.GetOutputStrict() {
		t.Fatalf("a content only update sent %v", spec)
	}
	if h.prompts.expected == nil || *h.prompts.expected != 4 || h.prompts.force {
		t.Fatalf("the update was built on version %v, force %v; want the version just read (4) and no force", h.prompts.expected, h.prompts.force)
	}
}

func TestUpdatePromptToolTakesAnExpectedVersionAndForce(t *testing.T) {
	h := newHarness(t)
	callPromptTool(t, h, "UpdatePrompt", map[string]any{"account_id": "a1", "prompt_id": "p1", "name": "greeter-2", "expected_version": 2})
	if h.prompts.expected == nil || *h.prompts.expected != 2 || h.prompts.force {
		t.Fatalf("expected %v force %v, want the version the caller named", h.prompts.expected, h.prompts.force)
	}
	callPromptTool(t, h, "UpdatePrompt", map[string]any{"account_id": "a1", "prompt_id": "p1", "name": "greeter-2", "force": true})
	if !h.prompts.force {
		t.Fatal("force was not passed")
	}
}

func TestUpdatePromptToolRefusesAModeSwitchThatWouldInventAContract(t *testing.T) {
	h := newHarness(t)
	result, calls, _ := callPromptTool(t, h, "UpdatePrompt", map[string]any{"account_id": "a1", "prompt_id": "p1", "output_mode": "array"})
	if !result.IsError {
		t.Fatalf("object -> array without a schema was accepted: %+v", result.StructuredContent)
	}
	if text := result.Content[0].(*mcp.TextContent).Text; !strings.Contains(text, "output_schema") {
		t.Fatalf("the refusal does not name output_schema: %s", text)
	}
	for _, call := range calls {
		if strings.HasPrefix(call, "UpdatePrompt") {
			t.Fatalf("a refused update reached the service: %v", calls)
		}
	}
}

func TestDeletePromptToolIsMarkedDestructive(t *testing.T) {
	h := newHarness(t)
	listed, err := h.connect(t, h.token(nil)).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range listed.Tools {
		if tool.Name == AuthoringToolForMethod["Prompts/DeletePrompt"] && (tool.Annotations == nil || tool.Annotations.DestructiveHint == nil || !*tool.Annotations.DestructiveHint) {
			t.Error("delete_prompt is not marked destructive")
		}
	}
}

func TestDeletePromptToolNamesTheVersionItReadOrTheOneGivenOrForces(t *testing.T) {
	h := newHarness(t)
	callPromptTool(t, h, "DeletePrompt", map[string]any{"account_id": "a1", "prompt_id": "p1"})
	if h.prompts.expected == nil || *h.prompts.expected != 4 || h.prompts.force {
		t.Fatalf("a delete that names nothing: expected = %v, force = %v; want the version it read", h.prompts.expected, h.prompts.force)
	}
	callPromptTool(t, h, "DeletePrompt", map[string]any{"account_id": "a1", "prompt_id": "p1", "expected_version": 2})
	if h.prompts.expected == nil || *h.prompts.expected != 2 {
		t.Fatalf("a delete that names version 2: expected = %v", h.prompts.expected)
	}
	_, calls, _ := callPromptTool(t, h, "DeletePrompt", map[string]any{"account_id": "a1", "prompt_id": "p1", "force": true})
	if !h.prompts.force || strings.Join(calls, ",") != "DeletePrompt:a1/p1" {
		t.Fatalf("a forced delete reached %v with force %v: it needs no read", calls, h.prompts.force)
	}
}

// A prompt has no credential: no tool of the Prompts service takes anything that looks like one.
func TestNoPromptToolTakesACredential(t *testing.T) {
	h := newHarness(t)
	listed, err := h.connect(t, h.token(nil)).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	mine := map[string]bool{}
	for rpc, tool := range AuthoringToolForMethod {
		if strings.HasPrefix(rpc, "Prompts/") {
			mine[tool] = true
		}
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
				t.Errorf("%s takes %q: a prompt has no credential", tool.Name, bad)
			}
		}
	}
}
