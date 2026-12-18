// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/runtime/controlplane/internal/signingkeys"
	"github.com/robotelos/robotelos/runtime/internal/domain/intakegrant"
)

// The intake grant carries the issuer the deployment configured for the control plane's tokens (Helm sets
// robotelos-control), because the fleet's intake verifies exactly that issuer (ROBOTELOS_INTAKE_ISSUER).
func TestTheIntakeGrantCarriesTheConfiguredIssuer(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ring, err := signingkeys.New(key)
	if err != nil {
		t.Fatal(err)
	}
	cfg := accountsConfig{tokenSigner: ring, protocolJWTIssuer: "robotelos-control"}
	issuer, err := intakegrant.NewIssuer(ring, cfg.intakeGrantOptions()...)
	if err != nil {
		t.Fatal(err)
	}
	fleetID := uuid.NewString()
	tok, err := issuer.Sign(intakegrant.Grant{Fleet: fleetID, Account: uuid.NewString(), Environment: "dev", SecretRef: "secret://models/" + uuid.NewString(), VersionID: uuid.NewString(), Actor: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	keys := intakegrant.KeySource(func(context.Context) ([]byte, error) { return ring.JWKS(), nil })
	verify := func(iss string) (intakegrant.Claims, error) {
		v, err := intakegrant.NewVerifier(keys, fleetID, intakegrant.WithIssuer(iss))
		if err != nil {
			t.Fatal(err)
		}
		return v.Verify(context.Background(), tok.Value)
	}
	claims, err := verify("robotelos-control")
	if err != nil {
		t.Fatalf("a verifier of the configured issuer refuses the grant: %v", err)
	}
	if claims.Issuer != "robotelos-control" {
		t.Errorf("iss = %q, want robotelos-control", claims.Issuer)
	}
	if _, err := verify(intakegrant.DefaultIssuer); !errors.Is(err, intakegrant.ErrInvalid) {
		t.Errorf("a verifier of another issuer: %v, want ErrInvalid", err)
	}
	// Without a configured issuer the default applies, as for the API token.
	if opts := (accountsConfig{}).intakeGrantOptions(); len(opts) != 0 {
		t.Errorf("no configured issuer gives %d options, want 0", len(opts))
	}
}
