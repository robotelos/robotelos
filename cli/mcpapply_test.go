// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/protoadapt"
	"google.golang.org/protobuf/types/known/timestamppb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// storeMcpServers is an McpServers server that keeps servers and bindings the way the real one decides: the spec is
// normalised (empty transport is sse, empty auth type is none, the auth config of none is dropped), a title or
// description change alone keeps the version, an update on another version is ABORTED, a binding is refused on an
// archived server and twice for one environment.
type storeMcpServers struct {
	controlplanev1.UnimplementedMcpServersServer
	mu       sync.Mutex
	servers  []*controlplanev1.McpServer
	bindings map[string][]*controlplanev1.McpBinding
	pageSize int // rows per page, 0 is all
	clock    time.Time
	calls    []string
	accounts []string
	// fail makes an RPC (or "CreateMcpBinding:stg", one environment of it) answer with an error.
	fail           map[string]error
	creates        []*controlplanev1.CreateMcpServerRequest
	updates        []*controlplanev1.UpdateMcpServerRequest
	bindingCreates []*controlplanev1.CreateMcpBindingRequest
	includes       []bool
	queries        []string
}

func newStoreMcpServers(e *cliEnv) *storeMcpServers {
	s := &storeMcpServers{clock: time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC), bindings: map[string][]*controlplanev1.McpBinding{}}
	e.mcp.hook = s
	return s
}

func (s *storeMcpServers) enter(rpc, detail, account string) error {
	s.calls = append(s.calls, rpc+detail)
	s.accounts = append(s.accounts, account)
	if err := s.fail[rpc+detail]; err != nil {
		return err
	}
	return s.fail[rpc]
}

func (s *storeMcpServers) writes() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.creates) + len(s.updates) + len(s.bindingCreates)
}

func (s *storeMcpServers) callLog() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.calls...)
}

func (s *storeMcpServers) tick() *timestamppb.Timestamp {
	s.clock = s.clock.Add(time.Minute)
	return timestamppb.New(s.clock)
}

func testBindingURL(env string) string { return "https://" + env + ".example.test/mcp" }

// seed stores a server that mcpFile states, with a binding for each environment named.
func (s *storeMcpServers) seed(name string, archived bool, envs ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sv := &controlplanev1.McpServer{
		Id: fmt.Sprintf("sv%d", len(s.servers)+1), Name: name, Title: "Weather", Description: "forecasts", Transport: "streamable_http",
		AuthType: "api_key", AuthConfig: map[string]string{"header": "X-Key"}, ForwardUserToken: true, Version: 1, UpdatedAt: s.tick(),
	}
	if archived {
		sv.ArchivedAt = s.tick()
	}
	s.servers = append(s.servers, sv)
	for _, env := range envs {
		s.addBinding(sv, env, testBindingURL(env))
	}
}

func (s *storeMcpServers) addBinding(sv *controlplanev1.McpServer, env, url string) *controlplanev1.McpBinding {
	id := fmt.Sprintf("b%d", len(s.bindings[sv.GetId()])+1)
	b := &controlplanev1.McpBinding{
		Id: sv.GetId() + "-" + id, ServerId: sv.GetId(), Environment: env, Url: url, Version: 1, SecretRef: "secret://mcp-bindings/" + sv.GetId() + "-" + id,
		HasCredential: true, CreatedAt: s.tick(), UpdatedAt: s.tick(),
	}
	s.bindings[sv.GetId()] = append(s.bindings[sv.GetId()], b)
	sv.Environments = append(sv.Environments, env)
	return b
}

func (s *storeMcpServers) server() *controlplanev1.McpServer {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sv := range s.servers {
		if sv.GetName() == "weather" {
			return proto.Clone(sv).(*controlplanev1.McpServer)
		}
	}
	return nil
}

func (s *storeMcpServers) bindingsOf() map[string]*controlplanev1.McpBinding {
	sv := s.server()
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]*controlplanev1.McpBinding{}
	if sv == nil {
		return out
	}
	for _, b := range s.bindings[sv.GetId()] {
		out[b.GetEnvironment()] = proto.Clone(b).(*controlplanev1.McpBinding)
	}
	return out
}

// edit changes the stored server "weather" directly, as someone else would.
func (s *storeMcpServers) edit(f func(*controlplanev1.McpServer)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sv := range s.servers {
		if sv.GetName() == "weather" {
			f(sv)
		}
	}
}

func (s *storeMcpServers) ListMcpServers(_ context.Context, r *controlplanev1.ListMcpServersRequest) (*controlplanev1.ListMcpServersResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.enter("ListMcpServers", "", r.GetAccountId()); err != nil {
		return nil, err
	}
	s.includes = append(s.includes, r.GetIncludeArchived())
	s.queries = append(s.queries, r.GetQuery())
	var rows []*controlplanev1.McpServer
	for _, sv := range s.servers {
		if (sv.GetArchivedAt() == nil || r.GetIncludeArchived()) && skillLike(sv.GetName(), r.GetQuery()) {
			rows = append(rows, proto.Clone(sv).(*controlplanev1.McpServer))
		}
	}
	start := 0
	if r.GetPageToken() != "" {
		start, _ = strconv.Atoi(r.GetPageToken())
	}
	end, next := len(rows), ""
	if s.pageSize > 0 && start+s.pageSize < len(rows) {
		end, next = start+s.pageSize, strconv.Itoa(start+s.pageSize)
	}
	return &controlplanev1.ListMcpServersResponse{Servers: rows[start:end], NextPageToken: next, TotalSize: int32(len(rows))}, nil
}

func (s *storeMcpServers) GetMcpServer(_ context.Context, r *controlplanev1.GetMcpServerRequest) (*controlplanev1.McpServer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.enter("GetMcpServer", ":"+r.GetServerId(), r.GetAccountId()); err != nil {
		return nil, err
	}
	for _, sv := range s.servers {
		if sv.GetId() == r.GetServerId() {
			return proto.Clone(sv).(*controlplanev1.McpServer), nil
		}
	}
	return nil, status.Error(codes.NotFound, "no such server")
}

func (s *storeMcpServers) ListMcpBindings(_ context.Context, r *controlplanev1.ListMcpBindingsRequest) (*controlplanev1.ListMcpBindingsResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.enter("ListMcpBindings", ":"+r.GetServerId(), r.GetAccountId()); err != nil {
		return nil, err
	}
	var rows []*controlplanev1.McpBinding
	for _, b := range s.bindings[r.GetServerId()] {
		rows = append(rows, proto.Clone(b).(*controlplanev1.McpBinding))
	}
	return &controlplanev1.ListMcpBindingsResponse{Bindings: rows}, nil
}

func normalisedMcpSpec(spec *controlplanev1.McpServerSpec) (transport, authType string, cfg map[string]string) {
	transport, authType = spec.GetTransport(), spec.GetAuthType()
	if transport == "" {
		transport = "sse"
	}
	if authType == "" {
		authType = "none"
	}
	cfg = map[string]string{}
	if authType != "none" {
		maps.Copy(cfg, spec.GetAuthConfig())
	}
	return transport, authType, cfg
}

func (s *storeMcpServers) CreateMcpServer(_ context.Context, r *controlplanev1.CreateMcpServerRequest) (*controlplanev1.McpServer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.enter("CreateMcpServer", ":"+r.GetSpec().GetName(), r.GetAccountId()); err != nil {
		return nil, err
	}
	s.creates = append(s.creates, proto.Clone(r).(*controlplanev1.CreateMcpServerRequest))
	spec := r.GetSpec()
	transport, authType, cfg := normalisedMcpSpec(spec)
	sv := &controlplanev1.McpServer{
		Id: fmt.Sprintf("sv%d", len(s.servers)+1), Name: spec.GetName(), Title: spec.GetTitle(), Description: spec.GetDescription(), Transport: transport,
		AuthType: authType, AuthConfig: cfg, ForwardUserToken: spec.GetForwardUserToken(), Version: 1, UpdatedAt: s.tick(),
	}
	s.servers = append(s.servers, sv)
	s.addBinding(sv, r.GetInitialBinding().GetEnvironment(), r.GetInitialBinding().GetUrl())
	return proto.Clone(sv).(*controlplanev1.McpServer), nil
}

func (s *storeMcpServers) UpdateMcpServer(_ context.Context, r *controlplanev1.UpdateMcpServerRequest) (*controlplanev1.McpServer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.enter("UpdateMcpServer", ":"+r.GetServerId(), r.GetAccountId()); err != nil {
		return nil, err
	}
	s.updates = append(s.updates, proto.Clone(r).(*controlplanev1.UpdateMcpServerRequest))
	for _, sv := range s.servers {
		if sv.GetId() != r.GetServerId() {
			continue
		}
		if !r.GetForce() && r.GetExpectedVersion() != sv.GetVersion() {
			st := status.New(codes.Aborted, fmt.Sprintf("conflict: the server is at version %d, not %d", sv.GetVersion(), r.GetExpectedVersion()))
			with, err := st.WithDetails(protoadapt.MessageV1Of(&errdetails.ErrorInfo{
				Reason: "VERSION_CONFLICT", Domain: "robotelos.controlplane.v1",
				Metadata: map[string]string{"current_version": strconv.Itoa(int(sv.GetVersion())), "attempted_version": strconv.Itoa(int(r.GetExpectedVersion()))},
			}))
			if err != nil {
				return nil, fmt.Errorf("attach the conflict details: %w", err)
			}
			return nil, with.Err()
		}
		spec := r.GetSpec()
		transport, authType, cfg := normalisedMcpSpec(spec)
		contract := transport != sv.GetTransport() || authType != sv.GetAuthType() || !maps.Equal(cfg, sv.GetAuthConfig()) || spec.GetForwardUserToken() != sv.GetForwardUserToken()
		if contract {
			sv.Version++
		}
		if contract || spec.GetTitle() != sv.GetTitle() || spec.GetDescription() != sv.GetDescription() {
			sv.UpdatedAt = s.tick()
		}
		sv.Title, sv.Description, sv.Transport, sv.AuthType, sv.AuthConfig, sv.ForwardUserToken = spec.GetTitle(), spec.GetDescription(), transport, authType, cfg, spec.GetForwardUserToken()
		return proto.Clone(sv).(*controlplanev1.McpServer), nil
	}
	return nil, status.Error(codes.NotFound, "no such server")
}

func (s *storeMcpServers) CreateMcpBinding(_ context.Context, r *controlplanev1.CreateMcpBindingRequest) (*controlplanev1.McpBinding, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.enter("CreateMcpBinding", ":"+r.GetBinding().GetEnvironment(), r.GetAccountId()); err != nil {
		return nil, err
	}
	for _, sv := range s.servers {
		if sv.GetId() != r.GetServerId() {
			continue
		}
		if sv.GetArchivedAt() != nil {
			return nil, status.Error(codes.FailedPrecondition, "the server is archived")
		}
		for _, b := range s.bindings[sv.GetId()] {
			if b.GetEnvironment() == r.GetBinding().GetEnvironment() {
				return nil, status.Error(codes.AlreadyExists, "the server is already bound in this environment")
			}
		}
		s.bindingCreates = append(s.bindingCreates, proto.Clone(r).(*controlplanev1.CreateMcpBindingRequest))
		return proto.Clone(s.addBinding(sv, r.GetBinding().GetEnvironment(), r.GetBinding().GetUrl())).(*controlplanev1.McpBinding), nil
	}
	return nil, status.Error(codes.NotFound, "no such server")
}

const mcpFile = `apiVersion: robotelos.io/v1
kind: McpServer
metadata:
  name: weather
spec:
  title: Weather
  description: forecasts
  transport: streamable_http
  authType: api_key
  authConfig:
    header: X-Key
  forwardUserToken: true
  bindings:
    - {environment: dev, url: "https://dev.example.test/mcp"}
`

// mcpFileWith states the same server with other bindings.
func mcpFileWith(envs ...string) string {
	head, _, _ := strings.Cut(mcpFile, "  bindings:\n")
	var b strings.Builder
	b.WriteString(head + "  bindings:\n")
	for _, env := range envs {
		fmt.Fprintf(&b, "    - {environment: %s, url: %q}\n", env, testBindingURL(env))
	}
	return b.String()
}

func mcpApplyEnv(t *testing.T) (*cliEnv, *storeMcpServers) {
	t.Helper()
	e := newCLIEnv(t)
	return e, newStoreMcpServers(e)
}

func applyMcp(t *testing.T, e *cliEnv, content string, extra ...string) (string, error) {
	t.Helper()
	args := append([]string{"apply", "-f", writeFile(t, "mcp.yaml", content), "--account", "a1"}, extra...)
	out, _, err := e.run(args...)
	return out, err
}

func TestApplyCreatesAnMcpServerWithItsBindings(t *testing.T) {
	e, store := mcpApplyEnv(t)
	out, err := applyMcp(t, e, mcpFile)
	if err != nil {
		t.Fatal(err)
	}
	if want := "mcp-server/weather created version 1\nbinding weather/dev created"; strings.TrimSpace(out) != want {
		t.Errorf("output = %q, want %q", out, want)
	}
	if len(store.creates) != 1 || len(store.bindingCreates) != 0 || len(store.updates) != 0 {
		t.Fatalf("creates=%d bindings=%d updates=%d", len(store.creates), len(store.bindingCreates), len(store.updates))
	}
	req := store.creates[0]
	spec := req.GetSpec()
	if req.GetAccountId() != "a1" || spec.GetName() != "weather" || spec.GetTitle() != "Weather" || spec.GetDescription() != "forecasts" || spec.GetTransport() != "streamable_http" ||
		spec.GetAuthType() != "api_key" || spec.GetAuthConfig()["header"] != "X-Key" || !spec.GetForwardUserToken() ||
		req.GetInitialBinding().GetEnvironment() != "dev" || req.GetInitialBinding().GetUrl() != "https://dev.example.test/mcp" {
		t.Errorf("create sent = %v", req)
	}
	if got := store.callLog()[0]; got != "ListMcpServers" {
		t.Errorf("first call = %q, want the lookup by name", got)
	}
	if len(store.includes) != 1 || !store.includes[0] {
		t.Errorf("the lookup must include archived servers: %v", store.includes)
	}
}

func TestApplyMcpServerRefusesAFileWithoutABinding(t *testing.T) {
	for name, content := range map[string]string{
		"no key":         strings.Replace(mcpFile, "  bindings:\n    - {environment: dev, url: \"https://dev.example.test/mcp\"}\n", "", 1),
		"empty list":     strings.Replace(mcpFile, "  bindings:\n    - {environment: dev, url: \"https://dev.example.test/mcp\"}\n", "  bindings: []\n", 1),
		"no url":         strings.Replace(mcpFile, "url: \"https://dev.example.test/mcp\"", "url: \"\"", 1),
		"no env":         strings.Replace(mcpFile, "environment: dev", "environment: \"\"", 1),
		"bad env":        strings.Replace(mcpFile, "environment: dev", "environment: qa", 1),
		"a bad name":     strings.Replace(mcpFile, "name: weather", "name: \"\"", 1),
		"generation 0":   strings.Replace(mcpFile, "  name: weather\n", "  name: weather\n  generation: 0\n", 1),
		"generation big": strings.Replace(mcpFile, "  name: weather\n", "  name: weather\n  generation: 2147483648\n", 1),
	} {
		t.Run(name, func(t *testing.T) {
			e, store := mcpApplyEnv(t)
			_, err := applyMcp(t, e, content)
			if err == nil {
				t.Fatal("accepted")
			}
			if got := store.callLog(); len(got) != 0 {
				t.Errorf("a refused file reached the API: %v", got)
			}
		})
	}
	e, _ := mcpApplyEnv(t)
	_, err := applyMcp(t, e, strings.Replace(mcpFile, "  bindings:\n    - {environment: dev, url: \"https://dev.example.test/mcp\"}\n", "", 1))
	if err == nil || !strings.Contains(err.Error(), "binding") {
		t.Errorf("err = %v, want it to name the missing binding", err)
	}
}

func TestApplyMcpServerCreatesSpecificEnvironmentsBeforeAll(t *testing.T) {
	e, store := mcpApplyEnv(t)
	if _, err := applyMcp(t, e, mcpFileWith("all", "prod", "dev")); err != nil {
		t.Fatal(err)
	}
	if got := store.creates[0].GetInitialBinding().GetEnvironment(); got != "prod" {
		t.Errorf("initial binding = %q, want the first specific environment of the file, prod", got)
	}
	var order []string
	for _, b := range store.bindingCreates {
		order = append(order, b.GetBinding().GetEnvironment())
	}
	if strings.Join(order, ",") != "dev,all" {
		t.Errorf("further bindings = %v, want dev then all last", order)
	}

	// A file with only all makes all the initial binding.
	e, store = mcpApplyEnv(t)
	if _, err := applyMcp(t, e, mcpFileWith("all")); err != nil {
		t.Fatal(err)
	}
	if got := store.creates[0].GetInitialBinding().GetEnvironment(); got != "all" || len(store.bindingCreates) != 0 {
		t.Errorf("initial = %q, further = %d, want all alone", got, len(store.bindingCreates))
	}
}

func TestApplyMcpServerReportsPartialCreateAndCompletesOnReapply(t *testing.T) {
	e, store := mcpApplyEnv(t)
	store.fail = map[string]error{"CreateMcpBinding:dev": status.Error(codes.Unavailable, "down")}
	_, err := applyMcp(t, e, mcpFileWith("prod", "dev", "stg"))
	if err == nil {
		t.Fatal("err = nil")
	}
	for _, w := range []string{"weather", "created", "version 1", "weather/prod", "dev", "stg", "apply again", "down", "code = Unavailable"} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("err = %q, missing %q", err, w)
		}
	}
	if store.server() == nil || len(store.bindingsOf()) != 1 {
		t.Fatalf("after the failure the server and the first binding must stay: %v", store.bindingsOf())
	}
	store.fail = nil
	out, err := applyMcp(t, e, mcpFileWith("prod", "dev", "stg"))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"mcp-server/weather unchanged version 1", "binding weather/prod unchanged", "binding weather/dev created", "binding weather/stg created"} {
		if !strings.Contains(out, w) {
			t.Errorf("output = %q, missing %q", out, w)
		}
	}
	if len(store.creates) != 1 || len(store.bindingsOf()) != 3 {
		t.Errorf("creates=%d bindings=%v", len(store.creates), store.bindingsOf())
	}
}

func TestApplyingTheSameMcpServerAgainChangesNothing(t *testing.T) {
	for name, content := range map[string]string{
		"all stated": mcpFile,
		// An empty transport is sse, an empty auth type is none, and the auth config of none is dropped.
		"defaults left out":  "apiVersion: robotelos.io/v1\nkind: McpServer\nmetadata:\n  name: weather\nspec:\n  title: Weather\n  bindings:\n    - {environment: dev, url: \"https://dev.example.test/mcp\"}\n",
		"none with a config": "apiVersion: robotelos.io/v1\nkind: McpServer\nmetadata:\n  name: weather\nspec:\n  transport: sse\n  authType: none\n  authConfig: {header: X}\n  bindings:\n    - {environment: dev, url: \"https://dev.example.test/mcp\"}\n",
	} {
		t.Run(name, func(t *testing.T) {
			e, store := mcpApplyEnv(t)
			if _, err := applyMcp(t, e, content); err != nil {
				t.Fatal(err)
			}
			before, beforeBindings := store.server(), store.bindingsOf()
			out, err := applyMcp(t, e, content)
			if err != nil {
				t.Fatal(err)
			}
			if want := "mcp-server/weather unchanged version 1\nbinding weather/dev unchanged"; strings.TrimSpace(out) != want {
				t.Errorf("output = %q, want %q", out, want)
			}
			if store.writes() != 1 {
				t.Errorf("writes = %d, want only the first create", store.writes())
			}
			if after := store.server(); !proto.Equal(before, after) {
				t.Errorf("the server moved: %v -> %v", before, after)
			}
			for env, b := range store.bindingsOf() {
				if !proto.Equal(b, beforeBindings[env]) {
					t.Errorf("binding %s moved", env)
				}
			}
		})
	}
}

func TestApplyMcpServerUpdatesTitleAndDescriptionOnTheVersionRead(t *testing.T) {
	e, store := mcpApplyEnv(t)
	store.seed("weather", false, "dev")
	var was string
	store.edit(func(sv *controlplanev1.McpServer) {
		sv.Title, sv.Description, sv.Version = "Old", "old text", 4
		was = formatTime(sv.UpdatedAt)
	})
	out, err := applyMcp(t, e, mcpFile)
	if err != nil {
		t.Fatal(err)
	}
	if want := "mcp-server/weather changed: was version 4 (updated_at " + was + "), now version 4\nbinding weather/dev unchanged"; strings.TrimSpace(out) != want {
		t.Errorf("output = %q, want %q", out, want)
	}
	if len(store.updates) != 1 {
		t.Fatalf("updates = %d", len(store.updates))
	}
	u := store.updates[0]
	if u.GetServerId() != "sv1" || u.ExpectedVersion == nil || *u.ExpectedVersion != 4 || u.GetForce() {
		t.Errorf("update = %v, want the version read, 4, and no force", u)
	}
	want := &controlplanev1.McpServerSpec{
		Name: "weather", Title: "Weather", Description: "forecasts", Transport: "streamable_http", AuthType: "api_key",
		AuthConfig: map[string]string{"header": "X-Key"}, ForwardUserToken: true,
	}
	if !proto.Equal(u.GetSpec(), want) {
		t.Errorf("spec sent = %v, want the stored spec with only title and description replaced: %v", u.GetSpec(), want)
	}
}

func TestApplyMcpServerRefusesAChangedConnectionFieldBeforeAnyWrite(t *testing.T) {
	const withAuth = "  authType: basic_auth\n  authConfig:\n    username: u\n"
	for _, c := range []struct {
		name     string
		content  string
		wants    []string
		contains string
	}{
		{"url", strings.Replace(mcpFile, "https://dev.example.test/mcp", "https://new.example.test/mcp", 1), []string{"dev", "https://dev.example.test/mcp", "https://new.example.test/mcp"}, "mcp-server binding update"},
		{"transport", strings.Replace(mcpFile, "streamable_http", "sse", 1), []string{"transport", "streamable_http", "sse"}, "mcp-server update"},
		{"authType", strings.Replace(mcpFile, "  authType: api_key\n  authConfig:\n    header: X-Key\n", withAuth, 1), []string{"authType", "api_key", "basic_auth"}, "mcp-server update"},
		{"authConfig", strings.Replace(mcpFile, "header: X-Key", "header: X-Other", 1), []string{"authConfig", "X-Key", "X-Other"}, "mcp-server update"},
		{"forwardUserToken", strings.Replace(mcpFile, "forwardUserToken: true", "forwardUserToken: false", 1), []string{"forwardUserToken", "true", "false"}, "mcp-server update"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, store := mcpApplyEnv(t)
			store.seed("weather", false, "dev")
			// The file also changes the title and adds a binding: neither may be written when the connection change is refused.
			content := strings.Replace(c.content, "title: Weather", "title: Other", 1)
			content = strings.Replace(content, "  bindings:\n", "  bindings:\n    - {environment: stg, url: \"https://stg.example.test/mcp\"}\n", 1)
			_, err := applyMcp(t, e, content)
			if err == nil {
				t.Fatal("accepted a changed connection field")
			}
			for _, w := range append(c.wants, c.contains) {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("err = %q, missing %q", err, w)
				}
			}
			if store.writes() != 0 {
				t.Errorf("a refused apply wrote %d times", store.writes())
			}
		})
	}
}

func TestApplyMcpServerRefusesASpecificBindingThatWouldShadowAll(t *testing.T) {
	for _, env := range []string{"dev", "stg", "prod"} {
		e, store := mcpApplyEnv(t)
		store.seed("weather", false, "all")
		content := strings.Replace(mcpFileWith("all", env), "title: Weather", "title: Other", 1)
		_, err := applyMcp(t, e, content)
		if err == nil {
			t.Fatalf("%s: a binding that shadows all was accepted", env)
		}
		for _, w := range []string{env, "all", "mcp-server binding create"} {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: err = %q, missing %q", env, err, w)
			}
		}
		if store.writes() != 0 {
			t.Errorf("%s: a refused apply wrote %d times", env, store.writes())
		}
	}
}

func TestApplyMcpServerAddsABindingForAnEnvironmentWithNone(t *testing.T) {
	e, store := mcpApplyEnv(t)
	store.seed("weather", false, "dev")
	out, err := applyMcp(t, e, mcpFileWith("dev", "stg", "all"))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"mcp-server/weather unchanged version 1", "binding weather/dev unchanged", "binding weather/stg created", "binding weather/all created"} {
		if !strings.Contains(out, w) {
			t.Errorf("output = %q, missing %q", out, w)
		}
	}
	if got := store.bindingsOf(); len(got) != 3 || got["stg"].GetUrl() != testBindingURL("stg") {
		t.Errorf("bindings = %v", got)
	}
	var order []string
	for _, b := range store.bindingCreates {
		order = append(order, b.GetBinding().GetEnvironment())
	}
	if strings.Join(order, ",") != "stg,all" {
		t.Errorf("creates = %v, want the specific environment before all", order)
	}
}

func TestApplyMcpServerLeavesUnlistedBindingsAlone(t *testing.T) {
	e, store := mcpApplyEnv(t)
	store.seed("weather", false, "dev", "stg", "all")
	out, err := applyMcp(t, e, mcpFileWith("dev"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "stg") || strings.Contains(out, "all") {
		t.Errorf("output = %q mentions bindings the file does not name", out)
	}
	if got := store.bindingsOf(); len(got) != 3 {
		t.Errorf("bindings = %v, want all three to stay", got)
	}
	for _, c := range store.callLog() {
		if strings.HasPrefix(c, "Delete") || strings.HasPrefix(c, "UpdateMcpBinding") {
			t.Errorf("apply called %s", c)
		}
	}
	if store.writes() != 0 {
		t.Errorf("writes = %d", store.writes())
	}
}

func TestApplyMcpServerRefusesDuplicateEnvironments(t *testing.T) {
	e, store := mcpApplyEnv(t)
	content := mcpFileWith("dev", "stg", "dev")
	_, err := applyMcp(t, e, content)
	if err == nil || !strings.Contains(err.Error(), "dev") || !strings.Contains(err.Error(), "twice") {
		t.Fatalf("err = %v, want a refusal that names the environment listed twice", err)
	}
	if got := store.callLog(); len(got) != 0 {
		t.Errorf("a refused file reached the API: %v", got)
	}
}

func TestApplyMcpServerRefusesANewBindingOnAnArchivedServerBeforeAnyWrite(t *testing.T) {
	e, store := mcpApplyEnv(t)
	store.seed("weather", true, "dev")
	content := strings.Replace(mcpFileWith("dev", "stg"), "title: Weather", "title: Other", 1)
	_, err := applyMcp(t, e, content)
	if err == nil || !strings.Contains(err.Error(), "archived") || !strings.Contains(err.Error(), "stg") {
		t.Fatalf("err = %v, want a refusal that names the archived server and the environment", err)
	}
	if store.writes() != 0 {
		t.Errorf("a refused apply wrote %d times, the title update must not land alone", store.writes())
	}
	if store.server().GetTitle() != "Weather" {
		t.Error("the title changed")
	}
}

func TestApplyMcpServerAppliesTitleOnAnArchivedServer(t *testing.T) {
	e, store := mcpApplyEnv(t)
	store.seed("weather", true, "dev")
	out, err := applyMcp(t, e, strings.Replace(mcpFile, "title: Weather", "title: Other", 1))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "mcp-server/weather changed") || !strings.Contains(out, "archived") {
		t.Errorf("output = %q, want a changed server that says archived", out)
	}
	if sv := store.server(); sv.GetTitle() != "Other" || sv.GetArchivedAt() == nil {
		t.Errorf("server = %v, want the new title and still archived", sv)
	}
}

func TestApplyMcpServerRefusesAGenerationThatIsNotTheStoredVersion(t *testing.T) {
	e, store := mcpApplyEnv(t)
	store.seed("weather", false, "dev")
	store.edit(func(sv *controlplanev1.McpServer) { sv.Version = 4 })
	withGeneration := func(g string) string {
		return strings.Replace(strings.Replace(mcpFile, "  name: weather\n", "  name: weather\n  generation: "+g+"\n", 1), "title: Weather", "title: Other", 1)
	}
	_, err := applyMcp(t, e, withGeneration("3"))
	if err == nil || !strings.Contains(err.Error(), "3") || !strings.Contains(err.Error(), "version 4") || !strings.Contains(err.Error(), "nothing was written") {
		t.Fatalf("err = %v, want both numbers named", err)
	}
	if store.writes() != 0 {
		t.Errorf("writes = %d", store.writes())
	}
	if _, err := applyMcp(t, e, withGeneration("4")); err != nil || len(store.updates) != 1 {
		t.Fatalf("a matching generation: err = %v, updates = %d", err, len(store.updates))
	}
	for _, u := range store.updates {
		if u.GetForce() {
			t.Error("apply sent force")
		}
	}

	// A generation for a server that does not exist.
	e, store = mcpApplyEnv(t)
	_, err = applyMcp(t, e, withGeneration("2"))
	if err == nil || !strings.Contains(err.Error(), "generation") || !strings.Contains(err.Error(), "weather") || store.writes() != 0 {
		t.Fatalf("err = %v, writes = %d, want a refusal naming the generation and the server", err, store.writes())
	}
}

func TestApplyMcpServerNameMatchIsExactAndReadsAllPages(t *testing.T) {
	e, store := mcpApplyEnv(t)
	store.pageSize = 1
	store.seed("weather-2", false, "dev")
	store.seed("Weather", false, "dev")
	store.seed("wea_her", false, "dev")
	store.seed("weather", false, "dev") // on the last page
	store.edit(func(sv *controlplanev1.McpServer) { sv.Title = "Old" })
	out, err := applyMcp(t, e, mcpFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "mcp-server/weather changed") || len(store.updates) != 1 || store.updates[0].GetServerId() != "sv4" || len(store.creates) != 0 {
		t.Fatalf("out = %q, updates = %v, creates = %d, want the update of the server with that exact name on the last page", out, store.updates, len(store.creates))
	}
	// A name with an underscore, which the list takes for any one character, is not the server it matches.
	e, store = mcpApplyEnv(t)
	store.seed("weather", false, "dev")
	out, err = applyMcp(t, e, strings.Replace(mcpFile, "name: weather", "name: wea_her", 1))
	if err != nil || !strings.Contains(out, "mcp-server/wea_her created") || len(store.updates) != 0 {
		t.Fatalf("out = %q, err = %v, updates = %v, want a create", out, err, store.updates)
	}
}

func TestApplyMcpServerRefusesCredentialAndUnknownKeys(t *testing.T) {
	for _, c := range []struct{ name, old, new, key string }{
		{"credential in the spec", "  forwardUserToken: true\n", "  forwardUserToken: true\n  credential: sk-123\n", "credential"},
		{"secretRef in the spec", "  forwardUserToken: true\n", "  forwardUserToken: true\n  secretRef: secret://x\n", "secretRef"},
		{"url outside a binding", "  forwardUserToken: true\n", "  forwardUserToken: true\n  url: https://x.test/mcp\n", "url"},
		{"credential in a binding", "{environment: dev,", "{credential: sk-123, environment: dev,", "credential"},
		{"secretRef in a binding", "{environment: dev,", "{secretRef: secret://x, environment: dev,", "secretRef"},
		{"unknown key", "  forwardUserToken: true\n", "  forwardUserToken: true\n  colour: blue\n", "colour"},
		{"unknown metadata key", "  name: weather\n", "  name: weather\n  scope: team\n", "scope"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, store := mcpApplyEnv(t)
			_, err := applyMcp(t, e, strings.Replace(mcpFile, c.old, c.new, 1))
			if err == nil || !strings.Contains(err.Error(), c.key) {
				t.Fatalf("err = %v, want a refusal that names %q", err, c.key)
			}
			if strings.Contains(err.Error(), "sk-123") {
				t.Errorf("the error shows the credential: %v", err)
			}
			if got := store.callLog(); len(got) != 0 {
				t.Errorf("a refused file reached the API: %v", got)
			}
		})
	}
}

func TestApplyMcpServerNeverPrintsASecretRef(t *testing.T) {
	e, store := mcpApplyEnv(t)
	store.seed("weather", false, "dev")
	store.seed("other", false)
	for name, content := range map[string]string{
		"unchanged":     mcpFile,
		"added binding": mcpFileWith("dev", "stg"),
		"created":       strings.Replace(mcpFile, "name: weather", "name: fresh", 1),
	} {
		for _, format := range []string{"text", "json"} {
			out, err := applyMcp(t, e, content, "-o", format)
			if err != nil {
				t.Fatalf("%s %s: %v", name, format, err)
			}
			for _, bad := range []string{"secret://", "secret_ref"} {
				if strings.Contains(out, bad) {
					t.Errorf("%s %s: output shows %q: %s", name, format, bad, out)
				}
			}
			if format == "json" {
				var items []map[string]any
				if err := json.Unmarshal([]byte(out), &items); err != nil {
					t.Fatalf("%s: output is not JSON: %v\n%s", name, err, out)
				}
				for _, item := range items {
					if ref, _ := item["secretRef"].(string); ref != "" {
						t.Errorf("%s: a message carries secretRef %q", name, ref)
					}
				}
				if len(items) < 2 && name != "created" {
					t.Errorf("%s: json has %d messages, want the server and its bindings", name, len(items))
				}
				if strings.Contains(out, "created version") {
					t.Errorf("%s: JSON output has the text line", name)
				}
			}
		}
	}
}

func TestApplyMcpServerSendsTheAccountOnEveryCall(t *testing.T) {
	e, store := mcpApplyEnv(t)
	if _, err := applyMcp(t, e, mcpFile); err != nil {
		t.Fatal(err)
	}
	if _, err := applyMcp(t, e, strings.Replace(mcpFileWith("dev", "stg"), "title: Weather", "title: Other", 1)); err != nil {
		t.Fatal(err)
	}
	if len(store.accounts) != 7 || len(store.accounts) != len(store.callLog()) {
		t.Fatalf("calls = %v", store.callLog())
	}
	for i, a := range store.accounts {
		if a != "a1" {
			t.Errorf("call %d (%s) carried account %q, want a1", i, store.callLog()[i], a)
		}
	}
}

func TestApplyMcpServerErrorsKeepTheirContextAndCause(t *testing.T) {
	aborted := status.Error(codes.Aborted, "retry the transaction")
	for _, c := range []struct {
		name    string
		seed    bool
		content string
		rpc     string
		err     error
		code    codes.Code
		wants   []string
	}{
		{"list fails", false, mcpFile, "ListMcpServers", status.Error(codes.Unavailable, "down"), codes.Unavailable, []string{`look up MCP server "weather"`, "down"}},
		{"get fails", true, mcpFile, "GetMcpServer", status.Error(codes.NotFound, "gone"), codes.NotFound, []string{`read MCP server "weather"`, "gone"}},
		{"bindings cannot be listed", true, mcpFile, "ListMcpBindings", status.Error(codes.PermissionDenied, "no read permission"), codes.PermissionDenied, []string{`bindings of MCP server "weather"`, "no read permission"}},
		{"create fails", false, mcpFile, "CreateMcpServer", status.Error(codes.InvalidArgument, "bad spec"), codes.InvalidArgument, []string{`create MCP server "weather"`, "bad spec"}},
		{"name taken", false, mcpFile, "CreateMcpServer", status.Error(codes.AlreadyExists, "name taken"), codes.AlreadyExists, []string{`create MCP server "weather"`, "name taken"}},
		{"update fails", true, strings.Replace(mcpFile, "title: Weather", "title: Other", 1), "UpdateMcpServer", status.Error(codes.PermissionDenied, "no manage permission"), codes.PermissionDenied, []string{`update MCP server "weather"`, "no manage permission"}},
		{"aborted without details", true, strings.Replace(mcpFile, "title: Weather", "title: Other", 1), "UpdateMcpServer", aborted, codes.Aborted, []string{`update MCP server "weather"`, "retry the transaction"}},
		{"binding create fails", true, mcpFileWith("dev", "stg"), "CreateMcpBinding", status.Error(codes.InvalidArgument, "http is not allowed"), codes.InvalidArgument, []string{"weather/stg", "http is not allowed"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, store := mcpApplyEnv(t)
			if c.seed {
				store.seed("weather", false, "dev")
			}
			store.fail = map[string]error{c.rpc: c.err}
			_, err := applyMcp(t, e, c.content)
			if err == nil {
				t.Fatal("err = nil")
			}
			for _, w := range c.wants {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("err = %q, missing %q", err, w)
				}
			}
			if strings.Contains(err.Error(), "changed while it was applied") {
				t.Errorf("err = %q claims a conflict the server did not report", err)
			}
			if !strings.Contains(err.Error(), "code = "+c.code.String()) {
				t.Errorf("err = %q, want the server status %v to stay in the message", err, c.code)
			}
		})
	}
}

func TestApplyMcpServerNamesTheStoredVersionWhenTheServerMovedOnAfterTheRead(t *testing.T) {
	e, store := mcpApplyEnv(t)
	store.seed("weather", false, "dev")
	// Someone else changes the server between the read and the write: the update is on the version read and is refused.
	store.fail = nil
	e.mcp.hook = &movingMcp{storeMcpServers: store}
	_, err := applyMcp(t, e, strings.Replace(mcpFile, "title: Weather", "title: Other", 1))
	if err == nil || !strings.Contains(err.Error(), "changed while it was applied") || !strings.Contains(err.Error(), "version 5") || !strings.Contains(err.Error(), "version 1") {
		t.Fatalf("err = %v, want both versions named", err)
	}
	if store.server().GetTitle() != "Weather" {
		t.Error("the stale update was stored")
	}
}

// movingMcp lets someone else move the server right before the update arrives.
type movingMcp struct{ *storeMcpServers }

func (m *movingMcp) UpdateMcpServer(ctx context.Context, r *controlplanev1.UpdateMcpServerRequest) (*controlplanev1.McpServer, error) {
	m.edit(func(sv *controlplanev1.McpServer) { sv.Version = 5 })
	return m.storeMcpServers.UpdateMcpServer(ctx, r)
}

func TestMcpServerCreateIsGoneButBindingCreateStays(t *testing.T) {
	e := newCLIEnv(t)
	e.mcp.reset()
	for _, args := range [][]string{
		{"mcp-server", "create", "a1", "--name", "x", "--url", "https://x.test/mcp", "--environment", "dev"},
		{"mcp-server", "create", "a1"},
	} {
		_, _, err := e.run(args...)
		if err == nil {
			t.Fatalf("%v: accepted", args)
		}
		if !strings.Contains(err.Error(), "unknown command") || !strings.Contains(err.Error(), "apply -f") || !strings.Contains(err.Error(), "McpServer file") {
			t.Errorf("%v: err = %q, want an unknown command that points to apply -f with a McpServer file", args, err)
		}
	}
	if calls, _ := e.mcp.snapshot(); len(calls) != 0 {
		t.Fatalf("a removed command reached the API: %v", calls)
	}
	if _, stderr, err := e.run("mcp-server", "binding", "create", "a1", "s1", "--url", "https://x.test/mcp", "--environment", "stg"); err != nil {
		t.Fatalf("binding create: %v (%s)", err, stderr)
	}
	if calls, _ := e.mcp.snapshot(); len(calls) != 1 || calls[0] != "CreateMcpBinding:a1/s1/stg" {
		t.Errorf("binding create reached %v", calls)
	}
	if _, _, err := e.run("mcp-server", "update", "a1", "s1", "--title", "T"); err != nil {
		t.Errorf("mcp-server update must stay: %v", err)
	}
}

func TestMcpServerGroupStillRefusesAnUnknownFlag(t *testing.T) {
	e := newCLIEnv(t)
	e.mcp.reset()
	_, _, err := e.run("mcp-server", "--bogus")
	if err == nil || !strings.Contains(err.Error(), "bogus") {
		t.Fatalf("mcp-server --bogus: err = %v, want an unknown flag error naming it", err)
	}
	if _, _, err := e.run("mcp-server", "bogus", "a1"); err == nil {
		t.Error("an unknown subcommand was accepted")
	}
}

func TestApplyMcpServerChangesADescriptionAloneAndKeepsTheTitle(t *testing.T) {
	e, store := mcpApplyEnv(t)
	store.seed("weather", false, "dev")
	store.edit(func(sv *controlplanev1.McpServer) { sv.Title, sv.Description = "Weather", "old text" })
	out, err := applyMcp(t, e, mcpFile)
	if err != nil || !strings.Contains(out, "mcp-server/weather changed: was version 1 (updated_at ") {
		t.Fatalf("out = %q, err = %v; want a changed line for a description-only change", out, err)
	}
	if len(store.updates) != 1 || store.updates[0].GetSpec().GetTitle() != "Weather" || store.updates[0].GetSpec().GetDescription() != "forecasts" {
		t.Fatalf("updates = %v", store.updates)
	}
}
