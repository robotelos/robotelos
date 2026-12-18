// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpapi

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/coreos/go-oidc/v3/oidc/oidctest"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/emptypb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/internal/version"
	"github.com/robotelos/robotelos/runtime/controlplane/accounts"
	"github.com/robotelos/robotelos/runtime/controlplane/apiserver"
	"github.com/robotelos/robotelos/runtime/controlplane/authoring"
	"github.com/robotelos/robotelos/runtime/controlplane/bearerauth"
	"github.com/robotelos/robotelos/runtime/internal/domain/apiidentity"
)

const testAudience = "robotelos-api"

// fakeAccounts records what the gRPC server saw, so tests can prove that the
// caller's identity and the tool arguments crossed both hops.
type fakeAccounts struct {
	controlplanev1.UnimplementedAccountsServer
	mu         sync.Mutex
	principal  apiidentity.Principal
	invitation *controlplanev1.CreateAccountInvitationRequest
	membersErr error
	calls      []string
}

func (f *fakeAccounts) record(ctx context.Context) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.principal, _ = apiidentity.FromContext(ctx)
}

func (f *fakeAccounts) ListAccounts(ctx context.Context, _ *controlplanev1.ListAccountsRequest) (*controlplanev1.ListAccountsResponse, error) {
	f.record(ctx)
	return &controlplanev1.ListAccountsResponse{Accounts: []*controlplanev1.Account{{Id: "account-1", Name: "Northwind", AccountRole: "owner"}}}, nil
}

func (f *fakeAccounts) GetAccountMembers(ctx context.Context, request *controlplanev1.GetAccountMembersRequest) (*controlplanev1.AccountMembers, error) {
	f.record(ctx)
	f.mu.Lock()
	err := f.membersErr
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return &controlplanev1.AccountMembers{Account: &controlplanev1.Account{Id: request.GetAccountId()}, CanManageInvitations: true}, nil
}

func (f *fakeAccounts) CreateAccountInvitation(ctx context.Context, request *controlplanev1.CreateAccountInvitationRequest) (*controlplanev1.CreateAccountInvitationResponse, error) {
	f.record(ctx)
	f.mu.Lock()
	f.invitation = request
	f.mu.Unlock()
	return &controlplanev1.CreateAccountInvitationResponse{Invitation: &controlplanev1.AccountInvitation{Id: "invite-1", Email: request.GetEmail(), Token: "one-time"}}, nil
}

type provisioner struct{}

func (provisioner) ProvisionIdentity(context.Context, string, string, string, string) (accounts.User, error) {
	return accounts.User{ID: "user-1", Email: "alex@example.test", DisplayName: "Alex Example"}, nil
}

type harness struct {
	url       string
	issuer    string
	key       *rsa.PrivateKey
	api       *fakeAccounts
	models    *fakeModels
	prompts   *fakePrompts
	skills    *fakeSkills
	mcp       *fakeMcpServers
	agents    *fakeAgents
	personas  *fakePersonas
	mockUsers *controlplanev1.UnimplementedMockUsersServer
	voices    *fakeVoices
	rollouts  *fakeRollouts
	usage     *fakeUsage
	plans     *fakePlans
	billing   *fakeBilling
	secrets   *fakeSecrets
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	idp := &oidctest.Server{PublicKeys: []oidctest.PublicKey{{PublicKey: key.Public(), KeyID: "k", Algorithm: oidc.RS256}}}
	idpServer := httptest.NewServer(idp)
	t.Cleanup(idpServer.Close)
	idp.SetIssuer(idpServer.URL)
	authenticator, err := bearerauth.New(context.Background(), bearerauth.Config{Issuer: idpServer.URL, Audience: testAudience}, provisioner{})
	if err != nil {
		t.Fatal(err)
	}

	api := &fakeAccounts{}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	grpcServer := apiserver.New(authenticator.AuthFunc(), api, logger)
	models := &fakeModels{}
	controlplanev1.RegisterModelsServer(grpcServer, models)
	prompts := &fakePrompts{}
	controlplanev1.RegisterPromptsServer(grpcServer, prompts)
	skills := &fakeSkills{}
	controlplanev1.RegisterSkillsServer(grpcServer, skills)
	mcpServers := &fakeMcpServers{}
	controlplanev1.RegisterMcpServersServer(grpcServer, mcpServers)
	agents := &fakeAgents{}
	controlplanev1.RegisterAgentsServer(grpcServer, agents)
	personas := &fakePersonas{}
	controlplanev1.RegisterPersonasServer(grpcServer, personas)
	mockUsers := &controlplanev1.UnimplementedMockUsersServer{}
	controlplanev1.RegisterMockUsersServer(grpcServer, mockUsers)
	voices := &fakeVoices{}
	controlplanev1.RegisterVoiceCatalogServer(grpcServer, voices)
	rollouts := &fakeRollouts{}
	controlplanev1.RegisterAgentRolloutsServer(grpcServer, rollouts)
	usage := &fakeUsage{}
	controlplanev1.RegisterUsageServer(grpcServer, usage)
	controlplanev1.RegisterUsageAdminServer(grpcServer, usage)
	plans := &fakePlans{}
	controlplanev1.RegisterPlanAdminServer(grpcServer, plans)
	billing := &fakeBilling{}
	controlplanev1.RegisterBillingServer(grpcServer, billing)
	secrets := &fakeSecrets{}
	controlplanev1.RegisterSecretsServer(grpcServer, secrets)
	listener := bufconn.Listen(1 << 20)
	go func() { _ = grpcServer.Serve(listener) }()
	t.Cleanup(grpcServer.Stop)
	conn, err := grpc.NewClient("passthrough:///api", grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) {
		return listener.Dial()
	}), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	mux := http.NewServeMux()
	web := httptest.NewServer(mux)
	t.Cleanup(web.Close)
	handler, err := NewHandler(Config{
		Client: controlplanev1.NewAccountsClient(conn), Models: controlplanev1.NewModelsClient(conn), Prompts: controlplanev1.NewPromptsClient(conn), Skills: controlplanev1.NewSkillsClient(conn), McpServers: controlplanev1.NewMcpServersClient(conn), Agents: controlplanev1.NewAgentsClient(conn), Personas: controlplanev1.NewPersonasClient(conn), MockUsers: controlplanev1.NewMockUsersClient(conn), Channels: controlplanev1.NewChannelsClient(conn), Voices: controlplanev1.NewVoiceCatalogClient(conn), Rollouts: controlplanev1.NewAgentRolloutsClient(conn), Usage: controlplanev1.NewUsageClient(conn), UsageAdmin: controlplanev1.NewUsageAdminClient(conn), Plans: controlplanev1.NewPlanAdminClient(conn), Billing: controlplanev1.NewBillingClient(conn), Secrets: controlplanev1.NewSecretsClient(conn), Verifier: authenticator,
		PublicURL: web.URL, AuthorizationServer: idpServer.URL, Logger: logger,
	})
	if err != nil {
		t.Fatal(err)
	}
	mux.Handle("/", handler)
	return &harness{url: web.URL, issuer: idpServer.URL, key: key, api: api, models: models, prompts: prompts, skills: skills, mcp: mcpServers, agents: agents, personas: personas, mockUsers: mockUsers, voices: voices, rollouts: rollouts, usage: usage, plans: plans, billing: billing, secrets: secrets}
}

func (h *harness) token(overrides map[string]string) string {
	claims := map[string]string{
		// A client that was trusted: it may write, which includes reading.
		"scope": `"openid mcp:write"`,
		"iss":   strconv.Quote(h.issuer), "aud": strconv.Quote(testAudience), "sub": `"kc-1"`,
		"exp":   strconv.FormatInt(time.Now().Add(5*time.Minute).Unix(), 10),
		"email": `"alex@example.test"`, "email_verified": "true",
	}
	maps.Copy(claims, overrides)
	raw := "{"
	first := true
	var fields strings.Builder
	for k, v := range claims {
		if !first {
			fields.WriteString(",")
		}
		first = false
		fields.WriteString(strconv.Quote(k) + ":" + v)
	}
	raw += fields.String()
	return oidctest.SignIDToken(h.key, "k", oidc.RS256, raw+"}")
}

type bearerTransport struct{ token string }

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	response, err := http.DefaultTransport.RoundTrip(r)
	if err != nil {
		return nil, fmt.Errorf("round trip: %w", err)
	}
	return response, nil
}

func (h *harness) connect(t *testing.T, token string) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint: h.url + "/mcp", HTTPClient: &http.Client{Transport: bearerTransport{token}}, DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// Every RPC of the Accounts service, and of every authoring service (package authoring), has exactly one MCP tool, and the
// server offers no tool that has no RPC. A service that is added to the authoring list without its tools fails here.
func TestEveryRPCOfEveryServiceHasExactlyOneMCPTool(t *testing.T) {
	want := map[string]bool{}
	methods := controlplanev1.File_robotelos_controlplane_v1_accounts_proto.Services().ByName("Accounts").Methods()
	for i := range methods.Len() {
		name := string(methods.Get(i).Name())
		tool, ok := ToolForMethod[name]
		if !ok {
			t.Fatalf("RPC %s has no MCP tool: add it to ToolForMethod and register it", name)
		}
		want[tool] = true
	}
	if len(ToolForMethod) != methods.Len() {
		t.Fatalf("ToolForMethod has %d entries for %d RPCs; remove stale entries", len(ToolForMethod), methods.Len())
	}
	authoringRPCs := authoring.Methods()
	for _, rpc := range authoringRPCs {
		tool, ok := AuthoringToolForMethod[rpc]
		if !ok {
			t.Fatalf("the authoring RPC %s has no MCP tool: add it to AuthoringToolForMethod and register it", rpc)
		}
		if want[tool] {
			t.Fatalf("the tool %s serves two RPCs", tool)
		}
		want[tool] = true
	}
	for rpc := range AuthoringToolForMethod {
		if !slices.Contains(authoringRPCs, rpc) {
			t.Fatalf("AuthoringToolForMethod names %s, which is not an RPC of an authoring service", rpc)
		}
	}
	// The rollout service is covered only where a tool exists: revoke. The other four RPCs have no tool by design.
	rolloutMethods := controlplanev1.File_robotelos_controlplane_v1_platform_proto.Services().ByName("AgentRollouts").Methods()
	for rpc, tool := range RolloutToolForMethod {
		if rolloutMethods.ByName(protoreflect.Name(strings.TrimPrefix(rpc, "AgentRollouts/"))) == nil || !strings.HasPrefix(rpc, "AgentRollouts/") {
			t.Fatalf("RolloutToolForMethod names %s, which is not an RPC of AgentRollouts", rpc)
		}
		if want[tool] {
			t.Fatalf("the tool %s serves two RPCs", tool)
		}
		want[tool] = true
	}
	// The Secrets service is covered only where a tool exists: read and revoke. The intake grant has none by design
	// (TestTheSecretsServiceHasAReadAndARevokeToolAndNoGrantTool).
	for _, tool := range SecretsToolForMethod {
		if want[tool] {
			t.Fatalf("the tool %s serves two RPCs", tool)
		}
		want[tool] = true
	}
	h := newHarness(t)
	listed, err := h.connect(t, h.token(nil)).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, tool := range listed.Tools {
		got[tool.Name] = true
		if !want[tool.Name] {
			t.Errorf("tool %s has no RPC", tool.Name)
		}
		if tool.Description == "" {
			t.Errorf("tool %s has no description", tool.Name)
		}
	}
	for name := range want {
		if !got[name] {
			t.Errorf("tool %s is mapped but not registered", name)
		}
	}
}

// The Secrets service has exactly two MCP tools: one reads the state of a secret's versions and one revokes a version.
// IssueSecretIntakeGrant has none, on purpose: its result is a credential, and a value must never pass through a model
// (docs/architecture/design-secrets.md, section 5). A new RPC of the service fails here until it is decided either way.
func TestTheSecretsServiceHasAReadAndARevokeToolAndNoGrantTool(t *testing.T) {
	withTool := []string{"Secrets/GetSecret", "Secrets/RevokeSecretVersion"}
	withoutTool := []string{"Secrets/IssueSecretIntakeGrant"}
	methods := controlplanev1.File_robotelos_controlplane_v1_secrets_proto.Services().ByName("Secrets").Methods()
	for i := range methods.Len() {
		rpc := "Secrets/" + string(methods.Get(i).Name())
		_, mapped := SecretsToolForMethod[rpc]
		switch {
		case slices.Contains(withTool, rpc) && !mapped:
			t.Errorf("RPC %s has no MCP tool: add it to SecretsToolForMethod and register it", rpc)
		case slices.Contains(withoutTool, rpc) && mapped:
			t.Errorf("RPC %s must have no MCP tool: its result is a credential", rpc)
		case !slices.Contains(withTool, rpc) && !slices.Contains(withoutTool, rpc):
			t.Errorf("RPC %s of Secrets is new: decide whether it gets an MCP tool and list it in this test", rpc)
		}
	}
	for rpc := range SecretsToolForMethod {
		if !slices.Contains(withTool, rpc) {
			t.Errorf("SecretsToolForMethod names %s, which is not an RPC of Secrets with a tool", rpc)
		}
	}
	h := newHarness(t)
	listed, err := h.connect(t, h.token(nil)).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	registered := map[string]bool{}
	for _, tool := range listed.Tools {
		registered[tool.Name] = true
		if strings.Contains(tool.Name, "grant") || strings.Contains(tool.Name, "intake") {
			t.Errorf("the tool %s hands out an intake grant", tool.Name)
		}
	}
	for _, rpc := range withTool {
		if tool := SecretsToolForMethod[rpc]; tool == "" || !registered[tool] {
			t.Errorf("the tool %q of %s is not registered", tool, rpc)
		}
	}
	h.secrets.mu.Lock()
	defer h.secrets.mu.Unlock()
	if h.secrets.grants != 0 {
		t.Error("listing the tools issued an intake grant")
	}
}

func TestMCPEndpointRequiresAValidBearerTokenAndAdvertisesTheAuthorizationServer(t *testing.T) {
	h := newHarness(t)
	for name, token := range map[string]string{
		"missing":        "",
		"garbage":        "not-a-jwt",
		"wrong audience": h.token(map[string]string{"aud": `"someone-else"`}),
		"expired":        h.token(map[string]string{"exp": strconv.FormatInt(time.Now().Add(-time.Minute).Unix(), 10)}),
	} {
		t.Run(name, func(t *testing.T) {
			request, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, h.url+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
			request.Header.Set("Content-Type", "application/json")
			if token != "" {
				request.Header.Set("Authorization", "Bearer "+token)
			}
			response, err := http.DefaultClient.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = response.Body.Close() }()
			challenge := response.Header.Get("WWW-Authenticate")
			if response.StatusCode != http.StatusUnauthorized || !strings.Contains(challenge, "resource_metadata=") || !strings.Contains(challenge, "/.well-known/oauth-protected-resource") {
				t.Fatalf("status = %d, WWW-Authenticate = %q; want 401 with a resource_metadata challenge", response.StatusCode, challenge)
			}
		})
	}
}

func TestProtectedResourceMetadataIsPublicAndNamesTheAuthorizationServer(t *testing.T) {
	h := newHarness(t)
	for _, path := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"} {
		request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, h.url+path, http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		var metadata struct {
			Resource             string   `json:"resource"`
			AuthorizationServers []string `json:"authorization_servers"`
			BearerMethods        []string `json:"bearer_methods_supported"`
		}
		err = json.NewDecoder(response.Body).Decode(&metadata)
		_ = response.Body.Close()
		if err != nil || response.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d, err %v", path, response.StatusCode, err)
		}
		if metadata.Resource != h.url+"/mcp" || len(metadata.AuthorizationServers) != 1 || metadata.AuthorizationServers[0] != h.issuer || len(metadata.BearerMethods) != 1 || metadata.BearerMethods[0] != "header" {
			t.Fatalf("%s: metadata = %+v", path, metadata)
		}
	}
}

func TestToolCallsReachTheControlAPIAsTheCaller(t *testing.T) {
	h := newHarness(t)
	session := h.connect(t, h.token(nil))
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_accounts"})
	if err != nil || result.IsError {
		t.Fatalf("list_accounts = %+v, %v", result, err)
	}
	structured, _ := json.Marshal(result.StructuredContent)
	if !strings.Contains(string(structured), `"id":"account-1"`) || !strings.Contains(string(structured), `"accountRole":"owner"`) {
		t.Fatalf("structured content = %s, want the REST JSON shape", structured)
	}
	h.api.mu.Lock()
	principal := h.api.principal
	h.api.mu.Unlock()
	if principal.UserID != "user-1" || principal.Email != "alex@example.test" {
		t.Fatalf("the Control API saw %+v, want the user resolved from the forwarded token", principal)
	}
}

func TestToolArgumentsAreForwardedAndRequiredOnesEnforced(t *testing.T) {
	h := newHarness(t)
	session := h.connect(t, h.token(nil))
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "create_account_invitation",
		Arguments: map[string]any{"account_id": "account-1", "email": "sam@example.test", "account_role": "developer"},
	})
	if err != nil || result.IsError {
		t.Fatalf("create_account_invitation = %+v, %v", result, err)
	}
	h.api.mu.Lock()
	got := h.api.invitation
	h.api.mu.Unlock()
	if got.GetAccountId() != "account-1" || got.GetEmail() != "sam@example.test" || got.GetAccountRole() != "developer" {
		t.Fatalf("the Control API received %v", got)
	}
	if result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_account_members", Arguments: map[string]any{}}); err == nil && !result.IsError {
		t.Fatal("get_account_members without account_id succeeded")
	}
}

func TestControlAPIFailuresBecomeToolErrors(t *testing.T) {
	h := newHarness(t)
	session := h.connect(t, h.token(nil))
	for name, test := range map[string]struct {
		err  error
		code string
	}{
		"not found": {status.Error(codes.NotFound, "account not found"), "NotFound"},
		"internal":  {status.Error(codes.Internal, "members could not be loaded"), "Internal"},
	} {
		t.Run(name, func(t *testing.T) {
			h.api.mu.Lock()
			h.api.membersErr = test.err
			h.api.mu.Unlock()
			result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_account_members", Arguments: map[string]any{"account_id": "x"}})
			if err != nil || !result.IsError {
				t.Fatalf("result = %+v, err = %v; want a tool error", result, err)
			}
			text := result.Content[0].(*mcp.TextContent).Text
			if !strings.Contains(text, test.code) || !strings.Contains(text, status.Convert(test.err).Message()) {
				t.Fatalf("tool error = %q", text)
			}
		})
	}
}

func TestNewHandlerValidatesConfiguration(t *testing.T) {
	valid := Config{Client: controlplanev1.NewAccountsClient(nil), Verifier: &bearerauth.Authenticator{}, PublicURL: "https://mcp.example", AuthorizationServer: "https://idp.example"}
	if _, err := NewHandler(valid); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	for name, mutate := range map[string]func(*Config){
		"no client":      func(c *Config) { c.Client = nil },
		"no verifier":    func(c *Config) { c.Verifier = nil },
		"no public URL":  func(c *Config) { c.PublicURL = "" },
		"relative URL":   func(c *Config) { c.PublicURL = "/mcp" },
		"no auth server": func(c *Config) { c.AuthorizationServer = "" },
	} {
		config := valid
		mutate(&config)
		if _, err := NewHandler(config); err == nil {
			t.Errorf("%s: accepted an invalid configuration", name)
		}
	}
}

// Remaining RPCs of the fake record their own name, so a tool wired to the
// wrong RPC is caught by TestEveryToolCallsItsOwnRPC.
func (f *fakeAccounts) called(ctx context.Context, rpc string) {
	f.record(ctx)
	f.mu.Lock()
	f.calls = append(f.calls, rpc)
	f.mu.Unlock()
}

func (f *fakeAccounts) GetCurrentUser(ctx context.Context, _ *controlplanev1.GetCurrentUserRequest) (*controlplanev1.CurrentUser, error) {
	f.called(ctx, "GetCurrentUser")
	return &controlplanev1.CurrentUser{UserId: "user-1"}, nil
}

func (f *fakeAccounts) SetActiveAccount(ctx context.Context, request *controlplanev1.SetActiveAccountRequest) (*controlplanev1.SetActiveAccountResponse, error) {
	f.called(ctx, "SetActiveAccount:"+request.GetAccountId())
	return &controlplanev1.SetActiveAccountResponse{}, nil
}

func (f *fakeAccounts) CreateAccount(ctx context.Context, request *controlplanev1.CreateAccountRequest) (*controlplanev1.Account, error) {
	call := "CreateAccount:" + request.GetName()
	if request.GetKind() != "" {
		call += "/" + request.GetKind()
	}
	f.called(ctx, call)
	return &controlplanev1.Account{Id: "new"}, nil
}

func (f *fakeAccounts) RevokeAccountInvitation(ctx context.Context, request *controlplanev1.RevokeAccountInvitationRequest) (*controlplanev1.RevokeAccountInvitationResponse, error) {
	f.called(ctx, "RevokeAccountInvitation:"+request.GetAccountId()+"/"+request.GetInvitationId())
	return &controlplanev1.RevokeAccountInvitationResponse{}, nil
}

func (f *fakeAccounts) GetInvitation(ctx context.Context, request *controlplanev1.GetInvitationRequest) (*controlplanev1.AccountInvitation, error) {
	f.called(ctx, "GetInvitation:"+request.GetToken())
	return &controlplanev1.AccountInvitation{Id: "invite-1"}, nil
}

func (f *fakeAccounts) AcceptInvitation(ctx context.Context, request *controlplanev1.AcceptInvitationRequest) (*controlplanev1.Account, error) {
	f.called(ctx, "AcceptInvitation:"+request.GetToken())
	return &controlplanev1.Account{Id: "joined"}, nil
}

func (f *fakeAccounts) IssueConversationToken(ctx context.Context, request *controlplanev1.IssueConversationTokenRequest) (*controlplanev1.ConversationToken, error) {
	f.called(ctx, "IssueConversationToken:"+request.GetAccountId()+"/"+request.GetEnvironment()+"/"+request.GetFleetId())
	return &controlplanev1.ConversationToken{AccountId: request.GetAccountId()}, nil
}

func (f *fakeAccounts) IssueApiToken(ctx context.Context, request *controlplanev1.IssueApiTokenRequest) (*controlplanev1.ApiToken, error) { //nolint:revive // the name is fixed by the generated gRPC interface
	f.called(ctx, "IssueApiToken:"+request.GetAccountId()+"/"+strings.Join(request.GetScopes(), ","))
	return &controlplanev1.ApiToken{AccountId: request.GetAccountId(), Scopes: request.GetScopes()}, nil
}

func (f *fakeAccounts) DeletePersonalAccount(ctx context.Context, request *controlplanev1.DeletePersonalAccountRequest) (*emptypb.Empty, error) {
	f.called(ctx, "DeletePersonalAccount:"+request.GetConfirmEmail())
	return &emptypb.Empty{}, nil
}

func (f *fakeAccounts) UpdatePersonalAccount(ctx context.Context, request *controlplanev1.UpdatePersonalAccountRequest) (*controlplanev1.Account, error) {
	f.called(ctx, "UpdatePersonalAccount:"+request.GetName())
	return &controlplanev1.Account{Id: "personal-1", Name: request.GetName(), IsPersonalAccount: true}, nil
}

func TestEveryToolCallsItsOwnRPC(t *testing.T) {
	h := newHarness(t)
	session := h.connect(t, h.token(nil))
	tests := map[string]struct {
		arguments map[string]any
		want      string
	}{
		"GetCurrentUser":          {nil, "GetCurrentUser"},
		"SetActiveAccount":        {map[string]any{"account_id": "a1"}, "SetActiveAccount:a1"},
		"CreateAccount":           {map[string]any{"name": "Acme"}, "CreateAccount:Acme"},
		"RevokeAccountInvitation": {map[string]any{"account_id": "a1", "invitation_id": "i1"}, "RevokeAccountInvitation:a1/i1"},
		"GetInvitation":           {map[string]any{"token": "t1"}, "GetInvitation:t1"},
		"AcceptInvitation":        {map[string]any{"token": "t2"}, "AcceptInvitation:t2"},
		"IssueConversationToken":  {map[string]any{"account_id": "a2", "environment": "stg", "fleet_id": "f-1"}, "IssueConversationToken:a2/stg/f-1"},
		"IssueApiToken":           {map[string]any{"account_id": "a2", "scopes": []any{"agents:read", "models:read"}}, "IssueApiToken:a2/agents:read,models:read"},
		"UpdatePersonalAccount":   {map[string]any{"name": "Alex"}, "UpdatePersonalAccount:Alex"},
		"DeletePersonalAccount":   {map[string]any{"confirm_email": "alex@example.test"}, "DeletePersonalAccount:alex@example.test"},
	}
	for rpc, test := range tests {
		tool := ToolForMethod[rpc]
		h.api.mu.Lock()
		h.api.calls = nil
		h.api.mu.Unlock()
		result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: test.arguments})
		if err != nil || result.IsError {
			t.Fatalf("%s: %+v, %v", tool, result, err)
		}
		h.api.mu.Lock()
		got := append([]string(nil), h.api.calls...)
		h.api.mu.Unlock()
		if len(got) != 1 || got[0] != test.want {
			t.Errorf("tool %s reached %v, want [%s]", tool, got, test.want)
		}
	}
	// A conversation token names its environment: without one the tool is refused before the Control API.
	h.api.mu.Lock()
	h.api.calls = nil
	h.api.mu.Unlock()
	if result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "issue_conversation_token", Arguments: map[string]any{"account_id": "a2"}}); err == nil && !result.IsError {
		t.Errorf("issue_conversation_token without an environment = %+v, want an error", result)
	}
	if got := calledTools(h); len(got) != 0 {
		t.Errorf("a conversation token without an environment reached %v", got)
	}
	// The three RPCs with their own tests above complete the set.
	if len(tests)+3 != len(ToolForMethod) {
		t.Fatalf("%d tools are checked here and 3 elsewhere, but ToolForMethod has %d", len(tests)+3, len(ToolForMethod))
	}
}

func calledTools(h *harness) []string {
	h.api.mu.Lock()
	defer h.api.mu.Unlock()
	return append([]string(nil), h.api.calls...)
}

// A client that has not been trusted gets mcp:read only: it reads, and a tool that changes anything is refused before it
// reaches the Control API.
func TestAReadOnlyClientReadsButDoesNotWrite(t *testing.T) {
	h := newHarness(t)
	session := h.connect(t, h.token(map[string]string{"scope": `"openid mcp:read"`}))
	if result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_accounts"}); err != nil || result.IsError {
		t.Fatalf("list_accounts with mcp:read = %+v, %v", result, err)
	}
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "create_account", Arguments: map[string]any{"name": "Acme"}})
	if err != nil || !result.IsError {
		t.Fatalf("create_account with mcp:read = %+v, %v, want a tool error", result, err)
	}
	text, _ := json.Marshal(result.Content)
	if !strings.Contains(string(text), "mcp:write") {
		t.Fatalf("the refusal says %s, want it to name mcp:write", text)
	}
	for _, call := range calledTools(h) {
		if strings.HasPrefix(call, "CreateAccount") {
			t.Fatalf("the Control API was called: %v", calledTools(h))
		}
	}
}

func TestAWriteScopeIncludesReading(t *testing.T) {
	h := newHarness(t)
	session := h.connect(t, h.token(map[string]string{"scope": `"mcp:write"`}))
	if result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_accounts"}); err != nil || result.IsError {
		t.Fatalf("list_accounts with mcp:write = %+v, %v", result, err)
	}
	if result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "create_account", Arguments: map[string]any{"name": "Acme"}}); err != nil || result.IsError {
		t.Fatalf("create_account with mcp:write = %+v, %v", result, err)
	}
}

func TestCreateAccountPassesTheKind(t *testing.T) {
	h := newHarness(t)
	session := h.connect(t, h.token(map[string]string{"scope": `"mcp:write"`}))
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "create_account", Arguments: map[string]any{"name": "Shop", "kind": "customers"}})
	if err != nil || result.IsError {
		t.Fatalf("create_account with a kind = %+v, %v", result, err)
	}
	found := false
	for _, call := range calledTools(h) {
		found = found || call == "CreateAccount:Shop/customers"
	}
	if !found {
		t.Fatalf("the kind did not reach the Control API: %v", calledTools(h))
	}
}

func TestATokenWithoutAnMCPScopeCallsNothing(t *testing.T) {
	h := newHarness(t)
	session := h.connect(t, h.token(map[string]string{"scope": `"openid profile"`}))
	for _, tool := range []string{"list_accounts", "get_current_user"} {
		result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: tool})
		if err != nil || !result.IsError {
			t.Fatalf("%s without an MCP scope = %+v, %v, want a tool error", tool, result, err)
		}
	}
	if calls := calledTools(h); len(calls) != 0 {
		t.Fatalf("the Control API was called: %v", calls)
	}
}

// What a tool changes is told by its annotation, and the scope of the caller is checked against it, so a tool that reads
// but carries no read-only hint would need mcp:write. Every list and get tool carries the hint.
func TestEveryListAndGetToolIsMarkedReadOnly(t *testing.T) {
	h := newHarness(t)
	session := h.connect(t, h.token(nil))
	tools, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if (strings.HasPrefix(tool.Name, "list_") || strings.HasPrefix(tool.Name, "get_")) && (tool.Annotations == nil || !tool.Annotations.ReadOnlyHint) {
			t.Errorf("%s reads but is not marked read-only", tool.Name)
		}
	}
}

// initialize reports the build, not a fixed literal, so that a client can tell which server it talks to.
func TestInitializeReportsTheBuildVersion(t *testing.T) {
	ov := version.Version
	version.Version = "7.8.9"
	t.Cleanup(func() { version.Version = ov })
	h := newHarness(t)
	session := h.connect(t, h.token(nil))
	info := session.InitializeResult().ServerInfo
	if info == nil || info.Name != "robotelos" || info.Version != "7.8.9" {
		t.Fatalf("serverInfo = %+v, want robotelos 7.8.9", info)
	}
}
