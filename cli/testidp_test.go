// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"maps"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/coreos/go-oidc/v3/oidc/oidctest"

	"github.com/robotelos/robotelos/runtime/controlplane/accounts"
	"github.com/robotelos/robotelos/runtime/controlplane/bearerauth"
)

// testAudience is the API audience the test identity provider's tokens are issued for.
const testAudience = "robotelos-api-test"

// testIdentityProvider is an OIDC provider for tests: it publishes one RSA key and signs access tokens with it. The CLI's
// test servers authenticate with the real bearerauth.Authenticator against it, so a test caller comes only from a token
// whose signature, issuer, audience and expiry were verified, never from an identity set by hand.
type testIdentityProvider struct {
	issuer        string
	key           *rsa.PrivateKey
	authenticator *bearerauth.Authenticator
}

// subjectProvisioner is the tests' stand-in for accounts.ProvisionIdentity: it does not look up or create a user, it
// takes the token's subject as the Robotelos user id. A test signs a token for the user it acts as.
type subjectProvisioner struct{}

func (subjectProvisioner) ProvisionIdentity(_ context.Context, _, subject, email, displayName string) (accounts.User, error) {
	return accounts.User{ID: subject, Email: email, DisplayName: displayName}, nil
}

func newTestIdentityProvider(tb testing.TB) *testIdentityProvider {
	tb.Helper()
	p, stop, err := startTestIdentityProvider()
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(stop)
	return p
}

// startTestIdentityProvider starts a provider; stop ends its server. It is newTestIdentityProvider for a TestMain.
func startTestIdentityProvider() (*testIdentityProvider, func(), error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, nil, fmt.Errorf("generate the signing key: %w", err)
	}
	idp := &oidctest.Server{PublicKeys: []oidctest.PublicKey{{PublicKey: key.Public(), KeyID: "k", Algorithm: oidc.RS256}}}
	server := httptest.NewServer(idp)
	idp.SetIssuer(server.URL)
	authenticator, err := bearerauth.New(context.Background(), bearerauth.Config{Issuer: server.URL, Audience: testAudience}, subjectProvisioner{})
	if err != nil {
		server.Close()
		return nil, nil, fmt.Errorf("build the authenticator: %w", err)
	}
	return &testIdentityProvider{issuer: server.URL, key: key, authenticator: authenticator}, server.Close, nil
}

// claims are the claims of a valid access token for subject; a test changes them to build a token that must be refused.
func (p *testIdentityProvider) claims(subject string) map[string]any {
	return map[string]any{
		"iss": p.issuer, "aud": testAudience, "sub": subject,
		"exp":   time.Now().Add(time.Hour).Unix(),
		"email": subject + "@example.test", "email_verified": true,
		"scope": "openid mcp:write",
	}
}

// token signs a valid access token for user-1, the caller of the CLI's test API, with overrides applied to its claims.
func (p *testIdentityProvider) token(tb testing.TB, overrides map[string]any) string {
	tb.Helper()
	claims := p.claims("user-1")
	maps.Copy(claims, overrides)
	return p.sign(tb, p.key, claims)
}

func (p *testIdentityProvider) sign(tb testing.TB, key *rsa.PrivateKey, claims map[string]any) string {
	tb.Helper()
	body, err := json.Marshal(claims)
	if err != nil {
		tb.Fatal(err)
	}
	return oidctest.SignIDToken(key, "k", oidc.RS256, string(body))
}
