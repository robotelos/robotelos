// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package accounts

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/keycloakadmin"
)

func TestKeycloakIdentityDeleterRemovesUserForMatchingIssuer(t *testing.T) {
	var deleted string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/token") {
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "expires_in": 300})
			return
		}
		if r.Method == http.MethodDelete && strings.Contains(r.URL.Path, "/users/") {
			deleted = strings.TrimPrefix(r.URL.Path, "/admin/realms/robotelos/users/")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)

	client, err := keycloakadmin.New(keycloakadmin.Config{
		Issuer:       srv.URL + "/realms/robotelos",
		ClientID:     "admin",
		ClientSecret: "s3cret",
	})
	if err != nil {
		t.Fatal(err)
	}
	deleter := NewKeycloakIdentityDeleter(client, srv.URL+"/realms/robotelos")
	if err := deleter.DeleteIdentityUser(context.Background(), srv.URL+"/realms/robotelos", "kc-user-1"); err != nil {
		t.Fatalf("DeleteIdentityUser: %v", err)
	}
	if deleted != "kc-user-1" {
		t.Fatalf("deleted id = %q, want kc-user-1", deleted)
	}
}

func TestKeycloakIdentityDeleterRejectsMismatchedIssuer(t *testing.T) {
	client, err := keycloakadmin.New(keycloakadmin.Config{
		Issuer:       "http://example.test/realms/robotelos",
		ClientID:     "admin",
		ClientSecret: "s3cret",
	})
	if err != nil {
		t.Fatal(err)
	}
	deleter := NewKeycloakIdentityDeleter(client, "http://example.test/realms/robotelos")
	err = deleter.DeleteIdentityUser(context.Background(), "http://other.test/realms/robotelos", "kc-user-1")
	if err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("issuer mismatch error = %v", err)
	}
}
