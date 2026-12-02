// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package serve_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/auth"
	"github.com/robotelos/robotelos/protocol/server/serve"
)

var jwtSecret = []byte("0123456789abcdef0123456789abcdef")

func token(t *testing.T, claims map[string]any) string {
	t.Helper()
	enc := func(v any) string { b, _ := json.Marshal(v); return base64.RawURLEncoding.EncodeToString(b) }
	signed := enc(map[string]string{"alg": "HS256"}) + "." + enc(claims)
	mac := hmac.New(sha256.New, jwtSecret)
	mac.Write([]byte(signed))
	return signed + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// One Authenticator guards all three transports: a JWT from the identity
// provider is accepted, a development token still works through the chain, and
// anything else is refused on every transport.
func TestOneAuthenticatorGuardsEveryTransport(t *testing.T) {
	srv, err := server.New(server.Config{Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}}})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	jwt, err := auth.JWT(auth.JWTConfig{Secret: jwtSecret, Issuer: "https://idp", Audience: "robotelos"})
	if err != nil {
		t.Fatal(err)
	}
	l, err := serve.Start(srv, serve.Config{
		HTTPAddr: "127.0.0.1:0", GRPCAddr: "127.0.0.1:0",
		Auth: auth.Chain(jwt, auth.Static(map[string]server.Principal{"dev": {ID: "par_dev", Account: "acct_dev"}})),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()

	good := token(t, map[string]any{
		"sub": "una", "account": "acct_1", "iss": "https://idp", "aud": "robotelos",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
	})
	wrongAudience := token(t, map[string]any{
		"sub": "una", "account": "acct_1", "iss": "https://idp", "aud": "other",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
	})

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for _, tr := range []struct{ name, url string }{
		{dial.WebSocket, l.WebSocketURL}, {dial.GRPC, l.GRPCAddr}, {dial.SSE, l.SSEURL},
	} {
		connect := func(tok string) (*robotelos.Client, error) {
			return robotelos.Connect(ctx, robotelos.Options{
				Transport: tr.name, URL: tr.url, Token: tok,
				Reconnect: robotelos.Reconnect{Disabled: true},
			})
		}
		c, err := connect(good)
		if err != nil {
			t.Fatalf("%s: a valid JWT must be accepted: %v", tr.name, err)
		}
		if c.Principal() != "par_una" {
			t.Errorf("%s: principal %q", tr.name, c.Principal())
		}
		_ = c.Close()
		if c, err := connect("dev"); err != nil {
			t.Errorf("%s: the development token must work through the chain: %v", tr.name, err)
		} else {
			_ = c.Close()
		}
		for name, bad := range map[string]string{"wrong audience": wrongAudience, "garbage": "garbage", "empty": ""} {
			if c, err := connect(bad); err == nil {
				_ = c.Close()
				t.Errorf("%s: %s must be refused", tr.name, name)
			}
		}
	}
}

// The end user's token in X-Auth-Identity is honoured on the HTTP routes only when an Identity
// authenticator is configured, and a token that does not verify refuses the request.
func TestTheIdentityHeaderIsHonouredOnlyWhenConfigured(t *testing.T) {
	srv, err := server.New(server.Config{Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}}})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	gateway := auth.Static(map[string]server.Principal{"gw-token": {ID: "par_gw", Account: "acct_1"}})
	jwt, err := auth.JWT(auth.JWTConfig{Secret: jwtSecret, Issuer: "https://idp", Audience: "robotelos", LabelClaims: []string{"tier"}})
	if err != nil {
		t.Fatal(err)
	}
	user := func(account string) string {
		return token(t, map[string]any{
			"sub": "una", "account": account, "iss": "https://idp", "aud": "robotelos", "tier": "beta",
			"exp": float64(time.Now().Add(time.Hour).Unix()),
		})
	}
	status := func(cfg serve.Config, identity string) int {
		t.Helper()
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/ws", http.NoBody)
		r.Header.Set("Authorization", "Bearer gw-token")
		if identity != "" {
			r.Header.Set(auth.IdentityHeader, "Bearer "+identity)
		}
		w := httptest.NewRecorder()
		serve.Handler(srv, cfg).ServeHTTP(w, r)
		return w.Code
	}
	with := serve.Config{Auth: gateway, Identity: jwt}
	without := serve.Config{Auth: gateway}
	if got := status(with, user("acct_1")); got == http.StatusUnauthorized {
		t.Errorf("a verified identity of the same account was refused (%d)", got)
	}
	for name, id := range map[string]string{"garbage": "garbage", "another account": user("acct_2")} {
		if got := status(with, id); got != http.StatusUnauthorized {
			t.Errorf("%s: status %d, want 401", name, got)
		}
	}
	// Not configured: the header is not read, so even garbage in it changes nothing.
	if got := status(without, "garbage"); got == http.StatusUnauthorized {
		t.Errorf("an unconfigured server refused the request over a header it ignores (%d)", got)
	}
}
