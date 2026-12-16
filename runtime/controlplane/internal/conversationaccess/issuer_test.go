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
	"github.com/robotelos/robotelos/runtime/controlplane/accounts"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/signingkeys"
	"github.com/robotelos/robotelos/runtime/internal/domain/apiidentity"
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
	issuer := newTestIssuer(t, selector, Config{Fleets: oneFleet(), Secret: secret, Now: func() time.Time { return now }})

	result, err := issuer.Issue(context.Background(), apiidentity.Principal{UserID: "user-1", Email: "ada@example.test", DisplayName: "Ada"}, dev("account-1"))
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
	verifier, err := protocolauth.JWT(protocolauth.JWTConfig{Secret: secret, Issuer: "robotelos-web", Audience: devAudience, Now: func() time.Time { return now }})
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
	issuer := newTestIssuer(t, selector, Config{Fleets: oneFleet(), Secret: []byte(strings.Repeat("s", 32)), Issuer: "iss", Audience: "aud"})
	result, err := issuer.Issue(context.Background(), apiidentity.Principal{UserID: "par_7", Email: "ada@example.test"}, dev("account-1"))
	if err != nil {
		t.Fatal(err)
	}
	if result.ParticipantID != "par_7" {
		t.Fatalf("participant = %q, want par_7", result.ParticipantID)
	}
	verifier, err := protocolauth.JWT(protocolauth.JWTConfig{Secret: []byte(strings.Repeat("s", 32)), Issuer: "iss", Audience: "aud:dev:" + testFleet})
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
	issuer := newTestIssuer(t, selector, Config{Fleets: oneFleet(), Secret: []byte("too-short")})
	_, err := issuer.Issue(context.Background(), apiidentity.Principal{UserID: "user-1"}, dev("account-1"))
	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("error = %v, want ErrNotConfigured", err)
	}
	if selector.calls != 0 {
		t.Fatal("membership must not be checked when signing is not configured")
	}
}

func TestIssuePropagatesAccountNotFoundForNonMembers(t *testing.T) {
	selector := &fakeSelector{err: accounts.ErrAccountNotFound}
	issuer := newTestIssuer(t, selector, Config{Fleets: oneFleet(), Secret: []byte(strings.Repeat("s", 32))})
	_, err := issuer.Issue(context.Background(), apiidentity.Principal{UserID: "user-1"}, dev("other"))
	if !errors.Is(err, accounts.ErrAccountNotFound) {
		t.Fatalf("error = %v, want ErrAccountNotFound", err)
	}
}

func TestIssueWrapsUnexpectedMembershipFailures(t *testing.T) {
	boom := errors.New("database down")
	issuer := newTestIssuer(t, &fakeSelector{err: boom}, Config{Fleets: oneFleet(), Secret: []byte(strings.Repeat("s", 32))})
	_, err := issuer.Issue(context.Background(), apiidentity.Principal{UserID: "user-1"}, dev("account-1"))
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
	issuer := newTestIssuer(t, selector, Config{Fleets: oneFleet(), Signer: ring})

	result, err := issuer.Issue(context.Background(), apiidentity.Principal{UserID: "user-1", DisplayName: "Ada"}, dev("account-1"))
	if err != nil || result.ParticipantID != "par_user-1" {
		t.Fatalf("Issue = %+v, %v", result, err)
	}
	verifier, err := protocolauth.JWT(protocolauth.JWTConfig{JWKSURL: jwks.URL, Issuer: "robotelos-web", Audience: devAudience})
	if err != nil {
		t.Fatal(err)
	}
	principal, err := verifier.Authenticate(context.Background(), result.AccessToken)
	if err != nil || principal.ID != "par_user-1" || principal.Account != "account-1" || principal.Display != "Ada" {
		t.Fatalf("the gateway = %+v, %v; want the participant, account and name of the token", principal, err)
	}
	// A gateway that was given a secret instead must not accept it: nothing is signed with one.
	hs, _ := protocolauth.JWT(protocolauth.JWTConfig{Secret: []byte(strings.Repeat("s", 32)), Issuer: "robotelos-web", Audience: devAudience})
	if _, err := hs.Authenticate(context.Background(), result.AccessToken); err == nil {
		t.Fatal("an ES256 token was accepted by an HS256 verifier")
	}
}

func TestWithNeitherASignerNorASecretIssueIsNotConfigured(t *testing.T) {
	issuer := newTestIssuer(t, &fakeSelector{account: accounts.Account{ID: "a"}}, Config{Fleets: oneFleet()})
	if _, err := issuer.Issue(context.Background(), apiidentity.Principal{UserID: "u"}, dev("a")); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("Issue = %v, want ErrNotConfigured", err)
	}
}

func TestASignerWinsOverASecretSoAMigrationNeverSignsWithTheSharedKey(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ring, _ := signingkeys.New(key)
	issuer := newTestIssuer(t, &fakeSelector{account: accounts.Account{ID: "a"}}, Config{Fleets: oneFleet(), Signer: ring, Secret: []byte(strings.Repeat("s", 32))})
	result, err := issuer.Issue(context.Background(), apiidentity.Principal{UserID: "u"}, dev("a"))
	if err != nil {
		t.Fatal(err)
	}
	hs, _ := protocolauth.JWT(protocolauth.JWTConfig{Secret: []byte(strings.Repeat("s", 32)), Issuer: "robotelos-web", Audience: devAudience})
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
	issuer := newTestIssuer(t, &fakeSelector{account: accounts.Account{ID: "account-1", AccountRole: "developer"}}, Config{Fleets: oneFleet(), Signer: ring})
	result, err := issuer.Issue(context.Background(), apiidentity.Principal{UserID: "user-1"}, dev("account-1"))
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := protocolauth.JWT(protocolauth.JWTConfig{JWKSURL: jwks.URL, Issuer: "robotelos-web", Audience: devAudience, LabelClaims: []string{"role"}})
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
	issuer := newTestIssuer(t, &fakeSelector{account: accounts.Account{ID: "account-1"}}, Config{Fleets: oneFleet(), Signer: ring})
	result, _ := issuer.Issue(context.Background(), apiidentity.Principal{UserID: "user-1"}, dev("account-1"))
	verifier, _ := protocolauth.JWT(protocolauth.JWTConfig{JWKSURL: jwks.URL, Issuer: "robotelos-web", Audience: devAudience, LabelClaims: []string{"role"}})
	principal, err := verifier.Authenticate(context.Background(), result.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := principal.Claims["role"]; ok {
		t.Fatalf("claims = %v: an empty role must not be asserted", principal.Claims)
	}
}

const (
	testFleet   = "6f1c2b9e-3a1d-4c55-9d0e-1a2b3c4d5e6f"
	devAudience = "robotelos-gateway:dev:" + testFleet
)

// fakeFleets resolves every request to one fleet, or returns err; it records what it was asked.
type fakeFleets struct {
	id                              string
	err                             error
	calls                           int
	accountID, environment, fleetID string
}

func (f *fakeFleets) ResolveFleet(_ context.Context, accountID, environment, fleetID string) (string, error) {
	f.calls++
	f.accountID, f.environment, f.fleetID = accountID, environment, fleetID
	if f.err != nil {
		return "", f.err
	}
	return f.id, nil
}

func oneFleet() *fakeFleets { return &fakeFleets{id: testFleet} }

func dev(accountID string) Request {
	return Request{AccountID: accountID, Environment: "dev", FleetID: testFleet}
}

func TestTheAudienceNamesTheBaseTheEnvironmentAndTheFleet(t *testing.T) {
	if got := Audience("robotelos-gateway", "stg", testFleet); got != "robotelos-gateway:stg:"+testFleet {
		t.Fatalf("Audience = %q", got)
	}
}

// A token is bound to one environment of one fleet: a gateway that expects the bare base audience, another environment or
// another fleet refuses it.
func TestATokenIsAcceptedOnlyByTheGatewayOfItsEnvironmentAndFleet(t *testing.T) {
	secret := []byte(strings.Repeat("s", 32))
	fleets := oneFleet()
	issuer := newTestIssuer(t, &fakeSelector{account: accounts.Account{ID: "account-1"}}, Config{Fleets: fleets, Secret: secret})
	result, err := issuer.Issue(context.Background(), apiidentity.Principal{UserID: "user-1"}, Request{AccountID: "account-1", Environment: "dev", FleetID: testFleet})
	if err != nil {
		t.Fatal(err)
	}
	if fleets.accountID != "account-1" || fleets.environment != "dev" || fleets.fleetID != testFleet {
		t.Fatalf("resolver asked for %q/%q/%q", fleets.accountID, fleets.environment, fleets.fleetID)
	}
	for audience, accepted := range map[string]bool{
		devAudience:                           true,
		"robotelos-gateway":                   false,
		"robotelos-gateway:stg:" + testFleet:  false,
		"robotelos-gateway:prod:" + testFleet: false,
		"robotelos-gateway:dev:00000000-0000-4000-8000-000000000000": false,
	} {
		verifier, err := protocolauth.JWT(protocolauth.JWTConfig{Secret: secret, Issuer: "robotelos-web", Audience: audience})
		if err != nil {
			t.Fatal(err)
		}
		_, err = verifier.Authenticate(context.Background(), result.AccessToken)
		if (err == nil) != accepted {
			t.Errorf("gateway with audience %q: err = %v, want accepted = %v", audience, err, accepted)
		}
	}
}

// Without a fleet id the resolver picks the single matching fleet; the token names the fleet it resolved.
func TestAnOmittedFleetIsResolvedAndNamedInTheAudience(t *testing.T) {
	secret := []byte(strings.Repeat("s", 32))
	fleets := oneFleet()
	issuer := newTestIssuer(t, &fakeSelector{account: accounts.Account{ID: "account-1"}}, Config{Fleets: fleets, Secret: secret})
	result, err := issuer.Issue(context.Background(), apiidentity.Principal{UserID: "user-1"}, Request{AccountID: "account-1", Environment: "dev"})
	if err != nil {
		t.Fatal(err)
	}
	if fleets.fleetID != "" {
		t.Fatalf("resolver asked for fleet %q, want none", fleets.fleetID)
	}
	verifier, _ := protocolauth.JWT(protocolauth.JWTConfig{Secret: secret, Issuer: "robotelos-web", Audience: devAudience})
	if _, err := verifier.Authenticate(context.Background(), result.AccessToken); err != nil {
		t.Fatalf("token for the resolved fleet refused: %v", err)
	}
}

func TestAMalformedEnvironmentOrFleetIsRefusedBeforeAnyLookup(t *testing.T) {
	for name, request := range map[string]Request{
		"no environment":    {AccountID: "a", FleetID: testFleet},
		"local":             {AccountID: "a", Environment: "local", FleetID: testFleet},
		"upper case":        {AccountID: "a", Environment: "Prod", FleetID: testFleet},
		"unknown":           {AccountID: "a", Environment: "qa", FleetID: testFleet},
		"fleet not an id":   {AccountID: "a", Environment: "dev", FleetID: "nonprod-1"},
		"fleet with spaces": {AccountID: "a", Environment: "dev", FleetID: " " + testFleet},
	} {
		t.Run(name, func(t *testing.T) {
			selector, fleets := &fakeSelector{account: accounts.Account{ID: "a"}}, oneFleet()
			issuer := newTestIssuer(t, selector, Config{Fleets: fleets, Secret: []byte(strings.Repeat("s", 32))})
			if _, err := issuer.Issue(context.Background(), apiidentity.Principal{UserID: "u"}, request); !errors.Is(err, ErrInvalidRequest) {
				t.Fatalf("Issue = %v, want ErrInvalidRequest", err)
			}
			if selector.calls != 0 || fleets.calls != 0 {
				t.Fatal("a malformed request reached the database")
			}
		})
	}
}

// A shared secret is a key every gateway holds: a production token is never signed with it.
func TestAControlPlaneWithOnlyASharedSecretRefusesProduction(t *testing.T) {
	selector, fleets := &fakeSelector{account: accounts.Account{ID: "a"}}, oneFleet()
	issuer := newTestIssuer(t, selector, Config{Fleets: fleets, Secret: []byte(strings.Repeat("s", 32))})
	_, err := issuer.Issue(context.Background(), apiidentity.Principal{UserID: "u"}, Request{AccountID: "a", Environment: "prod", FleetID: testFleet})
	if !errors.Is(err, ErrProductionNeedsSigner) {
		t.Fatalf("Issue = %v, want ErrProductionNeedsSigner", err)
	}
	if selector.calls != 0 || fleets.calls != 0 {
		t.Fatal("a refused production request reached the database")
	}
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ring, _ := signingkeys.New(key)
	signed := newTestIssuer(t, &fakeSelector{account: accounts.Account{ID: "a"}}, Config{Fleets: oneFleet(), Signer: ring})
	if _, err := signed.Issue(context.Background(), apiidentity.Principal{UserID: "u"}, Request{AccountID: "a", Environment: "prod", FleetID: testFleet}); err != nil {
		t.Fatalf("with a signer production = %v, want a token", err)
	}
}

func TestTheFleetIsCheckedAfterTheMembershipAndItsRefusalIsReturned(t *testing.T) {
	fleets := &fakeFleets{err: ErrFleetNotFound}
	issuer := newTestIssuer(t, &fakeSelector{err: accounts.ErrAccountNotFound}, Config{Fleets: fleets, Secret: []byte(strings.Repeat("s", 32))})
	if _, err := issuer.Issue(context.Background(), apiidentity.Principal{UserID: "u"}, dev("a")); !errors.Is(err, accounts.ErrAccountNotFound) || fleets.calls != 0 {
		t.Fatalf("non-member: %v, fleet lookups %d; want ErrAccountNotFound and none", err, fleets.calls)
	}
	issuer = newTestIssuer(t, &fakeSelector{account: accounts.Account{ID: "a"}}, Config{Fleets: fleets, Secret: []byte(strings.Repeat("s", 32))})
	if _, err := issuer.Issue(context.Background(), apiidentity.Principal{UserID: "u"}, dev("a")); !errors.Is(err, ErrFleetNotFound) {
		t.Fatalf("Issue = %v, want ErrFleetNotFound", err)
	}
}

func TestWithoutAFleetResolverIssueIsNotConfigured(t *testing.T) {
	issuer := newTestIssuer(t, &fakeSelector{account: accounts.Account{ID: "a"}}, Config{Secret: []byte(strings.Repeat("s", 32))})
	if _, err := issuer.Issue(context.Background(), apiidentity.Principal{UserID: "u"}, dev("a")); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("Issue = %v, want ErrNotConfigured", err)
	}
}
