// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package apiaccess_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	protocolauth "github.com/robotelos/robotelos/protocol/server/auth"
	"github.com/robotelos/robotelos/runtime/controlplane/accounts"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/apiaccess"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/conversationaccess"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/signingkeys"
	"github.com/robotelos/robotelos/runtime/internal/domain/apiidentity"
)

const (
	createAgent = "/robotelos.controlplane.v1.Agents/CreateAgent"
	getDraft    = "/robotelos.controlplane.v1.Agents/GetAgentDraft"
	deleteAgent = "/robotelos.controlplane.v1.Agents/DeleteAgent"
)

type selector struct {
	account accounts.Account
	err     error
}

// oneFleet resolves every conversation token to one fleet.
type oneFleet struct{}

func (oneFleet) ResolveFleet(context.Context, string, string, string) (string, error) {
	return "6f1c2b9e-3a1d-4c55-9d0e-1a2b3c4d5e6f", nil
}

func (s selector) SelectableAccount(context.Context, string, string) (accounts.Account, error) {
	return s.account, s.err
}

func ring(t *testing.T) *signingkeys.Ring {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	r, err := signingkeys.New(key)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func newIssuer(t *testing.T, r *signingkeys.Ring, s selector) *apiaccess.Issuer {
	t.Helper()
	i, err := apiaccess.NewIssuer(s, r)
	if err != nil {
		t.Fatal(err)
	}
	return i
}

func member() selector {
	return selector{account: accounts.Account{ID: "acct-1", AccountRole: "developer"}}
}

func incoming(token, method string) context.Context {
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+token))
	return grpc.NewContextWithServerTransportStream(ctx, stream{method})
}

type stream struct{ method string }

func (s stream) Method() string             { return s.method }
func (stream) SetHeader(metadata.MD) error  { return nil }
func (stream) SendHeader(metadata.MD) error { return nil }
func (stream) SetTrailer(metadata.MD) error { return nil }

func fail(t *testing.T) func(context.Context) (context.Context, error) {
	t.Helper()
	return func(context.Context) (context.Context, error) {
		t.Helper()
		t.Fatal("the call went to another authenticator")
		return nil, nil
	}
}

func TestATokenForTheAPICarriesTheUserTheAccountTheRoleAndTheScopes(t *testing.T) {
	r := ring(t)
	token, err := newIssuer(t, r, member()).Issue(t.Context(), apiidentity.Principal{UserID: "user-1"}, "acct-1", []string{"agents:create", "agents:read"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, err := apiaccess.NewVerifier(r.JWKS).AuthFunc(fail(t))(incoming(token.AccessToken, createAgent))
	if err != nil {
		t.Fatal(err)
	}
	p, ok := apiidentity.FromContext(ctx)
	if !ok || p.UserID != "user-1" || p.Account != "acct-1" || p.Role != "developer" || !p.Claimed() || len(strings.Fields(p.Scope)) != 2 {
		t.Fatalf("principal = %+v, %v", p, ok)
	}
}

// The control plane signs two kinds of token with one key: for the gateway and for the Control API. Neither may be used
// for the other.
func TestTheControlAPIRefusesTheConversationTokenAndTheGatewayRefusesTheAPIToken(t *testing.T) {
	r := ring(t)
	conv, err := conversationaccess.New(selector{account: accounts.Account{ID: "acct-1", AccountRole: "owner"}}, conversationaccess.Config{Signer: r, Fleets: oneFleet{}})
	if err != nil {
		t.Fatal(err)
	}
	convToken, err := conv.Issue(t.Context(), apiidentity.Principal{UserID: "user-1"}, conversationaccess.Request{AccountID: "acct-1", Environment: "dev"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := apiaccess.NewVerifier(r.JWKS).AuthFunc(fail(t))(incoming(convToken.AccessToken, createAgent)); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("the Control API with a conversation token = %v, want Unauthenticated and no fallback", err)
	}

	apiToken, err := newIssuer(t, r, member()).Issue(t.Context(), apiidentity.Principal{UserID: "user-1"}, "acct-1", []string{"agents:read"})
	if err != nil {
		t.Fatal(err)
	}
	jwks := httptest.NewServer(r.Handler())
	t.Cleanup(jwks.Close)
	gateway, err := protocolauth.JWT(protocolauth.JWTConfig{JWKSURL: jwks.URL, Issuer: "robotelos-web", Audience: "robotelos-gateway"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gateway.Authenticate(t.Context(), apiToken.AccessToken); err == nil {
		t.Fatal("the gateway accepted a token meant for the Control API")
	}
}

func TestATokenCannotBeIssuedWithoutMembershipOrWithAnUnregisteredScope(t *testing.T) {
	r := ring(t)
	notMember := selector{err: accounts.ErrAccountNotFound}
	if _, err := newIssuer(t, r, notMember).Issue(t.Context(), apiidentity.Principal{UserID: "u"}, "acct-1", []string{"agents:read"}); err == nil {
		t.Fatal("a token was issued to a non-member")
	}
	i := newIssuer(t, r, member())
	for name, scopes := range map[string][]string{"none": nil, "a wildcard": {"*"}, "an unregistered scope": {"agents:destroy"}, "a method": {createAgent}} {
		if _, err := i.Issue(t.Context(), apiidentity.Principal{UserID: "u"}, "acct-1", scopes); err == nil {
			t.Errorf("%s: a token was issued", name)
		}
	}
	if _, err := i.Issue(t.Context(), apiidentity.Principal{}, "acct-1", []string{"agents:read"}); err == nil {
		t.Error("a token was issued with no user")
	}
}

func TestATokenThatIsExpiredTamperedOrOfAnotherKeyIsRefusedAndAForeignOneGoesToTheNormalAuthentication(t *testing.T) {
	r, other := ring(t), ring(t)
	v := apiaccess.NewVerifier(r.JWKS)
	handed := func(context.Context) (context.Context, error) {
		return nil, status.Error(codes.Unauthenticated, "handed on")
	}
	refused := func(name string, token string) {
		t.Helper()
		if _, err := v.AuthFunc(handed)(incoming(token, getDraft)); status.Code(err) != codes.Unauthenticated || strings.Contains(err.Error(), "handed on") {
			t.Errorf("%s = %v, want refused by this verifier and not handed on", name, err)
		}
	}

	foreign, _ := newIssuer(t, other, member()).Issue(t.Context(), apiidentity.Principal{UserID: "u"}, "acct-1", []string{"agents:read"})
	refused("a token of another key", foreign.AccessToken)
	good, _ := newIssuer(t, r, member()).Issue(t.Context(), apiidentity.Principal{UserID: "u"}, "acct-1", []string{"agents:read"})
	parts := strings.Split(good.AccessToken, ".")
	parts[2] = parts[2][:len(parts[2])-4] + "AAAA"
	refused("a tampered token", strings.Join(parts, "."))
	old, _ := apiaccess.NewIssuer(member(), r, apiaccess.WithClock(func() time.Time { return time.Now().Add(-time.Hour) }))
	expired, _ := old.Issue(t.Context(), apiidentity.Principal{UserID: "u"}, "acct-1", []string{"agents:read"})
	refused("an expired token", expired.AccessToken)

	// A token that is not ours (an identity provider's access token) is the normal authentication's business.
	idp := "eyJhbGciOiJSUzI1NiJ9.eyJpc3MiOiJodHRwczovL2tleWNsb2FrLmV4YW1wbGUvcmVhbG1zL21hc2FpYyIsInN1YiI6IngifQ.c2ln"
	if _, err := v.AuthFunc(handed)(incoming(idp, getDraft)); err == nil || !strings.Contains(err.Error(), "handed on") {
		t.Errorf("a foreign token = %v, want it handed to the next authenticator", err)
	}
}

func TestACallNeedsTheScopeOfItsMethodAndTheAccountOfItsToken(t *testing.T) {
	r := ring(t)
	token, _ := newIssuer(t, r, member()).Issue(t.Context(), apiidentity.Principal{UserID: "u"}, "acct-1", []string{"agents:read"})
	handler := func(context.Context, any) (any, error) { return "ok", nil }
	intercept := apiaccess.Enforce()
	auth := apiaccess.NewVerifier(r.JWKS).AuthFunc(nil)
	info := func(m string) *grpc.UnaryServerInfo { return &grpc.UnaryServerInfo{FullMethod: m} }

	ctxRead, err := auth(incoming(token.AccessToken, getDraft))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := intercept(ctxRead, &controlplanev1.GetAgentDraftRequest{AccountId: "acct-1"}, info(getDraft), handler); err != nil {
		t.Fatalf("the scope of the method and the account of the token: %v", err)
	}
	if _, err := intercept(ctxRead, &controlplanev1.GetAgentDraftRequest{AccountId: "acct-2"}, info(getDraft), handler); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("another account = %v, want PermissionDenied", err)
	}
	if _, err := intercept(ctxRead, &controlplanev1.GetAgentDraftRequest{}, info(getDraft), handler); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("no account = %v, want PermissionDenied", err)
	}
	ctxCreate, _ := auth(incoming(token.AccessToken, createAgent))
	if _, err := intercept(ctxCreate, &controlplanev1.CreateAgentRequest{AccountId: "acct-1"}, info(createAgent), handler); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("a method the scopes do not open = %v, want PermissionDenied", err)
	}
	ctxDelete, _ := auth(incoming(token.AccessToken, deleteAgent))
	if _, err := intercept(ctxDelete, &controlplanev1.DeleteAgentRequest{AccountId: "acct-1"}, info(deleteAgent), handler); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("a method no scope names = %v, want PermissionDenied: nothing is open by default", err)
	}
	// A caller whose membership is not a claim (an identity provider's token) is none of this interceptor's business.
	plain := apiidentity.WithPrincipal(context.Background(), apiidentity.Principal{UserID: "u"})
	if _, err := intercept(plain, &controlplanev1.CreateAgentRequest{AccountId: "acct-9"}, info(createAgent), handler); err != nil {
		t.Fatalf("an unclaimed caller: %v", err)
	}
}

// A token that is not valid yet is refused, as a token that has expired is.
func TestATokenThatIsNotYetValidIsRefused(t *testing.T) {
	r := ring(t)
	now := time.Now()
	token, err := r.Sign(map[string]any{
		"iss": "robotelos-web", "aud": "robotelos-api", "sub": "u", "account": "acct-1", "role": "developer", "scope": "agents:read", "jti": "j",
		"iat": now.Unix(), "nbf": now.Add(10 * time.Minute).Unix(), "exp": now.Add(15 * time.Minute).Unix(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := apiaccess.NewVerifier(r.JWKS).AuthFunc(fail(t))(incoming(token, getDraft)); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("a token valid from the future = %v, want Unauthenticated", err)
	}
}

// The control plane's issuer is configured (ROBOTELOS_WEB_PROTOCOL_JWT_ISSUER). The API token carries it and the verifier checks
// it, the same string as the conversation token's, or the claimed path would be off without a sign.
func TestTheConfiguredIssuerIsUsedOnBothSides(t *testing.T) {
	r := ring(t)
	issuer, err := apiaccess.NewIssuer(member(), r, apiaccess.WithIssuer("https://robotelos.example.com"))
	if err != nil {
		t.Fatal(err)
	}
	tok, err := issuer.Issue(t.Context(), apiidentity.Principal{UserID: "u"}, "acct-1", []string{"agents:read"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := apiaccess.NewVerifier(r.JWKS, apiaccess.WithIssuer("https://robotelos.example.com")).AuthFunc(fail(t))(incoming(tok.AccessToken, getDraft)); err != nil {
		t.Fatalf("a verifier with the same issuer: %v", err)
	}
	handed := func(context.Context) (context.Context, error) {
		return nil, status.Error(codes.Unauthenticated, "handed on")
	}
	if _, err := apiaccess.NewVerifier(r.JWKS).AuthFunc(handed)(incoming(tok.AccessToken, getDraft)); err == nil || !strings.Contains(err.Error(), "handed on") {
		t.Fatalf("a verifier with the default issuer = %v, want the token handed on as not its own", err)
	}
}
