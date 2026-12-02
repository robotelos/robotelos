// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cliauth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zalando/go-keyring"
)

// fakeProvider is a minimal OpenID provider with the RFC 8628 device endpoint.
// It is a test double: the code under test uses go-oidc and x/oauth2 against it.
type fakeProvider struct {
	mu           sync.Mutex
	server       *httptest.Server
	deviceForms  []map[string]string
	tokenForms   []map[string]string
	pendingPolls int    // device polls answered with authorization_pending before approval
	denied       bool   // the user denies the request
	refreshToken string // the refresh token the provider currently accepts
	rotate       bool   // issue a new refresh token on every refresh
	revoked      bool   // refresh fails with invalid_grant
	issued       int
}

func newFakeProvider(t *testing.T) *fakeProvider {
	t.Helper()
	p := &fakeProvider{refreshToken: "rt-1"}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		base := p.server.URL
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer": base, "authorization_endpoint": base + "/auth", "token_endpoint": base + "/token",
			"device_authorization_endpoint": base + "/device", "jwks_uri": base + "/keys",
		})
	})
	mux.HandleFunc("/device", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		p.mu.Lock()
		p.deviceForms = append(p.deviceForms, flatten(r))
		p.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"device_code": "device-code", "user_code": "ABCD-EFGH", "verification_uri": p.server.URL + "/activate",
			"verification_uri_complete": p.server.URL + "/activate?user_code=ABCD-EFGH", "expires_in": 60, "interval": 1,
		})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		p.mu.Lock()
		defer p.mu.Unlock()
		p.tokenForms = append(p.tokenForms, flatten(r))
		w.Header().Set("Content-Type", "application/json")
		fail := func(code string) {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
		}
		switch r.PostForm.Get("grant_type") {
		case "urn:ietf:params:oauth:grant-type:device_code":
			switch {
			case p.denied:
				fail("access_denied")
			case p.pendingPolls > 0:
				p.pendingPolls--
				fail("authorization_pending")
			default:
				p.issue(w)
			}
		case "refresh_token":
			if p.revoked || r.PostForm.Get("refresh_token") != p.refreshToken {
				fail("invalid_grant")
				return
			}
			p.issue(w)
		default:
			fail("unsupported_grant_type")
		}
	})
	p.server = httptest.NewServer(mux)
	t.Cleanup(p.server.Close)
	return p
}

// issue writes a token response; callers hold p.mu.
func (p *fakeProvider) issue(w http.ResponseWriter) {
	p.issued++
	refresh := p.refreshToken
	if p.rotate {
		refresh = "rt-" + string(rune('1'+p.issued))
		p.refreshToken = refresh
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"access_token": "at-" + string(rune('0'+p.issued)), "token_type": "Bearer", "expires_in": 300, "refresh_token": refresh,
	})
}

func flatten(r *http.Request) map[string]string {
	out := map[string]string{}
	for k, v := range r.PostForm {
		out[k] = strings.Join(v, " ")
	}
	return out
}

func (p *fakeProvider) config() Config {
	return Config{Issuer: p.server.URL, ClientID: "robotelos-cli"}
}

func TestLoginRunsTheDeviceFlowAndReturnsTheRefreshToken(t *testing.T) {
	p := newFakeProvider(t)
	p.pendingPolls = 1
	var out bytes.Buffer
	token, err := Login(context.Background(), p.config(), &out)
	if err != nil {
		t.Fatal(err)
	}
	if token.RefreshToken != "rt-1" || token.AccessToken == "" {
		t.Fatalf("token = %+v", token)
	}
	// The user is told where to go and what to confirm.
	if !strings.Contains(out.String(), p.server.URL+"/activate?user_code=ABCD-EFGH") || !strings.Contains(out.String(), "ABCD-EFGH") {
		t.Fatalf("instructions = %q", out.String())
	}
	if len(p.deviceForms) != 1 || p.deviceForms[0]["client_id"] != "robotelos-cli" || !strings.Contains(p.deviceForms[0]["scope"], "openid") {
		t.Fatalf("device request = %v", p.deviceForms)
	}
	if len(p.tokenForms) != 2 {
		t.Fatalf("polled %d times, want 2 (one pending, one approved)", len(p.tokenForms))
	}
}

func TestLoginReportsADeniedRequestAndStopsOnContextCancellation(t *testing.T) {
	p := newFakeProvider(t)
	p.denied = true
	if _, err := Login(context.Background(), p.config(), &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "access_denied") {
		t.Fatalf("denied login error = %v", err)
	}

	q := newFakeProvider(t)
	q.pendingPolls = 1000
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	if _, err := Login(ctx, q.config(), &bytes.Buffer{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("cancelled login error = %v, want the context error", err)
	}
}

func TestLoginRejectsIncompleteConfigurationAndProvidersWithoutDeviceFlow(t *testing.T) {
	if _, err := Login(context.Background(), Config{ClientID: "x"}, &bytes.Buffer{}); err == nil {
		t.Error("accepted a configuration without an issuer")
	}
	if _, err := Login(context.Background(), Config{Issuer: "http://127.0.0.1:1"}, &bytes.Buffer{}); err == nil {
		t.Error("accepted a configuration without a client id")
	}
	// A provider that does not advertise the device endpoint.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"issuer": "http://" + r.Host, "authorization_endpoint": "http://x/a", "token_endpoint": "http://x/t", "jwks_uri": "http://x/k"})
	}))
	defer server.Close()
	if _, err := Login(context.Background(), Config{Issuer: server.URL, ClientID: "robotelos-cli"}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "device") {
		t.Fatalf("error = %v, want a message about the missing device authorization endpoint", err)
	}
}

func TestTokenSourceRefreshesOnceAndPersistsRotatedRefreshTokens(t *testing.T) {
	p := newFakeProvider(t)
	p.rotate = true
	store := NewMemoryStore()
	if err := store.Save("prod", "rt-1"); err != nil {
		t.Fatal(err)
	}
	source, err := TokenSource(context.Background(), p.config(), store, "prod")
	if err != nil {
		t.Fatal(err)
	}
	first, err := source.Token()
	if err != nil {
		t.Fatal(err)
	}
	second, err := source.Token()
	if err != nil {
		t.Fatal(err)
	}
	if first.AccessToken != second.AccessToken || len(p.tokenForms) != 1 {
		t.Fatalf("access token was refreshed %d times for two calls, want once", len(p.tokenForms))
	}
	if p.tokenForms[0]["refresh_token"] != "rt-1" || p.tokenForms[0]["client_id"] != "robotelos-cli" {
		t.Fatalf("refresh request = %v", p.tokenForms[0])
	}
	stored, err := store.Load("prod")
	if err != nil || stored != "rt-2" {
		t.Fatalf("stored refresh token = %q, %v; want the rotated one", stored, err)
	}
	// The next process starts from the rotated token and still works.
	again, err := TokenSource(context.Background(), p.config(), store, "prod")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := again.Token(); err != nil {
		t.Fatalf("second run with the rotated token: %v", err)
	}
}

func TestTokenSourceNeedsALoginAndReportsExpiredSessions(t *testing.T) {
	p := newFakeProvider(t)
	store := NewMemoryStore()
	if _, err := TokenSource(context.Background(), p.config(), store, "prod"); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("no stored login: error = %v, want ErrNotLoggedIn", err)
	}
	if err := store.Save("prod", "rt-1"); err != nil {
		t.Fatal(err)
	}
	p.revoked = true
	source, err := TokenSource(context.Background(), p.config(), store, "prod")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := source.Token(); !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("revoked session: error = %v, want ErrSessionExpired", err)
	}
	if kept, err := store.Load("prod"); err != nil || kept != "rt-1" {
		t.Fatalf("a failed refresh must not erase the stored login: %q, %v", kept, err)
	}
}

func TestKeyringStoreSavesLoadsAndDeletesPerContext(t *testing.T) {
	keyring.MockInit()
	store := NewKeyringStore()
	if _, err := store.Load("prod"); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("empty store: error = %v, want ErrNotLoggedIn", err)
	}
	if err := store.Save("prod", "rt-prod"); err != nil {
		t.Fatal(err)
	}
	if err := store.Save("dev", "rt-dev"); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Load("prod"); err != nil || got != "rt-prod" {
		t.Fatalf("prod = %q, %v", got, err)
	}
	if err := store.Delete("prod"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load("prod"); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("after delete: error = %v", err)
	}
	if got, _ := store.Load("dev"); got != "rt-dev" {
		t.Fatal("deleting one context removed another")
	}
	if err := store.Delete("prod"); err != nil {
		t.Fatalf("deleting a missing login must not fail: %v", err)
	}
}
