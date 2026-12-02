// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiidentity"
)

// An extension may add plain HTTP routes next to the Control API, behind the same sign-in: the browser session, or a
// bearer token where the deployment verifies one. The credential intake is the first. These routes are not under the
// Control API's cross-origin check, so the authentication they are given enforces it for a session.

func newBrowserWithRoutes(t *testing.T, bearer func(context.Context, string) (apiidentity.Principal, error)) *browser {
	t.Helper()
	return newBrowser(t, func(cfg *Config) {
		cfg.Bearer = bearer
		cfg.Extensions = []Extension{{RegisterRoutes: func(mux *http.ServeMux, authenticate func(*http.Request) (apiidentity.Principal, error)) {
			mux.HandleFunc("PUT /api/v1/accounts/{account_id}/credentials/{ref...}", func(w http.ResponseWriter, r *http.Request) {
				p, err := authenticate(r)
				if err != nil {
					http.Error(w, "unauthenticated", http.StatusUnauthorized)
					return
				}
				_, _ = w.Write([]byte("user=" + p.UserID))
			})
			mux.HandleFunc("GET /plain", func(w http.ResponseWriter, r *http.Request) {
				if _, err := authenticate(r); err != nil {
					http.Error(w, "unauthenticated", http.StatusUnauthorized)
					return
				}
				_, _ = w.Write([]byte("read"))
			})
		}}}
	})
}

func (b *browser) signIn() []*http.Cookie {
	b.t.Helper()
	cookies, query := b.startLogin("/")
	b.op.idToken = b.op.signIDToken(query.Get("nonce"), nil)
	response := b.finishLogin(cookies, query.Get("state"), "code")
	session := cookieNamed(response.Result().Cookies(), "robotelos_session")
	if session == nil {
		b.t.Fatalf("no session after sign-in: %d", response.Code)
	}
	return []*http.Cookie{session}
}

func (b *browser) put(cookies []*http.Cookie, origin, authorization string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPut, "/api/v1/accounts/a/credentials/models/m", strings.NewReader("v"))
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	return b.do(req, cookies)
}

func TestARouteOfAnExtensionIsReachedWithTheSessionOfTheSameOrigin(t *testing.T) {
	b := newBrowserWithRoutes(t, nil)
	cookies := b.signIn()
	if r := b.put(cookies, testOrigin, ""); r.Code != http.StatusOK || r.Body.String() != "user=user-1" {
		t.Fatalf("PUT with the session = %d %q", r.Code, r.Body.String())
	}
	if r := b.get("/plain", cookies); r.Code != http.StatusOK {
		t.Fatalf("GET with the session and no Origin = %d, want 200: a read needs no origin", r.Code)
	}
}

func TestARouteOfAnExtensionRefusesWhatAnOriginOrASessionDoesNotAllow(t *testing.T) {
	b := newBrowserWithRoutes(t, nil)
	cookies := b.signIn()
	for name, r := range map[string]*httptest.ResponseRecorder{
		"a session on a cross-origin write":      b.put(cookies, "https://evil.example", ""),
		"a session on a write without an Origin": b.put(cookies, "", ""),
		"no session":                             b.put(nil, testOrigin, ""),
		"a bearer token no one verifies":         b.put(nil, "", "Bearer abc"),
		"a bearer token over a session":          b.put(cookies, testOrigin, "Bearer abc"),
	} {
		if r.Code != http.StatusUnauthorized {
			t.Errorf("%s: %d, want 401", name, r.Code)
		}
	}
}

func TestARouteOfAnExtensionAcceptsAVerifiedBearerTokenWithoutAnOrigin(t *testing.T) {
	b := newBrowserWithRoutes(t, func(_ context.Context, raw string) (apiidentity.Principal, error) {
		if raw != "good-token" {
			return apiidentity.Principal{}, errors.New("invalid token")
		}
		return apiidentity.Principal{UserID: "cli-user"}, nil
	})
	if r := b.put(nil, "", "Bearer good-token"); r.Code != http.StatusOK || r.Body.String() != "user=cli-user" {
		t.Fatalf("PUT with a verified token = %d %q", r.Code, r.Body.String())
	}
	if r := b.put(nil, "", "Bearer wrong"); r.Code != http.StatusUnauthorized {
		t.Fatalf("PUT with a wrong token = %d, want 401", r.Code)
	}
	// A cookie does not rescue a bad token: the header that was sent is the one that counts.
	if r := b.put(b.signIn(), testOrigin, "Bearer wrong"); r.Code != http.StatusUnauthorized {
		t.Fatalf("PUT with a session and a wrong token = %d, want 401", r.Code)
	}
}
