//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"testing"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/intakegrants"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/signingkeys"
	"github.com/robotelos/robotelos/runtime/controlplane/models"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/domain/intakegrant"
)

// The accounts role wires the configured issuer into the intake grants it signs (buildPlatform): a grant issued through
// the services it builds carries ROBOTELOS_WEB_PROTOCOL_JWT_ISSUER as iss, which a fleet's intake configured with that
// issuer accepts. The stack of the end-to-end tests builds its services itself and cannot see this wiring.
func TestTheAccountsRoleSignsIntakeGrantsWithTheConfiguredIssuer(t *testing.T) {
	env := platformtest.New(t)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ring, err := signingkeys.New(key)
	if err != nil {
		t.Fatal(err)
	}
	const issuer = "robotelos-control"
	services, _, closeAll, err := buildPlatform(t.Context(), accountsConfig{publicURL: "https://robotelos.test", tokenSigner: ring, protocolJWTIssuer: issuer}, env.App, quiet())
	if err != nil {
		t.Fatal(err)
	}
	defer closeAll()
	if services.IntakeGrants == nil {
		t.Fatal("with a token signer the accounts role offers no intake grants")
	}
	acct := env.NewAccount()
	owner := core.Actor{UserID: acct.Owner.ID, AccountID: acct.ID}
	model, err := services.Models.Create(env.Ctx(), owner, models.Spec{Name: "gpt", Provider: "openai", ProviderModelID: "gpt-4.1", AuthStrategy: "api_key"})
	if err != nil {
		t.Fatal(err)
	}
	fl := env.NewFleet("nonprod", acct)
	tok, err := services.IntakeGrants.Issue(env.Ctx(), owner, intakegrants.Request{FleetID: fl.ID, Environment: "dev", SecretRef: model.SecretRef})
	if err != nil {
		t.Fatal(err)
	}
	keys := intakegrant.KeySource(func(context.Context) ([]byte, error) { return ring.JWKS(), nil })
	verifier, err := intakegrant.NewVerifier(keys, fl.ID, intakegrant.WithIssuer(issuer))
	if err != nil {
		t.Fatal(err)
	}
	claims, err := verifier.Verify(context.Background(), tok.Value)
	if err != nil {
		t.Fatalf("an intake configured with the issuer %s refuses the grant: %v", issuer, err)
	}
	if claims.Issuer != issuer {
		t.Errorf("iss = %q, want %q", claims.Issuer, issuer)
	}
}
