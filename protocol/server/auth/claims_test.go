// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package auth_test

import (
	"context"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol/server/auth"
)

func claimsAuth(t *testing.T, claims ...string) auth.Authenticator {
	t.Helper()
	a, err := auth.JWT(auth.JWTConfig{Secret: secret, Issuer: "https://idp", Audience: "robotelos", LabelClaims: claims})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestOnlyTheConfiguredClaimsOfAVerifiedTokenBecomeTheirClaims(t *testing.T) {
	a := claimsAuth(t, "tier", "region")
	p, err := a.Authenticate(context.Background(), hs256(with(good(), "tier", "beta", "region", "eu", "email", "u@example.com")))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Claims) != 2 || p.Claims["tier"] != "beta" || p.Claims["region"] != "eu" {
		t.Fatalf("claims = %v; want only tier and region", p.Claims)
	}
}

func TestAClaimThatIsNotAStringOrIsAbsentIsLeftOut(t *testing.T) {
	a := claimsAuth(t, "tier", "beta", "groups")
	p, err := a.Authenticate(context.Background(), hs256(with(good(), "tier", 7, "beta", true, "groups", []string{"a"})))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Claims) != 0 {
		t.Fatalf("claims = %v; want none", p.Claims)
	}
}

func TestATokenWithoutConfiguredClaimsCarriesNone(t *testing.T) {
	p, err := claimsAuth(t).Authenticate(context.Background(), hs256(with(good(), "tier", "beta")))
	if err != nil || p.Claims != nil {
		t.Fatalf("claims = %v, err = %v", p.Claims, err)
	}
}

func TestAForgedTokenYieldsNoClaims(t *testing.T) {
	a := claimsAuth(t, "tier")
	tok := hs256(with(good(), "tier", "stable"))
	// Swap the payload for one that claims the beta tier, keeping the old signature.
	parts := strings.Split(tok, ".")
	forgedTok := parts[0] + "." + enc(with(good(), "tier", "beta")) + "." + parts[2]
	p, err := a.Authenticate(context.Background(), forgedTok)
	if err == nil || p.Claims != nil {
		t.Fatalf("forged token = %v, %v; want refused with no claims", p.Claims, err)
	}
}
