//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package conversationaccess_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"errors"
	"net/http/httptest"
	"os"
	"testing"

	protocolauth "github.com/robotelos/robotelos/protocol/server/auth"
	"github.com/robotelos/robotelos/runtime/controlplane/accounts"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/conversationaccess"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/signingkeys"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/domain/apiidentity"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

type fleetFixture struct {
	env    *platformtest.Env
	acct   platformtest.Account
	issuer *conversationaccess.Issuer
	ring   *signingkeys.Ring
}

func newFleetFixture(t *testing.T) *fleetFixture {
	t.Helper()
	env := platformtest.New(t)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ring, err := signingkeys.New(key)
	if err != nil {
		t.Fatal(err)
	}
	selector, err := accounts.New(env.App)
	if err != nil {
		t.Fatal(err)
	}
	fleets, err := conversationaccess.NewFleetStore(env.App)
	if err != nil {
		t.Fatal(err)
	}
	issuer, err := conversationaccess.New(selector, conversationaccess.Config{Signer: ring, Fleets: fleets})
	if err != nil {
		t.Fatal(err)
	}
	return &fleetFixture{env: env, acct: env.NewAccount(), issuer: issuer, ring: ring}
}

func (f *fleetFixture) issue(userID, environment, fleetID string) (conversationaccess.Token, error) {
	return f.issuer.Issue(f.env.Ctx(), apiidentity.Principal{UserID: userID},
		conversationaccess.Request{AccountID: f.acct.ID, Environment: environment, FleetID: fleetID})
}

func (f *fleetFixture) verify(t *testing.T, token, audience string) error {
	t.Helper()
	jwks := httptest.NewServer(f.ring.Handler())
	t.Cleanup(jwks.Close)
	verifier, err := protocolauth.JWT(protocolauth.JWTConfig{JWKSURL: jwks.URL, Issuer: "robotelos-web", Audience: audience})
	if err != nil {
		t.Fatal(err)
	}
	_, err = verifier.Authenticate(f.env.Ctx(), token)
	return err
}

func TestAMemberGetsATokenForTheGrantedFleetOfTheEnvironment(t *testing.T) {
	f := newFleetFixture(t)
	fleet := f.env.NewFleet("nonprod", f.acct)
	tok, err := f.issue(f.acct.Owner.ID, "dev", fleet.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.verify(t, tok.AccessToken, "robotelos-gateway:dev:"+fleet.ID); err != nil {
		t.Fatalf("the gateway of the fleet's dev environment refused the token: %v", err)
	}
	for _, other := range []string{"robotelos-gateway", "robotelos-gateway:stg:" + fleet.ID, "robotelos-gateway:prod:" + fleet.ID} {
		if err := f.verify(t, tok.AccessToken, other); err == nil {
			t.Errorf("a gateway with audience %q accepted the token", other)
		}
	}
}

func TestASingleMatchingFleetIsResolvedWhenNoneIsNamed(t *testing.T) {
	f := newFleetFixture(t)
	nonprod := f.env.NewFleet("nonprod", f.acct)
	prod := f.env.NewFleet("prod", f.acct)
	f.env.NewFleet("nonprod") // a fleet of nobody's does not count
	tok, err := f.issue(f.acct.Owner.ID, "dev", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.verify(t, tok.AccessToken, "robotelos-gateway:dev:"+nonprod.ID); err != nil {
		t.Fatalf("dev token for the only nonprod fleet: %v", err)
	}
	tok, err = f.issue(f.acct.Owner.ID, "prod", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.verify(t, tok.AccessToken, "robotelos-gateway:prod:"+prod.ID); err != nil {
		t.Fatalf("prod token for the only prod fleet: %v", err)
	}
}

func TestTwoMatchingFleetsNeedAFleetID(t *testing.T) {
	f := newFleetFixture(t)
	first := f.env.NewFleet("nonprod", f.acct)
	f.env.NewFleet("nonprod", f.acct)
	if _, err := f.issue(f.acct.Owner.ID, "dev", ""); !errors.Is(err, conversationaccess.ErrFleetAmbiguous) {
		t.Fatalf("Issue = %v, want ErrFleetAmbiguous", err)
	}
	if _, err := f.issue(f.acct.Owner.ID, "dev", first.ID); err != nil {
		t.Fatalf("with the fleet named: %v", err)
	}
}

// An ungranted, disabled, unknown or wrong-class fleet looks alike.
func TestAFleetTheAccountCannotUseIsNotFound(t *testing.T) {
	f := newFleetFixture(t)
	ungranted := f.env.NewFleet("nonprod", f.env.NewAccount())
	disabled := f.env.NewFleet("nonprod", f.acct)
	f.env.Exec(`UPDATE fleets SET status = 'disabled' WHERE id = $1`, disabled.ID)
	prod := f.env.NewFleet("prod", f.acct)
	for name, fleetID := range map[string]string{
		"ungranted":   ungranted.ID,
		"disabled":    disabled.ID,
		"unknown":     "00000000-0000-4000-8000-000000000000",
		"class (dev)": prod.ID,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := f.issue(f.acct.Owner.ID, "dev", fleetID); !errors.Is(err, conversationaccess.ErrFleetNotFound) {
				t.Fatalf("Issue = %v, want ErrFleetNotFound", err)
			}
		})
	}
	nonprod := f.env.NewFleet("nonprod", f.acct)
	if _, err := f.issue(f.acct.Owner.ID, "prod", nonprod.ID); !errors.Is(err, conversationaccess.ErrFleetNotFound) {
		t.Fatalf("a nonprod fleet for prod = %v, want ErrFleetNotFound", err)
	}
	// Only the disabled fleet is granted for dev besides nonprod; without a fleet id the active one is chosen.
	if _, err := f.issue(f.acct.Owner.ID, "dev", ""); err != nil {
		t.Fatalf("the disabled fleet made the choice ambiguous: %v", err)
	}
}

func TestADisabledEnvironmentIsRefused(t *testing.T) {
	f := newFleetFixture(t)
	fleet := f.env.NewFleet("nonprod", f.acct)
	// stg is seeded disabled.
	if _, err := f.issue(f.acct.Owner.ID, "stg", fleet.ID); !errors.Is(err, conversationaccess.ErrEnvironmentUnavailable) {
		t.Fatalf("Issue = %v, want ErrEnvironmentUnavailable", err)
	}
	f.acct.EnableEnvironment("stg")
	if _, err := f.issue(f.acct.Owner.ID, "stg", fleet.ID); err != nil {
		t.Fatalf("after enabling stg: %v", err)
	}
}

func TestAnUnknownEnvironmentIsRefused(t *testing.T) {
	f := newFleetFixture(t)
	fleet := f.env.NewFleet("nonprod", f.acct)
	if _, err := f.issue(f.acct.Owner.ID, "qa", fleet.ID); !errors.Is(err, conversationaccess.ErrInvalidRequest) {
		t.Fatalf("Issue = %v, want ErrInvalidRequest", err)
	}
}

func TestANonMemberGetsNoTokenEvenForAGrantedFleet(t *testing.T) {
	f := newFleetFixture(t)
	fleet := f.env.NewFleet("nonprod", f.acct)
	outsider := f.env.NewAccount()
	if _, err := f.issue(outsider.Owner.ID, "dev", fleet.ID); !errors.Is(err, accounts.ErrAccountNotFound) {
		t.Fatalf("Issue = %v, want ErrAccountNotFound", err)
	}
}
