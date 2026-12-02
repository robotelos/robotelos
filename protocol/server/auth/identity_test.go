// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package auth_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/auth"
)

func identityRequest(t *testing.T, authorization, identity string) *http.Request {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	if authorization != "" {
		r.Header.Set("Authorization", "Bearer "+authorization)
	}
	if identity != "" {
		r.Header.Set(auth.IdentityHeader, "Bearer "+identity)
	}
	return r
}

func gatewayAuth() auth.Authenticator {
	return auth.Static(map[string]server.Principal{"gateway-token": {ID: "par_gw", Account: "acct_1"}})
}

func TestTheEndUsersTokenInTheIdentityHeaderAddsItsClaimsToTheGatewaysPrincipal(t *testing.T) {
	f := auth.HTTPWithIdentity(gatewayAuth(), claimsAuth(t, "tier"))
	p, ok := f(identityRequest(t, "gateway-token", hs256(with(good(), "tier", "beta"))))
	if !ok || p.ID != "par_gw" || p.Claims["tier"] != "beta" {
		t.Fatalf("principal = %+v, ok = %v; want the gateway's principal with tier=beta", p, ok)
	}
	if p.CallerClass != "gateway" {
		t.Fatalf("caller class = %q, want gateway", p.CallerClass)
	}
}

func TestWithoutTheIdentityHeaderThePrincipalCarriesNoClaims(t *testing.T) {
	f := auth.HTTPWithIdentity(gatewayAuth(), claimsAuth(t, "tier"))
	p, ok := f(identityRequest(t, "gateway-token", ""))
	if !ok || p.Claims != nil {
		t.Fatalf("principal = %+v, ok = %v", p, ok)
	}
}

func TestAnIdentityTokenThatDoesNotVerifyRefusesTheRequest(t *testing.T) {
	f := auth.HTTPWithIdentity(gatewayAuth(), claimsAuth(t, "tier"))
	if _, ok := f(identityRequest(t, "gateway-token", "not-a-token")); ok {
		t.Fatal("a request with an unverifiable identity token was accepted")
	}
}

func TestAnIdentityTokenForAnotherAccountRefusesTheRequest(t *testing.T) {
	f := auth.HTTPWithIdentity(gatewayAuth(), claimsAuth(t, "tier"))
	if _, ok := f(identityRequest(t, "gateway-token", hs256(with(good(), "account", "acct_2", "tier", "beta")))); ok {
		t.Fatal("a user of another account lent claims to this account's principal")
	}
}

func TestTheIdentityHeaderAloneDoesNotAuthenticate(t *testing.T) {
	f := auth.HTTPWithIdentity(gatewayAuth(), claimsAuth(t, "tier"))
	if _, ok := f(identityRequest(t, "", hs256(with(good(), "tier", "beta")))); ok {
		t.Fatal("a request without the gateway credential was accepted")
	}
}
