// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package bearerauth

import (
	"context"
	"os"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/accounts"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiidentity"
)

// TestRealKeycloakAccessToken checks the assumption the unit tests cannot: that a
// token issued by the dev realm's robotelos-cli client has the claims this package
// requires (issuer, robotelos-api audience, sub, verified email). It is opt-in:
// run the device flow against deploy/dev/keycloak, then set
// ROBOTELOS_TEST_KEYCLOAK_ISSUER and ROBOTELOS_TEST_KEYCLOAK_TOKEN.
func TestRealKeycloakAccessToken(t *testing.T) {
	issuer, token := os.Getenv("ROBOTELOS_TEST_KEYCLOAK_ISSUER"), os.Getenv("ROBOTELOS_TEST_KEYCLOAK_TOKEN")
	if issuer == "" || token == "" {
		t.Skip("set ROBOTELOS_TEST_KEYCLOAK_ISSUER and ROBOTELOS_TEST_KEYCLOAK_TOKEN to run against a real Keycloak")
	}
	users := &fakeProvisioner{user: accounts.User{ID: "user-1", Email: "alex@example.test"}}
	auth, err := New(context.Background(), Config{Issuer: issuer, Audience: "robotelos-api"}, users)
	if err != nil {
		t.Fatal(err)
	}
	ctx, err := auth.AuthFunc()(bearerContext(token))
	if err != nil {
		t.Fatalf("real Keycloak token rejected: %v", err)
	}
	if principal, ok := apiidentity.FromContext(ctx); !ok || principal.UserID != "user-1" {
		t.Fatalf("principal = %+v", principal)
	}
	if users.issuer != issuer || users.subject == "" || users.email != "alex@example.test" {
		t.Fatalf("provisioned %q/%q/%q", users.issuer, users.subject, users.email)
	}
	// The same token must not be accepted for a different API audience.
	other, err := New(context.Background(), Config{Issuer: issuer, Audience: "some-other-api"}, users)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.AuthFunc()(bearerContext(token)); err == nil {
		t.Fatal("a token minted for robotelos-api was accepted for another audience")
	}
}
