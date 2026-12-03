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
	"google.golang.org/protobuf/types/known/timestamppb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiidentity"
)

// fakeModels records which RPC the tool reached and with what.
type fakeModels struct {
	controlplanev1.UnimplementedModelsServer
	mu      sync.Mutex
	calls   []string
	spec    *controlplanev1.ModelSpec
	user    string
	expect  *int32
	force   bool
	version int32 // the version the stored model has
}

func (f *fakeModels) called(ctx context.Context, call string, spec *controlplanev1.ModelSpec, expect *int32, force bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	principal, _ := apiidentity.FromContext(ctx)
	f.user = principal.UserID
	f.calls = append(f.calls, call)
	f.spec, f.expect, f.force = spec, expect, force
}

func (f *fakeModels) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls, f.spec, f.expect, f.force = nil, nil, nil, false
}

func (f *fakeModels) storedVersion() int32 {
	if f.version == 0 {
		return 3
	}
	return f.version
}

func (f *fakeModels) model(id string) *controlplanev1.Model {
	cfg, _ := structpb.NewStruct(map[string]any{"baseURL": "https://stored.test"})
	window, out := int32(1000), int32(200)
	return &controlplanev1.Model{
		Id: id, Name: "gpt", ModelType: "chat", Provider: "openai", ProviderModelId: "gpt-4.1", AuthStrategy: "api_key",
		AuthConfig: cfg, Labels: map[string]string{"team": "a"}, ContextWindow: &window, MaxOutputTokens: &out,
		Capabilities: []string{"vision"}, HasCredential: true, Version: f.storedVersion(), SecretRef: "secret://models/" + id,
	}
}

func (f *fakeModels) ListModels(ctx context.Context, r *controlplanev1.ListModelsRequest) (*controlplanev1.ListModelsResponse, error) {
	f.called(ctx, fmt.Sprintf("ListModels:%s/%v", r.GetAccountId(), r.GetIncludeArchived()), nil, nil, false)
	return &controlplanev1.ListModelsResponse{Models: []*controlplanev1.Model{f.model("m1")}}, nil
}

func (f *fakeModels) GetModel(ctx context.Context, r *controlplanev1.GetModelRequest) (*controlplanev1.Model, error) {
	f.called(ctx, "GetModel:"+r.GetAccountId()+"/"+r.GetModelId(), nil, nil, false)
	return f.model(r.GetModelId()), nil
}

func (f *fakeModels) CreateModel(ctx context.Context, r *controlplanev1.CreateModelRequest) (*controlplanev1.Model, error) {
	f.called(ctx, "CreateModel:"+r.GetAccountId(), r.GetSpec(), nil, false)
	return f.model("new"), nil
}

func (f *fakeModels) UpdateModel(ctx context.Context, r *controlplanev1.UpdateModelRequest) (*controlplanev1.Model, error) {
	f.called(ctx, "UpdateModel:"+r.GetAccountId()+"/"+r.GetModelId(), r.GetSpec(), r.ExpectedVersion, r.GetForce())
	return f.model(r.GetModelId()), nil
}

func (f *fakeModels) ArchiveModel(ctx context.Context, r *controlplanev1.ArchiveModelRequest) (*controlplanev1.Model, error) {
	f.called(ctx, "ArchiveModel:"+r.GetAccountId()+"/"+r.GetModelId(), nil, r.ExpectedVersion, r.GetForce())
	return f.model(r.GetModelId()), nil
}

func (f *fakeModels) UnarchiveModel(ctx context.Context, r *controlplanev1.UnarchiveModelRequest) (*controlplanev1.Model, error) {
	f.called(ctx, "UnarchiveModel:"+r.GetAccountId()+"/"+r.GetModelId(), nil, r.ExpectedVersion, r.GetForce())
	return f.model(r.GetModelId()), nil
}

func (f *fakeModels) DeleteModel(ctx context.Context, r *controlplanev1.DeleteModelRequest) (*emptypb.Empty, error) {
	f.called(ctx, "DeleteModel:"+r.GetAccountId()+"/"+r.GetModelId(), nil, r.ExpectedVersion, r.GetForce())
	return &emptypb.Empty{}, nil
}

func (f *fakeModels) CreateModelCredentialLink(ctx context.Context, r *controlplanev1.CreateModelCredentialLinkRequest) (*controlplanev1.ModelCredentialLink, error) {
	f.called(ctx, "CreateModelCredentialLink:"+r.GetAccountId()+"/"+r.GetModelId(), nil, nil, false)
	return &controlplanev1.ModelCredentialLink{
		SecretRef: "secret://models/" + r.GetModelId(), Url: "https://robotelos.test/api/v1/credential-links/one-time-token",
		ExpiresAt: timestamppb.Now(),
	}, nil
}

func (h *harness) call(t *testing.T, tool string, arguments map[string]any) *mcp.CallToolResult {
	t.Helper()
	result, err := h.connect(t, h.token(nil)).CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: arguments})
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	return result
}

func (f *fakeModels) seen() (calls []string, spec *controlplanev1.ModelSpec, expect *int32, force bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...), f.spec, f.expect, f.force
}

func TestEveryModelToolCallsItsOwnRPCWithTheCallersArguments(t *testing.T) {
	h := newHarness(t)
	session := h.connect(t, h.token(nil))
	spec := map[string]any{
		"account_id": "a1", "name": "gpt", "model_type": "chat", "provider": "openai", "provider_model_id": "gpt-4.1",
		"auth_strategy": "api_key", "auth_config": map[string]any{"baseURL": "https://x.test"}, "labels": map[string]any{"k": "v"},
		"context_window": 1000, "max_output_tokens": 200, "capabilities": []any{"vision"},
	}
	update := map[string]any{"model_id": "m1"}
	maps.Copy(update, spec)
	ref := map[string]any{"account_id": "a1", "model_id": "m1"}
	tests := map[string]struct {
		arguments map[string]any
		want      string
	}{
		"Models/ListModels":                {map[string]any{"account_id": "a1", "include_archived": true}, "ListModels:a1/true"},
		"Models/GetModel":                  {ref, "GetModel:a1/m1"},
		"Models/CreateModel":               {spec, "CreateModel:a1"},
		"Models/UpdateModel":               {update, "GetModel:a1/m1,UpdateModel:a1/m1"},
		"Models/ArchiveModel":              {ref, "GetModel:a1/m1,ArchiveModel:a1/m1"},
		"Models/UnarchiveModel":            {ref, "GetModel:a1/m1,UnarchiveModel:a1/m1"},
		"Models/DeleteModel":               {ref, "GetModel:a1/m1,DeleteModel:a1/m1"},
		"Models/CreateModelCredentialLink": {ref, "CreateModelCredentialLink:a1/m1"},
	}
	for rpc, test := range tests {
		tool := AuthoringToolForMethod[rpc]
		if tool == "" {
			t.Fatalf("%s has no tool", rpc)
		}
		h.models.reset()
		result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: test.arguments})
		if err != nil || result.IsError {
			t.Fatalf("%s: %+v, %v", tool, result, err)
		}
		got, gotSpec, _, _ := h.models.seen()
		if strings.Join(got, ",") != test.want || h.models.user != "user-1" {
			t.Errorf("tool %s reached %v as %q, want [%s] as user-1", tool, got, h.models.user, test.want)
		}
		if rpc == "Models/CreateModel" || rpc == "Models/UpdateModel" {
			if gotSpec == nil || gotSpec.GetName() != "gpt" || gotSpec.GetProviderModelId() != "gpt-4.1" || gotSpec.GetContextWindow() != 1000 ||
				gotSpec.GetMaxOutputTokens() != 200 || gotSpec.GetLabels()["k"] != "v" ||
				gotSpec.GetAuthConfig().AsMap()["baseURL"] != "https://x.test" || len(gotSpec.GetCapabilities()) != 1 {
				t.Errorf("tool %s sent the spec %v", tool, gotSpec)
			}
		}
	}
}

func TestDeleteModelToolIsMarkedDestructiveAndNoToolReturnsACredential(t *testing.T) {
	h := newHarness(t)
	session := h.connect(t, h.token(nil))
	listed, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range listed.Tools {
		if tool.Name == AuthoringToolForMethod["Models/DeleteModel"] && (tool.Annotations == nil || tool.Annotations.DestructiveHint == nil || !*tool.Annotations.DestructiveHint) {
			t.Error("delete_model is not marked destructive")
		}
	}
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: AuthoringToolForMethod["Models/GetModel"], Arguments: map[string]any{"account_id": "a", "model_id": "m"}})
	if err != nil || result.IsError {
		t.Fatalf("get_model: %+v, %v", result, err)
	}
	raw, _ := json.Marshal(result.StructuredContent)
	if !strings.Contains(string(raw), `"hasCredential":true`) || !strings.Contains(string(raw), `"secretRef":"secret://models/m"`) {
		t.Errorf("get_model output must say whether a credential exists and give its reference: %s", raw)
	}
}

// The value of a credential must never enter a language model's context: no tool takes one. The input schemas are the
// contract, and the server rejects an argument that is not in them, so a model that tries to pass a value gets an error
// and the service never sees it.
func TestNoModelToolTakesACredentialValue(t *testing.T) {
	h := newHarness(t)
	session := h.connect(t, h.token(nil))
	listed, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, tool := range listed.Tools {
		if !strings.Contains(tool.Name, "model") {
			continue
		}
		checked++
		raw, _ := json.Marshal(tool.InputSchema)
		var schema struct {
			Properties map[string]any `json:"properties"`
		}
		_ = json.Unmarshal(raw, &schema)
		for name := range schema.Properties {
			for _, bad := range []string{"credential", "secret", "password", "api_key", "token", "value"} {
				// max_output_tokens is a limit, not a token, and a page token names a position in a list.
				if strings.Contains(name, bad) && name != "max_output_tokens" && name != "page_token" {
					t.Errorf("tool %s takes %q, which could carry a credential value", tool.Name, name)
				}
			}
		}
	}
	if checked < 8 {
		t.Fatalf("only %d model tools found", checked)
	}
	for _, tool := range []string{"create_model", "update_model", "set_model_credential"} {
		h.models.reset()
		args := map[string]any{"account_id": "a1", "model_id": "m1", "name": "gpt", "provider": "openai", "provider_model_id": "x", "auth_strategy": "api_key", "credential": "sk-live-1"}
		result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
		if err == nil && !result.IsError {
			t.Errorf("%s accepted a credential argument", tool)
		}
		if calls, spec, _, _ := h.models.seen(); len(calls) != 0 || spec != nil {
			t.Errorf("%s with a credential argument reached the service: %v", tool, calls)
		}
	}
}

func TestSetModelCredentialReturnsTheReferenceAndAOneTimeLinkAndNothingSecret(t *testing.T) {
	h := newHarness(t)
	result := h.call(t, AuthoringToolForMethod["Models/CreateModelCredentialLink"], map[string]any{"account_id": "a1", "model_id": "m1"})
	if result.IsError {
		t.Fatalf("set_model_credential: %+v", result)
	}
	raw, _ := json.Marshal(result.StructuredContent)
	var out struct {
		SecretRef string `json:"secretRef"`
		URL       string `json:"url"`
		ExpiresAt string `json:"expiresAt"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.SecretRef != "secret://models/m1" || !strings.HasPrefix(out.URL, "https://robotelos.test/api/v1/credential-links/") || out.ExpiresAt == "" {
		t.Fatalf("the tool returned %s", raw)
	}
	listed, err := h.connect(t, h.token(nil)).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range listed.Tools {
		if tool.Name != "set_model_credential" {
			continue
		}
		for _, want := range []string{"one-time", "person", "never"} {
			if !strings.Contains(strings.ToLower(tool.Description), want) {
				t.Errorf("the description of set_model_credential does not say %q: %s", want, tool.Description)
			}
		}
	}
}

func updateWith(t *testing.T, h *harness, arguments map[string]any) (*controlplanev1.ModelSpec, *int32, bool) {
	t.Helper()
	arguments["account_id"], arguments["model_id"] = "a1", "m1"
	h.models.reset()
	result := h.call(t, AuthoringToolForMethod["Models/UpdateModel"], arguments)
	if result.IsError {
		t.Fatalf("update_model: %+v", result)
	}
	_, spec, expect, force := h.models.seen()
	if spec == nil {
		t.Fatal("no UpdateModel reached the service")
	}
	return spec, expect, force
}

// The prototype's update-ai-model changes what it is told to and nothing else ("does not clobber declared
// metadata on an unrelated update"). The REST body is a full spec, so the tool reads the model first.
func TestUpdateModelToolChangesOnlyWhatItIsToldTo(t *testing.T) {
	h := newHarness(t)
	spec, expect, force := updateWith(t, h, map[string]any{"name": "renamed"})
	if spec.GetName() != "renamed" || spec.GetProvider() != "openai" || spec.GetProviderModelId() != "gpt-4.1" || spec.GetAuthStrategy() != "api_key" ||
		spec.GetModelType() != "chat" || spec.GetContextWindow() != 1000 || spec.GetMaxOutputTokens() != 200 ||
		strings.Join(spec.GetCapabilities(), ",") != "vision" || spec.GetLabels()["team"] != "a" ||
		spec.GetAuthConfig().AsMap()["baseURL"] != "https://stored.test" {
		t.Fatalf("an update of the name alone sent %v", spec)
	}
	// The change was built on what the tool just read, so it names that version.
	if expect == nil || *expect != 3 || force {
		t.Fatalf("expected version = %v, force = %v; want the stored version 3 and no force", expect, force)
	}
}

func TestUpdateModelToolNamesTheVersionTheModelSawOrForces(t *testing.T) {
	h := newHarness(t)
	_, expect, force := updateWith(t, h, map[string]any{"name": "renamed", "expected_version": 2})
	if expect == nil || *expect != 2 || force {
		t.Fatalf("a named version: expected = %v, force = %v", expect, force)
	}
	_, expect, force = updateWith(t, h, map[string]any{"name": "renamed", "expected_version": 2, "force": true})
	if expect == nil || *expect != 2 || !force {
		t.Fatalf("a forced update: expected = %v, force = %v", expect, force)
	}
	_, expect, force = updateWith(t, h, map[string]any{"name": "renamed", "force": true})
	if !force {
		t.Fatalf("force was not passed: expected = %v, force = %v", expect, force)
	}
}

func TestArchiveUnarchiveAndDeleteToolsNameTheVersionTheyReadOrTheOneGivenOrForce(t *testing.T) {
	h := newHarness(t)
	for _, rpc := range []string{"Models/ArchiveModel", "Models/UnarchiveModel", "Models/DeleteModel"} {
		tool := AuthoringToolForMethod[rpc]
		h.models.reset()
		if r := h.call(t, tool, map[string]any{"account_id": "a1", "model_id": "m1"}); r.IsError {
			t.Fatalf("%s: %+v", tool, r)
		}
		if _, _, expect, force := h.models.seen(); expect == nil || *expect != 3 || force {
			t.Errorf("%s with nothing named: expected = %v, force = %v; want the version it read", tool, expect, force)
		}
		h.models.reset()
		h.call(t, tool, map[string]any{"account_id": "a1", "model_id": "m1", "expected_version": 1})
		if _, _, expect, _ := h.models.seen(); expect == nil || *expect != 1 {
			t.Errorf("%s with a version named: expected = %v", tool, expect)
		}
		h.models.reset()
		h.call(t, tool, map[string]any{"account_id": "a1", "model_id": "m1", "force": true})
		if _, _, _, force := h.models.seen(); !force {
			t.Errorf("%s with force: force = %v", tool, force)
		}
	}
}

func TestUpdateModelToolReplacesWhatIsGivenAndZeroClearsALimit(t *testing.T) {
	h := newHarness(t)
	spec, _, _ := updateWith(t, h, map[string]any{
		"capabilities": []any{"pdf", "streaming"}, "labels": map[string]any{"env": "prod"},
		"auth_config": map[string]any{"baseURL": "https://new.test"}, "context_window": 0,
	})
	if strings.Join(spec.GetCapabilities(), ",") != "pdf,streaming" || len(spec.GetLabels()) != 1 || spec.GetLabels()["env"] != "prod" ||
		spec.GetAuthConfig().AsMap()["baseURL"] != "https://new.test" {
		t.Fatalf("given fields were not replaced: %v", spec)
	}
	if spec.ContextWindow != nil {
		t.Fatalf("a context window of 0 must clear the limit, got %d", spec.GetContextWindow())
	}
	if spec.GetMaxOutputTokens() != 200 {
		t.Fatalf("a field that was not mentioned changed: %d", spec.GetMaxOutputTokens())
	}
}

func TestUpdateModelToolEmptyListsClearCapabilitiesAndLabels(t *testing.T) {
	h := newHarness(t)
	spec, _, _ := updateWith(t, h, map[string]any{"capabilities": []any{}, "labels": map[string]any{}})
	if len(spec.GetCapabilities()) != 0 || len(spec.GetLabels()) != 0 {
		t.Fatalf("empty lists must clear capabilities and labels, got %v", spec)
	}
}

func TestCreateModelToolPassesAnOllamaModelWithNoCredentialAndTheSchemaNamesThem(t *testing.T) {
	h := newHarness(t)
	session := h.connect(t, h.token(nil))
	h.models.reset()
	result := h.call(t, AuthoringToolForMethod["Models/CreateModel"], map[string]any{
		"account_id": "a1", "name": "local", "provider": "ollama", "provider_model_id": "llama3", "auth_strategy": "none",
	})
	if result.IsError {
		t.Fatalf("create_model: %+v", result)
	}
	if _, spec, _, _ := h.models.seen(); spec == nil || spec.GetProvider() != "ollama" || spec.GetAuthStrategy() != "none" || len(spec.GetAuthConfig().AsMap()) != 0 {
		t.Fatalf("the service saw %v, want ollama/none with no auth config", spec)
	}
	listed, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range listed.Tools {
		raw, _ := json.Marshal(tool.InputSchema)
		switch tool.Name {
		case "create_model", "update_model":
			if !strings.Contains(string(raw), "ollama") || !strings.Contains(string(raw), "none") {
				t.Errorf("the schema of %s does not name ollama and none: %s", tool.Name, raw)
			}
		case "set_model_credential":
			if !strings.Contains(tool.Description, "auth_strategy none") {
				t.Errorf("set_model_credential does not say a none model takes no credential: %s", tool.Description)
			}
		}
	}
}
