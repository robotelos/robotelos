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

// endUsers verifies the identity tokens of a test: a token is a key of the map.
type endUsers map[string]auth.EndUser

func (e endUsers) VerifyEndUser(_ context.Context, token string) (auth.EndUser, error) {
	if u, ok := e[token]; ok {
		return u, nil
	}
	return auth.EndUser{}, auth.ErrUnauthenticated
}

// With an Admission, every HTTP route of the protocol refuses a gateway without a verified identity token, and an
// identity token beside any other credential.
func TestEveryRouteAppliesTheAdmission(t *testing.T) {
	srv, err := server.New(server.Config{Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}}})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	admission, err := auth.NewAdmission(auth.AdmissionConfig{
		Credentials: auth.Static(map[string]server.Principal{"gw-token": {ID: "par_gw", Account: "acct_1"}, "direct-token": {ID: "par_una", Account: "acct_1"}}),
		Gateways:    []auth.CredentialID{{Account: "acct_1", ID: "par_gw"}},
		EndUsers: endUsers{
			"una":     {Principal: server.Principal{ID: "par_xuna", Account: "acct_1"}, Gateway: "par_gw"},
			"foreign": {Principal: server.Principal{ID: "par_xuna", Account: "acct_2"}, Gateway: "par_gw"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	h := serve.Handler(srv, serve.Config{Admission: admission})
	refused := func(method, path, credential, identity string) bool {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond) // an accepted stream stays open
		defer cancel()
		r := httptest.NewRequestWithContext(ctx, method, path, http.NoBody)
		r.Header.Set("Authorization", "Bearer "+credential)
		if identity != "" {
			r.Header.Set(auth.IdentityHeader, "Bearer "+identity)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code == http.StatusUnauthorized
	}
	for path, method := range map[string]string{"/v1/ws": http.MethodGet, "/v1/stream": http.MethodGet, "/v1/rpc": http.MethodPost} {
		for _, c := range []struct {
			credential, identity string
			refused              bool
		}{
			{"gw-token", "una", false},
			{"direct-token", "", false},
			{"gw-token", "", true},
			{"gw-token", "garbage", true},
			{"gw-token", "foreign", true},
			{"direct-token", "una", true},
			{"una", "", true},
		} {
			if got := refused(method, path, c.credential, c.identity); got != c.refused {
				t.Errorf("%s with credential %q and identity %q: refused = %v, want %v", path, c.credential, c.identity, got, c.refused)
			}
		}
	}
}
