// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package delegation_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"time"

	grpcauth "github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/auth"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiidentity"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/delegation"
)

const (
	createAgent = "/robotelos.controlplane.v1.Agents/CreateAgent"
	getDraft    = "/robotelos.controlplane.v1.Agents/GetAgentDraft"
	deleteAgent = "/robotelos.controlplane.v1.Agents/DeleteAgent"
)

var now = time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)

func keys(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv
}

func claims() delegation.Claims {
	return delegation.Claims{
		Subject: "user-1", AccountID: "acct-1", RunID: "run-1", OpKey: "create",
		Scopes: []string{"agents:create", "agents:draft:read"}, Command: "6f1c2f0e-3c5e-5b7a-9a4e-2d1f0c9b8a77",
	}
}

func pair(t *testing.T) (*delegation.Signer, *delegation.Verifier) {
	t.Helper()
	pub, priv := keys(t)
	signer, err := delegation.NewSigner(priv, delegation.WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := delegation.NewVerifier(pub, delegation.WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}
	return signer, verifier
}

func TestAnAssertionIsSignedAndVerifiedForTheMethodsItNames(t *testing.T) {
	signer, verifier := pair(t)
	token, err := signer.Sign(claims())
	if err != nil {
		t.Fatal(err)
	}
	got, err := verifier.Verify(token, createAgent)
	if err != nil || got.Subject != "user-1" || got.AccountID != "acct-1" || got.RunID != "run-1" || got.OpKey != "create" || got.JTI == "" {
		t.Fatalf("Verify = %+v, %v", got, err)
	}
	if want := now.Add(delegation.DefaultLifetime); !got.Expiry.Equal(want) {
		t.Fatalf("expiry = %v, want %v: the lifetime is about a minute", got.Expiry, want)
	}
	if _, err := verifier.Verify(token, getDraft); err != nil {
		t.Fatalf("the second named method: %v", err)
	}
}

func TestAnAssertionDoesNotOpenAMethodItDoesNotName(t *testing.T) {
	signer, verifier := pair(t)
	token, _ := signer.Sign(claims())
	if _, err := verifier.Verify(token, deleteAgent); !errors.Is(err, delegation.ErrMethodNotAllowed) {
		t.Fatalf("Verify for another RPC = %v, want ErrMethodNotAllowed", err)
	}
}

func TestEveryAssertionHasItsOwnIdentifier(t *testing.T) {
	signer, verifier := pair(t)
	a, _ := signer.Sign(claims())
	b, _ := signer.Sign(claims())
	ca, _ := verifier.Verify(a, createAgent)
	cb, _ := verifier.Verify(b, createAgent)
	if ca.JTI == cb.JTI {
		t.Fatal("two assertions share a jti")
	}
}

func TestAnExpiredOrNotYetValidAssertionIsRefused(t *testing.T) {
	pub, priv := keys(t)
	at := now
	signer, _ := delegation.NewSigner(priv, delegation.WithClock(func() time.Time { return at }))
	verifier, _ := delegation.NewVerifier(pub, delegation.WithClock(func() time.Time { return now }))

	at = now.Add(-2 * delegation.DefaultLifetime)
	old, _ := signer.Sign(claims())
	if _, err := verifier.Verify(old, createAgent); !errors.Is(err, delegation.ErrExpired) {
		t.Fatalf("expired = %v, want ErrExpired", err)
	}
	at = now.Add(10 * time.Minute)
	future, _ := signer.Sign(claims())
	if _, err := verifier.Verify(future, createAgent); !errors.Is(err, delegation.ErrInvalid) {
		t.Fatalf("issued in the future = %v, want ErrInvalid", err)
	}
}

func TestAnAssertionThatLivesLongerThanTheLimitIsRefusedEvenIfSigned(t *testing.T) {
	pub, priv := keys(t)
	long, _ := delegation.NewSigner(priv, delegation.WithClock(func() time.Time { return now }), delegation.WithLifetime(time.Hour))
	verifier, _ := delegation.NewVerifier(pub, delegation.WithClock(func() time.Time { return now }))
	token, _ := long.Sign(claims())
	if _, err := verifier.Verify(token, createAgent); !errors.Is(err, delegation.ErrInvalid) {
		t.Fatalf("an hour-long assertion = %v, want ErrInvalid", err)
	}
}

func TestAnAssertionOfAnotherKeyOrWithATamperedPayloadIsRefused(t *testing.T) {
	signer, verifier := pair(t)
	_, otherPriv := keys(t)
	other, _ := delegation.NewSigner(otherPriv, delegation.WithClock(func() time.Time { return now }))
	foreign, _ := other.Sign(claims())
	if _, err := verifier.Verify(foreign, createAgent); !errors.Is(err, delegation.ErrInvalid) {
		t.Fatalf("another signer = %v, want ErrInvalid", err)
	}
	good, _ := signer.Sign(claims())
	parts := strings.Split(good, ".")
	parts[1] = parts[1][:len(parts[1])-2] + "AA"
	if _, err := verifier.Verify(strings.Join(parts, "."), createAgent); !errors.Is(err, delegation.ErrInvalid) {
		t.Fatalf("a tampered payload = %v, want ErrInvalid", err)
	}
	for _, junk := range []string{"", "a.b.c", "not a token", `{"alg":"none"}`} {
		if _, err := verifier.Verify(junk, createAgent); !errors.Is(err, delegation.ErrInvalid) {
			t.Fatalf("%q = %v, want ErrInvalid", junk, err)
		}
	}
}

func TestAnAssertionWithoutWhatItNeedsIsNeverSigned(t *testing.T) {
	signer, _ := pair(t)
	for name, mutate := range map[string]func(*delegation.Claims){
		"no subject":                  func(c *delegation.Claims) { c.Subject = "" },
		"no account":                  func(c *delegation.Claims) { c.AccountID = "" },
		"no run":                      func(c *delegation.Claims) { c.RunID = "" },
		"no scopes":                   func(c *delegation.Claims) { c.Scopes = nil },
		"a wildcard":                  func(c *delegation.Claims) { c.Scopes = []string{"*"} },
		"a scope nobody registered":   func(c *delegation.Claims) { c.Scopes = []string{"agents:destroy"} },
		"a method instead of a scope": func(c *delegation.Claims) { c.Scopes = []string{createAgent} },
	} {
		c := claims()
		mutate(&c)
		if _, err := signer.Sign(c); err == nil {
			t.Fatalf("%s: Sign succeeded", name)
		}
	}
}

func TestAuthenticationMakesTheSubjectThePrincipalAndKeepsTheClaims(t *testing.T) {
	signer, verifier := pair(t)
	token, _ := signer.Sign(claims())
	auth := verifier.AuthFunc(func(context.Context) (context.Context, error) {
		t.Fatal("the next authenticator ran for a delegated call")
		return nil, nil
	})
	ctx, err := auth(incoming(token, createAgent))
	if err != nil {
		t.Fatal(err)
	}
	if p, ok := apiidentity.FromContext(ctx); !ok || p.UserID != "user-1" {
		t.Fatalf("principal = %+v, %v; want the subject", p, ok)
	}
	if c, ok := delegation.FromContext(ctx); !ok || c.RunID != "run-1" {
		t.Fatalf("claims = %+v, %v", c, ok)
	}
}

func TestACallWithoutAnAssertionIsLeftToTheNormalAuthentication(t *testing.T) {
	_, verifier := pair(t)
	ran := false
	auth := verifier.AuthFunc(func(ctx context.Context) (context.Context, error) { ran = true; return ctx, nil })
	if _, err := auth(metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer x"))); err != nil || !ran {
		t.Fatalf("a bearer call = %v, next ran %v", err, ran)
	}
}

func TestABadOrAmbiguousAssertionNeverFallsBackToAnotherCredential(t *testing.T) {
	signer, verifier := pair(t)
	next := func(ctx context.Context) (context.Context, error) {
		t.Fatal("fell back to the next authenticator")
		return ctx, nil
	}
	auth := verifier.AuthFunc(next)
	if _, err := auth(incoming("garbage", createAgent)); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("a bad assertion = %v, want Unauthenticated", err)
	}
	token, _ := signer.Sign(claims())
	both := metadata.Pairs(delegation.Header, token, "authorization", "Bearer user-token")
	if _, err := auth(grpcMethod(metadata.NewIncomingContext(context.Background(), both), createAgent)); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("an assertion next to a bearer token = %v, want Unauthenticated", err)
	}
	if _, err := auth(incoming(token, deleteAgent)); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("a method the assertion does not name = %v, want PermissionDenied", err)
	}
}

func TestTheAccountOfTheRequestMustBeTheAccountOfTheAssertion(t *testing.T) {
	signer, verifier := pair(t)
	token, _ := signer.Sign(claims())
	ctx, _ := verifier.AuthFunc(nil)(incoming(token, createAgent))
	handler := func(context.Context, any) (any, error) { return "ok", nil }
	intercept := delegation.AccountBinding()

	if _, err := intercept(ctx, &controlplanev1.CreateAgentRequest{AccountId: "acct-1", CommandId: "6F1C2F0E-3C5E-5B7A-9A4E-2D1F0C9B8A77"}, &grpc.UnaryServerInfo{FullMethod: createAgent}, handler); err != nil {
		t.Fatalf("the same account: %v", err)
	}
	if _, err := intercept(ctx, &controlplanev1.CreateAgentRequest{AccountId: "acct-2"}, &grpc.UnaryServerInfo{FullMethod: createAgent}, handler); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("another account = %v, want PermissionDenied", err)
	}
	if _, err := intercept(ctx, &controlplanev1.CreateAgentRequest{}, &grpc.UnaryServerInfo{FullMethod: createAgent}, handler); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("no account = %v, want PermissionDenied", err)
	}
	// A call that is not delegated is none of this interceptor's business.
	if _, err := intercept(context.Background(), &controlplanev1.CreateAgentRequest{AccountId: "acct-2"}, &grpc.UnaryServerInfo{FullMethod: createAgent}, handler); err != nil {
		t.Fatalf("a call without an assertion: %v", err)
	}
}

func TestTheClientMintsAFreshAssertionForEveryCall(t *testing.T) {
	signer, verifier := pair(t)
	creds, err := delegation.NewCredentials(signer, claims())
	if err != nil {
		t.Fatal(err)
	}
	if creds.RequireTransportSecurity() {
		t.Log("transport security is required; tests use a plain listener")
	}
	var seen []string
	for range 2 {
		md, err := creds.GetRequestMetadata(context.Background())
		if err != nil || md[delegation.Header] == "" {
			t.Fatalf("metadata = %v, %v", md, err)
		}
		c, err := verifier.Verify(md[delegation.Header], createAgent)
		if err != nil {
			t.Fatal(err)
		}
		seen = append(seen, c.JTI)
	}
	if seen[0] == seen[1] {
		t.Fatal("two calls carried the same assertion")
	}
}

func incoming(token, method string) context.Context {
	return grpcMethod(metadata.NewIncomingContext(context.Background(), metadata.Pairs(delegation.Header, token)), method)
}

func grpcMethod(ctx context.Context, method string) context.Context {
	return grpc.NewContextWithServerTransportStream(ctx, fakeStream{method})
}

type fakeStream struct{ method string }

func (f fakeStream) Method() string             { return f.method }
func (fakeStream) SetHeader(metadata.MD) error  { return nil }
func (fakeStream) SendHeader(metadata.MD) error { return nil }
func (fakeStream) SetTrailer(metadata.MD) error { return nil }

var _ grpcauth.AuthFunc = (*delegation.Verifier)(nil).AuthFunc(nil)

func TestAScopeOpensExactlyTheMethodsItIsRegisteredFor(t *testing.T) {
	signer, verifier := pair(t)
	readOnly := claims()
	readOnly.Scopes = []string{"agents:draft:read"}
	token, err := signer.Sign(readOnly)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := verifier.Verify(token, getDraft); err != nil {
		t.Fatalf("agents:draft:read must open GetAgentDraft: %v", err)
	}
	if _, err := verifier.Verify(token, createAgent); !errors.Is(err, delegation.ErrMethodNotAllowed) {
		t.Fatalf("agents:draft:read opened CreateAgent: %v", err)
	}
	createOnly := claims()
	createOnly.Scopes = []string{"agents:create"}
	token, _ = signer.Sign(createOnly)
	if _, err := verifier.Verify(token, getDraft); !errors.Is(err, delegation.ErrMethodNotAllowed) {
		t.Fatalf("agents:create opened GetAgentDraft: %v", err)
	}
}

func TestTheScopesComeBackAsTheTokenSaidThem(t *testing.T) {
	signer, verifier := pair(t)
	token, _ := signer.Sign(claims())
	got, err := verifier.Verify(token, createAgent)
	if err != nil || len(got.Scopes) != 2 || got.Scopes[0] != "agents:create" || got.Scopes[1] != "agents:draft:read" {
		t.Fatalf("scopes = %v, %v", got.Scopes, err)
	}
}

// Delegation is the narrowest use of the scope registry: the engine may sign only the scopes marked delegable, never one that
// opens a write beyond creating a draft, a deletion, or any read beyond the draft it just made.
// The read scopes of the platform capabilities are delegable (scopes_test pins the list); every scope that writes, deletes or deploys is not.
func TestTheEngineCannotSignAScopeThatIsNotDelegable(t *testing.T) {
	signer, _ := pair(t)
	for _, scope := range []string{"agents:update", "agents:delete", "models:write", "mcpservers:write", "mcpservers:delete", "skills:write", "prompts:delete", "nope:read", "*"} {
		c := claims()
		c.Scopes = []string{scope}
		if _, err := signer.Sign(c); err == nil {
			t.Errorf("an assertion for %q was signed", scope)
		}
	}
	c := claims()
	c.Scopes = []string{"agents:create", "agents:delete"}
	if _, err := signer.Sign(c); err == nil {
		t.Error("one delegable and one non-delegable scope together were signed")
	}
}

// A captured assertion is good for one command, not for anything the holder cares to send: CreateAgent must carry the command
// id the assertion was signed for. A replay then does no more than the idempotent command it names.
func TestACreateAgentCallMustCarryTheCommandTheAssertionWasSignedFor(t *testing.T) {
	signer, verifier := pair(t)
	token, _ := signer.Sign(claims())
	ctx, err := verifier.AuthFunc(nil)(incoming(token, createAgent))
	if err != nil {
		t.Fatal(err)
	}
	handler := func(context.Context, any) (any, error) { return "ok", nil }
	intercept := delegation.AccountBinding()
	info := &grpc.UnaryServerInfo{FullMethod: createAgent}
	for name, command := range map[string]string{"another command": "00000000-0000-4000-8000-000000000001", "no command": ""} {
		if _, err := intercept(ctx, &controlplanev1.CreateAgentRequest{AccountId: "acct-1", CommandId: command}, info, handler); status.Code(err) != codes.PermissionDenied {
			t.Errorf("%s = %v, want PermissionDenied", name, err)
		}
	}
	if _, err := intercept(ctx, &controlplanev1.CreateAgentRequest{AccountId: "acct-1", CommandId: "6f1c2f0e-3c5e-5b7a-9a4e-2d1f0c9b8a77"}, info, handler); err != nil {
		t.Fatalf("the signed command: %v", err)
	}
	// An assertion that names no command cannot create anything.
	bare := claims()
	bare.Command = ""
	bareToken, _ := signer.Sign(bare)
	bareCtx, _ := verifier.AuthFunc(nil)(incoming(bareToken, createAgent))
	if _, err := intercept(bareCtx, &controlplanev1.CreateAgentRequest{AccountId: "acct-1", CommandId: "6f1c2f0e-3c5e-5b7a-9a4e-2d1f0c9b8a77"}, info, handler); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("an assertion without a command creating = %v, want PermissionDenied", err)
	}
	// A read is not a command: the assertion's command does not matter.
	readCtx, _ := verifier.AuthFunc(nil)(incoming(token, getDraft))
	if _, err := intercept(readCtx, &controlplanev1.GetAgentDraftRequest{AccountId: "acct-1"}, &grpc.UnaryServerInfo{FullMethod: getDraft}, handler); err != nil {
		t.Fatalf("a read: %v", err)
	}
	got, err := verifier.Verify(token, createAgent)
	if err != nil || got.Command != "6f1c2f0e-3c5e-5b7a-9a4e-2d1f0c9b8a77" {
		t.Fatalf("Verify = %+v, %v; want the command back as signed", got, err)
	}
}

// Each engine has a key of its own, registered with the accounts it may serve. A key that leaks, or an engine run by someone
// else, can then act only inside those accounts, not for every user of every tenant.
func TestAKeyMayOnlyActInTheAccountsItIsRegisteredFor(t *testing.T) {
	pubA, privA := keys(t)
	pubB, privB := keys(t)
	clock := delegation.WithClock(func() time.Time { return now })
	signerA, _ := delegation.NewSigner(privA, clock, delegation.WithKeyID("engine-a"))
	signerB, _ := delegation.NewSigner(privB, clock, delegation.WithKeyID("engine-b"))
	verifier, err := delegation.NewKeyRing([]delegation.Key{
		{ID: "engine-a", Public: pubA, Accounts: []string{"acct-1"}},
		{ID: "engine-b", Public: pubB, Accounts: []string{"acct-2", "acct-3"}},
	}, clock)
	if err != nil {
		t.Fatal(err)
	}
	sign := func(s *delegation.Signer, account string) string {
		c := claims()
		c.AccountID = account
		tok, err := s.Sign(c)
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	if _, err := verifier.Verify(sign(signerA, "acct-1"), createAgent); err != nil {
		t.Fatalf("A in its account: %v", err)
	}
	if _, err := verifier.Verify(sign(signerB, "acct-3"), createAgent); err != nil {
		t.Fatalf("B in one of its accounts: %v", err)
	}
	for name, tok := range map[string]string{"A in B's account": sign(signerA, "acct-2"), "B in A's account": sign(signerB, "acct-1"), "A in an account nobody registered": sign(signerA, "acct-9")} {
		if _, err := verifier.Verify(tok, createAgent); !errors.Is(err, delegation.ErrAccountNotAllowed) {
			t.Errorf("%s = %v, want ErrAccountNotAllowed", name, err)
		}
	}
	// A key that signs under another key's id fails the signature; an id nobody registered, and no id at all, are refused.
	_, privC := keys(t)
	impostor, _ := delegation.NewSigner(privC, clock, delegation.WithKeyID("engine-a"))
	stranger, _ := delegation.NewSigner(privC, clock, delegation.WithKeyID("engine-z"))
	anonymous, _ := delegation.NewSigner(privC, clock)
	for name, tok := range map[string]string{"an impostor under A's id": sign(impostor, "acct-1"), "an unregistered id": sign(stranger, "acct-1"), "no id": sign(anonymous, "acct-1")} {
		if _, err := verifier.Verify(tok, createAgent); !errors.Is(err, delegation.ErrInvalid) {
			t.Errorf("%s = %v, want ErrInvalid", name, err)
		}
	}
	// Through the authentication the account refusal is PermissionDenied, not a missing credential.
	if _, err := verifier.AuthFunc(nil)(incoming(sign(signerA, "acct-2"), createAgent)); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("AuthFunc for a registered key in another account = %v, want PermissionDenied", err)
	}
}

func TestAKeyRingNeedsKeysWithIdsAndAccounts(t *testing.T) {
	pub, _ := keys(t)
	for name, ring := range map[string][]delegation.Key{
		"none":                  nil,
		"a key without an id":   {{Public: pub, Accounts: []string{"a"}}},
		"a key with no account": {{ID: "k", Public: pub}},
		"a duplicate id":        {{ID: "k", Public: pub, Accounts: []string{"a"}}, {ID: "k", Public: pub, Accounts: []string{"b"}}},
		"a bad key":             {{ID: "k", Public: []byte("short"), Accounts: []string{"a"}}},
	} {
		if _, err := delegation.NewKeyRing(ring); err == nil {
			t.Errorf("%s: the ring was accepted", name)
		}
	}
}
