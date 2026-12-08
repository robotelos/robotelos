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
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// mcpSpec is the contract of a server that speaks to the real MCP mock server of the stack: the protocol and the tools
// are real and deterministic. The address is the binding's; mcpBinding is the one of the mock, which the egress policy of
// the stack lets the control plane call.
func (a *api) mcpSpec(name string) *controlplanev1.McpServerSpec {
	return &controlplanev1.McpServerSpec{Name: name, Title: "Mock", Transport: "streamable_http"}
}

func (a *api) mcpBinding(environment string) *controlplanev1.McpBindingSpec {
	return &controlplanev1.McpBindingSpec{Environment: environment, Url: a.s.McpMock.URL + "/mcp"}
}

// createMcpServer stores a server bound in dev to the mock.
func (a *api) createMcpServer(t *testing.T, user, name string) *controlplanev1.McpServer {
	t.Helper()
	s, err := a.mcpServers.CreateMcpServer(as(user), &controlplanev1.CreateMcpServerRequest{AccountId: a.tn.Account.ID, Spec: a.mcpSpec(name), InitialBinding: a.mcpBinding("dev")})
	if err != nil {
		t.Fatalf("CreateMcpServer %s: %v", name, err)
	}
	return s
}

func (a *api) toolByName(t *testing.T, user, serverID, name string) *controlplanev1.McpTool {
	t.Helper()
	list, err := a.mcpServers.ListMcpTools(as(user), &controlplanev1.ListMcpToolsRequest{AccountId: a.tn.Account.ID, ServerId: serverID})
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range list.GetTools() {
		if tool.GetName() == name {
			return tool
		}
	}
	t.Fatalf("the server offers no tool %q", name)
	return nil
}

func TestMcpServersOverTheAPIFromCreateToDeleteAgainstARealMcpServer(t *testing.T) {
	a := newAPI(t)
	acct, owner, reporter := a.tn.Account.ID, a.tn.Owner.UserID, a.tn.Reporter.UserID
	s := a.createMcpServer(t, owner, "mock")
	if s.GetVersion() != 1 || s.GetVersionId() == "" || len(s.GetEnvironments()) != 1 || s.GetEnvironments()[0] != "dev" {
		t.Fatalf("created = %v", s)
	}
	got, err := a.mcpServers.GetMcpServer(as(reporter), &controlplanev1.GetMcpServerRequest{AccountId: acct, ServerId: s.GetId()})
	if err != nil || got.GetName() != "mock" {
		t.Fatalf("a reporter reads: %v, %v", got, err)
	}
	b, err := a.mcpServers.GetMcpBinding(as(reporter), &controlplanev1.GetMcpBindingRequest{AccountId: acct, ServerId: s.GetId(), Environment: "dev"})
	if err != nil || b.GetStatus() != "unknown" || b.GetVersion() != 1 || b.GetUrl() != a.s.McpMock.URL+"/mcp" || b.GetHasCredential() {
		t.Fatalf("the binding = %v, %v", b, err)
	}

	// The real protocol: the tools of the mock server are discovered through the binding and stored, with their definitions.
	synced, err := a.mcpServers.SyncMcpServerTools(as(owner), &controlplanev1.SyncMcpServerToolsRequest{AccountId: acct, ServerId: s.GetId()})
	if err != nil || len(synced.GetTools()) < 5 {
		t.Fatalf("sync = %v, %v", synced, err)
	}
	after, _ := a.mcpServers.GetMcpServer(as(owner), &controlplanev1.GetMcpServerRequest{AccountId: acct, ServerId: s.GetId()})
	if after.GetVersion() != 2 || int(after.GetToolCount()) != len(synced.GetTools()) || after.GetLastSyncedAt() == nil {
		t.Fatalf("the catalog is the second version of the server: %v", after)
	}
	echo := a.toolByName(t, reporter, s.GetId(), "echo")
	if echo.GetNeedsApproval() || echo.GetServerName() != "mock" || echo.GetInputSchema() == nil || echo.GetVersionId() == "" {
		t.Fatalf("echo = %v", echo)
	}
	if fail := a.toolByName(t, reporter, s.GetId(), "fail"); !fail.GetNeedsApproval() {
		t.Fatalf("a tool that does not say read only needs approval: %v", fail)
	}

	args, _ := structpb.NewStruct(map[string]any{"message": "hello"})
	attempt, err := a.mcpServers.CallMcpTool(as(owner), &controlplanev1.CallMcpToolRequest{AccountId: acct, ToolId: echo.GetId(), Arguments: args})
	if err != nil || attempt.GetStatus() != "SUCCEEDED" || attempt.GetResult().AsMap()["text"] != "hello" ||
		attempt.GetEnvironment() != "dev" || attempt.GetServerVersionId() != after.GetVersionId() || attempt.GetBindingVersionId() != b.GetVersionId() {
		t.Fatalf("call = %v, %v", attempt, err)
	}
	failing, err := a.mcpServers.CallMcpTool(as(owner), &controlplanev1.CallMcpToolRequest{AccountId: acct, ToolId: a.toolByName(t, owner, s.GetId(), "fail").GetId(), Confirm: true})
	if err != nil || failing.GetStatus() != "FAILED" || !strings.Contains(failing.GetError(), "on purpose") {
		t.Fatalf("a tool that answers with an error = %v, %v; want FAILED", failing, err)
	}

	checked, err := a.mcpServers.CheckMcpServerHealth(as(owner), &controlplanev1.CheckMcpServerHealthRequest{AccountId: acct, ServerId: s.GetId()})
	if err != nil || checked.GetStatus() != "healthy" || checked.GetHealthPercentage() != 100 || checked.GetEnvironment() != "dev" {
		t.Fatalf("health = %v, %v", checked, err)
	}

	// A change names the version it was built on; what a version holds makes the next one, a title does not.
	retitled := a.mcpSpec("mock")
	retitled.Title = "Renamed"
	u, err := a.mcpServers.UpdateMcpServer(as(owner), &controlplanev1.UpdateMcpServerRequest{AccountId: acct, ServerId: s.GetId(), Spec: retitled, ExpectedVersion: new(int32(2))})
	if err != nil || u.GetVersion() != 2 || u.GetTitle() != "Renamed" {
		t.Fatalf("a title update = %v, %v; want version 2", u, err)
	}
	moved := a.mcpSpec("mock")
	moved.Transport = "sse"
	u, err = a.mcpServers.UpdateMcpServer(as(owner), &controlplanev1.UpdateMcpServerRequest{AccountId: acct, ServerId: s.GetId(), Spec: moved, ExpectedVersion: new(int32(2))})
	if err != nil || u.GetVersion() != 3 {
		t.Fatalf("a transport update = %v, %v; want version 3", u, err)
	}
	// The same catalog through the sse transport of the mock: the address of the binding moves with it, and the server
	// stays at version 3 because its catalog did not change.
	ub, err := a.mcpServers.UpdateMcpBinding(as(owner), &controlplanev1.UpdateMcpBindingRequest{AccountId: acct, ServerId: s.GetId(), Environment: "dev", Url: a.s.McpMock.URL + "/sse", ExpectedVersion: new(int32(1))})
	if err != nil || ub.GetVersion() != 2 || ub.GetVersionId() == b.GetVersionId() {
		t.Fatalf("a new address = %v, %v; want binding version 2", ub, err)
	}
	if again, err := a.mcpServers.SyncMcpServerTools(as(owner), &controlplanev1.SyncMcpServerToolsRequest{AccountId: acct, ServerId: s.GetId()}); err != nil || len(again.GetTools()) != len(synced.GetTools()) {
		t.Fatalf("a sync over SSE = %v, %v", again, err)
	}
	if now, _ := a.mcpServers.GetMcpServer(as(owner), &controlplanev1.GetMcpServerRequest{AccountId: acct, ServerId: s.GetId()}); now.GetVersion() != 3 {
		t.Fatalf("a sync that found the same tools moved the version: %v", now)
	}

	ar, err := a.mcpServers.ArchiveMcpServer(as(owner), &controlplanev1.ArchiveMcpServerRequest{AccountId: acct, ServerId: s.GetId(), ExpectedVersion: new(int32(3))})
	if err != nil || ar.GetArchivedAt() == nil {
		t.Fatalf("archive = %v, %v", ar, err)
	}
	un, err := a.mcpServers.UnarchiveMcpServer(as(owner), &controlplanev1.UnarchiveMcpServerRequest{AccountId: acct, ServerId: s.GetId(), Force: true})
	if err != nil || un.GetArchivedAt() != nil {
		t.Fatalf("unarchive = %v, %v", un, err)
	}
	if _, err := a.mcpServers.DeleteMcpServer(as(owner), &controlplanev1.DeleteMcpServerRequest{AccountId: acct, ServerId: s.GetId(), ExpectedVersion: new(int32(3))}); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := a.mcpServers.GetMcpServer(as(owner), &controlplanev1.GetMcpServerRequest{AccountId: acct, ServerId: s.GetId()}); code(err) != codes.NotFound {
		t.Fatalf("get after delete = %v, want NotFound", err)
	}
}

func TestMcpBindingsOverTheAPI(t *testing.T) {
	a := newAPI(t)
	acct, owner, reporter := a.tn.Account.ID, a.tn.Owner.UserID, a.tn.Reporter.UserID
	s := a.createMcpServer(t, owner, "mock")
	stg, err := a.mcpServers.CreateMcpBinding(as(owner), &controlplanev1.CreateMcpBindingRequest{AccountId: acct, ServerId: s.GetId(), Binding: a.mcpBinding("stg")})
	if err != nil || stg.GetEnvironment() != "stg" || stg.GetVersion() != 1 || stg.GetSecretRef() != "secret://mcp-bindings/"+stg.GetId() {
		t.Fatalf("stg = %v, %v", stg, err)
	}
	if _, err := a.mcpServers.CreateMcpBinding(as(owner), &controlplanev1.CreateMcpBindingRequest{AccountId: acct, ServerId: s.GetId(), Binding: a.mcpBinding("stg")}); code(err) != codes.Aborted {
		t.Fatalf("a second binding in stg = %v, want Aborted", err)
	}
	list, err := a.mcpServers.ListMcpBindings(as(reporter), &controlplanev1.ListMcpBindingsRequest{AccountId: acct, ServerId: s.GetId()})
	if err != nil || len(list.GetBindings()) != 2 || list.GetBindings()[0].GetEnvironment() != "dev" {
		t.Fatalf("bindings = %v, %v", list, err)
	}
	if _, err := a.mcpServers.CreateMcpBinding(as(reporter), &controlplanev1.CreateMcpBindingRequest{AccountId: acct, ServerId: s.GetId(), Binding: a.mcpBinding("prod")}); code(err) != codes.PermissionDenied {
		t.Fatalf("a reporter binds = %v, want PermissionDenied", err)
	}
	if _, err := a.mcpServers.GetMcpBinding(as(owner), &controlplanev1.GetMcpBindingRequest{AccountId: acct, ServerId: s.GetId(), Environment: "prod"}); code(err) != codes.NotFound {
		t.Fatalf("no binding in prod = %v, want NotFound", err)
	}

	// A change names the version of the binding; a stale one is Aborted with the current version in the details.
	if _, err := a.mcpServers.UpdateMcpBinding(as(owner), &controlplanev1.UpdateMcpBindingRequest{AccountId: acct, ServerId: s.GetId(), Environment: "stg", Url: a.s.McpMock.URL + "/mine", ExpectedVersion: new(int32(1))}); err != nil {
		t.Fatal(err)
	}
	_, err = a.mcpServers.UpdateMcpBinding(as(a.tn.Maintainer.UserID), &controlplanev1.UpdateMcpBindingRequest{AccountId: acct, ServerId: s.GetId(), Environment: "stg", Url: a.s.McpMock.URL + "/theirs", ExpectedVersion: new(int32(1))})
	st := status.Convert(err)
	if st.Code() != codes.Aborted {
		t.Fatalf("code = %v, want Aborted", st.Code())
	}
	var found bool
	for _, d := range st.Details() {
		if info, ok := d.(*errdetails.ErrorInfo); ok {
			found = true
			if info.GetReason() != "VERSION_CONFLICT" || info.GetMetadata()["current_version"] != "2" || info.GetMetadata()["attempted_version"] != "1" || info.GetMetadata()["resource"] != "MCP server binding" {
				t.Fatalf("details = %v", info)
			}
		}
	}
	if !found {
		t.Fatal("no ErrorInfo VERSION_CONFLICT in the details")
	}
	forced, err := a.mcpServers.UpdateMcpBinding(as(a.tn.Maintainer.UserID), &controlplanev1.UpdateMcpBindingRequest{AccountId: acct, ServerId: s.GetId(), Environment: "stg", Url: a.s.McpMock.URL + "/theirs", Force: true})
	if err != nil || forced.GetVersion() != 3 {
		t.Fatalf("forced update = %v, %v", forced, err)
	}
	if _, err := a.mcpServers.DeleteMcpBinding(as(owner), &controlplanev1.DeleteMcpBindingRequest{AccountId: acct, ServerId: s.GetId(), Environment: "stg", ExpectedVersion: new(int32(3))}); err != nil {
		t.Fatal(err)
	}
	if got, _ := a.mcpServers.GetMcpServer(as(owner), &controlplanev1.GetMcpServerRequest{AccountId: acct, ServerId: s.GetId()}); len(got.GetEnvironments()) != 1 {
		t.Fatalf("after the delete: %v", got.GetEnvironments())
	}
}

func TestMcpServerErrorsMapToTheirStatusCodes(t *testing.T) {
	a := newAPI(t)
	acct, owner, reporter := a.tn.Account.ID, a.tn.Owner.UserID, a.tn.Reporter.UserID
	s := a.createMcpServer(t, owner, "mock")
	if _, err := a.mcpServers.SyncMcpServerTools(as(owner), &controlplanev1.SyncMcpServerToolsRequest{AccountId: acct, ServerId: s.GetId()}); err != nil {
		t.Fatal(err)
	}
	write := a.toolByName(t, owner, s.GetId(), "fail")
	other := a.s.NewTenant()
	blocked := &controlplanev1.McpBindingSpec{Environment: "dev", Url: "https://10.9.8.7/mcp"}
	keyed := a.mcpSpec("keyed")
	keyed.AuthType = "api_key"
	create := func(user string, spec *controlplanev1.McpServerSpec, initial *controlplanev1.McpBindingSpec) (*controlplanev1.McpServer, error) {
		return a.mcpServers.CreateMcpServer(as(user), &controlplanev1.CreateMcpServerRequest{AccountId: acct, Spec: spec, InitialBinding: initial})
	}

	for name, c := range map[string]struct {
		err  error
		want codes.Code
	}{
		"a reporter writes": {func() error { _, err := create(reporter, a.mcpSpec("x"), a.mcpBinding("dev")); return err }(), codes.PermissionDenied},
		"a stranger reads": {func() error {
			_, err := a.mcpServers.ListMcpServers(as(other.Owner.UserID), &controlplanev1.ListMcpServersRequest{AccountId: acct})
			return err
		}(), codes.PermissionDenied},
		"no such server": {func() error {
			_, err := a.mcpServers.GetMcpServer(as(owner), &controlplanev1.GetMcpServerRequest{AccountId: acct, ServerId: "00000000-0000-0000-0000-000000000000"})
			return err
		}(), codes.NotFound},
		"no such tool": {func() error {
			_, err := a.mcpServers.GetMcpTool(as(owner), &controlplanev1.GetMcpToolRequest{AccountId: acct, ToolId: "00000000-0000-0000-0000-000000000000"})
			return err
		}(), codes.NotFound},
		"a create without a first binding": {func() error { _, err := create(owner, a.mcpSpec("bare"), nil); return err }(), codes.InvalidArgument},
		"a first binding without an environment": {func() error {
			_, err := create(owner, a.mcpSpec("unnamed"), &controlplanev1.McpBindingSpec{Url: a.s.McpMock.URL})
			return err
		}(), codes.InvalidArgument},
		"a call through an environment without a binding and without a default": {func() error {
			created, err := create(owner, a.mcpSpec("only-dev"), a.mcpBinding("dev"))
			if err != nil {
				return err
			}
			_, err = a.mcpServers.SyncMcpServerTools(as(owner), &controlplanev1.SyncMcpServerToolsRequest{AccountId: acct, ServerId: created.GetId(), Environment: "prod"})
			return err
		}(), codes.FailedPrecondition},
		"a name that is taken": {func() error { _, err := create(owner, a.mcpSpec("mock"), a.mcpBinding("dev")); return err }(), codes.Aborted},
		"basic auth without a user name": {func() error {
			b := a.mcpSpec("basic")
			b.AuthType = "basic_auth"
			_, err := create(owner, b, a.mcpBinding("dev"))
			return err
		}(), codes.InvalidArgument},
		"an update that names no version and does not force": {func() error {
			_, err := a.mcpServers.UpdateMcpServer(as(owner), &controlplanev1.UpdateMcpServerRequest{AccountId: acct, ServerId: s.GetId(), Spec: a.mcpSpec("mock")})
			return err
		}(), codes.InvalidArgument},
		"a delete that names no version and does not force": {func() error {
			_, err := a.mcpServers.DeleteMcpServer(as(owner), &controlplanev1.DeleteMcpServerRequest{AccountId: acct, ServerId: s.GetId()})
			return err
		}(), codes.InvalidArgument},
		"a binding change that names no version and does not force": {func() error {
			_, err := a.mcpServers.UpdateMcpBinding(as(owner), &controlplanev1.UpdateMcpBindingRequest{AccountId: acct, ServerId: s.GetId(), Environment: "dev", Url: a.s.McpMock.URL})
			return err
		}(), codes.InvalidArgument},
		"a tool that needs approval, not confirmed": {func() error {
			_, err := a.mcpServers.CallMcpTool(as(owner), &controlplanev1.CallMcpToolRequest{AccountId: acct, ToolId: write.GetId()})
			return err
		}(), codes.FailedPrecondition},
		"a server at an address the operator did not allow": {func() error {
			created, err := create(owner, a.mcpSpec("blocked"), blocked)
			if err != nil {
				return err
			}
			_, err = a.mcpServers.SyncMcpServerTools(as(owner), &controlplanev1.SyncMcpServerToolsRequest{AccountId: acct, ServerId: created.GetId()})
			return err
		}(), codes.FailedPrecondition},
		"a server that authenticates and has no credential": {func() error {
			created, err := create(owner, keyed, a.mcpBinding("dev"))
			if err != nil {
				return err
			}
			_, err = a.mcpServers.CheckMcpServerHealth(as(owner), &controlplanev1.CheckMcpServerHealthRequest{AccountId: acct, ServerId: created.GetId()})
			return err
		}(), codes.FailedPrecondition},
	} {
		if got := code(c.err); got != c.want {
			t.Errorf("%s: code = %v (%v), want %v", name, got, c.err, c.want)
		}
	}
}

func TestAServerThatIsDownIsUnavailableAndOneThatIsStaleIsAbortedWithTheCurrentVersion(t *testing.T) {
	a := newAPI(t)
	acct, owner := a.tn.Account.ID, a.tn.Owner.UserID
	// loopback is allowed by the stack; nothing listens there
	created, err := a.mcpServers.CreateMcpServer(as(owner), &controlplanev1.CreateMcpServerRequest{
		AccountId: acct, Spec: a.mcpSpec("down"),
		InitialBinding: &controlplanev1.McpBindingSpec{Environment: "dev", Url: "http://127.0.0.1:1/mcp"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.mcpServers.SyncMcpServerTools(as(owner), &controlplanev1.SyncMcpServerToolsRequest{AccountId: acct, ServerId: created.GetId()}); code(err) != codes.Unavailable {
		t.Fatalf("sync of a server that is down = %v, want Unavailable", err)
	}

	m := a.createMcpServer(t, owner, "mock-2")
	theirs := a.mcpSpec("mock-2")
	theirs.ForwardUserToken = true
	if _, err := a.mcpServers.UpdateMcpServer(as(owner), &controlplanev1.UpdateMcpServerRequest{AccountId: acct, ServerId: m.GetId(), Spec: theirs, ExpectedVersion: new(int32(1))}); err != nil {
		t.Fatal(err)
	}
	mine := a.mcpSpec("mock-2")
	mine.Transport = "sse"
	_, err = a.mcpServers.UpdateMcpServer(as(a.tn.Maintainer.UserID), &controlplanev1.UpdateMcpServerRequest{AccountId: acct, ServerId: m.GetId(), Spec: mine, ExpectedVersion: new(int32(1))})
	st := status.Convert(err)
	if st.Code() != codes.Aborted {
		t.Fatalf("code = %v, want Aborted", st.Code())
	}
	var found bool
	for _, d := range st.Details() {
		if info, ok := d.(*errdetails.ErrorInfo); ok {
			found = true
			if info.GetReason() != "VERSION_CONFLICT" || info.GetMetadata()["current_version"] != "2" || info.GetMetadata()["attempted_version"] != "1" || info.GetMetadata()["resource"] != "MCP server" {
				t.Fatalf("details = %v", info)
			}
		}
	}
	if !found {
		t.Fatal("no ErrorInfo VERSION_CONFLICT in the details")
	}
	forced, err := a.mcpServers.UpdateMcpServer(as(a.tn.Maintainer.UserID), &controlplanev1.UpdateMcpServerRequest{AccountId: acct, ServerId: m.GetId(), Spec: mine, Force: true})
	if err != nil || forced.GetVersion() != 3 {
		t.Fatalf("forced update = %v, %v", forced, err)
	}
}

// What a reader of the REST gateway sees: the paths of the prototype's pages, a lock in the body of an update and in the
// query of the other changes, and no value.
func TestTheMcpServersRESTGatewayTakesTheLockWhereThePagesSendIt(t *testing.T) {
	a := newAPI(t)
	acct, owner := a.tn.Account.ID, a.tn.Owner.UserID
	base := "/api/v1/accounts/" + acct + "/mcp-servers"
	spec := map[string]any{"name": "mock", "transport": "streamable_http"}
	status, created := a.rest(t, "POST", base, owner, map[string]any{"spec": spec, "initialBinding": map[string]any{"environment": "dev", "url": a.s.McpMock.URL + "/mcp"}})
	if status != 200 || created["version"] != float64(1) || created["hasCredential"] != nil {
		t.Fatalf("POST = %d %v", status, created)
	}
	id := created["id"].(string)
	if status, got := a.rest(t, "GET", base+"/"+id, owner, nil); status != 200 || got["name"] != "mock" {
		t.Fatalf("GET = %d %v", status, got)
	}
	spec["transport"] = "sse"
	if status, body := a.rest(t, "PUT", base+"/"+id, owner, map[string]any{"spec": spec}); status != 400 {
		t.Fatalf("PUT with no version = %d %v, want 400", status, body)
	}
	if status, body := a.rest(t, "PUT", base+"/"+id, owner, map[string]any{"spec": spec, "expectedVersion": 1}); status != 200 || body["version"] != float64(2) {
		t.Fatalf("PUT with the version in the body = %d %v", status, body)
	}
	if status, body := a.rest(t, "PUT", base+"/"+id, owner, map[string]any{"spec": spec, "expectedVersion": 1}); status != 409 {
		t.Fatalf("a stale PUT = %d %v, want 409", status, body)
	} else if details, _ := body["details"].([]any); len(details) == 0 {
		t.Fatalf("the 409 carries no details: %v", body)
	} else if first, _ := details[0].(map[string]any); first["reason"] != "VERSION_CONFLICT" {
		t.Fatalf("details = %v", details)
	}
	if status, got := a.rest(t, "GET", base+"/"+id+"/bindings", owner, nil); status != 200 || len(got["bindings"].([]any)) != 1 {
		t.Fatalf("bindings = %d %v", status, got)
	}
	if status, body := a.rest(t, "PUT", base+"/"+id+"/bindings/dev", owner, map[string]any{"url": a.s.McpMock.URL + "/sse"}); status != 400 {
		t.Fatalf("a binding PUT with no version = %d %v, want 400", status, body)
	}
	if status, body := a.rest(t, "PUT", base+"/"+id+"/bindings/dev", owner, map[string]any{"url": a.s.McpMock.URL + "/sse", "expectedVersion": 1}); status != 200 || body["version"] != float64(2) {
		t.Fatalf("a binding PUT = %d %v", status, body)
	}
	if status, got := a.rest(t, "POST", base+"/"+id+":archive?force=true", owner, nil); status != 200 || got["archivedAt"] == nil {
		t.Fatalf("archive = %d %v", status, got)
	}
	if status, _ := a.rest(t, "POST", base+"/"+id+":unarchive?expectedVersion=2", owner, nil); status != 200 {
		t.Fatalf("unarchive = %d", status)
	}
	if status, body := a.rest(t, "POST", base+"/"+id+":syncTools?environment=dev", owner, nil); status != 200 || len(body["tools"].([]any)) < 5 {
		t.Fatalf("syncTools = %d %v", status, body)
	}
	if status, body := a.rest(t, "GET", base+"/"+id+"/tools", owner, nil); status != 200 || len(body["tools"].([]any)) < 5 {
		t.Fatalf("tools = %d %v", status, body)
	}
	if status, _ := a.rest(t, "DELETE", base+"/"+id+"/bindings/dev?expectedVersion=2", owner, nil); status != 200 {
		t.Fatalf("binding delete = %d", status)
	}
	if status, _ := a.rest(t, "DELETE", base+"/"+id+"?expectedVersion=3", owner, nil); status != 200 {
		t.Fatalf("delete = %d", status)
	}
}

func TestABindingsCredentialIsReportedNotReturnedAndALinkNeverCarriesIt(t *testing.T) {
	a := newAPI(t)
	acct, owner, reporter := a.tn.Account.ID, a.tn.Owner.UserID, a.tn.Reporter.UserID
	keyed := a.mcpSpec("keyed")
	keyed.AuthType, keyed.AuthConfig = "api_key", map[string]string{"header": "X-Key"}
	s, err := a.mcpServers.CreateMcpServer(as(owner), &controlplanev1.CreateMcpServerRequest{AccountId: acct, Spec: keyed, InitialBinding: a.mcpBinding("dev")})
	if err != nil {
		t.Fatal(err)
	}
	b, err := a.mcpServers.GetMcpBinding(as(owner), &controlplanev1.GetMcpBindingRequest{AccountId: acct, ServerId: s.GetId(), Environment: "dev"})
	if err != nil || b.GetSecretRef() != "secret://mcp-bindings/"+b.GetId() || b.GetHasCredential() {
		t.Fatalf("binding = %v, %v", b, err)
	}
	if err := a.s.Secrets.Put(a.s.Env.Ctx(), acct, b.GetSecretRef(), []byte("key-the-value")); err != nil {
		t.Fatal(err)
	}
	status, body := a.rest(t, "GET", "/api/v1/accounts/"+acct+"/mcp-servers/"+s.GetId()+"/bindings/dev", reporter, nil)
	if status != 200 || body["hasCredential"] != true {
		t.Fatalf("GET = %d %v; want hasCredential", status, body)
	}
	got, err := a.mcpServers.GetMcpBinding(as(reporter), &controlplanev1.GetMcpBindingRequest{AccountId: acct, ServerId: s.GetId(), Environment: "dev"})
	if err != nil || !got.GetHasCredential() || strings.Contains(got.String(), "key-the-value") {
		t.Fatalf("GetMcpBinding = %v, %v", got, err)
	}
	// The server is called with the value; the value never comes back.
	if checked, err := a.mcpServers.CheckMcpServerHealth(as(owner), &controlplanev1.CheckMcpServerHealthRequest{AccountId: acct, ServerId: s.GetId()}); err != nil || checked.GetStatus() != "healthy" || strings.Contains(checked.String(), "key-the-value") {
		t.Fatalf("health of a server that authenticates = %v, %v", checked, err)
	}

	link, err := a.mcpServers.CreateMcpBindingCredentialLink(as(owner), &controlplanev1.CreateMcpBindingCredentialLinkRequest{AccountId: acct, ServerId: s.GetId(), Environment: "dev"})
	if err != nil || link.GetSecretRef() != b.GetSecretRef() || !strings.HasPrefix(link.GetUrl(), "https://robotelos.test/api/v1/credential-links/") || link.GetExpiresAt() == nil || strings.Contains(link.String(), "key-the-value") {
		t.Fatalf("link = %v, %v", link, err)
	}
	if _, err := a.mcpServers.CreateMcpBindingCredentialLink(as(reporter), &controlplanev1.CreateMcpBindingCredentialLinkRequest{AccountId: acct, ServerId: s.GetId(), Environment: "dev"}); code(err) != codes.PermissionDenied {
		t.Fatalf("a reporter's link = %v, want PermissionDenied", err)
	}
	open := a.createMcpServer(t, owner, "open")
	if _, err := a.mcpServers.CreateMcpBindingCredentialLink(as(owner), &controlplanev1.CreateMcpBindingCredentialLinkRequest{AccountId: acct, ServerId: open.GetId(), Environment: "dev"}); code(err) != codes.FailedPrecondition {
		t.Fatalf("a link for a server that does not authenticate = %v, want FailedPrecondition", err)
	}
	if _, err := a.mcpServers.CreateMcpBindingCredentialLink(as(owner), &controlplanev1.CreateMcpBindingCredentialLinkRequest{AccountId: acct, ServerId: "00000000-0000-0000-0000-000000000000", Environment: "dev"}); code(err) != codes.NotFound {
		t.Fatalf("a link for no server = %v, want NotFound", err)
	}
	if _, err := a.mcpServers.CreateMcpBindingCredentialLink(as(owner), &controlplanev1.CreateMcpBindingCredentialLinkRequest{AccountId: acct, ServerId: s.GetId(), Environment: "prod"}); code(err) != codes.NotFound {
		t.Fatalf("a link for a binding that does not exist = %v, want NotFound", err)
	}
}

// No message of the McpServers service has a place where a credential value could travel; the one-time link carries a
// reference and an address, which is a secret only until it is used.
func TestNoMessageOfTheMcpServersServiceCanCarryACredentialValue(t *testing.T) {
	file := controlplanev1.File_robotelos_controlplane_v1_mcp_servers_proto
	for i := range file.Messages().Len() {
		msg := file.Messages().Get(i)
		for j := range msg.Fields().Len() {
			f := msg.Fields().Get(j)
			name := string(f.Name())
			// A reference and a flag, and the switch that forwards the caller's own token, hold no value.
			// A page token names a position in a list and holds no value (package page).
			if name == "secret_ref" || name == "has_credential" || name == "forward_user_token" || name == "page_token" || name == "next_page_token" {
				continue
			}
			for _, bad := range []string{"credential", "secret", "password", "token", "api_key", "apikey", "value", "key"} {
				if (name == bad || strings.HasSuffix(name, "_"+bad)) && f.Kind() != protoreflect.MessageKind {
					t.Errorf("%s.%s could carry a credential value", msg.Name(), name)
				}
			}
		}
	}
}

func TestTheDefaultBindingOverTheAPIAppliesToEveryEnvironmentAndSaysSoInTheListAndInTheLink(t *testing.T) {
	a := newAPI(t)
	acct, owner := a.tn.Account.ID, a.tn.Owner.UserID
	keyed := a.mcpSpec("keyed")
	keyed.AuthType = "api_key"
	s, err := a.mcpServers.CreateMcpServer(as(owner), &controlplanev1.CreateMcpServerRequest{AccountId: acct, Spec: keyed, InitialBinding: a.mcpBinding("all")})
	if err != nil || len(s.GetEnvironments()) != 1 || s.GetEnvironments()[0] != "all" {
		t.Fatalf("created = %v, %v", s, err)
	}
	if _, err := a.mcpServers.CreateMcpBinding(as(owner), &controlplanev1.CreateMcpBindingRequest{AccountId: acct, ServerId: s.GetId(), Binding: a.mcpBinding("all")}); code(err) != codes.Aborted {
		t.Fatalf("a second default binding = %v, want Aborted", err)
	}
	if _, err := a.mcpServers.CreateMcpBinding(as(owner), &controlplanev1.CreateMcpBindingRequest{AccountId: acct, ServerId: s.GetId(), Binding: a.mcpBinding("stg")}); err != nil {
		t.Fatal(err)
	}
	list, err := a.mcpServers.ListMcpBindings(as(owner), &controlplanev1.ListMcpBindingsRequest{AccountId: acct, ServerId: s.GetId()})
	if err != nil || len(list.GetBindings()) != 2 || list.GetBindings()[0].GetEnvironment() != "all" {
		t.Fatalf("bindings = %v, %v", list, err)
	}
	via := map[string]string{}
	for _, r := range list.GetResolutions() {
		via[r.GetEnvironment()] = r.GetVia()
		if r.GetBindingId() == "" || r.GetBindingVersion() != 1 || r.GetBindingVersionId() == "" {
			t.Errorf("resolution %v", r)
		}
	}
	if via["dev"] != "default" || via["stg"] != "specific" || via["prod"] != "default" || len(via) != 3 {
		t.Fatalf("which binding applies where = %v", via)
	}
	def, err := a.mcpServers.GetMcpBinding(as(owner), &controlplanev1.GetMcpBindingRequest{AccountId: acct, ServerId: s.GetId(), Environment: "all"})
	if err != nil || def.GetEnvironment() != "all" {
		t.Fatalf("the default binding = %v, %v", def, err)
	}
	link, err := a.mcpServers.CreateMcpBindingCredentialLink(as(owner), &controlplanev1.CreateMcpBindingCredentialLinkRequest{AccountId: acct, ServerId: s.GetId(), Environment: "all"})
	if err != nil || !strings.Contains(link.GetScope(), "ONE credential shared by every environment") {
		t.Fatalf("link = %v, %v; its scope must say that one credential is shared", link, err)
	}
	specific, err := a.mcpServers.CreateMcpBindingCredentialLink(as(owner), &controlplanev1.CreateMcpBindingCredentialLinkRequest{AccountId: acct, ServerId: s.GetId(), Environment: "stg"})
	if err != nil || strings.Contains(specific.GetScope(), "shared") || specific.GetSecretRef() == link.GetSecretRef() {
		t.Fatalf("the link of stg = %v, %v; it has its own credential", specific, err)
	}
	if _, err := a.mcpServers.DeleteMcpBinding(as(owner), &controlplanev1.DeleteMcpBindingRequest{AccountId: acct, ServerId: s.GetId(), Environment: "all", ExpectedVersion: new(int32(1))}); err != nil {
		t.Fatal(err)
	}
}
