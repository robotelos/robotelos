//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/faultkit/proxy"
	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/conformance"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/runtime/internal/pgtest"
)

const migrationsDir = "../../../db/migrations" // the gateway package is three levels below the root

func config(t *testing.T, sd pgtest.Schema) Config {
	t.Helper()
	type entry struct{ ID, Account, Display string }
	all := map[string]entry{
		"alice-secret-token": {"par_alice", "acct_1", "Alice"},
		"bob-secret-token":   {"par_bob", "acct_2", "Bob"},
	}
	for _, p := range conformance.Principals {
		all["tok-"+p.ID+"-secret"] = entry{p.ID, p.Account, p.Display}
	}
	doc := map[string]map[string]map[string]string{"tokens": {}}
	for tok, e := range all {
		doc["tokens"][tok] = map[string]string{"id": e.ID, "account": e.Account, "display": e.Display}
	}
	body, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	tokens := filepath.Join(t.TempDir(), "tokens.json")
	if err := os.WriteFile(tokens, body, 0o600); err != nil {
		t.Fatal(err)
	}
	return Config{
		DatabaseURL: sd.App, WorkerDatabaseURL: sd.Worker, TokensFile: tokens,
		HTTPAddr: "127.0.0.1:0", GRPCAddr: "127.0.0.1:0",
		Workers: 4, TurnLease: 5 * time.Second, MaxTurnAttempts: 3, MaxConns: 10,
		// The conformance suite bursts commands and holds many connections as one principal.
		MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1,
	}
}

// wireFaults breaks the gateway's connection to PostgreSQL (conformance.Faults):
// a lost acknowledgement is a connection cut right after a client's COMMIT has
// been forwarded, a refusal is a short cut of every connection.
type wireFaults struct {
	px      *proxy.Proxy
	refused atomic.Int32
}

func newWireFaults(t *testing.T, base string) *wireFaults {
	t.Helper()
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	return &wireFaults{px: proxy.New(t, u.Host)}
}

// through returns raw with the proxy's address in place of the database's.
func (w *wireFaults) through(t *testing.T, raw string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	u.Host = w.px.Addr()
	return u.String()
}

func (w *wireFaults) LoseNextCommitAck() { w.px.CutAfterClientBytes("commit", 100*time.Millisecond) }

func (w *wireFaults) RefuseNextCommands(int) {
	w.refused.Add(1)
	w.px.Cut(300 * time.Millisecond)
}

func (w *wireFaults) Fired() int { return w.px.Triggered() + int(w.refused.Load()) }

func logger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func ctx(t *testing.T) context.Context {
	c, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	return c
}

// The gateway chats with a real PostgreSQL over all three transports, as the
// role that row level security binds, and refuses to run on an unsafe database.
func TestGatewayServesChatOnPostgres(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), migrationsDir)
	g, err := Start(ctx(t), config(t, sd), logger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.Close() })

	// Liveness and readiness.
	for path, want := range map[string]int{"/healthz": 200, "/readyz": 200} {
		resp, err := http.Get(g.SSEURL + path)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("GET %s: %d, want %d", path, resp.StatusCode, want)
		}
	}

	// One person chats over each transport.
	for name, o := range map[string]dial.Options{
		"websocket": {Transport: dial.WebSocket, URL: g.WebSocketURL, Token: "alice-secret-token"},
		"grpc":      {Transport: dial.GRPC, URL: g.GRPCAddr, Token: "alice-secret-token"},
		"sse":       {Transport: dial.SSE, URL: g.SSEURL, Token: "alice-secret-token"},
	} {
		t.Run(name, func(t *testing.T) {
			c, err := dial.Client(ctx(t), o)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = c.Close() })
			if _, err := c.Initialize(ctx(t), protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "gateway-test"}}); err != nil {
				t.Fatal(err)
			}
			created, err := c.CreateConversation(ctx(t), protocol.NewID("cmd"), "mock", name)
			if err != nil || created.Disposition != protocol.Accepted {
				t.Fatalf("create: %+v %v", created, err)
			}
			sub, err := c.Subscribe(ctx(t), created.ConversationID, nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := c.SendText(ctx(t), created.ConversationID, protocol.NewID("cmd"), "hello over "+name); err != nil {
				t.Fatal(err)
			}
			for {
				f, err := sub.Next(ctx(t))
				if err != nil {
					t.Fatal(err)
				}
				if f.Event.Type == protocol.TypeMessage && f.Event.Sender != "par_alice" {
					return
				}
			}
		})
	}

	// Another account cannot open Alice's conversation.
	alice := connect(t, g, "alice-secret-token")
	created, err := alice.CreateConversation(ctx(t), protocol.NewID("cmd"), "mock", "private")
	if err != nil {
		t.Fatal(err)
	}
	bob := connect(t, g, "bob-secret-token")
	if _, err := bob.Subscribe(ctx(t), created.ConversationID, nil); err == nil || !strings.Contains(err.Error(), "unknown_conversation") {
		t.Fatalf("bob must not see alice's conversation: %v", err)
	}

	// An unknown token is refused.
	if _, err := dial.Client(ctx(t), dial.Options{Transport: dial.WebSocket, URL: g.WebSocketURL, Token: "not-a-token"}); err == nil {
		t.Fatal("a connection with an unknown token must be refused")
	}
}

func connect(t *testing.T, g *Gateway, token string) *client.Client {
	t.Helper()
	c, err := dial.Client(ctx(t), dial.Options{Transport: dial.WebSocket, URL: g.WebSocketURL, Token: token})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if _, err := c.Initialize(ctx(t), protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "gateway-test"}}); err != nil {
		t.Fatal(err)
	}
	return c
}

// A database role that can bypass row level security would void the tenant
// separation, so the gateway will not start on it.
func TestGatewayRefusesAnUnsafeDatabaseRole(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), migrationsDir)
	cfg := config(t, sd)
	cfg.DatabaseURL = sd.Admin // the superuser
	_, err := Start(ctx(t), cfg, logger())
	if err == nil || !strings.Contains(err.Error(), "bypasses row level security") {
		t.Fatalf("the gateway must refuse a superuser: %v", err)
	}
	cfg.AllowUnsafeDatabaseRole = true
	g, err := Start(ctx(t), cfg, logger())
	if err != nil {
		t.Fatalf("the explicit override must work: %v", err)
	}
	_ = g.Close()
}

// An old schema is refused with an instruction, not a crash later.
func TestGatewayRefusesAnOldSchema(t *testing.T) {
	base := pgtest.BaseURL(t)
	empty := pgtest.EmptySchema(t, base) // no migrations at all
	cfg := config(t, pgtest.NewSchema(t, base, migrationsDir))
	cfg.DatabaseURL, cfg.WorkerDatabaseURL = empty, empty
	cfg.AllowUnsafeDatabaseRole = true
	_, err := Start(ctx(t), cfg, logger())
	if err == nil || !strings.Contains(err.Error(), "migration") {
		t.Fatalf("an unmigrated database must be refused with a pointer to the migration command: %v", err)
	}
}

// The gateway on PostgreSQL, as the role row level security binds, passes the
// same conformance suite as the in-memory server, over WebSocket and gRPC.
func TestGatewayConformsOnPostgres(t *testing.T) {
	base := pgtest.BaseURL(t)
	for _, tr := range []string{dial.WebSocket, dial.GRPC} {
		t.Run(tr, func(t *testing.T) {
			conformance.Run(t, func(t *testing.T) conformance.Target {
				sd := pgtest.NewSchema(t, base, migrationsDir)
				// The gateway reaches PostgreSQL through a proxy that the fault scenarios
				// break: no fault code in the gateway.
				faults := newWireFaults(t, base)
				cfg := config(t, sd)
				cfg.DatabaseURL, cfg.WorkerDatabaseURL = faults.through(t, sd.App), faults.through(t, sd.Worker)
				g, err := Start(ctx(t), cfg, logger())
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = g.Close() })
				addr := map[string]string{dial.WebSocket: g.WebSocketURL, dial.GRPC: g.GRPCAddr}[tr]
				return conformance.Target{Faults: faults, Connect: func(t testing.TB, p server.Principal) *robotelos.Client {
					c, err := robotelos.Connect(ctx(t.(*testing.T)), robotelos.Options{Transport: tr, URL: addr, Token: "tok-" + p.ID + "-secret"})
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() { _ = c.Close() })
					return c
				}}
			})
		})
	}
}

// A stop signal drains the gateway: open streams end and Shutdown returns.
func TestGatewayShutsDownGracefully(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), migrationsDir)
	g, err := Start(ctx(t), config(t, sd), logger())
	if err != nil {
		t.Fatal(err)
	}
	c, err := robotelos.Connect(ctx(t), robotelos.Options{
		Transport: dial.WebSocket, URL: g.WebSocketURL, Token: "alice-secret-token",
		Reconnect: robotelos.Reconnect{Disabled: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	conv, err := c.Start(ctx(t), "mock", "x")
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { _, err := conv.Next(ctx(t)); ended <- err }()

	sctx, cancel := context.WithTimeout(ctx(t), 15*time.Second)
	defer cancel()
	if err := g.Shutdown(sctx); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the open stream was not ended")
	}
}
