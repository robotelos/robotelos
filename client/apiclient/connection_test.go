// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package apiclient_test

import (
	"context"
	"net"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/client/apiclient"
)

// server is a Control API that issues tokens and records every authorization header of every call it receives.
type server struct {
	controlplanev1.UnimplementedAccountsServer
	controlplanev1.UnimplementedAgentsServer
	mu    sync.Mutex
	auth  map[string][]string // method -> the authorization values of the last call
	scope string
}

func (s *server) note(ctx context.Context) {
	method, _ := grpc.Method(ctx)
	md, _ := metadata.FromIncomingContext(ctx)
	s.mu.Lock()
	s.auth[method] = md.Get("authorization")
	s.mu.Unlock()
}

func (s *server) IssueApiToken(ctx context.Context, r *controlplanev1.IssueApiTokenRequest) (*controlplanev1.ApiToken, error) { //nolint:revive // the name is fixed by the generated gRPC interface
	s.note(ctx)
	s.scope = r.GetScopes()[0]
	return &controlplanev1.ApiToken{
		AccessToken: "api-token", TokenType: "Bearer", AccountId: r.GetAccountId(), Scopes: r.GetScopes(),
		ExpiresAt: timestamppb.New(time.Now().Add(5 * time.Minute)),
	}, nil
}

func (s *server) GetAgent(ctx context.Context, _ *controlplanev1.GetAgentRequest) (*controlplanev1.Agent, error) {
	s.note(ctx)
	return &controlplanev1.Agent{Id: "a1"}, nil
}

func (s *server) ListAccounts(ctx context.Context, _ *controlplanev1.ListAccountsRequest) (*controlplanev1.ListAccountsResponse, error) {
	s.note(ctx)
	return &controlplanev1.ListAccountsResponse{}, nil
}

func startServer(t *testing.T) (*server, *grpc.ClientConn) {
	t.Helper()
	s := &server{auth: map[string][]string{}}
	srv := grpc.NewServer()
	controlplanev1.RegisterAccountsServer(srv, s)
	controlplanev1.RegisterAgentsServer(srv, s)
	l, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(srv.Stop)
	c := apiclient.New(nil, apiclient.IdentityFromMetadata)
	conn, err := grpc.NewClient(l.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithChainUnaryInterceptor(c.UnaryInterceptor()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	c.SetIssuer(controlplanev1.NewAccountsClient(conn))
	return s, conn
}

// The MCP server's way: the caller's identity token travels as outgoing metadata. Over a real connection the call must carry
// the scoped token and nothing else, and the issue call the identity token and nothing else.
func TestOverARealConnectionACallCarriesExactlyOneCredential(t *testing.T) {
	s, conn := startServer(t)
	ctx := metadata.AppendToOutgoingContext(context.Background(), "authorization", "Bearer idp-token")

	if _, err := controlplanev1.NewAgentsClient(conn).GetAgent(ctx, &controlplanev1.GetAgentRequest{AccountId: "acct-1", AgentId: "a1"}); err != nil {
		t.Fatal(err)
	}
	if got := s.auth["/robotelos.controlplane.v1.Agents/GetAgent"]; len(got) != 1 || got[0] != "Bearer api-token" {
		t.Fatalf("GetAgent carried %v, want exactly the scoped token", got)
	}
	if got := s.auth["/robotelos.controlplane.v1.Accounts/IssueApiToken"]; len(got) != 1 || got[0] != "Bearer idp-token" {
		t.Fatalf("IssueApiToken carried %v, want exactly the identity token", got)
	}
	if s.scope != "agents:read" {
		t.Fatalf("the scope asked for = %q, want agents:read", s.scope)
	}
	if _, err := controlplanev1.NewAccountsClient(conn).ListAccounts(ctx, &controlplanev1.ListAccountsRequest{}); err != nil {
		t.Fatal(err)
	}
	if got := s.auth["/robotelos.controlplane.v1.Accounts/ListAccounts"]; len(got) != 1 || got[0] != "Bearer idp-token" {
		t.Fatalf("ListAccounts (no scope) carried %v, want exactly the identity token", got)
	}
}

func TestIdentityFromMetadataReadsTheBearerTokenOfTheCallerOnly(t *testing.T) {
	for name, tc := range map[string]struct {
		md    []string
		want  string
		fails bool
	}{
		"a bearer token":        {[]string{"authorization", "Bearer abc"}, "abc", false},
		"lower case scheme":     {[]string{"authorization", "bearer abc"}, "abc", false},
		"no header":             {nil, "", true},
		"another scheme":        {[]string{"authorization", "Basic abc"}, "", true},
		"an empty token":        {[]string{"authorization", "Bearer "}, "", true},
		"two headers is unsafe": {[]string{"authorization", "Bearer a", "authorization", "Bearer b"}, "", true},
	} {
		ctx := context.Background()
		if tc.md != nil {
			ctx = metadata.AppendToOutgoingContext(ctx, tc.md...)
		}
		got, err := apiclient.IdentityFromMetadata(ctx)
		if (err != nil) != tc.fails || got != tc.want {
			t.Errorf("%s: = %q, %v; want %q, fails=%v", name, got, err, tc.want, tc.fails)
		}
	}
	_ = status.Error
	_ = codes.OK
}
