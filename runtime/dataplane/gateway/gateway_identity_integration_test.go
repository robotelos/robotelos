//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	ws "github.com/coder/websocket"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

var identitySecret = []byte("0123456789abcdef0123456789abcdef")

// endUserToken signs a token the way the identity provider would, with a test key.
func endUserToken(t *testing.T, account, tier string) string {
	t.Helper()
	enc := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return base64.RawURLEncoding.EncodeToString(b)
	}
	claims := map[string]any{
		"sub": "una", "account": account, "iss": "https://idp", "aud": "robotelos:dev:" + gatewayFleet, "tier": tier,
		"exp": float64(time.Now().Add(time.Hour).Unix()),
	}
	signed := enc(map[string]string{"alg": "HS256", "typ": "JWT"}) + "." + enc(claims)
	mac := hmac.New(sha256.New, identitySecret)
	mac.Write([]byte(signed))
	return signed + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func identityConfig(t *testing.T, sd pgtest.Schema) Config {
	t.Helper()
	cfg := config(t, sd)
	cfg.JWTSecretFile = filepath.Join(t.TempDir(), "jwt-secret")
	if err := os.WriteFile(cfg.JWTSecretFile, identitySecret, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg.JWTIssuer, cfg.JWTAudience = "https://idp", "robotelos"
	cfg.Environment, cfg.FleetID = "dev", gatewayFleet
	cfg.JWTLabelClaims = []string{"tier"}
	return cfg
}

// startConversation opens a socket with the gateway's credential and the given end-user token and creates a
// conversation on it.
func startConversation(t *testing.T, g *Gateway, identity string) error {
	t.Helper()
	cctx := ctx(t)
	h := http.Header{"Authorization": {"Bearer alice-secret-token"}}
	if identity != "" {
		h.Set("X-Auth-Identity", "Bearer "+identity)
	}
	c, _, err := ws.Dial(cctx, g.WebSocketURL, &ws.DialOptions{HTTPHeader: h})
	if err != nil {
		return err
	}
	defer func() { _ = c.CloseNow() }()
	send := func(id, op string, body any) {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req, _ := json.Marshal(protocol.Request{ID: id, Op: op, Body: b})
		if err := c.Write(cctx, ws.MessageText, req); err != nil {
			t.Fatal(err)
		}
		for {
			_, m, err := c.Read(cctx)
			if err != nil {
				t.Fatal(err)
			}
			var env protocol.Envelope
			if json.Unmarshal(m, &env) == nil && env.Kind() == "response" && env.ID == id {
				return
			}
		}
	}
	send("init", protocol.OpInitialize, protocol.InitializeRequest{ProtocolVersions: []string{"1"}})
	send("create", protocol.OpCommand, protocol.Command{
		CommandID: "c-" + identity[:min(8, len(identity))] + "-" + protocol.NewID("n"), Type: protocol.CmdCreateConversation,
		Content: json.RawMessage(`{"kind":"direct","participants":[{"agent_id":"mock"}]}`),
	})
	return nil
}

// The end user's token in X-Auth-Identity is verified, and its configured claims are written onto the
// conversation it starts, in PostgreSQL, by the server.
func TestTheEndUsersClaimsAreRecordedOnTheConversationItStarts(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	g, err := Start(ctx(t), identityConfig(t, sd), logger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.Close() })
	admin := pgtest.OpenDB(t, sd.Admin, 2)
	count := func(like string) int {
		var n int
		if err := admin.QueryRowContext(t.Context(),
			`SELECT count(*) FROM robotelos_conversation_events WHERE event_type = 'robotelos.conversation' AND event::text LIKE $1`, like).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	if err := startConversation(t, g, endUserToken(t, "acct_1", "beta")); err != nil {
		t.Fatalf("a verified identity of the same account was refused: %v", err)
	}
	if n := count(`%"labels":{"tier":"beta"}%`); n != 1 {
		t.Fatalf("conversations recorded with tier=beta: %d, want 1", n)
	}
	if n := count(`%"channel":"ws"%`) + count(`%"caller_class":"gateway"%`); n != 2 {
		t.Fatalf("the conversation records the websocket channel and the gateway caller class: %d of 2", n)
	}
	if err := startConversation(t, g, endUserToken(t, "acct_2", "beta")); err == nil {
		t.Fatal("an identity of another account was accepted")
	}
	if err := startConversation(t, g, "garbage-token"); err == nil {
		t.Fatal("an identity that does not verify was accepted")
	}
	if n := count(`%"labels"%`); n != 1 {
		t.Fatalf("conversations with labels after the refusals: %d, want still 1", n)
	}
}

// A connection without an identity token is a direct caller, and its conversation carries no labels.
func TestAConnectionWithoutAnIdentityTokenIsADirectCaller(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	g, err := Start(ctx(t), identityConfig(t, sd), logger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.Close() })
	if err := startConversation(t, g, ""); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := pgtest.OpenDB(t, sd.Admin, 2).QueryRowContext(t.Context(),
		`SELECT count(*) FROM robotelos_conversation_events WHERE event_type = 'robotelos.conversation' AND event::text LIKE '%"channel":"ws"%' AND event::text LIKE '%"caller_class":"direct"%' AND event::text NOT LIKE '%"labels"%'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("direct ws conversations without labels: %d, %v; want 1", n, err)
	}
}

// Without claims configured the header is not read at all.
func TestTheIdentityHeaderIsIgnoredWhenNoClaimsAreConfigured(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	cfg := identityConfig(t, sd)
	cfg.JWTLabelClaims = nil
	g, err := Start(ctx(t), cfg, logger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.Close() })
	if err := startConversation(t, g, "garbage-token"); err != nil {
		t.Fatalf("the header should be ignored, got %v", err)
	}
	var n int
	if err := pgtest.OpenDB(t, sd.Admin, 2).QueryRowContext(t.Context(),
		`SELECT count(*) FROM robotelos_conversation_events WHERE event::text LIKE '%"labels"%'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("labels recorded without configuration: %d, %v", n, err)
	}
}
