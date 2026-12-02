// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package conversationaccess

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	protocolauth "github.com/robotelos/robotelos/protocol/server/auth"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/accounts"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiidentity"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/signingkeys"
)

type fakeSelector struct {
	account accounts.Account
	err     error
	calls   int
	userID  string
	id      string
}

func (f *fakeSelector) SelectableAccount(_ context.Context, userID, accountID string) (accounts.Account, error) {
	f.calls++
	f.userID, f.id = userID, accountID
	return f.account, f.err
}

func newTestIssuer(t *testing.T, selector AccountSelector, config Config) *Issuer {
	t.Helper()
	issuer, err := New(selector, config)
	if err != nil {
		t.Fatal(err)
	}
	return issuer
}

func TestIssueSignsAShortLivedTokenTheGatewayVerifierAccepts(t *testing.T) {
	secret := []byte(strings.Repeat("s", 32))
	now := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	selector := &fakeSelector{account: accounts.Account{ID: "account-1"}}
	issuer := newTestIssuer(t, selector, Config{Secret: secret, Now: func() time.Time { return now }})

	result, err := issuer.Issue(context.Background(), apiidentity.Principal{UserID: "user-1", Email: "ada@example.test", DisplayName: "Ada"}, "account-1")
	if err != nil {
		t.Fatal(err)
	}
	if selector.userID != "user-1" || selector.id != "account-1" {
		t.Fatalf("membership checked for %q/%q, want user-1/account-1", selector.userID, selector.id)
	}
	if result.ParticipantID != "par_user-1" || result.AccountID != "account-1" || result.TokenType != "Bearer" {
		t.Fatalf("result = %+v", result)
	}
	if want := now.Add(5 * time.Minute); !result.ExpiresAt.Equal(want) {
		t.Fatalf("expires at %s, want %s", result.ExpiresAt, want)
	}
	verifier, err := protocolauth.JWT(protocolauth.JWTConfig{Secret: secret, Issuer: "robotelos-web", Audience: "robotelos-gateway", Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	principal, err := verifier.Authenticate(context.Background(), result.AccessToken)
	if err != nil {
		t.Fatalf("gateway verifier rejected the token: %v", err)
	}
	if principal.ID != "par_user-1" || principal.Account != "account-1" || principal.Display != "Ada" {
		t.Fatalf("principal = %+v", principal)
	}
}

func TestIssueKeepsAnExistingParticipantPrefixAndFallsBackToEmail(t *testing.T) {
	selector := &fakeSelector{account: accounts.Account{ID: "account-1"}}
	issuer := newTestIssuer(t, selector, Config{Secret: []byte(strings.Repeat("s", 32)), Issuer: "iss", Audience: "aud"})
	result, err := issuer.Issue(context.Background(), apiidentity.Principal{UserID: "par_7", Email: "ada@example.test"}, "account-1")
	if err != nil {
		t.Fatal(err)
	}
	if result.ParticipantID != "par_7" {
		t.Fatalf("participant = %q, want par_7", result.ParticipantID)
	}
	verifier, err := protocolauth.JWT(protocolauth.JWTConfig{Secret: []byte(strings.Repeat("s", 32)), Issuer: "iss", Audience: "aud"})
	if err != nil {
		t.Fatal(err)
	}
	principal, err := verifier.Authenticate(context.Background(), result.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if principal.Display != "ada@example.test" {
		t.Fatalf("display = %q, want the email fallback", principal.Display)
	}
}

func TestIssueRefusesWithoutCheckingMembershipWhenSigningIsNotConfigured(t *testing.T) {
	selector := &fakeSelector{}
	issuer := newTestIssuer(t, selector, Config{Secret: []byte("too-short")})
	_, err := issuer.Issue(context.Background(), apiidentity.Principal{UserID: "user-1"}, "account-1")
	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("error = %v, want ErrNotConfigured", err)
	}
	if selector.calls != 0 {
		t.Fatal("membership must not be checked when signing is not configured")
	}
}

func TestIssuePropagatesAccountNotFoundForNonMembers(t *testing.T) {
	selector := &fakeSelector{err: accounts.ErrAccountNotFound}
	issuer := newTestIssuer(t, selector, Config{Secret: []byte(strings.Repeat("s", 32))})
	_, err := issuer.Issue(context.Background(), apiidentity.Principal{UserID: "user-1"}, "other")
	if !errors.Is(err, accounts.ErrAccountNotFound) {
		t.Fatalf("error = %v, want ErrAccountNotFound", err)
	}
}

func TestIssueWrapsUnexpectedMembershipFailures(t *testing.T) {
	boom := errors.New("database down")
	issuer := newTestIssuer(t, &fakeSelector{err: boom}, Config{Secret: []byte(strings.Repeat("s", 32))})
	_, err := issuer.Issue(context.Background(), apiidentity.Principal{UserID: "user-1"}, "account-1")
	if !errors.Is(err, boom) || errors.Is(err, ErrNotConfigured) || errors.Is(err, accounts.ErrAccountNotFound) {
		t.Fatalf("error = %v, want the wrapped database error only", err)
	}
}

func TestNewRequiresAnAccountSelector(t *testing.T) {
	if _, err := New(nil, Config{}); err == nil {
		t.Fatal("New accepted a nil account selector")
	}
}

func TestIssueSignsAsymmetricallyAndTheGatewayNeedsOnlyThePublishedKeys(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ring, err := signingkeys.New(key)
	if err != nil {
		t.Fatal(err)
	}
	jwks := httptest.NewServer(ring.Handler())
	t.Cleanup(jwks.Close)
	selector := &fakeSelector{account: accounts.Account{ID: "account-1"}}
	// No shared secret at all: the issuer holds only the signing key.
	issuer := newTestIssuer(t, selector, Config{Signer: ring})

	result, err := issuer.Issue(context.Background(), apiidentity.Principal{UserID: "user-1", DisplayName: "Ada"}, "account-1")
	if err != nil || result.ParticipantID != "par_user-1" {
		t.Fatalf("Issue = %+v, %v", result, err)
	}
	verifier, err := protocolauth.JWT(protocolauth.JWTConfig{JWKSURL: jwks.URL, Issuer: "robotelos-web", Audience: "robotelos-gateway"})
	if err != nil {
		t.Fatal(err)
	}
	principal, err := verifier.Authenticate(context.Background(), result.AccessToken)
	if err != nil || principal.ID != "par_user-1" || principal.Account != "account-1" || principal.Display != "Ada" {
		t.Fatalf("the gateway = %+v, %v; want the participant, account and name of the token", principal, err)
	}
	// A gateway that was given a secret instead must not accept it: nothing is signed with one.
	hs, _ := protocolauth.JWT(protocolauth.JWTConfig{Secret: []byte(strings.Repeat("s", 32)), Issuer: "robotelos-web", Audience: "robotelos-gateway"})
	if _, err := hs.Authenticate(context.Background(), result.AccessToken); err == nil {
		t.Fatal("an ES256 token was accepted by an HS256 verifier")
	}
}

func TestWithNeitherASignerNorASecretIssueIsNotConfigured(t *testing.T) {
	issuer := newTestIssuer(t, &fakeSelector{account: accounts.Account{ID: "a"}}, Config{})
	if _, err := issuer.Issue(context.Background(), apiidentity.Principal{UserID: "u"}, "a"); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("Issue = %v, want ErrNotConfigured", err)
	}
}

func TestASignerWinsOverASecretSoAMigrationNeverSignsWithTheSharedKey(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ring, _ := signingkeys.New(key)
	issuer := newTestIssuer(t, &fakeSelector{account: accounts.Account{ID: "a"}}, Config{Signer: ring, Secret: []byte(strings.Repeat("s", 32))})
	result, err := issuer.Issue(context.Background(), apiidentity.Principal{UserID: "u"}, "a")
	if err != nil {
		t.Fatal(err)
	}
	hs, _ := protocolauth.JWT(protocolauth.JWTConfig{Secret: []byte(strings.Repeat("s", 32)), Issuer: "robotelos-web", Audience: "robotelos-gateway"})
	if _, err := hs.Authenticate(context.Background(), result.AccessToken); err == nil {
		t.Fatal("with a signer configured the token was still signed with the shared secret")
	}
}

// Membership is a claim: the token names the account and the role the user holds in it, so a verifier needs no call to the
// control plane to know either. (The gateway's verifier keeps the claims it is told to as labels.)
func TestTheTokenCarriesTheAccountAndTheRoleOfTheMembership(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ring, _ := signingkeys.New(key)
	jwks := httptest.NewServer(ring.Handler())
	t.Cleanup(jwks.Close)
	issuer := newTestIssuer(t, &fakeSelector{account: accounts.Account{ID: "account-1", AccountRole: "developer"}}, Config{Signer: ring})
	result, err := issuer.Issue(context.Background(), apiidentity.Principal{UserID: "user-1"}, "account-1")
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := protocolauth.JWT(protocolauth.JWTConfig{JWKSURL: jwks.URL, Issuer: "robotelos-web", Audience: "robotelos-gateway", LabelClaims: []string{"role"}})
	if err != nil {
		t.Fatal(err)
	}
	principal, err := verifier.Authenticate(context.Background(), result.AccessToken)
	if err != nil || principal.Account != "account-1" || principal.Claims["role"] != "developer" {
		t.Fatalf("principal = %+v, %v; want account-1 and the role developer as claims of the token", principal, err)
	}
}

func TestATokenOfAMemberWithoutARoleCarriesNoRoleClaim(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ring, _ := signingkeys.New(key)
	jwks := httptest.NewServer(ring.Handler())
	t.Cleanup(jwks.Close)
	issuer := newTestIssuer(t, &fakeSelector{account: accounts.Account{ID: "account-1"}}, Config{Signer: ring})
	result, _ := issuer.Issue(context.Background(), apiidentity.Principal{UserID: "user-1"}, "account-1")
	verifier, _ := protocolauth.JWT(protocolauth.JWTConfig{JWKSURL: jwks.URL, Issuer: "robotelos-web", Audience: "robotelos-gateway", LabelClaims: []string{"role"}})
	principal, err := verifier.Authenticate(context.Background(), result.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := principal.Claims["role"]; ok {
		t.Fatalf("claims = %v: an empty role must not be asserted", principal.Claims)
	}
}
