// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package bearerauth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"fmt"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/internal/platform/oidcverify"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/coreos/go-oidc/v3/oidc/oidctest"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/accounts"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiidentity"
)

const (
	testAudience = "robotelos-api"
	testKeyID    = "test-key"
)

var testNow = time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)

type fakeProvisioner struct {
	user    accounts.User
	err     error
	calls   int
	issuer  string
	subject string
	email   string
	name    string
}

func (f *fakeProvisioner) ProvisionIdentity(_ context.Context, issuer, subject, email, name string) (accounts.User, error) {
	f.calls++
	f.issuer, f.subject, f.email, f.name = issuer, subject, email, name
	return f.user, f.err
}

type fixture struct {
	issuer string
	key    *rsa.PrivateKey
	auth   *Authenticator
	users  *fakeProvisioner
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	provider := &oidctest.Server{PublicKeys: []oidctest.PublicKey{{PublicKey: key.Public(), KeyID: testKeyID, Algorithm: oidc.RS256}}}
	server := httptest.NewServer(provider)
	t.Cleanup(server.Close)
	provider.SetIssuer(server.URL)
	users := &fakeProvisioner{user: accounts.User{ID: "user-1", Email: "alex@example.test", DisplayName: "Alex Example"}}
	auth, err := New(context.Background(), Config{Issuer: server.URL, Audience: testAudience, Now: func() time.Time { return testNow }}, users)
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{issuer: server.URL, key: key, auth: auth, users: users}
}

// token signs access-token claims; overrides replace the valid defaults.
func (f *fixture) token(t *testing.T, key *rsa.PrivateKey, overrides map[string]string) string {
	t.Helper()
	claims := map[string]string{
		"iss": strconv.Quote(f.issuer), "aud": strconv.Quote(testAudience), "sub": `"kc-subject-1"`,
		"exp": strconv.FormatInt(testNow.Add(5*time.Minute).Unix(), 10), "iat": strconv.FormatInt(testNow.Unix(), 10),
		"email": `"alex@example.test"`, "email_verified": "true", "name": `"Alex Example"`,
	}
	for k, v := range overrides {
		if v == "" {
			delete(claims, k)
			continue
		}
		claims[k] = v
	}
	raw := "{"
	first := true
	var fields strings.Builder
	for k, v := range claims {
		if !first {
			fields.WriteString(",")
		}
		first = false
		fmt.Fprintf(&fields, "%q:%s", k, v)
	}
	raw += fields.String()
	return oidctest.SignIDToken(key, testKeyID, oidc.RS256, raw+"}")
}

func bearerContext(token string) context.Context {
	return metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+token))
}

func TestAuthenticateMapsAValidAccessTokenToAProvisionedPrincipal(t *testing.T) {
	f := newFixture(t)
	ctx, err := f.auth.AuthFunc()(bearerContext(f.token(t, f.key, nil)))
	if err != nil {
		t.Fatal(err)
	}
	principal, ok := apiidentity.FromContext(ctx)
	if !ok || principal.UserID != "user-1" || principal.Email != "alex@example.test" || principal.DisplayName != "Alex Example" {
		t.Fatalf("principal = %+v (ok=%v)", principal, ok)
	}
	if f.users.issuer != f.issuer || f.users.subject != "kc-subject-1" || f.users.email != "alex@example.test" || f.users.name != "Alex Example" {
		t.Fatalf("identity provisioned as %q/%q/%q/%q", f.users.issuer, f.users.subject, f.users.email, f.users.name)
	}
}

func TestAuthenticateFallsBackToPreferredUsernameForTheDisplayName(t *testing.T) {
	f := newFixture(t)
	token := f.token(t, f.key, map[string]string{"name": "", "preferred_username": `"alex"`})
	if _, err := f.auth.AuthFunc()(bearerContext(token)); err != nil {
		t.Fatal(err)
	}
	if f.users.name != "alex" {
		t.Fatalf("display name = %q, want the preferred username", f.users.name)
	}
}

func TestAuthenticateRejectsInvalidCredentialsWithoutProvisioningAnyone(t *testing.T) {
	f := newFixture(t)
	otherKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		ctx  context.Context
	}{
		{"no authorization header", context.Background()},
		{"wrong scheme", metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Basic abc"))},
		{"garbage token", bearerContext("not-a-jwt")},
		{"signed by an unknown key", bearerContext(f.token(t, otherKey, nil))},
		{"wrong audience", bearerContext(f.token(t, f.key, map[string]string{"aud": `"someone-else"`}))},
		{"wrong issuer", bearerContext(f.token(t, f.key, map[string]string{"iss": `"https://evil.example"`}))},
		{"expired", bearerContext(f.token(t, f.key, map[string]string{"exp": strconv.FormatInt(testNow.Add(-time.Minute).Unix(), 10)}))},
		{"no subject", bearerContext(f.token(t, f.key, map[string]string{"sub": ""}))},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := f.auth.AuthFunc()(test.ctx)
			if status.Code(err) != codes.Unauthenticated {
				t.Fatalf("code = %v, want %v (%v)", status.Code(err), codes.Unauthenticated, err)
			}
		})
	}
	if f.users.calls != 0 {
		t.Fatalf("%d identities were provisioned for rejected credentials", f.users.calls)
	}
}

func TestAuthenticateRequiresAVerifiedEmail(t *testing.T) {
	f := newFixture(t)
	for name, overrides := range map[string]map[string]string{
		"unverified": {"email_verified": "false"},
		"missing":    {"email": "", "email_verified": "true"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := f.auth.AuthFunc()(bearerContext(f.token(t, f.key, overrides)))
			if status.Code(err) != codes.PermissionDenied {
				t.Fatalf("code = %v, want %v (%v)", status.Code(err), codes.PermissionDenied, err)
			}
		})
	}
	if f.users.calls != 0 {
		t.Fatal("an identity without a verified email must not be provisioned")
	}
}

func TestAuthenticateHidesProvisioningFailures(t *testing.T) {
	f := newFixture(t)
	f.users.err = errors.New("pq: password authentication failed for user robotelos")
	_, err := f.auth.AuthFunc()(bearerContext(f.token(t, f.key, nil)))
	if status.Code(err) != codes.Internal {
		t.Fatalf("code = %v, want %v", status.Code(err), codes.Internal)
	}
	if got := err.Error(); got != "rpc error: code = Internal desc = identity could not be resolved" {
		t.Fatalf("error leaks detail: %q", got)
	}
}

func TestNewValidatesConfiguration(t *testing.T) {
	users := &fakeProvisioner{}
	for name, config := range map[string]Config{
		"no issuer":   {Audience: testAudience},
		"no audience": {Issuer: "https://idp.example"},
	} {
		if _, err := New(context.Background(), config, users); err == nil {
			t.Errorf("%s: New accepted an incomplete configuration", name)
		}
	}
	if _, err := New(context.Background(), Config{Issuer: "https://idp.example", Audience: testAudience}, nil); err == nil {
		t.Error("New accepted a nil identity provisioner")
	}
}

func TestVerifyChecksTheTokenWithoutTouchingTheDatabase(t *testing.T) {
	f := newFixture(t)
	identity, err := f.auth.Verify(context.Background(), f.token(t, f.key, nil))
	if err != nil {
		t.Fatal(err)
	}
	if identity.Issuer != f.issuer || identity.Subject != "kc-subject-1" || identity.Email != "alex@example.test" || identity.DisplayName != "Alex Example" {
		t.Fatalf("identity = %+v", identity)
	}
	if want := testNow.Add(5 * time.Minute); !identity.ExpiresAt.Equal(want) {
		t.Fatalf("expires at %s, want %s", identity.ExpiresAt, want)
	}
	if f.users.calls != 0 {
		t.Fatal("Verify must not provision identities")
	}
}

func TestVerifyClassifiesFailures(t *testing.T) {
	f := newFixture(t)
	if _, err := f.auth.Verify(context.Background(), "not-a-jwt"); !errors.Is(err, oidcverify.ErrInvalidToken) {
		t.Fatalf("garbage token error = %v, want oidcverify.ErrInvalidToken", err)
	}
	if _, err := f.auth.Verify(context.Background(), f.token(t, f.key, map[string]string{"aud": `"someone-else"`})); !errors.Is(err, oidcverify.ErrInvalidToken) {
		t.Fatalf("wrong audience error = %v, want oidcverify.ErrInvalidToken", err)
	}
	if _, err := f.auth.Verify(context.Background(), f.token(t, f.key, map[string]string{"email_verified": "false"})); !errors.Is(err, oidcverify.ErrEmailNotVerified) {
		t.Fatalf("unverified email error = %v, want oidcverify.ErrEmailNotVerified", err)
	}
}

func TestNewVerifierVerifiesTokensWithoutAnIdentityProvisioner(t *testing.T) {
	f := newFixture(t)
	verifier, err := oidcverify.NewVerifier(context.Background(), Config{Issuer: f.issuer, Audience: testAudience, Now: func() time.Time { return testNow }})
	if err != nil {
		t.Fatal(err)
	}
	identity, err := verifier.Verify(context.Background(), f.token(t, f.key, nil))
	if err != nil || identity.Subject != "kc-subject-1" {
		t.Fatalf("identity = %+v, err = %v", identity, err)
	}
	if _, err := verifier.Verify(context.Background(), f.token(t, f.key, map[string]string{"aud": `"someone-else"`})); !errors.Is(err, oidcverify.ErrInvalidToken) {
		t.Fatalf("wrong audience error = %v, want oidcverify.ErrInvalidToken", err)
	}
	if _, err := oidcverify.NewVerifier(context.Background(), Config{Issuer: f.issuer}); err == nil {
		t.Fatal("oidcverify.NewVerifier accepted a configuration without an audience")
	}
}

func TestVerifyReadsTheScopesOfTheToken(t *testing.T) {
	f := newFixture(t)
	identity, err := f.auth.Verify(context.Background(), f.token(t, f.key, map[string]string{"scope": `"openid mcp:read offline_access"`}))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(identity.Scopes, ","); got != "openid,mcp:read,offline_access" {
		t.Fatalf("scopes = %q", got)
	}
	bare, err := f.auth.Verify(context.Background(), f.token(t, f.key, nil))
	if err != nil || len(bare.Scopes) != 0 {
		t.Fatalf("a token without a scope claim: %+v, %v, want no scopes", bare, err)
	}
}
