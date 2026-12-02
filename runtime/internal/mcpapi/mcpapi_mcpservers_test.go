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
	"google.golang.org/protobuf/types/known/timestamppb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiidentity"
)

// fakeMcpServers records which RPC the tool reached and with what.
type fakeMcpServers struct {
	controlplanev1.UnimplementedMcpServersServer
	mu       sync.Mutex
	calls    []string
	spec     *controlplanev1.McpServerSpec
	binding  *controlplanev1.McpBindingSpec
	envSeen  string
	expected *int32
	force    bool
	confirm  bool
	args     map[string]any
	user     string
}

func (f *fakeMcpServers) called(ctx context.Context, call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	principal, _ := apiidentity.FromContext(ctx)
	f.user = principal.UserID
	f.calls = append(f.calls, call)
}

func (f *fakeMcpServers) change(spec *controlplanev1.McpServerSpec, expected *int32, force bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.spec, f.expected, f.force = spec, expected, force
}

func storedMcpServer(id string) *controlplanev1.McpServer {
	return &controlplanev1.McpServer{
		Id: id, Name: "weather", Title: "Weather", Description: "forecasts", Transport: "streamable_http",
		AuthType: "api_key", AuthConfig: map[string]string{"header": "X-Key"}, ForwardUserToken: true, Version: 6, Environments: []string{"dev"},
	}
}

func storedMcpBinding(serverID, environment string) *controlplanev1.McpBinding {
	return &controlplanev1.McpBinding{
		Id: "b-" + environment, ServerId: serverID, Environment: environment, Url: "https://mcp.example.test/mcp", HasCredential: true, Version: 3,
		SecretRef: "secret://mcp-bindings/b-" + environment, Status: "healthy",
	}
}

func (f *fakeMcpServers) ListMcpServers(ctx context.Context, r *controlplanev1.ListMcpServersRequest) (*controlplanev1.ListMcpServersResponse, error) {
	f.called(ctx, fmt.Sprintf("ListMcpServers:%s/%v", r.GetAccountId(), r.GetIncludeArchived()))
	return &controlplanev1.ListMcpServersResponse{Servers: []*controlplanev1.McpServer{storedMcpServer("s1")}}, nil
}

func (f *fakeMcpServers) GetMcpServer(ctx context.Context, r *controlplanev1.GetMcpServerRequest) (*controlplanev1.McpServer, error) {
	f.called(ctx, "GetMcpServer:"+r.GetAccountId()+"/"+r.GetServerId())
	return storedMcpServer(r.GetServerId()), nil
}

func (f *fakeMcpServers) CreateMcpServer(ctx context.Context, r *controlplanev1.CreateMcpServerRequest) (*controlplanev1.McpServer, error) {
	f.called(ctx, "CreateMcpServer:"+r.GetAccountId())
	f.change(r.GetSpec(), nil, false)
	f.mu.Lock()
	f.binding = r.GetInitialBinding()
	f.mu.Unlock()
	return storedMcpServer("new"), nil
}

func (f *fakeMcpServers) UpdateMcpServer(ctx context.Context, r *controlplanev1.UpdateMcpServerRequest) (*controlplanev1.McpServer, error) {
	f.called(ctx, "UpdateMcpServer:"+r.GetAccountId()+"/"+r.GetServerId())
	f.change(r.GetSpec(), r.ExpectedVersion, r.GetForce())
	return storedMcpServer(r.GetServerId()), nil
}

func (f *fakeMcpServers) ArchiveMcpServer(ctx context.Context, r *controlplanev1.ArchiveMcpServerRequest) (*controlplanev1.McpServer, error) {
	f.called(ctx, "ArchiveMcpServer:"+r.GetAccountId()+"/"+r.GetServerId())
	f.change(nil, r.ExpectedVersion, r.GetForce())
	return storedMcpServer(r.GetServerId()), nil
}

func (f *fakeMcpServers) UnarchiveMcpServer(ctx context.Context, r *controlplanev1.UnarchiveMcpServerRequest) (*controlplanev1.McpServer, error) {
	f.called(ctx, "UnarchiveMcpServer:"+r.GetAccountId()+"/"+r.GetServerId())
	f.change(nil, r.ExpectedVersion, r.GetForce())
	return storedMcpServer(r.GetServerId()), nil
}

func (f *fakeMcpServers) DeleteMcpServer(ctx context.Context, r *controlplanev1.DeleteMcpServerRequest) (*emptypb.Empty, error) {
	f.called(ctx, "DeleteMcpServer:"+r.GetAccountId()+"/"+r.GetServerId())
	f.change(nil, r.ExpectedVersion, r.GetForce())
	return &emptypb.Empty{}, nil
}

func (f *fakeMcpServers) SyncMcpServerTools(ctx context.Context, r *controlplanev1.SyncMcpServerToolsRequest) (*controlplanev1.ListMcpToolsResponse, error) {
	f.called(ctx, "SyncMcpServerTools:"+r.GetAccountId()+"/"+r.GetServerId()+"/"+r.GetEnvironment())
	return &controlplanev1.ListMcpToolsResponse{Tools: []*controlplanev1.McpTool{{Id: "t1", Name: "forecast"}}}, nil
}

func (f *fakeMcpServers) CheckMcpServerHealth(ctx context.Context, r *controlplanev1.CheckMcpServerHealthRequest) (*controlplanev1.McpBinding, error) {
	f.called(ctx, "CheckMcpServerHealth:"+r.GetAccountId()+"/"+r.GetServerId()+"/"+r.GetEnvironment())
	return storedMcpBinding(r.GetServerId(), "dev"), nil
}

func (f *fakeMcpServers) ListMcpBindings(ctx context.Context, r *controlplanev1.ListMcpBindingsRequest) (*controlplanev1.ListMcpBindingsResponse, error) {
	f.called(ctx, "ListMcpBindings:"+r.GetAccountId()+"/"+r.GetServerId())
	return &controlplanev1.ListMcpBindingsResponse{Bindings: []*controlplanev1.McpBinding{storedMcpBinding(r.GetServerId(), "dev")}}, nil
}

func (f *fakeMcpServers) GetMcpBinding(ctx context.Context, r *controlplanev1.GetMcpBindingRequest) (*controlplanev1.McpBinding, error) {
	f.called(ctx, "GetMcpBinding:"+r.GetAccountId()+"/"+r.GetServerId()+"/"+r.GetEnvironment())
	return storedMcpBinding(r.GetServerId(), r.GetEnvironment()), nil
}

func (f *fakeMcpServers) CreateMcpBinding(ctx context.Context, r *controlplanev1.CreateMcpBindingRequest) (*controlplanev1.McpBinding, error) {
	f.called(ctx, "CreateMcpBinding:"+r.GetAccountId()+"/"+r.GetServerId()+"/"+r.GetBinding().GetEnvironment())
	f.mu.Lock()
	f.binding = r.GetBinding()
	f.mu.Unlock()
	return storedMcpBinding(r.GetServerId(), r.GetBinding().GetEnvironment()), nil
}

func (f *fakeMcpServers) UpdateMcpBinding(ctx context.Context, r *controlplanev1.UpdateMcpBindingRequest) (*controlplanev1.McpBinding, error) {
	f.called(ctx, "UpdateMcpBinding:"+r.GetAccountId()+"/"+r.GetServerId()+"/"+r.GetEnvironment())
	f.change(nil, r.ExpectedVersion, r.GetForce())
	f.mu.Lock()
	f.binding = &controlplanev1.McpBindingSpec{Environment: r.GetEnvironment(), Url: r.GetUrl()}
	f.mu.Unlock()
	return storedMcpBinding(r.GetServerId(), r.GetEnvironment()), nil
}

func (f *fakeMcpServers) DeleteMcpBinding(ctx context.Context, r *controlplanev1.DeleteMcpBindingRequest) (*emptypb.Empty, error) {
	f.called(ctx, "DeleteMcpBinding:"+r.GetAccountId()+"/"+r.GetServerId()+"/"+r.GetEnvironment())
	f.change(nil, r.ExpectedVersion, r.GetForce())
	return &emptypb.Empty{}, nil
}

func (f *fakeMcpServers) ListMcpTools(ctx context.Context, r *controlplanev1.ListMcpToolsRequest) (*controlplanev1.ListMcpToolsResponse, error) {
	f.called(ctx, "ListMcpTools:"+r.GetAccountId()+"/"+r.GetServerId())
	return &controlplanev1.ListMcpToolsResponse{Tools: []*controlplanev1.McpTool{{Id: "t1", Name: "forecast"}}}, nil
}

func (f *fakeMcpServers) GetMcpTool(ctx context.Context, r *controlplanev1.GetMcpToolRequest) (*controlplanev1.McpTool, error) {
	f.called(ctx, "GetMcpTool:"+r.GetAccountId()+"/"+r.GetToolId())
	return &controlplanev1.McpTool{Id: r.GetToolId(), Name: "forecast"}, nil
}

func (f *fakeMcpServers) CallMcpTool(ctx context.Context, r *controlplanev1.CallMcpToolRequest) (*controlplanev1.McpToolCallAttempt, error) {
	f.called(ctx, "CallMcpTool:"+r.GetAccountId()+"/"+r.GetToolId())
	f.mu.Lock()
	f.confirm, f.args, f.envSeen = r.GetConfirm(), r.GetArguments().AsMap(), r.GetEnvironment()
	f.mu.Unlock()
	return &controlplanev1.McpToolCallAttempt{Id: "a1", ToolId: r.GetToolId(), Status: "UNKNOWN"}, nil
}

func (f *fakeMcpServers) CreateMcpBindingCredentialLink(ctx context.Context, r *controlplanev1.CreateMcpBindingCredentialLinkRequest) (*controlplanev1.McpBindingCredentialLink, error) {
	f.called(ctx, "CreateMcpBindingCredentialLink:"+r.GetAccountId()+"/"+r.GetServerId()+"/"+r.GetEnvironment())
	return &controlplanev1.McpBindingCredentialLink{
		SecretRef: "secret://mcp-bindings/b-" + r.GetEnvironment(), Url: "https://robotelos.test/api/v1/credential-links/one-time-token", ExpiresAt: timestamppb.Now(),
	}, nil
}

func (f *fakeMcpServers) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls, f.spec, f.binding, f.envSeen, f.expected, f.force, f.confirm, f.args = nil, nil, nil, "", nil, false, false, nil
}

func callMcpServerTool(t *testing.T, h *harness, rpc string, arguments map[string]any) (*mcp.CallToolResult, []string, *controlplanev1.McpServerSpec) {
	t.Helper()
	h.mcp.reset()
	result, err := h.connect(t, h.token(nil)).CallTool(context.Background(), &mcp.CallToolParams{Name: AuthoringToolForMethod["McpServers/"+rpc], Arguments: arguments})
	if err != nil {
		t.Fatalf("%s: %v", rpc, err)
	}
	h.mcp.mu.Lock()
	defer h.mcp.mu.Unlock()
	return result, append([]string(nil), h.mcp.calls...), h.mcp.spec
}

func TestEveryMcpServerToolCallsItsOwnRPCAsTheCaller(t *testing.T) {
	h := newHarness(t)
	ref := map[string]any{"account_id": "a1", "server_id": "s1"}
	for rpc, c := range map[string]struct {
		arguments map[string]any
		want      string
	}{
		"ListMcpServers":                 {map[string]any{"account_id": "a1", "include_archived": true}, "ListMcpServers:a1/true"},
		"GetMcpServer":                   {ref, "GetMcpServer:a1/s1"},
		"CreateMcpServer":                {map[string]any{"account_id": "a1", "name": "weather", "url": "https://x.test/mcp", "environment": "all"}, "CreateMcpServer:a1"},
		"UpdateMcpServer":                {map[string]any{"account_id": "a1", "server_id": "s1", "title": "New"}, "GetMcpServer:a1/s1,UpdateMcpServer:a1/s1"},
		"ArchiveMcpServer":               {ref, "GetMcpServer:a1/s1,ArchiveMcpServer:a1/s1"},
		"UnarchiveMcpServer":             {ref, "GetMcpServer:a1/s1,UnarchiveMcpServer:a1/s1"},
		"DeleteMcpServer":                {ref, "GetMcpServer:a1/s1,DeleteMcpServer:a1/s1"},
		"SyncMcpServerTools":             {ref, "SyncMcpServerTools:a1/s1/"},
		"CheckMcpServerHealth":           {map[string]any{"account_id": "a1", "server_id": "s1", "environment": "stg"}, "CheckMcpServerHealth:a1/s1/stg"},
		"ListMcpBindings":                {ref, "ListMcpBindings:a1/s1"},
		"GetMcpBinding":                  {map[string]any{"account_id": "a1", "server_id": "s1", "environment": "stg"}, "GetMcpBinding:a1/s1/stg"},
		"CreateMcpBinding":               {map[string]any{"account_id": "a1", "server_id": "s1", "environment": "stg", "url": "https://x.test/mcp"}, "CreateMcpBinding:a1/s1/stg"},
		"UpdateMcpBinding":               {map[string]any{"account_id": "a1", "server_id": "s1", "environment": "stg", "url": "https://y.test/mcp"}, "GetMcpBinding:a1/s1/stg,UpdateMcpBinding:a1/s1/stg"},
		"DeleteMcpBinding":               {map[string]any{"account_id": "a1", "server_id": "s1", "environment": "stg"}, "GetMcpBinding:a1/s1/stg,DeleteMcpBinding:a1/s1/stg"},
		"ListMcpTools":                   {ref, "ListMcpTools:a1/s1"},
		"GetMcpTool":                     {map[string]any{"account_id": "a1", "tool_id": "t1"}, "GetMcpTool:a1/t1"},
		"CallMcpTool":                    {map[string]any{"account_id": "a1", "tool_id": "t1"}, "CallMcpTool:a1/t1"},
		"CreateMcpBindingCredentialLink": {ref, "CreateMcpBindingCredentialLink:a1/s1/dev"},
	} {
		result, calls, _ := callMcpServerTool(t, h, rpc, c.arguments)
		if result.IsError {
			t.Errorf("%s: the tool reported an error: %+v", rpc, result.Content)
		}
		if strings.Join(calls, ",") != c.want || h.mcp.user != "user-1" {
			t.Errorf("%s reached %v as %q, want [%s] as user-1", rpc, calls, h.mcp.user, c.want)
		}
	}
}

func TestCreateMcpServerToolSendsTheWholeSpecTheFirstBindingAndNothingSecret(t *testing.T) {
	h := newHarness(t)
	result, _, spec := callMcpServerTool(t, h, "CreateMcpServer", map[string]any{
		"account_id": "a1", "name": "weather", "title": "W", "description": "d", "url": "https://x.test/mcp", "environment": "stg", "transport": "streamable_http",
		"auth_type": "basic_auth", "auth_config": map[string]any{"username": "u"}, "forward_user_token": true,
	})
	if result.IsError {
		t.Fatalf("create_mcp_server: %+v", result.Content)
	}
	if spec == nil || spec.GetName() != "weather" || spec.GetTransport() != "streamable_http" || spec.GetAuthType() != "basic_auth" ||
		spec.GetAuthConfig()["username"] != "u" || !spec.GetForwardUserToken() || spec.GetTitle() != "W" || spec.GetDescription() != "d" {
		t.Fatalf("spec sent = %v", spec)
	}
	if b := h.mcp.binding; b == nil || b.GetUrl() != "https://x.test/mcp" || b.GetEnvironment() != "stg" {
		t.Fatalf("first binding sent = %v", b)
	}
	// The first binding is required: a server is not created without an address and an environment, and the default
	// binding is named "all".
	for name, args := range map[string]map[string]any{
		"no address":     {"account_id": "a1", "name": "bare", "environment": "dev"},
		"no environment": {"account_id": "a1", "name": "bare", "url": "https://x.test/mcp"},
	} {
		h.mcp.reset()
		result, err := h.connect(t, h.token(nil)).CallTool(context.Background(), &mcp.CallToolParams{Name: AuthoringToolForMethod["McpServers/CreateMcpServer"], Arguments: args})
		if err == nil && !result.IsError {
			t.Errorf("%s: create_mcp_server accepted it", name)
		}
		if h.mcp.binding != nil {
			t.Errorf("%s reached the service with %v", name, h.mcp.binding)
		}
	}
	callMcpServerTool(t, h, "CreateMcpServer", map[string]any{"account_id": "a1", "name": "everywhere", "url": "https://x.test/mcp", "environment": "all"})
	if b := h.mcp.binding; b == nil || b.GetEnvironment() != "all" {
		t.Fatalf("the default binding sent = %v", b)
	}
}

// The update tool changes what it is told to and keeps the rest; the REST body is a full spec, so the tool reads the
// server first.
func TestUpdateMcpServerToolKeepsWhatItIsNotToldToChangeAndBuildsOnTheVersionJustRead(t *testing.T) {
	h := newHarness(t)
	_, _, spec := callMcpServerTool(t, h, "UpdateMcpServer", map[string]any{"account_id": "a1", "server_id": "s1", "title": "New title"})
	if spec == nil || spec.GetTitle() != "New title" || spec.GetName() != "weather" ||
		spec.GetTransport() != "streamable_http" || spec.GetAuthType() != "api_key" || spec.GetAuthConfig()["header"] != "X-Key" ||
		!spec.GetForwardUserToken() || spec.GetDescription() != "forecasts" {
		t.Fatalf("a title only update sent %v", spec)
	}
	if h.mcp.expected == nil || *h.mcp.expected != 6 || h.mcp.force {
		t.Fatalf("built on version %v, force %v; want the version just read (6) and no force", h.mcp.expected, h.mcp.force)
	}
}

func TestUpdateMcpServerToolCanTurnForwardingOffAndTakesVersionAndForce(t *testing.T) {
	h := newHarness(t)
	_, _, spec := callMcpServerTool(t, h, "UpdateMcpServer", map[string]any{"account_id": "a1", "server_id": "s1", "forward_user_token": false, "expected_version": 2})
	if spec.GetForwardUserToken() || h.mcp.expected == nil || *h.mcp.expected != 2 {
		t.Fatalf("spec %v expected %v", spec, h.mcp.expected)
	}
	callMcpServerTool(t, h, "UpdateMcpServer", map[string]any{"account_id": "a1", "server_id": "s1", "title": "x", "force": true})
	if !h.mcp.force || h.mcp.expected != nil {
		t.Fatalf("force %v expected %v; a forced change names no version", h.mcp.force, h.mcp.expected)
	}
}

func TestArchiveAndDeleteToolsNameTheVersionJustReadOrTheOneGiven(t *testing.T) {
	h := newHarness(t)
	for _, rpc := range []string{"ArchiveMcpServer", "UnarchiveMcpServer", "DeleteMcpServer"} {
		callMcpServerTool(t, h, rpc, map[string]any{"account_id": "a1", "server_id": "s1"})
		if h.mcp.expected == nil || *h.mcp.expected != 6 || h.mcp.force {
			t.Errorf("%s built on version %v, force %v; want the version just read", rpc, h.mcp.expected, h.mcp.force)
		}
		callMcpServerTool(t, h, rpc, map[string]any{"account_id": "a1", "server_id": "s1", "expected_version": 4})
		if h.mcp.expected == nil || *h.mcp.expected != 4 {
			t.Errorf("%s ignored the version given: %v", rpc, h.mcp.expected)
		}
		callMcpServerTool(t, h, rpc, map[string]any{"account_id": "a1", "server_id": "s1", "force": true})
		if !h.mcp.force || h.mcp.expected != nil {
			t.Errorf("%s forced: force %v expected %v", rpc, h.mcp.force, h.mcp.expected)
		}
	}
}

func TestBindingToolsNameTheVersionJustReadOrTheOneGivenAndDefaultToDev(t *testing.T) {
	h := newHarness(t)
	for _, rpc := range []string{"UpdateMcpBinding", "DeleteMcpBinding"} {
		args := map[string]any{"account_id": "a1", "server_id": "s1", "environment": "stg", "url": "https://y.test/mcp"}
		callMcpServerTool(t, h, rpc, args)
		if h.mcp.expected == nil || *h.mcp.expected != 3 || h.mcp.force {
			t.Errorf("%s built on version %v, force %v; want the version just read (3)", rpc, h.mcp.expected, h.mcp.force)
		}
		args["expected_version"] = 2
		callMcpServerTool(t, h, rpc, args)
		if h.mcp.expected == nil || *h.mcp.expected != 2 {
			t.Errorf("%s ignored the version given: %v", rpc, h.mcp.expected)
		}
		delete(args, "expected_version")
		args["force"] = true
		callMcpServerTool(t, h, rpc, args)
		if !h.mcp.force || h.mcp.expected != nil {
			t.Errorf("%s forced: force %v expected %v", rpc, h.mcp.force, h.mcp.expected)
		}
	}
	_, calls, _ := callMcpServerTool(t, h, "GetMcpBinding", map[string]any{"account_id": "a1", "server_id": "s1"})
	if strings.Join(calls, ",") != "GetMcpBinding:a1/s1/dev" {
		t.Fatalf("a read without an environment reached %v, want dev", calls)
	}
}

func TestCallMcpToolPassesArgumentsEnvironmentAndConfirmation(t *testing.T) {
	h := newHarness(t)
	callMcpServerTool(t, h, "CallMcpTool", map[string]any{"account_id": "a1", "tool_id": "t1", "arguments": map[string]any{"city": "Bonn"}, "confirm": true, "environment": "stg"})
	if !h.mcp.confirm || h.mcp.args["city"] != "Bonn" || h.mcp.envSeen != "stg" {
		t.Fatalf("confirm %v args %v environment %q", h.mcp.confirm, h.mcp.args, h.mcp.envSeen)
	}
	callMcpServerTool(t, h, "CallMcpTool", map[string]any{"account_id": "a1", "tool_id": "t1"})
	if h.mcp.confirm {
		t.Fatal("a call without confirm must not confirm")
	}
}

func TestMcpServerToolAnnotations(t *testing.T) {
	h := newHarness(t)
	listed, err := h.connect(t, h.token(nil)).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]*mcp.Tool{}
	for _, tool := range listed.Tools {
		byName[tool.Name] = tool
	}
	for _, rpc := range []string{"ListMcpServers", "GetMcpServer", "ListMcpTools", "GetMcpTool"} {
		tool := byName[AuthoringToolForMethod["McpServers/"+rpc]]
		if tool == nil || tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("%s must be offered as read only", rpc)
		}
	}
	del := byName[AuthoringToolForMethod["McpServers/DeleteMcpServer"]]
	if del == nil || del.Annotations == nil || del.Annotations.DestructiveHint == nil || !*del.Annotations.DestructiveHint {
		t.Error("delete_mcp_server is not marked destructive")
	}
	call := byName[AuthoringToolForMethod["McpServers/CallMcpTool"]]
	if call == nil || (call.Annotations != nil && call.Annotations.ReadOnlyHint) {
		t.Error("call_mcp_tool can have an effect and must not be marked read only")
	}
}

// The value of a credential must never enter a language model's context: no tool takes one. The input schemas are the
// contract, and the server rejects an argument that is not in them, so a model that tries to pass a value gets an error
// and the service never sees it.
func TestNoMcpServerToolTakesACredentialValue(t *testing.T) {
	h := newHarness(t)
	session := h.connect(t, h.token(nil))
	listed, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, tool := range listed.Tools {
		if !strings.Contains(tool.Name, "mcp_") {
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
				// forward_user_token is a switch, not a token, and a page token names a position in a list.
				if strings.Contains(name, bad) && name != "forward_user_token" && name != "page_token" {
					t.Errorf("tool %s takes %q, which could carry a credential value", tool.Name, name)
				}
			}
		}
	}
	if checked < 18 {
		t.Fatalf("only %d MCP server tools found", checked)
	}
	for _, rpc := range []string{"CreateMcpServer", "UpdateMcpServer", "CreateMcpBinding", "UpdateMcpBinding", "CreateMcpBindingCredentialLink"} {
		h.mcp.reset()
		args := map[string]any{"account_id": "a1", "server_id": "s1", "name": "weather", "url": "https://x.test/mcp", "secret": "sk-live-1", "credential": "sk-live-1"}
		result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: AuthoringToolForMethod["McpServers/"+rpc], Arguments: args})
		if err == nil && !result.IsError {
			t.Errorf("%s accepted a credential argument", rpc)
		}
		h.mcp.mu.Lock()
		reached := len(h.mcp.calls)
		h.mcp.mu.Unlock()
		if reached != 0 {
			t.Errorf("%s with a credential argument reached the service", rpc)
		}
	}
}

func TestSetMcpBindingCredentialReturnsTheReferenceAndAOneTimeLinkAndNothingSecret(t *testing.T) {
	h := newHarness(t)
	result := h.call(t, AuthoringToolForMethod["McpServers/CreateMcpBindingCredentialLink"], map[string]any{"account_id": "a1", "server_id": "s1"})
	if result.IsError {
		t.Fatalf("set_mcp_binding_credential: %+v", result)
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
	if out.SecretRef != "secret://mcp-bindings/b-dev" || !strings.HasPrefix(out.URL, "https://robotelos.test/api/v1/credential-links/") || out.ExpiresAt == "" {
		t.Fatalf("the tool returned %s", raw)
	}
}

func TestGetMcpBindingSaysWhetherACredentialExistsAndGivesItsReferenceNeverTheValue(t *testing.T) {
	h := newHarness(t)
	result := h.call(t, AuthoringToolForMethod["McpServers/GetMcpBinding"], map[string]any{"account_id": "a1", "server_id": "s1", "environment": "dev"})
	raw, _ := json.Marshal(result.StructuredContent)
	if !strings.Contains(string(raw), `"hasCredential":true`) || !strings.Contains(string(raw), `"secretRef":"secret://mcp-bindings/b-dev"`) {
		t.Errorf("get_mcp_binding must say whether a credential exists and give its reference: %s", raw)
	}
}
