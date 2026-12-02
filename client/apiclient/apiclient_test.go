// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package apiclient_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/client/apiclient"
)

const (
	getAgent    = "/robotelos.controlplane.v1.Agents/GetAgent"
	getDraft    = "/robotelos.controlplane.v1.Agents/GetAgentDraft"
	listModels  = "/robotelos.controlplane.v1.Models/ListModels"
	issueMethod = "/robotelos.controlplane.v1.Accounts/IssueApiToken"
	listAccts   = "/robotelos.controlplane.v1.Accounts/ListAccounts"
	deployAgent = "/robotelos.controlplane.v1.Deployments/DeployAgentRelease"
)

var t0 = time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)

type fakeIssuer struct {
	mu       sync.Mutex
	requests []*controlplanev1.IssueApiTokenRequest
	identity []string // the identity token each issue call carried
	err      error
	lifetime time.Duration
	now      func() time.Time
}

func (f *fakeIssuer) IssueApiToken(ctx context.Context, in *controlplanev1.IssueApiTokenRequest, _ ...grpc.CallOption) (*controlplanev1.ApiToken, error) { //nolint:revive // the name is fixed by the generated gRPC interface
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, in)
	if md, ok := metadata.FromOutgoingContext(ctx); ok {
		f.identity = append(f.identity, md.Get("authorization")...)
	}
	if f.err != nil {
		return nil, f.err
	}
	life := f.lifetime
	if life == 0 {
		life = 5 * time.Minute
	}
	return &controlplanev1.ApiToken{
		AccessToken: fmt.Sprintf("api-%d", len(f.requests)), TokenType: "Bearer", ExpiresAt: timestamppb.New(f.now().Add(life)),
		AccountId: in.GetAccountId(), Role: "developer", Scopes: in.GetScopes(),
	}, nil
}

func (f *fakeIssuer) calls() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.requests) }

type harness struct {
	c      *apiclient.Client
	issuer *fakeIssuer
	now    time.Time
	idErr  error
	id     string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{now: t0, id: "idp-token-A"}
	h.issuer = &fakeIssuer{now: func() time.Time { return h.now }}
	h.c = apiclient.New(h.issuer, func(context.Context) (string, error) { return h.id, h.idErr }, apiclient.WithClock(func() time.Time { return h.now }))
	return h
}

// call runs one RPC through the interceptor and returns the context the invoker received.
func (h *harness) call(t *testing.T, ctx context.Context, method string, req any) (context.Context, error) {
	t.Helper()
	var got context.Context
	err := h.c.UnaryInterceptor()(ctx, method, req, nil, nil, func(ctx context.Context, _ string, _, _ any, _ *grpc.ClientConn, _ ...grpc.CallOption) error {
		got = ctx
		return nil
	})
	return got, err
}

func TestARegisteredMethodUsesATokenOfTheNarrowestScopeForItsAccount(t *testing.T) {
	h := newHarness(t)
	ctx, err := h.call(t, context.Background(), getDraft, &controlplanev1.GetAgentDraftRequest{AccountId: "acct-1"})
	if err != nil {
		t.Fatal(err)
	}
	tok, ok := apiclient.TokenFrom(ctx)
	if !ok || tok != "api-1" {
		t.Fatalf("token = %q, %v; want the issued API token", tok, ok)
	}
	if h.issuer.calls() != 1 || h.issuer.requests[0].GetAccountId() != "acct-1" || len(h.issuer.requests[0].GetScopes()) != 1 || h.issuer.requests[0].GetScopes()[0] != "agents:draft:read" {
		t.Fatalf("issue request = %v; want account acct-1 and the narrowest scope agents:draft:read", h.issuer.requests)
	}
}

func TestTheTokenIsReusedUntilItIsAboutToExpireAndPerAccountAndScope(t *testing.T) {
	h := newHarness(t)
	for range 3 {
		if _, err := h.call(t, context.Background(), getAgent, &controlplanev1.GetAgentRequest{AccountId: "acct-1"}); err != nil {
			t.Fatal(err)
		}
	}
	if h.issuer.calls() != 1 {
		t.Fatalf("issue calls = %d, want 1: the token is reused", h.issuer.calls())
	}
	// Another account, and another scope, need their own.
	_, _ = h.call(t, context.Background(), getAgent, &controlplanev1.GetAgentRequest{AccountId: "acct-2"})
	_, _ = h.call(t, context.Background(), listModels, &controlplanev1.ListModelsRequest{AccountId: "acct-1"})
	if h.issuer.calls() != 3 {
		t.Fatalf("issue calls = %d, want 3 (account 1 agents, account 2 agents, account 1 models)", h.issuer.calls())
	}
	// Close to expiry a new one is asked for, so a call never starts with a token that dies on the way.
	h.now = t0.Add(5*time.Minute - 10*time.Second)
	_, _ = h.call(t, context.Background(), getAgent, &controlplanev1.GetAgentRequest{AccountId: "acct-1"})
	if h.issuer.calls() != 4 {
		t.Fatalf("issue calls = %d, want 4: the first token was about to expire", h.issuer.calls())
	}
}

func TestAMethodNoScopeNamesAndARequestWithoutAnAccountAreLeftAlone(t *testing.T) {
	h := newHarness(t)
	for name, c := range map[string]struct {
		method string
		req    any
	}{
		"a method no scope names":      {deployAgent, &controlplanev1.DeployAgentReleaseRequest{AccountId: "acct-1"}},
		"the token endpoint itself":    {issueMethod, &controlplanev1.IssueApiTokenRequest{AccountId: "acct-1"}},
		"a method of the account list": {listAccts, &controlplanev1.ListAccountsRequest{}},
		"a request with no account":    {getAgent, &controlplanev1.GetAgentRequest{}},
	} {
		ctx, err := h.call(t, context.Background(), c.method, c.req)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, has := apiclient.TokenFrom(ctx); has {
			t.Errorf("%s: an API token was attached", name)
		}
	}
	if h.issuer.calls() != 0 {
		t.Fatalf("issue calls = %d, want 0", h.issuer.calls())
	}
}

// The MCP server serves many people over one connection. A token is the property of the identity that asked for it.
func TestTokensAreNeverSharedBetweenCallers(t *testing.T) {
	h := newHarness(t)
	req := &controlplanev1.GetAgentRequest{AccountId: "acct-1"}
	ctxA, _ := h.call(t, context.Background(), getAgent, req)
	h.id = "idp-token-B"
	ctxB, _ := h.call(t, context.Background(), getAgent, req)
	a, _ := apiclient.TokenFrom(ctxA)
	b, _ := apiclient.TokenFrom(ctxB)
	if a == b || h.issuer.calls() != 2 {
		t.Fatalf("A got %q and B got %q after %d issue calls; each caller must have a token of their own", a, b, h.issuer.calls())
	}
}

func TestTheIssueCallCarriesTheIdentityAndTheAPITokenReplacesItForTheCall(t *testing.T) {
	h := newHarness(t)
	// The MCP server: the caller's identity token travels as outgoing metadata.
	ctx := metadata.AppendToOutgoingContext(context.Background(), "authorization", "Bearer idp-token-A", "x-other", "keep")
	got, err := h.call(t, ctx, getAgent, &controlplanev1.GetAgentRequest{AccountId: "acct-1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(h.issuer.identity) != 1 || h.issuer.identity[0] != "Bearer idp-token-A" {
		t.Fatalf("the issue call carried %v, want the caller's identity token", h.issuer.identity)
	}
	md, _ := metadata.FromOutgoingContext(got)
	if v := md.Get("authorization"); len(v) != 1 || v[0] != "Bearer api-1" {
		t.Fatalf("authorization of the call = %v, want exactly the API token", v)
	}
	if v := md.Get("x-other"); len(v) != 1 || v[0] != "keep" {
		t.Fatalf("other metadata = %v, must be kept", v)
	}
}

// A scoped token is the narrower credential. When it cannot be had the call must not quietly take the broader one, except
// where the server does not offer tokens at all.
func TestAFailureToGetATokenFailsTheCallExceptWhereTheServerOffersNone(t *testing.T) {
	for _, code := range []codes.Code{codes.PermissionDenied, codes.NotFound, codes.Unavailable, codes.InvalidArgument, codes.Internal} {
		h := newHarness(t)
		h.issuer.err = status.Error(code, "no")
		called := false
		err := h.c.UnaryInterceptor()(context.Background(), getAgent, &controlplanev1.GetAgentRequest{AccountId: "acct-1"}, nil, nil,
			func(context.Context, string, any, any, *grpc.ClientConn, ...grpc.CallOption) error {
				called = true
				return nil
			})
		if err == nil || called || status.Code(err) != code {
			t.Errorf("%v: err = %v, called %v; want the failure returned and the call not made", code, err, called)
		}
	}
	for _, code := range []codes.Code{codes.Unimplemented, codes.FailedPrecondition} {
		h := newHarness(t)
		h.issuer.err = status.Error(code, "not offered")
		for range 3 {
			ctx, err := h.call(t, context.Background(), getAgent, &controlplanev1.GetAgentRequest{AccountId: "acct-1"})
			if err != nil {
				t.Fatalf("%v: %v", code, err)
			}
			if _, has := apiclient.TokenFrom(ctx); has {
				t.Fatalf("%v: a token was attached", code)
			}
		}
		if h.issuer.calls() != 1 {
			t.Errorf("%v: issue calls = %d, want 1: a server without tokens is not asked again for a while", code, h.issuer.calls())
		}
		h.now = t0.Add(10 * time.Minute)
		_, _ = h.call(t, context.Background(), getAgent, &controlplanev1.GetAgentRequest{AccountId: "acct-1"})
		if h.issuer.calls() != 2 {
			t.Errorf("%v: issue calls = %d, want 2: asked again later", code, h.issuer.calls())
		}
	}
}

func TestWithoutAnIdentityTheCallGoesOnAndFailsWhereItShould(t *testing.T) {
	h := newHarness(t)
	h.idErr = errors.New("not signed in")
	ctx, err := h.call(t, context.Background(), getAgent, &controlplanev1.GetAgentRequest{AccountId: "acct-1"})
	if err != nil {
		t.Fatalf("the interceptor must leave the failure to the server: %v", err)
	}
	if _, has := apiclient.TokenFrom(ctx); has || h.issuer.calls() != 0 {
		t.Fatal("a token was asked for or attached without an identity")
	}
}

func TestTheCacheIsBounded(t *testing.T) {
	h := newHarness(t)
	for i := range 600 {
		if _, err := h.call(t, context.Background(), getAgent, &controlplanev1.GetAgentRequest{AccountId: fmt.Sprintf("acct-%d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	if n := h.c.CachedTokens(); n > 256 {
		t.Fatalf("cached tokens = %d, want at most 256", n)
	}
}

// The connection is made after the interceptor, and the token endpoint is on that connection: the issuer is attached once it
// exists. Until then, and without one, calls go with the identity token.
func TestTheIssuerCanBeAttachedAfterTheConnectionExists(t *testing.T) {
	now := t0
	c := apiclient.New(nil, func(context.Context) (string, error) { return "idp", nil }, apiclient.WithClock(func() time.Time { return now }))
	var got context.Context
	run := func() error {
		return c.UnaryInterceptor()(context.Background(), getAgent, &controlplanev1.GetAgentRequest{AccountId: "a"}, nil, nil,
			func(ctx context.Context, _ string, _, _ any, _ *grpc.ClientConn, _ ...grpc.CallOption) error {
				got = ctx
				return nil
			})
	}
	if err := run(); err != nil {
		t.Fatal(err)
	}
	if _, has := apiclient.TokenFrom(got); has {
		t.Fatal("a token was attached without an issuer")
	}
	c.SetIssuer(&fakeIssuer{now: func() time.Time { return now }})
	if err := run(); err != nil {
		t.Fatal(err)
	}
	if tok, has := apiclient.TokenFrom(got); !has || tok != "api-1" {
		t.Fatalf("token = %q, %v; want the issued one after SetIssuer", tok, has)
	}
}
