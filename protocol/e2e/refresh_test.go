// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/auth"
	"github.com/robotelos/robotelos/protocol/transport/websocket"
)

var jwtSecret = []byte("0123456789abcdef0123456789abcdef")

func signedToken(t *testing.T, exp time.Time) string {
	t.Helper()
	enc := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return base64.RawURLEncoding.EncodeToString(b)
	}
	signed := enc(map[string]string{"alg": "HS256", "typ": "JWT"}) + "." +
		enc(map[string]any{"sub": "u1", "account": "acct_1", "name": "Una", "exp": exp.Unix()})
	mac := hmac.New(sha256.New, jwtSecret)
	mac.Write([]byte(signed))
	return signed + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// A client that refreshes its token keeps its WebSocket past the first token's expiry; one that
// does not is cut off at it. The whole path is real: JWT verification, the handler, the client.
func TestRefreshKeepsAWebSocketPastTheFirstTokensExpiry(t *testing.T) {
	jwt, err := auth.JWT(auth.JWTConfig{Secret: jwtSecret, Leeway: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	srv, err := server.New(server.Config{
		Reauthenticate: auth.Reauthenticate(jwt), AuthGrace: -1,
		Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	ts := httptest.NewServer(websocket.Handler(srv, auth.HTTP(jwt)))
	t.Cleanup(ts.Close)

	open := func(token string) (*client.Client, protocol.InitializeResult) {
		conn, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(ts.URL, "http"), token)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		c := client.New(conn)
		t.Cleanup(func() { _ = c.Close() })
		res, err := c.Initialize(t.Context(), protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "t"}})
		if err != nil {
			t.Fatal(err)
		}
		return c, res
	}
	short := time.Now().Add(2 * time.Second)
	refreshed, res := open(signedToken(t, short))
	if res.SessionExpiresAt == "" {
		t.Fatal("a token with exp must give the connection an end")
	}
	plain, _ := open(signedToken(t, short))

	long := signedToken(t, time.Now().Add(time.Hour))
	if _, err := refreshed.RefreshAuth(t.Context(), long); err != nil {
		t.Fatalf("refresh: %v", err)
	}

	time.Sleep(time.Until(short) + 700*time.Millisecond)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := refreshed.CreateConversation(ctx, "after-refresh", "mock", "t"); err != nil {
		t.Fatalf("the refreshed connection must still work: %v", err)
	}
	if _, err := plain.CreateConversation(ctx, "after-expiry", "mock", "t"); err == nil {
		t.Fatal("the connection that was not refreshed must have ended at its token's expiry")
	}
}
