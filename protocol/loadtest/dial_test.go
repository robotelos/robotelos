// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/serve"
)

const loopbackToken = "load-token"

// loopback serves all three transports on random loopback ports, with one token.
func loopback(t *testing.T) *serve.Listener {
	t.Helper()
	srv, err := server.New(server.Config{
		Store: memstore.New(), Workers: -1,
		MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1, // one principal carries the whole load
		Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	l, err := serve.Start(srv, serve.Config{
		HTTPAddr: "127.0.0.1:0", GRPCAddr: "127.0.0.1:0",
		Tokens: map[string]server.Principal{loopbackToken: {ID: "par_l", Account: "acct_l", Display: "L"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close(); srv.Close() })
	return l
}

// The same scenario runs over each real transport, and each follower still sees every event
// once and in order.
func TestFanoutOverEveryTransport(t *testing.T) {
	l := loopback(t)
	for name, dial := range map[string]Dialer{
		"websocket": DialWebSocket(l.WebSocketURL, loopbackToken),
		"grpc":      DialGRPC(l.GRPCAddr, loopbackToken),
		"sse":       DialSSE(l.SSEURL, loopbackToken),
	} {
		t.Run(name, func(t *testing.T) {
			f := Fanout{Dial: dial, AgentID: "mock", Followers: 3, Events: 15, Warmup: 3, Interval: 5 * time.Millisecond, Drain: 5 * time.Second}
			res, err := f.Run(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			p := res.Steady
			if p.Lost+p.Duplicates+p.Reordered+p.Errors != 0 || p.Deliveries != 3*15 {
				t.Fatalf("faults or missing deliveries over %s: %+v", name, p)
			}
		})
	}
}

// A wrong token is refused by every transport, and the dialer says so instead of returning a
// client that fails later.
func TestDialersRefuseAWrongToken(t *testing.T) {
	l := loopback(t)
	for name, dial := range map[string]Dialer{
		"websocket": DialWebSocket(l.WebSocketURL, "wrong"),
		"grpc":      DialGRPC(l.GRPCAddr, "wrong"),
		"sse":       DialSSE(l.SSEURL, "wrong"),
	} {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		if c, err := dial(ctx); err == nil {
			_ = c.Close()
			t.Errorf("%s accepted a wrong token", name)
		}
		cancel()
	}
}

// A redirect could take the token to another address, or to the same one without TLS.
func TestDialSSEDoesNotFollowARedirect(t *testing.T) {
	var followed atomic.Bool
	to := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { followed.Store(true) }))
	defer to.Close()
	from := httptest.NewServer(http.RedirectHandler(to.URL, http.StatusTemporaryRedirect))
	defer from.Close()
	if c, err := DialSSE(from.URL, "token-123456")(t.Context()); err == nil {
		_ = c.Close()
		t.Error("a redirected stream was accepted")
	}
	if followed.Load() {
		t.Error("the redirect was followed")
	}
}
