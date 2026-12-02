// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package robotelos_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/serve"
)

func listen(t *testing.T, cfg serve.Config) *serve.Listener {
	t.Helper()
	srv, err := server.New(server.Config{Agents: []server.AgentSpec{
		{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	cfg.HTTPAddr, cfg.GRPCAddr = "127.0.0.1:0", "127.0.0.1:0"
	if cfg.Tokens == nil {
		cfg.Tokens = map[string]server.Principal{}
	}
	cfg.Tokens["tok"] = alice
	l, err := serve.Start(srv, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l
}

func ctx(t *testing.T) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(cancel)
	return c
}

func TestConnectDiscoversAndPrefersWebSocket(t *testing.T) {
	l := listen(t, serve.Config{})
	c, err := robotelos.Connect(ctx(t), robotelos.Options{URL: l.SSEURL, Token: "tok"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if c.Transport() != dial.WebSocket || c.Principal() != alice.ID {
		t.Fatalf("transport %q principal %q", c.Transport(), c.Principal())
	}
	conv, err := c.Start(ctx(t), "mock", "x")
	if err != nil {
		t.Fatal(err)
	}
	if r, err := conv.Ask(ctx(t), "hi"); err != nil || !strings.Contains(r.Text, "hi") {
		t.Fatalf("%+v %v", r, err)
	}
}

// A proxy that blocks WebSocket: the client falls back to the next transport.
func TestConnectFallsBackWhenWebSocketIsBlocked(t *testing.T) {
	l := listen(t, serve.Config{})
	target, _ := url.Parse(l.SSEURL)
	rp := httputil.NewSingleHostReverseProxy(target)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/ws" {
			http.Error(w, "websocket blocked by policy", http.StatusForbidden)
			return
		}
		rp.ServeHTTP(w, r)
	}))
	t.Cleanup(proxy.Close)

	c, err := robotelos.Connect(ctx(t), robotelos.Options{URL: proxy.URL, Token: "tok", Prefer: []string{dial.WebSocket, dial.SSE}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if c.Transport() != dial.SSE {
		t.Fatalf("want the fallback to SSE, got %q", c.Transport())
	}
	conv, err := c.Start(ctx(t), "mock", "x")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conv.Ask(ctx(t), "over sse"); err != nil {
		t.Fatal(err)
	}
}

// A discovery document must not be able to send the token to another host.
func TestDiscoveryCannotRedirectTheToken(t *testing.T) {
	l := listen(t, serve.Config{PublicURL: "http://other.example:9", PublicGRPCAddr: "other.example:9"})
	_, err := robotelos.Connect(ctx(t), robotelos.Options{URL: l.SSEURL, Token: "tok"})
	if err == nil || !strings.Contains(err.Error(), "different host") {
		t.Fatalf("a document pointing to another host must be refused: %v", err)
	}
}

func TestExplicitTransportSkipsDiscovery(t *testing.T) {
	l := listen(t, serve.Config{})
	c, err := robotelos.Connect(ctx(t), robotelos.Options{Transport: dial.GRPC, URL: l.GRPCAddr, Token: "tok"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if c.Transport() != dial.GRPC {
		t.Fatal(c.Transport())
	}
}

func TestDiscoveryDocument(t *testing.T) {
	l := listen(t, serve.Config{})
	d, err := robotelos.Discover(ctx(t), l.SSEURL, nil)
	if err != nil || len(d.Transports) != 3 || len(d.ProtocolVersions) == 0 {
		t.Fatalf("%+v %v", d, err)
	}
	if _, err := robotelos.Discover(ctx(t), "ws://x", nil); err == nil {
		t.Fatal("discovery needs an http(s) URL")
	}
}
