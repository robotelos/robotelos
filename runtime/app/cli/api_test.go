// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	grpcauth "github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/auth"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/controlplane/apiserver"
	"github.com/robotelos/robotelos/runtime/controlplane/bearerauth"
	"github.com/robotelos/robotelos/runtime/internal/cliauth"
	"github.com/robotelos/robotelos/runtime/internal/cliconfig"
)

// fakeAPI records the RPC the CLI reached, with its arguments.
type fakeAPI struct {
	controlplanev1.UnimplementedAccountsServer
	mu          sync.Mutex
	calls       []string
	principal   bearerauth.Caller
	scopedToken string // the API token IssueApiToken hands out
	failWith    error
	inviterless bool
	noActive    bool // the user has no active account
}

func (f *fakeAPI) record(ctx context.Context, call string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
	f.principal, _ = bearerauth.CallerFromContext(ctx)
	return f.failWith
}

func (f *fakeAPI) GetCurrentUser(ctx context.Context, _ *controlplanev1.GetCurrentUserRequest) (*controlplanev1.CurrentUser, error) {
	active := "account-1"
	if f.noActive {
		active = ""
	}
	return &controlplanev1.CurrentUser{UserId: "user-1", Email: "alex@example.test", DisplayName: "Alex Example", ActiveAccountId: active}, f.record(ctx, "GetCurrentUser")
}

func (f *fakeAPI) SetActiveAccount(ctx context.Context, r *controlplanev1.SetActiveAccountRequest) (*controlplanev1.SetActiveAccountResponse, error) {
	return &controlplanev1.SetActiveAccountResponse{Account: &controlplanev1.Account{Id: r.GetAccountId(), Name: "Northwind", AccountRole: "owner"}}, f.record(ctx, "SetActiveAccount:"+r.GetAccountId())
}

func (f *fakeAPI) ListAccounts(ctx context.Context, _ *controlplanev1.ListAccountsRequest) (*controlplanev1.ListAccountsResponse, error) {
	return &controlplanev1.ListAccountsResponse{Accounts: []*controlplanev1.Account{
		{Id: "account-1", Name: "Northwind", Slug: "northwind", AccountRole: "owner"},
		{Id: "account-0", Name: "Alex", IsPersonalAccount: true, AccountRole: "owner"},
	}}, f.record(ctx, "ListAccounts")
}

func (f *fakeAPI) CreateAccount(ctx context.Context, r *controlplanev1.CreateAccountRequest) (*controlplanev1.Account, error) {
	call := "CreateAccount:" + r.GetName()
	if r.GetKind() != "" {
		call += "/" + r.GetKind()
	}
	return &controlplanev1.Account{Id: "account-9", Name: r.GetName(), Slug: "acme", AccountRole: "owner", Kind: r.GetKind()}, f.record(ctx, call)
}

func (f *fakeAPI) GetAccountMembers(ctx context.Context, r *controlplanev1.GetAccountMembersRequest) (*controlplanev1.AccountMembers, error) {
	return &controlplanev1.AccountMembers{
		Account:              &controlplanev1.Account{Id: r.GetAccountId(), Name: "Northwind"},
		Members:              []*controlplanev1.AccountMember{{UserId: "user-1", Email: "alex@example.test", AccountRole: "owner", IsPrimaryOwner: true}},
		Invitations:          []*controlplanev1.AccountInvitation{{Id: "invite-1", Email: "sam@example.test", AccountRole: "developer", ExpiresAt: timestamppb.New(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))}},
		CanManageInvitations: true,
	}, f.record(ctx, "GetAccountMembers:"+r.GetAccountId())
}

func (f *fakeAPI) CreateAccountInvitation(ctx context.Context, r *controlplanev1.CreateAccountInvitationRequest) (*controlplanev1.CreateAccountInvitationResponse, error) {
	return &controlplanev1.CreateAccountInvitationResponse{Invitation: &controlplanev1.AccountInvitation{
		Id: "invite-2", Email: r.GetEmail(), AccountRole: r.GetAccountRole(), AccountId: r.GetAccountId(), Token: "one-time-invite-token",
	}}, f.record(ctx, "CreateAccountInvitation:"+r.GetAccountId()+"/"+r.GetEmail()+"/"+r.GetAccountRole())
}

func (f *fakeAPI) RevokeAccountInvitation(ctx context.Context, r *controlplanev1.RevokeAccountInvitationRequest) (*controlplanev1.RevokeAccountInvitationResponse, error) {
	return &controlplanev1.RevokeAccountInvitationResponse{}, f.record(ctx, "RevokeAccountInvitation:"+r.GetAccountId()+"/"+r.GetInvitationId())
}

func (f *fakeAPI) GetInvitation(ctx context.Context, r *controlplanev1.GetInvitationRequest) (*controlplanev1.AccountInvitation, error) {
	inviter := "Alex"
	if f.inviterless {
		inviter = ""
	}
	return &controlplanev1.AccountInvitation{Id: "invite-1", Email: "sam@example.test", AccountName: "Northwind", AccountRole: "developer", InviterName: inviter}, f.record(ctx, "GetInvitation:"+r.GetToken())
}

func (f *fakeAPI) AcceptInvitation(ctx context.Context, r *controlplanev1.AcceptInvitationRequest) (*controlplanev1.Account, error) {
	return &controlplanev1.Account{Id: "account-1", Name: "Northwind", AccountRole: "developer"}, f.record(ctx, "AcceptInvitation:"+r.GetToken())
}

func (f *fakeAPI) IssueConversationToken(ctx context.Context, r *controlplanev1.IssueConversationTokenRequest) (*controlplanev1.ConversationToken, error) {
	return &controlplanev1.ConversationToken{
		AccessToken: "conversation-secret", TokenType: "Bearer", AccountId: r.GetAccountId(), ParticipantId: "par_user-1",
		ExpiresAt: timestamppb.New(time.Date(2026, 11, 16, 12, 5, 0, 0, time.UTC)),
	}, f.record(ctx, "IssueConversationToken:"+r.GetAccountId()+"/"+r.GetEnvironment()+"/"+r.GetFleetId())
}

func (f *fakeAPI) IssueApiToken(ctx context.Context, r *controlplanev1.IssueApiTokenRequest) (*controlplanev1.ApiToken, error) { //nolint:revive // the name is fixed by the generated gRPC interface
	return &controlplanev1.ApiToken{
		AccessToken: f.scopedToken, TokenType: "Bearer", AccountId: r.GetAccountId(), Role: "developer", Scopes: r.GetScopes(),
		ExpiresAt: timestamppb.New(time.Now().Add(5 * time.Minute)),
	}, f.record(ctx, "IssueApiToken:"+r.GetAccountId()+"/"+strings.Join(r.GetScopes(), ","))
}

func (f *fakeAPI) DeletePersonalAccount(ctx context.Context, r *controlplanev1.DeletePersonalAccountRequest) (*emptypb.Empty, error) {
	return &emptypb.Empty{}, f.record(ctx, "DeletePersonalAccount:"+r.GetConfirmEmail())
}

func (f *fakeAPI) UpdatePersonalAccount(ctx context.Context, r *controlplanev1.UpdatePersonalAccountRequest) (*controlplanev1.Account, error) {
	name := r.GetName()
	return &controlplanev1.Account{Id: "account-0", Name: name, IsPersonalAccount: true, AccountRole: "owner"}, f.record(ctx, "UpdatePersonalAccount:"+name)
}

// caller is the verified caller of the last recorded RPC.
func (f *fakeAPI) caller() bearerauth.Caller {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.principal
}

func (f *fakeAPI) lastCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *fakeAPI) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls, f.failWith = nil, nil
}

// cliEnv is a CLI configured against a real gRPC server on a loopback port.
type cliEnv struct {
	credentials *credentialLog
	api         *fakeAPI
	models      *fakeModels
	prompts     *fakePrompts
	skills      *fakeSkills
	mcp         *fakeMcpServers
	agents      *fakeAgents
	voices      *fakeVoices
	personas    *fakePersonas
	channels    *fakeChannelsServer
	intake      *fakeIntake
	getenv      func(string) string
	deps        deps
	config      string
	address     string
	idp         *testIdentityProvider
	values      map[string]string
	token       string // the login's access token, signed by idp for user-1
	scopedToken string // the API token IssueApiToken hands out
}

// useToken makes the next runs present raw as the login's token.
func (e *cliEnv) useToken(raw string) { e.values["ROBOTELOS_TEST_TOKEN"] = raw }

func newCLIEnv(t *testing.T) *cliEnv {
	t.Helper()
	idp := newTestIdentityProvider(t)
	alex := map[string]any{"email": "alex@example.test", "name": "Alex Example"}
	token := idp.token(t, alex)
	// In production the scoped API token is minted by the platform and verified by apiaccess, not by bearerauth. Here
	// both tokens come from the test identity provider, so the real authenticator verifies either; the scoped one
	// differs only in its scope, which keeps the two apart in the credential log.
	scoped := idp.token(t, map[string]any{"email": "alex@example.test", "name": "Alex Example", "scope": "models:read agents:read"})
	api := &fakeAPI{scopedToken: scoped}
	credentials := &credentialLog{used: map[string]string{}}
	verify := idp.authenticator.AuthFunc()
	authenticate := func(ctx context.Context) (context.Context, error) {
		ctx, err := verify(ctx)
		if err != nil {
			return nil, err
		}
		// Only a verified token is recorded, as the raw value the CLI sent.
		raw, _ := grpcauth.AuthFromMD(ctx, "bearer")
		method, _ := grpc.Method(ctx)
		credentials.record(method, raw)
		return ctx, nil
	}
	server := apiserver.New(authenticate, api, slog.New(slog.NewTextHandler(io.Discard, nil)))
	models := &fakeModels{}
	controlplanev1.RegisterModelsServer(server, models)
	prompts := &fakePrompts{}
	controlplanev1.RegisterPromptsServer(server, prompts)
	skills := &fakeSkills{}
	controlplanev1.RegisterSkillsServer(server, skills)
	mcpServers := &fakeMcpServers{}
	controlplanev1.RegisterMcpServersServer(server, mcpServers)
	agents := &fakeAgents{}
	controlplanev1.RegisterAgentsServer(server, agents)
	voices := &fakeVoices{}
	controlplanev1.RegisterVoiceCatalogServer(server, voices)
	personas := &fakePersonas{}
	controlplanev1.RegisterPersonasServer(server, personas)
	channels := &fakeChannelsServer{}
	controlplanev1.RegisterChannelsServer(server, channels)
	intake := newFakeIntake(t, token)
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)

	config := filepath.Join(t.TempDir(), "config")
	file, _ := cliconfig.Load(config)
	if err := file.SetContext("local", cliconfig.Cluster{API: listener.Addr().String(), Web: intake.server.URL}, cliconfig.User{TokenEnv: "ROBOTELOS_TEST_TOKEN"}, ""); err != nil {
		t.Fatal(err)
	}
	if err := file.UseContext("local"); err != nil {
		t.Fatal(err)
	}
	if err := cliconfig.Save(config, file); err != nil {
		t.Fatal(err)
	}
	values := map[string]string{"ROBOTELOS_CONFIG": config, "ROBOTELOS_TEST_TOKEN": token}
	return &cliEnv{
		idp: idp, values: values, token: token, scopedToken: scoped,
		credentials: credentials, api: api, models: models, prompts: prompts, skills: skills, mcp: mcpServers, agents: agents, voices: voices, personas: personas, channels: channels, intake: intake, config: config, address: listener.Addr().String(), getenv: func(k string) string { return values[k] },
		deps: deps{store: cliauth.NewMemoryStore()},
	}
}

func (e *cliEnv) run(args ...string) (stdout, stderr string, err error) {
	var out, errOut bytes.Buffer
	err = runWith(context.Background(), args, &out, &errOut, e.getenv, e.deps)
	return out.String(), errOut.String(), err
}

func TestEveryAccountsRPCHasExactlyOneCLICommand(t *testing.T) {
	methods := controlplanev1.File_robotelos_controlplane_v1_accounts_proto.Services().ByName("Accounts").Methods()
	seen := map[string]bool{}
	for i := range methods.Len() {
		rpc := string(methods.Get(i).Name())
		path, ok := commandForMethod[rpc]
		if !ok {
			t.Fatalf("RPC %s has no CLI command: add it to commandForMethod and implement it", rpc)
		}
		seen[path] = true
	}
	if len(commandForMethod) != methods.Len() || len(seen) != methods.Len() {
		t.Fatalf("commandForMethod has %d entries (%d distinct commands) for %d RPCs; remove stale or duplicate entries", len(commandForMethod), len(seen), methods.Len())
	}
	for _, command := range apiCommands {
		if !seen[command.path] {
			t.Errorf("command %q is registered but maps to no RPC", command.path)
		}
		delete(seen, command.path)
	}
	for path := range seen {
		t.Errorf("command %q is mapped to an RPC but not registered", path)
	}
}

func TestEveryCommandCallsItsOwnRPC(t *testing.T) {
	e := newCLIEnv(t)
	tests := map[string]struct {
		args []string
		want string
	}{
		"GetCurrentUser":          {[]string{"whoami"}, "GetCurrentUser"},
		"SetActiveAccount":        {[]string{"account", "use", "a1"}, "SetActiveAccount:a1"},
		"ListAccounts":            {[]string{"account", "list"}, "ListAccounts"},
		"CreateAccount":           {[]string{"account", "create", "Acme Inc"}, "CreateAccount:Acme Inc"},
		"GetAccountMembers":       {[]string{"account", "members", "a1"}, "GetAccountMembers:a1"},
		"CreateAccountInvitation": {[]string{"account", "invite", "a1", "--email", "sam@example.test", "--role", "developer"}, "CreateAccountInvitation:a1/sam@example.test/developer"},
		"RevokeAccountInvitation": {[]string{"account", "revoke-invite", "a1", "i1"}, "RevokeAccountInvitation:a1/i1"},
		"GetInvitation":           {[]string{"invitation", "show", "t1"}, "GetInvitation:t1"},
		"AcceptInvitation":        {[]string{"invitation", "accept", "t2"}, "AcceptInvitation:t2"},
		"IssueConversationToken":  {[]string{"account", "conversation-token", "a2", "--environment", "stg", "--fleet", "f-1"}, "IssueConversationToken:a2/stg/f-1"},
		"IssueApiToken":           {[]string{"account", "api-token", "a2", "--scope", "agents:read"}, "IssueApiToken:a2/agents:read"},
		"UpdatePersonalAccount":   {[]string{"account", "profile", "set", "--name", "Alex"}, "UpdatePersonalAccount:Alex"},
		"DeletePersonalAccount":   {[]string{"account", "profile", "delete", "--confirm-email", "alex@example.test"}, "DeletePersonalAccount:alex@example.test"},
	}
	if len(tests) != len(commandForMethod) {
		t.Fatalf("%d commands are checked but commandForMethod has %d", len(tests), len(commandForMethod))
	}
	for rpc, test := range tests {
		e.api.reset()
		e.api.mu.Lock()
		e.api.principal = bearerauth.Caller{}
		e.api.mu.Unlock()
		if _, stderr, err := e.run(test.args...); err != nil {
			t.Fatalf("%s: %v (%s)", strings.Join(test.args, " "), err, stderr)
		}
		if got := e.api.lastCalls(); len(got) != 1 || got[0] != test.want {
			t.Errorf("%s (%s) reached %v, want [%s]", strings.Join(test.args, " "), rpc, got, test.want)
		}
		// GetInvitation is the one public RPC: the token in the link is its credential, so no principal is attached.
		if rpc != "GetInvitation" && e.api.principal.UserID != "user-1" {
			t.Errorf("%s: the server did not receive the bearer token", rpc)
		}
	}
}

func TestAccountCreateTakesTheKind(t *testing.T) {
	e := newCLIEnv(t)
	for _, args := range [][]string{
		{"account", "create", "Shop", "--kind", "customers"},
		{"account", "create", "Shop", "--kind", "members"},
	} {
		e.api.reset()
		if _, stderr, err := e.run(args...); err != nil {
			t.Fatalf("%v: %v (%s)", args, err, stderr)
		}
		if got, want := e.api.lastCalls(), []string{"CreateAccount:Shop/" + args[4]}; len(got) != 1 || got[0] != want[0] {
			t.Errorf("%v reached %v, want %v", args, got, want)
		}
	}
	out, _, err := e.run("account", "create", "Shop", "--kind", "customers")
	if err != nil || !strings.Contains(out, "customers") {
		t.Errorf("the line must name the kind: %q, %v", out, err)
	}
	// A kind the server would refuse is refused before any call.
	e.api.reset()
	if _, _, err := e.run("account", "create", "Shop", "--kind", "everyone"); err == nil {
		t.Error("an unknown kind must be refused")
	}
	if got := e.api.lastCalls(); len(got) != 0 {
		t.Errorf("a refused kind reached the API: %v", got)
	}
}

func TestOutputIsTextByDefaultAndTheRESTJSONShapeOnRequest(t *testing.T) {
	e := newCLIEnv(t)
	text, _, err := e.run("whoami")
	if err != nil || !strings.Contains(text, "alex@example.test") || !strings.Contains(text, "account-1") || strings.Contains(text, "{") {
		t.Fatalf("text = %q, err = %v", text, err)
	}
	raw, _, err := e.run("whoami", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(raw), &body); err != nil || body["userId"] != "user-1" || body["activeAccountId"] != "account-1" {
		t.Fatalf("json = %s, err = %v; want the camelCase shape of the REST gateway", raw, err)
	}
	list, _, err := e.run("account", "list")
	if err != nil || !strings.Contains(list, "Northwind") || !strings.Contains(list, "account-0") {
		t.Fatalf("list = %q, err = %v", list, err)
	}
	members, _, err := e.run("account", "members", "account-1")
	if err != nil || !strings.Contains(members, "alex@example.test") || !strings.Contains(members, "sam@example.test") || !strings.Contains(members, "invite-1") {
		t.Fatalf("members = %q, err = %v", members, err)
	}
	if _, _, err := e.run("whoami", "-o", "yaml"); err == nil {
		t.Fatal("an unknown output format was accepted")
	}
}

func TestSecretsAreWrittenToStandardOutputOnly(t *testing.T) {
	e := newCLIEnv(t)
	stdout, stderr, err := e.run("account", "conversation-token", "account-1", "--environment", "dev")
	if err != nil || strings.TrimSpace(stdout) != "conversation-secret" || strings.Contains(stderr, "conversation-secret") {
		t.Fatalf("stdout = %q, stderr = %q, err = %v; want only the token on stdout, so it can be captured by a script", stdout, stderr, err)
	}
	stdout, stderr, err = e.run("account", "invite", "account-1", "--email", "sam@example.test", "--role", "developer")
	if err != nil || !strings.Contains(stdout, "one-time-invite-token") || strings.Contains(stderr, "one-time-invite-token") {
		t.Fatalf("stdout = %q, stderr = %q, err = %v", stdout, stderr, err)
	}
}

func TestUsageErrorsReachNoRPC(t *testing.T) {
	e := newCLIEnv(t)
	for _, args := range [][]string{
		{"account", "use"},
		{"account", "use", "a", "b"},
		{"account", "create"},
		{"account", "members"},
		{"account", "invite", "a1"},
		{"account", "invite", "a1", "--email", "x@example.test"},
		{"account", "revoke-invite", "a1"},
		{"account", "conversation-token"},
		{"account", "conversation-token", "a1"},
		{"account", "conversation-token", "a1", "--fleet", "f-1"},
		{"invitation", "show"},
		{"invitation", "accept"},
		{"invitation", "bogus", "t"},
		{"account", "bogus"},
		{"account", "profile", "delete", "unexpected", "--confirm-email", "self@example.test"},
		{"account", "profile", "set", "-name", "Old spelling"},
		{"--context", "local", "account", "create", "team", "--context", "prod"},
		{"whoami", "extra"},
	} {
		if _, _, err := e.run(args...); err == nil {
			t.Errorf("%v: accepted invalid arguments", args)
		}
	}
	if calls := e.api.lastCalls(); len(calls) != 0 {
		t.Fatalf("invalid commands reached the API: %v", calls)
	}
}

func TestAPIFailuresAreReportedWithTheirStatusAndNeverPanic(t *testing.T) {
	e := newCLIEnv(t)
	e.api.failWith = status.Error(codes.NotFound, "account not found")
	_, _, err := e.run("account", "members", "missing")
	if err == nil || !strings.Contains(err.Error(), "NotFound") || !strings.Contains(err.Error(), "account not found") {
		t.Fatalf("error = %v, want the status code and message", err)
	}
	values := map[string]string{"ROBOTELOS_CONFIG": e.config, "ROBOTELOS_TEST_TOKEN": "wrong"}
	e.getenv = func(k string) string { return values[k] }
	if _, _, err := e.run("whoami"); err == nil || !strings.Contains(err.Error(), "Unauthenticated") {
		t.Fatalf("wrong token error = %v, want Unauthenticated", err)
	}
}

func TestCommandsNeedAContextWithAControlAPIAddress(t *testing.T) {
	e := newCLIEnv(t)
	file, _ := cliconfig.Load(e.config)
	if err := file.SetContext("protocol-only", cliconfig.Cluster{Server: "127.0.0.1:8788"}, cliconfig.User{TokenEnv: "ROBOTELOS_TEST_TOKEN"}, ""); err != nil {
		t.Fatal(err)
	}
	if err := cliconfig.Save(e.config, file); err != nil {
		t.Fatal(err)
	}
	_, _, err := e.run("--context", "protocol-only", "whoami")
	if err == nil || !strings.Contains(err.Error(), "Control API") {
		t.Fatalf("error = %v, want a message about the missing Control API address", err)
	}
	if _, _, err := e.run("--context", "nope", "whoami"); err == nil {
		t.Fatal("an unknown context was accepted")
	}
}

func TestCleartextIsRefusedOffLoopback(t *testing.T) {
	e := newCLIEnv(t)
	file, _ := cliconfig.Load(e.config)
	// A non-loopback address must use TLS, so a plaintext test server cannot be reached.
	if err := file.SetContext("remote", cliconfig.Cluster{API: "203.0.113.7:443", CAFile: filepath.Join(t.TempDir(), "missing.pem")}, cliconfig.User{TokenEnv: "ROBOTELOS_TEST_TOKEN"}, ""); err != nil {
		t.Fatal(err)
	}
	if err := cliconfig.Save(e.config, file); err != nil {
		t.Fatal(err)
	}
	_, _, err := e.run("--context", "remote", "whoami")
	if err == nil || !strings.Contains(err.Error(), "CA") {
		t.Fatalf("error = %v, want the unreadable CA file reported (TLS is mandatory off loopback)", err)
	}
}

func TestInvitationPreviewReadsWellWithoutAnInviterName(t *testing.T) {
	e := newCLIEnv(t)
	text, _, err := e.run("invitation", "show", "t1")
	if err != nil || !strings.Contains(text, "Alex invited sam@example.test") {
		t.Fatalf("with an inviter: %q, %v", text, err)
	}
	// The real server may not know the inviter's display name.
	e.api.inviterless = true
	text, _, err = e.run("invitation", "show", "t1")
	if err != nil || strings.HasPrefix(strings.TrimSpace(text), "invites") || strings.HasPrefix(text, " ") || !strings.Contains(text, "Invitation for sam@example.test to Northwind as developer") {
		t.Fatalf("without an inviter: %q, %v", text, err)
	}
}

// credentialLog records, per method, the bearer token the server saw: the identity token, or a scoped API token.
type credentialLog struct {
	mu   sync.Mutex
	used map[string]string
}

func (c *credentialLog) record(method, token string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.used[method] = token
}

func (c *credentialLog) of(method string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.used[method]
}

// The CLI asks for a token of the narrowest scope for the methods that have one, and keeps the identity token for the rest:
// the account commands (no scope), and anything a scope does not name.
func TestTheCLIUsesAScopedTokenWhereAScopeExistsAndTheIdentityTokenElsewhere(t *testing.T) {
	e := newCLIEnv(t)
	if _, stderr, err := e.run("model", "list", "acct-1"); err != nil {
		t.Fatalf("model list: %v (%s)", err, stderr)
	}
	if got := e.credentials.of("/robotelos.controlplane.v1.Models/ListModels"); got != e.scopedToken {
		t.Fatalf("ListModels went with %q, want the scoped API token", got)
	}
	var issued string
	for _, c := range e.api.lastCalls() {
		if strings.HasPrefix(c, "IssueApiToken:") {
			issued = c
		}
	}
	if issued != "IssueApiToken:acct-1/models:read" {
		t.Fatalf("the token endpoint was asked %q, want the account of the request and the narrowest scope", issued)
	}
	if got := e.credentials.of("/robotelos.controlplane.v1.Accounts/IssueApiToken"); got != e.token {
		t.Fatalf("the token endpoint was called with %q, want the identity token", got)
	}
	if _, _, err := e.run("account", "list"); err != nil {
		t.Fatal(err)
	}
	if got := e.credentials.of("/robotelos.controlplane.v1.Accounts/ListAccounts"); got != e.token {
		t.Fatalf("ListAccounts went with %q, want the identity token: no scope names it", got)
	}
}

func TestTheCLIAPITokenCommandPrintsOnlyTheTokenAndNeedsAScope(t *testing.T) {
	e := newCLIEnv(t)
	stdout, _, err := e.run("account", "api-token", "acct-1", "--scope", "agents:read", "--scope", "models:read")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(stdout) != e.scopedToken {
		t.Fatalf("stdout = %q, want only the token so a script can capture it", stdout)
	}
	if calls := e.api.lastCalls(); len(calls) == 0 || calls[len(calls)-1] != "IssueApiToken:acct-1/agents:read,models:read" {
		t.Fatalf("calls = %v", calls)
	}
	if _, _, err := e.run("account", "api-token", "acct-1"); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Fatalf("without a scope = %v, want a usage error", err)
	}
}
