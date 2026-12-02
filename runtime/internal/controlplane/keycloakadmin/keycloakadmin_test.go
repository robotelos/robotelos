// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package keycloakadmin_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/keycloakadmin"
)

// fakeKeycloak answers the few admin endpoints the adapter uses, from a table of clients.
type fakeKeycloak struct {
	mu      sync.Mutex
	clients map[string]map[string]any
	scopes  map[string]string // name -> id
	tokens  int
	deleted []string
}

func newFake() *fakeKeycloak {
	f := &fakeKeycloak{scopes: map[string]string{"mcp:read": "s-read", "mcp:write": "s-write"}, clients: map[string]map[string]any{}}
	f.clients["u-cli"] = map[string]any{"id": "u-cli", "clientId": "robotelos-cli", "enabled": true, "publicClient": true, "consentRequired": false, "defaultClientScopes": []string{"mcp:read", "mcp:write"}}
	f.clients["u-dcr"] = map[string]any{"id": "u-dcr", "clientId": "dea930da", "name": "Codex", "enabled": true, "publicClient": true, "consentRequired": true, "redirectUris": []string{"http://127.0.0.1:33333/callback"}, "defaultClientScopes": []string{"profile", "mcp:read"}}
	f.clients["u-trusted"] = map[string]any{"id": "u-trusted", "clientId": "aaaa", "name": "Claude", "enabled": true, "publicClient": true, "consentRequired": true, "defaultClientScopes": []string{"mcp:read", "mcp:write"}}
	f.clients["u-blocked"] = map[string]any{"id": "u-blocked", "clientId": "bbbb", "name": "Gone", "enabled": false, "publicClient": true, "consentRequired": true, "defaultClientScopes": []string{"mcp:read"}}
	f.clients["u-svc"] = map[string]any{"id": "u-svc", "clientId": "robotelos-platform-admin", "enabled": true, "publicClient": false, "consentRequired": false, "serviceAccountsEnabled": true}
	return f
}

func (f *fakeKeycloak) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path == "/realms/robotelos/protocol/openid-connect/token" {
		_ = r.ParseForm()
		if r.Form.Get("grant_type") != "client_credentials" || r.Form.Get("client_id") != "admin" || r.Form.Get("client_secret") != "s3cret" {
			http.Error(w, `{"error":"unauthorized_client"}`, http.StatusUnauthorized)
			return
		}
		f.tokens++
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "expires_in": 300})
		return
	}
	if r.Header.Get("Authorization") != "Bearer tok" {
		http.Error(w, "no", http.StatusUnauthorized)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/admin/realms/robotelos")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	switch {
	case r.Method == http.MethodGet && path == "/clients":
		out := []map[string]any{}
		for _, c := range f.clients {
			out = append(out, c)
		}
		_ = json.NewEncoder(w).Encode(out)
	case r.Method == http.MethodGet && path == "/client-scopes":
		out := []map[string]any{}
		for name, id := range f.scopes {
			out = append(out, map[string]any{"id": id, "name": name})
		}
		_ = json.NewEncoder(w).Encode(out)
	case r.Method == http.MethodGet && len(parts) == 3 && parts[2] == "session-count":
		_ = json.NewEncoder(w).Encode(map[string]int{"count": 2})
	case r.Method == http.MethodDelete && len(parts) == 2 && parts[0] == "users":
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodGet && len(parts) == 2 && parts[0] == "clients":
		c, ok := f.clients[parts[1]]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(c)
	case r.Method == http.MethodPut && len(parts) == 4 && parts[2] == "default-client-scopes":
		c := f.clients[parts[1]]
		c["defaultClientScopes"] = append(c["defaultClientScopes"].([]string), map[string]string{"s-write": "mcp:write"}[parts[3]])
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodDelete && len(parts) == 4 && parts[2] == "default-client-scopes":
		c := f.clients[parts[1]]
		var kept []string
		for _, s := range c["defaultClientScopes"].([]string) {
			if s != "mcp:write" {
				kept = append(kept, s)
			}
		}
		c["defaultClientScopes"] = kept
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodPut && len(parts) == 2 && parts[0] == "clients":
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.clients[parts[1]]["enabled"] = body["enabled"]
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodDelete && len(parts) == 2 && parts[0] == "clients":
		f.deleted = append(f.deleted, parts[1])
		delete(f.clients, parts[1])
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}

func newAdmin(t *testing.T, f *fakeKeycloak) *keycloakadmin.Client {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	c, err := keycloakadmin.New(keycloakadmin.Config{Issuer: srv.URL + "/realms/robotelos", ClientID: "admin", ClientSecret: "s3cret"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

func TestListShowsOnlyRegisteredClientsWithTheirStatus(t *testing.T) {
	got, err := newAdmin(t, newFake()).ListMCPClients(context.Background())
	if err != nil {
		t.Fatalf("ListMCPClients: %v", err)
	}
	byID := map[string]keycloakadmin.MCPClient{}
	for _, c := range got {
		byID[c.ID] = c
	}
	if len(byID) != 3 || byID["u-cli"].ID != "" || byID["u-svc"].ID != "" {
		t.Fatalf("only self-registered clients are listed, got %v", got)
	}
	for id, want := range map[string]string{"u-dcr": "pending", "u-trusted": "trusted", "u-blocked": "blocked"} {
		if byID[id].Status != want {
			t.Errorf("%s status = %q, want %q", id, byID[id].Status, want)
		}
	}
	if d := byID["u-dcr"]; d.Name != "Codex" || d.RedirectURIs[0] != "http://127.0.0.1:33333/callback" || d.Sessions != 2 {
		t.Errorf("client details lost: %+v", d)
	}
}

func TestStatusChangesAreWrittenToKeycloak(t *testing.T) {
	a := newAdmin(t, newFake())
	ctx := context.Background()
	steps := []struct{ id, status string }{{"u-dcr", "trusted"}, {"u-dcr", "pending"}, {"u-dcr", "blocked"}, {"u-blocked", "pending"}}
	for _, s := range steps {
		if err := a.SetMCPClientStatus(ctx, s.id, s.status); err != nil {
			t.Fatalf("set %s %s: %v", s.id, s.status, err)
		}
		got, _ := a.ListMCPClients(ctx)
		for _, c := range got {
			if c.ID == s.id && c.Status != s.status {
				t.Fatalf("after setting %s the client is %q", s.status, c.Status)
			}
		}
	}
}

func TestBlockingAClientDoesNotKeepItsWriteScope(t *testing.T) {
	f := newFake()
	if err := newAdmin(t, f).SetMCPClientStatus(context.Background(), "u-trusted", "blocked"); err != nil {
		t.Fatal(err)
	}
	if got := f.clients["u-trusted"]["defaultClientScopes"].([]string); len(got) != 1 || got[0] != "mcp:read" {
		t.Fatalf("a blocked client keeps mcp:write: %v", got)
	}
}

func TestOnlySelfRegisteredClientsCanBeChangedOrDeleted(t *testing.T) {
	f := newFake()
	a := newAdmin(t, f)
	ctx := context.Background()
	for _, id := range []string{"u-cli", "u-svc", "missing"} {
		if err := a.SetMCPClientStatus(ctx, id, "blocked"); err == nil {
			t.Errorf("status of %s was changed", id)
		}
		if err := a.DeleteMCPClient(ctx, id); err == nil {
			t.Errorf("%s was deleted", id)
		}
	}
	if len(f.deleted) != 0 || !f.clients["u-cli"]["enabled"].(bool) {
		t.Fatalf("a first-party client was touched: deleted=%v", f.deleted)
	}
	if err := a.SetMCPClientStatus(ctx, "u-dcr", "weird"); err == nil {
		t.Error("an unknown status was accepted")
	}
	if err := a.DeleteMCPClient(ctx, "u-dcr"); err != nil || len(f.deleted) != 1 {
		t.Fatalf("delete of a registered client: %v %v", err, f.deleted)
	}
}

func TestTheTokenIsReusedAndWrongCredentialsFail(t *testing.T) {
	f := newFake()
	a := newAdmin(t, f)
	for range 3 {
		if _, err := a.ListMCPClients(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if f.tokens != 1 {
		t.Fatalf("asked for %d tokens, want 1", f.tokens)
	}
	srv := httptest.NewServer(f)
	defer srv.Close()
	bad, _ := keycloakadmin.New(keycloakadmin.Config{Issuer: srv.URL + "/realms/robotelos", ClientID: "admin", ClientSecret: "wrong"})
	if _, err := bad.ListMCPClients(context.Background()); err == nil {
		t.Fatal("wrong credentials were accepted")
	}
}

func TestDeleteUserCallsKeycloakAdminAPI(t *testing.T) {
	f := newFake()
	srv := httptest.NewServer(f)
	defer srv.Close()
	admin := newAdmin(t, f)
	if err := admin.DeleteUser(context.Background(), "user-1"); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}
}

func TestConfigIsValidated(t *testing.T) {
	for name, cfg := range map[string]keycloakadmin.Config{
		"no issuer": {ClientID: "a", ClientSecret: "b"},
		"no client": {Issuer: "http://x/realms/r", ClientSecret: "b"},
		"no secret": {Issuer: "http://x/realms/r", ClientID: "a"},
		"no realm":  {Issuer: "http://x", ClientID: "a", ClientSecret: "b"},
	} {
		if _, err := keycloakadmin.New(cfg); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
