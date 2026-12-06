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
	"google.golang.org/protobuf/types/known/timestamppb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// fakeMcpServers records which RPC a command reached, the spec and the lock it carried.
type fakeMcpServers struct {
	controlplanev1.UnimplementedMcpServersServer
	mu      sync.Mutex
	calls   []string
	spec    *controlplanev1.McpServerSpec
	binding *controlplanev1.McpBindingSpec
	expect  *int32
	force   bool
	confirm bool
	args    map[string]any
	callEnv string
	// hook, when set, answers the three RPCs that skill apply uses (skillapply_test.go).
	hook controlplanev1.McpServersServer
}

func (f *fakeMcpServers) record(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

func (f *fakeMcpServers) change(spec *controlplanev1.McpServerSpec, expect *int32, force bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if spec != nil {
		f.spec = spec
	}
	f.expect, f.force = expect, force
}

func (f *fakeMcpServers) snapshot() ([]string, *controlplanev1.McpServerSpec) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...), f.spec
}

func (f *fakeMcpServers) lock() (*int32, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.expect, f.force
}

func (f *fakeMcpServers) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls, f.spec, f.binding, f.expect, f.force, f.confirm, f.args = nil, nil, nil, nil, false, false, nil
}

func storedMcpServer(id string) *controlplanev1.McpServer {
	return &controlplanev1.McpServer{
		Id: id, Name: "weather", Title: "Weather", Description: "forecasts", Transport: "streamable_http",
		AuthType: "api_key", AuthConfig: map[string]string{"header": "X-Key"}, ForwardUserToken: true,
		Version: 6, ToolCount: 2, Environments: []string{"dev", "stg"}, CreatedAt: timestamppb.Now(), UpdatedAt: timestamppb.Now(),
	}
}

func storedMcpBinding(serverID, environment string) *controlplanev1.McpBinding {
	health := int32(90)
	return &controlplanev1.McpBinding{
		Id: "b-" + environment, ServerId: serverID, Environment: environment, Url: "https://mcp.example.test/mcp", HasCredential: true, Status: "degraded",
		HealthPercentage: &health, Version: 3, SecretRef: "secret://mcp-bindings/b-" + environment, CreatedAt: timestamppb.Now(), UpdatedAt: timestamppb.Now(),
	}
}

func (f *fakeMcpServers) ListMcpBindings(_ context.Context, r *controlplanev1.ListMcpBindingsRequest) (*controlplanev1.ListMcpBindingsResponse, error) {
	f.record("ListMcpBindings:" + r.GetAccountId() + "/" + r.GetServerId())
	return &controlplanev1.ListMcpBindingsResponse{Bindings: []*controlplanev1.McpBinding{storedMcpBinding(r.GetServerId(), "dev")}}, nil
}

func (f *fakeMcpServers) GetMcpBinding(_ context.Context, r *controlplanev1.GetMcpBindingRequest) (*controlplanev1.McpBinding, error) {
	f.record("GetMcpBinding:" + r.GetAccountId() + "/" + r.GetServerId() + "/" + r.GetEnvironment())
	return storedMcpBinding(r.GetServerId(), r.GetEnvironment()), nil
}

func (f *fakeMcpServers) CreateMcpBinding(_ context.Context, r *controlplanev1.CreateMcpBindingRequest) (*controlplanev1.McpBinding, error) {
	f.record("CreateMcpBinding:" + r.GetAccountId() + "/" + r.GetServerId() + "/" + r.GetBinding().GetEnvironment())
	f.mu.Lock()
	f.binding = r.GetBinding()
	f.mu.Unlock()
	return storedMcpBinding(r.GetServerId(), r.GetBinding().GetEnvironment()), nil
}

func (f *fakeMcpServers) UpdateMcpBinding(_ context.Context, r *controlplanev1.UpdateMcpBindingRequest) (*controlplanev1.McpBinding, error) {
	f.record("UpdateMcpBinding:" + r.GetAccountId() + "/" + r.GetServerId() + "/" + r.GetEnvironment())
	f.change(nil, r.ExpectedVersion, r.GetForce())
	f.mu.Lock()
	f.binding = &controlplanev1.McpBindingSpec{Environment: r.GetEnvironment(), Url: r.GetUrl()}
	f.mu.Unlock()
	return storedMcpBinding(r.GetServerId(), r.GetEnvironment()), nil
}

func (f *fakeMcpServers) DeleteMcpBinding(_ context.Context, r *controlplanev1.DeleteMcpBindingRequest) (*emptypb.Empty, error) {
	f.record("DeleteMcpBinding:" + r.GetAccountId() + "/" + r.GetServerId() + "/" + r.GetEnvironment())
	f.change(nil, r.ExpectedVersion, r.GetForce())
	return &emptypb.Empty{}, nil
}

func (f *fakeMcpServers) ListMcpServers(ctx context.Context, r *controlplanev1.ListMcpServersRequest) (*controlplanev1.ListMcpServersResponse, error) {
	if f.hook != nil {
		return f.hook.ListMcpServers(ctx, r)
	}
	f.record(fmt.Sprintf("ListMcpServers:%s/%v", r.GetAccountId(), r.GetIncludeArchived()))
	return &controlplanev1.ListMcpServersResponse{Servers: []*controlplanev1.McpServer{storedMcpServer("s1")}}, nil
}

func (f *fakeMcpServers) GetMcpServer(_ context.Context, r *controlplanev1.GetMcpServerRequest) (*controlplanev1.McpServer, error) {
	f.record("GetMcpServer:" + r.GetAccountId() + "/" + r.GetServerId())
	return storedMcpServer(r.GetServerId()), nil
}

func (f *fakeMcpServers) CreateMcpServer(_ context.Context, r *controlplanev1.CreateMcpServerRequest) (*controlplanev1.McpServer, error) {
	f.record("CreateMcpServer:" + r.GetAccountId())
	f.change(r.GetSpec(), nil, false)
	f.mu.Lock()
	f.binding = r.GetInitialBinding()
	f.mu.Unlock()
	return storedMcpServer("s-new"), nil
}

func (f *fakeMcpServers) UpdateMcpServer(_ context.Context, r *controlplanev1.UpdateMcpServerRequest) (*controlplanev1.McpServer, error) {
	f.record("UpdateMcpServer:" + r.GetAccountId() + "/" + r.GetServerId())
	f.change(r.GetSpec(), r.ExpectedVersion, r.GetForce())
	return storedMcpServer(r.GetServerId()), nil
}

func (f *fakeMcpServers) ArchiveMcpServer(_ context.Context, r *controlplanev1.ArchiveMcpServerRequest) (*controlplanev1.McpServer, error) {
	f.record("ArchiveMcpServer:" + r.GetAccountId() + "/" + r.GetServerId())
	f.change(nil, r.ExpectedVersion, r.GetForce())
	return storedMcpServer(r.GetServerId()), nil
}

func (f *fakeMcpServers) UnarchiveMcpServer(_ context.Context, r *controlplanev1.UnarchiveMcpServerRequest) (*controlplanev1.McpServer, error) {
	f.record("UnarchiveMcpServer:" + r.GetAccountId() + "/" + r.GetServerId())
	f.change(nil, r.ExpectedVersion, r.GetForce())
	return storedMcpServer(r.GetServerId()), nil
}

func (f *fakeMcpServers) DeleteMcpServer(_ context.Context, r *controlplanev1.DeleteMcpServerRequest) (*emptypb.Empty, error) {
	f.record("DeleteMcpServer:" + r.GetAccountId() + "/" + r.GetServerId())
	f.change(nil, r.ExpectedVersion, r.GetForce())
	return &emptypb.Empty{}, nil
}

func (f *fakeMcpServers) SyncMcpServerTools(_ context.Context, r *controlplanev1.SyncMcpServerToolsRequest) (*controlplanev1.ListMcpToolsResponse, error) {
	f.record("SyncMcpServerTools:" + r.GetAccountId() + "/" + r.GetServerId() + "/" + r.GetEnvironment())
	return &controlplanev1.ListMcpToolsResponse{Tools: []*controlplanev1.McpTool{{Id: "t1", Name: "forecast", Version: 2, NeedsApproval: true, Description: "Forecast"}}}, nil
}

func (f *fakeMcpServers) CheckMcpServerHealth(_ context.Context, r *controlplanev1.CheckMcpServerHealthRequest) (*controlplanev1.McpBinding, error) {
	f.record("CheckMcpServerHealth:" + r.GetAccountId() + "/" + r.GetServerId() + "/" + r.GetEnvironment())
	return storedMcpBinding(r.GetServerId(), "dev"), nil
}

func (f *fakeMcpServers) ListMcpTools(ctx context.Context, r *controlplanev1.ListMcpToolsRequest) (*controlplanev1.ListMcpToolsResponse, error) {
	if f.hook != nil {
		return f.hook.ListMcpTools(ctx, r)
	}
	f.record("ListMcpTools:" + r.GetAccountId() + "/" + r.GetServerId())
	return &controlplanev1.ListMcpToolsResponse{Tools: []*controlplanev1.McpTool{{Id: "t1", Name: "forecast", Version: 2, Description: "Forecast"}}}, nil
}

func (f *fakeMcpServers) GetMcpTool(ctx context.Context, r *controlplanev1.GetMcpToolRequest) (*controlplanev1.McpTool, error) {
	if f.hook != nil {
		return f.hook.GetMcpTool(ctx, r)
	}
	f.record("GetMcpTool:" + r.GetAccountId() + "/" + r.GetToolId())
	schema, _ := structpb.NewStruct(map[string]any{"type": "object"})
	return &controlplanev1.McpTool{Id: r.GetToolId(), Name: "forecast", Version: 2, ServerName: "weather", InputSchema: schema}, nil
}

func (f *fakeMcpServers) CallMcpTool(_ context.Context, r *controlplanev1.CallMcpToolRequest) (*controlplanev1.McpToolCallAttempt, error) {
	f.record("CallMcpTool:" + r.GetAccountId() + "/" + r.GetToolId())
	f.mu.Lock()
	f.confirm, f.args = r.GetConfirm(), r.GetArguments().AsMap()
	f.callEnv = r.GetEnvironment()
	f.mu.Unlock()
	return &controlplanev1.McpToolCallAttempt{Id: "a1", ToolId: r.GetToolId(), Status: "UNKNOWN", Error: "the server did not answer in time"}, nil
}

func (f *fakeMcpServers) CreateMcpBindingCredentialLink(_ context.Context, r *controlplanev1.CreateMcpBindingCredentialLinkRequest) (*controlplanev1.McpBindingCredentialLink, error) {
	f.record("CreateMcpBindingCredentialLink:" + r.GetAccountId() + "/" + r.GetServerId() + "/" + r.GetEnvironment())
	return &controlplanev1.McpBindingCredentialLink{
		SecretRef: "secret://mcp-bindings/b-" + r.GetEnvironment(), Url: "https://robotelos.test/api/v1/credential-links/one-time-token", ExpiresAt: timestamppb.Now(),
	}, nil
}

func TestTheMcpServerCommandsAreTheOnesTheRegistryNames(t *testing.T) {
	want := map[string]string{
		"McpServers/ListMcpServers": "mcp-server list", "McpServers/GetMcpServer": "mcp-server show", "McpServers/CreateMcpServer": "mcp-server create",
		"McpServers/UpdateMcpServer": "mcp-server update", "McpServers/ArchiveMcpServer": "mcp-server archive", "McpServers/UnarchiveMcpServer": "mcp-server unarchive",
		"McpServers/DeleteMcpServer": "mcp-server delete", "McpServers/SyncMcpServerTools": "mcp-server sync-tools", "McpServers/CheckMcpServerHealth": "mcp-server check-health",
		"McpServers/ListMcpTools": "mcp-tool list", "McpServers/GetMcpTool": "mcp-tool show", "McpServers/CallMcpTool": "mcp-tool call",
		"McpServers/ListMcpBindings": "mcp-server binding list", "McpServers/GetMcpBinding": "mcp-server binding show",
		"McpServers/CreateMcpBinding": "mcp-server binding create", "McpServers/UpdateMcpBinding": "mcp-server binding update",
		"McpServers/DeleteMcpBinding": "mcp-server binding delete", "McpServers/CreateMcpBindingCredentialLink": "mcp-server binding credential-link",
	}
	for rpc, path := range want {
		if got := platformCommandForMethod[rpc]; got != path {
			t.Errorf("platformCommandForMethod[%s] = %q, want %q", rpc, got, path)
		}
	}
}

func TestEveryMcpServerCommandCallsItsOwnRPC(t *testing.T) {
	e := newCLIEnv(t)
	create := []string{"mcp-server", "create", "a1", "--name", "weather", "--url", "https://x.test/mcp", "--all-environments"}
	for rpc, c := range map[string]struct {
		args []string
		want string
	}{
		"ListMcpServers":                 {[]string{"mcp-server", "list", "a1", "--include-archived"}, "ListMcpServers:a1/true"},
		"GetMcpServer":                   {[]string{"mcp-server", "show", "a1", "s1"}, "GetMcpServer:a1/s1"},
		"CreateMcpServer":                {create, "CreateMcpServer:a1"},
		"ArchiveMcpServer":               {[]string{"mcp-server", "archive", "a1", "s1", "--expected-version", "2"}, "ArchiveMcpServer:a1/s1"},
		"UnarchiveMcpServer":             {[]string{"mcp-server", "unarchive", "a1", "s1", "--force"}, "UnarchiveMcpServer:a1/s1"},
		"DeleteMcpServer":                {[]string{"mcp-server", "delete", "a1", "s1", "--yes", "--force"}, "DeleteMcpServer:a1/s1"},
		"SyncMcpServerTools":             {[]string{"mcp-server", "sync-tools", "a1", "s1", "--environment", "stg"}, "SyncMcpServerTools:a1/s1/stg"},
		"CheckMcpServerHealth":           {[]string{"mcp-server", "check-health", "a1", "s1"}, "CheckMcpServerHealth:a1/s1/"},
		"ListMcpBindings":                {[]string{"mcp-server", "binding", "list", "a1", "s1"}, "ListMcpBindings:a1/s1"},
		"GetMcpBinding":                  {[]string{"mcp-server", "binding", "show", "a1", "s1", "--environment", "stg"}, "GetMcpBinding:a1/s1/stg"},
		"DeleteMcpBinding":               {[]string{"mcp-server", "binding", "delete", "a1", "s1", "--environment", "stg", "--yes", "--force"}, "DeleteMcpBinding:a1/s1/stg"},
		"ListMcpTools":                   {[]string{"mcp-tool", "list", "a1", "s1"}, "ListMcpTools:a1/s1"},
		"GetMcpTool":                     {[]string{"mcp-tool", "show", "a1", "t1"}, "GetMcpTool:a1/t1"},
		"CallMcpTool":                    {[]string{"mcp-tool", "call", "a1", "t1"}, "CallMcpTool:a1/t1"},
		"CreateMcpBindingCredentialLink": {[]string{"mcp-server", "binding", "credential-link", "a1", "s1"}, "CreateMcpBindingCredentialLink:a1/s1/dev"},
	} {
		e.mcp.reset()
		if _, stderr, err := e.run(c.args...); err != nil {
			t.Fatalf("%s: %v (%s)", strings.Join(c.args, " "), err, stderr)
		}
		if got, _ := e.mcp.snapshot(); len(got) != 1 || got[0] != c.want {
			t.Errorf("%s (%s) reached %v, want [%s]", strings.Join(c.args, " "), rpc, got, c.want)
		}
		if want := platformCommandForMethod["McpServers/"+rpc]; !strings.HasPrefix(strings.Join(c.args, " "), want+" ") {
			t.Errorf("platformCommandForMethod[McpServers/%s] = %q, but the test runs %v", rpc, want, c.args)
		}
	}
	// An update reads the stored server, then writes the merged spec on top of the version it read.
	e.mcp.reset()
	if _, stderr, err := e.run("mcp-server", "update", "a1", "s1", "--title", "New"); err != nil {
		t.Fatalf("update: %v (%s)", err, stderr)
	}
	if got, _ := e.mcp.snapshot(); len(got) != 2 || got[0] != "GetMcpServer:a1/s1" || got[1] != "UpdateMcpServer:a1/s1" {
		t.Errorf("update reached %v, want a read then an update", got)
	}
}

func TestAMcpServerChangeNamesTheVersionItReadTheOneGivenOrForces(t *testing.T) {
	e := newCLIEnv(t)
	for _, verb := range []string{"archive", "unarchive", "delete"} {
		base := []string{"mcp-server", verb, "a1", "s1"}
		if verb == "delete" {
			base = append(base, "--yes")
		}
		for name, c := range map[string]struct {
			extra  []string
			expect int32
			force  bool
			reads  bool
		}{
			"nothing named": {nil, 6, false, true},
			"a version":     {[]string{"--expected-version", "7"}, 7, false, false},
			"force":         {[]string{"--force"}, 0, true, false},
		} {
			e.mcp.reset()
			if _, stderr, err := e.run(append(append([]string(nil), base...), c.extra...)...); err != nil {
				t.Fatalf("%s %s: %v (%s)", verb, name, err, stderr)
			}
			calls, _ := e.mcp.snapshot()
			if reads := len(calls) == 2; reads != c.reads {
				t.Errorf("%s with %s: calls %v", verb, name, calls)
			}
			expect, force := e.mcp.lock()
			if force != c.force || (!c.force && (expect == nil || *expect != c.expect)) {
				t.Errorf("%s with %s locked on %v, force %v", verb, name, expect, force)
			}
		}
	}
	e.mcp.reset()
	if _, _, err := e.run("mcp-server", "archive", "a1", "s1", "--expected-version", "two"); err == nil {
		t.Fatal("a version that is no number was accepted")
	}
	if got, _ := e.mcp.snapshot(); len(got) != 0 {
		t.Fatalf("a refused command reached the API: %v", got)
	}
}

func TestCreateMcpServerSendsEveryFlagAndHasNoWayToTakeACredential(t *testing.T) {
	e := newCLIEnv(t)
	args := []string{
		"mcp-server", "create", "a1", "--name", "weather", "--title", "W", "--description", "d", "--url", "https://x.test/mcp", "--environment", "stg", "--transport", "streamable_http",
		"--auth-type", "basic_auth", "--auth-config", "username=u", "--forward-user-token", "true",
	}
	if _, stderr, err := e.run(args...); err != nil {
		t.Fatalf("create: %v (%s)", err, stderr)
	}
	_, spec := e.mcp.snapshot()
	if spec == nil || spec.GetName() != "weather" || spec.GetTitle() != "W" || spec.GetDescription() != "d" ||
		spec.GetTransport() != "streamable_http" || spec.GetAuthType() != "basic_auth" || spec.GetAuthConfig()["username"] != "u" || !spec.GetForwardUserToken() {
		t.Fatalf("spec = %v", spec)
	}
	if b := e.mcp.binding; b == nil || b.GetUrl() != "https://x.test/mcp" || b.GetEnvironment() != "stg" {
		t.Fatalf("first binding = %v", b)
	}
	e.mcp.reset()
	if _, stderr, err := e.run("mcp-server", "create", "a1", "--name", "n", "--url", "https://x.test/mcp", "--all-environments"); err != nil {
		t.Fatalf("create for all environments: %v (%s)", err, stderr)
	}
	if b := e.mcp.binding; b == nil || b.GetEnvironment() != "all" {
		t.Fatalf("the default binding sent = %v", b)
	}
	// Neither a flag with the value nor a source for it: the value goes to the intake with `mcp-server binding set-credential`.
	for _, flag := range []string{"--secret", "--secret-env", "--secret-file", "--credential", "--credential-env", "--api-key", "--password"} {
		e.mcp.reset()
		if _, _, err := e.run("mcp-server", "create", "a1", "--name", "n", flag, "sk-in-history"); err == nil {
			t.Errorf("mcp-server create accepted %s", flag)
		}
		if got, _ := e.mcp.snapshot(); len(got) != 0 {
			t.Errorf("a refused command reached the API: %v", got)
		}
	}
}

func TestUpdateMcpServerKeepsWhatItIsNotToldToChange(t *testing.T) {
	e := newCLIEnv(t)
	e.mcp.reset()
	if _, stderr, err := e.run("mcp-server", "update", "a1", "s1", "--title", "New title", "--forward-user-token", "false"); err != nil {
		t.Fatalf("update: %v (%s)", err, stderr)
	}
	_, spec := e.mcp.snapshot()
	if spec.GetTitle() != "New title" || spec.GetName() != "weather" || spec.GetTransport() != "streamable_http" ||
		spec.GetAuthType() != "api_key" || spec.GetAuthConfig()["header"] != "X-Key" || spec.GetForwardUserToken() || spec.GetDescription() != "forecasts" {
		t.Fatalf("merged spec = %v", spec)
	}
	if expect, force := e.mcp.lock(); expect == nil || *expect != 6 || force {
		t.Fatalf("locked on %v, force %v; want the version it read, 6", expect, force)
	}
	e.mcp.reset()
	if _, stderr, err := e.run("mcp-server", "update", "a1", "s1", "--name", "n", "--expected-version", "2", "--force"); err != nil {
		t.Fatalf("update: %v (%s)", err, stderr)
	}
	if expect, force := e.mcp.lock(); expect == nil || *expect != 2 || !force {
		t.Fatalf("locked on %v, force %v", expect, force)
	}
}

func TestMcpServerUsageErrorsReachNoRPC(t *testing.T) {
	e := newCLIEnv(t)
	e.mcp.reset()
	for _, args := range [][]string{
		{"mcp-server", "delete", "a1", "s1"},
		{"mcp-server", "list"},
		{"mcp-server", "show", "a1"},
		{"mcp-server", "create", "a1"},
		{"mcp-server", "create", "a1", "--url", "https://x.test", "--environment", "dev"},
		{"mcp-server", "create", "a1", "--name", "n", "--environment", "stg"},
		{"mcp-server", "create", "a1", "--name", "n", "--url", "https://x.test"},
		{"mcp-server", "create", "a1", "--name", "n", "--url", "https://x.test", "--environment", "dev", "--all-environments"},
		{"mcp-server", "create", "a1", "--name", "n", "--url", "https://x.test", "--all-environments", "--environment", "dev"},
		{"mcp-server", "binding", "create", "a1", "s1", "--url", "https://x.test"},
		{"mcp-server", "create", "a1", "--name", "n", "--auth-config", "no-equals"},
		{"mcp-server", "create", "a1", "--name", "n", "--forward-user-token", "maybe"},
		{"mcp-server", "update", "a1"},
		{"mcp-server", "binding", "credential-link", "a1"},
		{"mcp-server", "binding", "create", "a1", "s1"},
		{"mcp-server", "binding", "update", "a1", "s1"},
		{"mcp-server", "binding", "delete", "a1", "s1"},
		{"mcp-tool", "call", "a1", "t1", "--arguments", "[1,2]"},
		{"mcp-tool", "call", "a1", "t1", "--arguments", "{}", "--arguments-file", "x.json"},
		{"mcp-server", "bogus", "a1"},
	} {
		if _, _, err := e.run(args...); err == nil {
			t.Errorf("%v: accepted invalid arguments", args)
		}
	}
	if got, _ := e.mcp.snapshot(); len(got) != 0 {
		t.Fatalf("invalid commands reached the API: %v", got)
	}
}

func TestMcpServerOutputIsATableOrTheRESTJSONShapeAndShowsOnlyTheReferenceAndWhetherACredentialExists(t *testing.T) {
	e := newCLIEnv(t)
	list, _, err := e.run("mcp-server", "list", "a1")
	if err != nil || !strings.Contains(list, "weather") || !strings.Contains(list, "dev,stg") {
		t.Fatalf("list = %q, err = %v", list, err)
	}
	text, _, err := e.run("mcp-server", "show", "a1", "s1")
	if err != nil || !strings.Contains(text, "version: 6") || !strings.Contains(text, "bound in: dev, stg") || strings.Contains(text, "https://") {
		t.Fatalf("show = %q, err = %v: a server has no address", text, err)
	}
	raw, _, err := e.run("mcp-server", "binding", "show", "a1", "s1", "--environment", "stg", "-o", "json")
	var body map[string]any
	decodeErr := json.Unmarshal([]byte(raw), &body)
	hasCredential, _ := body["hasCredential"].(bool)
	if err != nil || decodeErr != nil || !hasCredential || body["secretRef"] != "secret://mcp-bindings/b-stg" || body["version"] != float64(3) {
		t.Fatalf("json = %s, err = %v; want the camelCase shape of the REST gateway", raw, err)
	}
	btext, _, err := e.run("mcp-server", "binding", "show", "a1", "s1")
	if err != nil || !strings.Contains(btext, "credential: stored") || !strings.Contains(btext, "secret://mcp-bindings/b-dev") || !strings.Contains(btext, "version: 3") || !strings.Contains(btext, "90%") || !strings.Contains(btext, "https://mcp.example.test/mcp") {
		t.Fatalf("binding show = %q, err = %v", btext, err)
	}
	tools, _, err := e.run("mcp-server", "sync-tools", "a1", "s1")
	if err != nil || !strings.Contains(tools, "forecast") || !strings.Contains(tools, "needs approval") {
		t.Fatalf("sync-tools = %q, err = %v", tools, err)
	}
}

func TestMcpToolCallPassesArgumentsAndConfirmationAndSaysWhenTheOutcomeIsNotKnown(t *testing.T) {
	e := newCLIEnv(t)
	e.mcp.reset()
	out, stderr, err := e.run("mcp-tool", "call", "a1", "t1", "--arguments", `{"city":"Bonn"}`, "--confirm")
	if err != nil {
		t.Fatalf("call: %v (%s)", err, stderr)
	}
	if !e.mcp.confirm || e.mcp.args["city"] != "Bonn" {
		t.Fatalf("confirm %v args %v", e.mcp.confirm, e.mcp.args)
	}
	if !strings.Contains(out, "UNKNOWN") || !strings.Contains(out, "may have run") {
		t.Fatalf("output = %q; an unknown outcome must say that the tool may have run", out)
	}
	file := filepath.Join(t.TempDir(), "args.json")
	if err := os.WriteFile(file, []byte(`{"city":"Köln"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, stderr, err := e.run("mcp-tool", "call", "a1", "t1", "--arguments-file", file); err != nil {
		t.Fatalf("call: %v (%s)", err, stderr)
	}
	if e.mcp.confirm || e.mcp.args["city"] != "Köln" {
		t.Fatalf("confirm %v args %v; a call without --confirm must not confirm", e.mcp.confirm, e.mcp.args)
	}
}

func TestBindingCreateAndUpdateReachTheirRPCsAndUpdateNamesTheVersionItReadTheOneGivenOrForces(t *testing.T) {
	e := newCLIEnv(t)
	e.mcp.reset()
	if _, stderr, err := e.run("mcp-server", "binding", "create", "a1", "s1", "--environment", "prod", "--url", "https://prod.test/mcp"); err != nil {
		t.Fatalf("create: %v (%s)", err, stderr)
	}
	if calls, _ := e.mcp.snapshot(); len(calls) != 1 || calls[0] != "CreateMcpBinding:a1/s1/prod" || e.mcp.binding.GetUrl() != "https://prod.test/mcp" {
		t.Fatalf("a first binding reached %v with %v", calls, e.mcp.binding)
	}
	e.mcp.reset()
	if _, stderr, err := e.run("mcp-server", "binding", "update", "a1", "s1", "--url", "https://new.test/mcp"); err != nil {
		t.Fatalf("update: %v (%s)", err, stderr)
	}
	if calls, _ := e.mcp.snapshot(); len(calls) != 2 || calls[0] != "GetMcpBinding:a1/s1/dev" || calls[1] != "UpdateMcpBinding:a1/s1/dev" {
		t.Fatalf("a change of the address reached %v, want a read then an update in dev", calls)
	}
	if expect, force := e.mcp.lock(); expect == nil || *expect != 3 || force {
		t.Fatalf("locked on %v, force %v; want the version it read, 3", expect, force)
	}
	e.mcp.reset()
	if _, stderr, err := e.run("mcp-server", "binding", "update", "a1", "s1", "--url", "https://new.test/mcp", "--expected-version", "2"); err != nil {
		t.Fatalf("update: %v (%s)", err, stderr)
	}
	if expect, force := e.mcp.lock(); expect == nil || *expect != 2 || force {
		t.Fatalf("locked on %v, force %v; want the version given, 2", expect, force)
	}
	e.mcp.reset()
	if _, stderr, err := e.run("mcp-server", "binding", "update", "a1", "s1", "--url", "https://new.test/mcp", "--force"); err != nil {
		t.Fatalf("update: %v (%s)", err, stderr)
	}
	if calls, _ := e.mcp.snapshot(); len(calls) != 1 {
		t.Fatalf("a forced update read the binding first: %v", calls)
	}
	if expect, force := e.mcp.lock(); expect != nil || !force {
		t.Fatalf("locked on %v, force %v; a forced change names no version", expect, force)
	}
}

func TestSetBindingCredentialSendsTheValueToTheIntakeAtTheReferenceOfTheBinding(t *testing.T) {
	e := newCLIEnv(t)
	e.with(map[string]string{"WEATHER_KEY": "wk-from-env"})
	e.mcp.reset()
	stdout, stderr, err := e.run("mcp-server", "binding", "set-credential", "a1", "s1", "--environment", "stg", "--credential-env", "WEATHER_KEY")
	if err != nil {
		t.Fatalf("set-credential: %v (%s)", err, stderr)
	}
	hits, body := e.intake.seen()
	if len(hits) != 1 || hits[0] != "PUT /api/v1/accounts/a1/credentials/mcp-bindings/b-stg auth=Bearer "+testToken || body != "wk-from-env" {
		t.Fatalf("the intake saw %v with body %q", hits, body)
	}
	if got, _ := e.mcp.snapshot(); len(got) != 1 || got[0] != "GetMcpBinding:a1/s1/stg" {
		t.Fatalf("the command reached %v; it reads the binding for its reference and nothing else", got)
	}
	if strings.Contains(stdout+stderr, "wk-from-env") || !strings.Contains(stdout, "secret://mcp-bindings/b-stg") {
		t.Fatalf("the output repeats the value or lacks the reference: %q %q", stdout, stderr)
	}
	keyFile := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(keyFile, []byte("wk-from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, stderr, err := e.run("mcp-server", "binding", "set-credential", "a1", "s1", "--credential-file", keyFile); err != nil {
		t.Fatalf("set-credential: %v (%s)", err, stderr)
	}
	if _, body := e.intake.seen(); body != "wk-from-file" {
		t.Fatalf("the intake received %q, want the file without its trailing newline", body)
	}
}

func TestSetBindingCredentialRefusesAValueAsAFlagAndASourceThatIsMissing(t *testing.T) {
	e := newCLIEnv(t)
	e.with(map[string]string{"WEATHER_KEY": "wk"})
	for name, extra := range map[string][]string{
		"the value as a flag": {"--credential", "sk-in-history"},
		"no source":           nil,
		"unset variable":      {"--credential-env", "NOT_SET"},
	} {
		if _, stderr, err := e.run(append([]string{"mcp-server", "binding", "set-credential", "a1", "s1"}, extra...)...); err == nil {
			t.Errorf("%s: accepted", name)
		} else if strings.Contains(err.Error()+stderr, "sk-in-history") {
			t.Errorf("%s: the refusal repeats the value", name)
		}
	}
	if hits, _ := e.intake.seen(); len(hits) != 0 {
		t.Fatalf("refused commands reached the intake: %v", hits)
	}
}

func TestRemoveBindingCredentialDeletesAtTheIntake(t *testing.T) {
	e := newCLIEnv(t)
	if _, stderr, err := e.run("mcp-server", "binding", "remove-credential", "a1", "s1", "--yes"); err != nil {
		t.Fatalf("remove-credential: %v (%s)", err, stderr)
	}
	if hits, _ := e.intake.seen(); len(hits) != 1 || hits[0] != "DELETE /api/v1/accounts/a1/credentials/mcp-bindings/b-dev auth=Bearer "+testToken {
		t.Fatalf("the intake saw %v", hits)
	}
	if _, _, err := e.run("mcp-server", "binding", "remove-credential", "a1", "s1"); err == nil {
		t.Fatal("remove-credential did not ask for confirmation")
	}
}

func TestMcpBindingCredentialLinkPrintsOnlyTheAddressOnStandardOutput(t *testing.T) {
	e := newCLIEnv(t)
	stdout, stderr, err := e.run("mcp-server", "binding", "credential-link", "a1", "s1")
	if err != nil || strings.TrimSpace(stdout) != "https://robotelos.test/api/v1/credential-links/one-time-token" {
		t.Fatalf("stdout = %q, stderr = %q, err = %v; want the link alone, so a script can capture it", stdout, stderr, err)
	}
	if !strings.Contains(stderr, "expires") || !strings.Contains(stderr, "once") {
		t.Fatalf("stderr = %q; it should say that the link expires and works once", stderr)
	}
}
