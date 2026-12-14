// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package serve_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/serve"
)

var devTokens = map[string]server.Principal{"dev": {ID: "par_dev", Account: "acct_dev", Display: "Dev"}}

func newServer(t *testing.T) *server.Server {
	t.Helper()
	srv, err := server.New(server.Config{Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	return srv
}

// The handler mounts in any router, here under a prefix, and the discovery
// document points at the prefixed addresses.
func TestHandlerMountsUnderAPrefix(t *testing.T) {
	srv := newServer(t)
	h := serve.Handler(srv, serve.Config{Tokens: devTokens})
	root := http.NewServeMux()
	root.Handle("/robotelos/", http.StripPrefix("/robotelos", h))
	ts := httptest.NewServer(root)
	t.Cleanup(ts.Close)

	// With the public URL set to the prefixed address, discovery is right.
	h = serve.Handler(srv, serve.Config{Tokens: devTokens, PublicURL: ts.URL + "/robotelos"})
	root = http.NewServeMux()
	root.Handle("/robotelos/", http.StripPrefix("/robotelos", h))
	ts2 := httptest.NewServer(root)
	t.Cleanup(ts2.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	d, err := robotelos.Discover(ctx, ts2.URL+"/robotelos", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tr := range d.Transports {
		if tr.Transport == "grpc" {
			t.Errorf("the handler alone has no gRPC: %+v", tr)
		}
		if !strings.Contains(tr.URL, "/robotelos") {
			t.Errorf("%s should carry the prefix: %s", tr.Transport, tr.URL)
		}
	}
	c, err := robotelos.Connect(ctx, robotelos.Options{URL: ts2.URL + "/robotelos", Token: "dev"})
	if err != nil {
		t.Fatalf("connect through the prefix: %v", err)
	}
	defer func() { _ = c.Close() }()
	conv, err := c.Start(ctx, "mock", "x")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conv.Ask(ctx, "hi"); err != nil {
		t.Fatal(err)
	}
	healthz, reqErr := http.NewRequestWithContext(t.Context(), http.MethodGet, ts2.URL+"/robotelos/healthz", http.NoBody)
	if reqErr != nil {
		t.Fatal(reqErr)
	}
	if resp, err := http.DefaultClient.Do(healthz); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("healthz: %v", err)
	}
}

func TestMiddlewareWrapsEveryRoute(t *testing.T) {
	var seen []string
	h := serve.Handler(newServer(t), serve.Config{Tokens: devTokens, Middleware: func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			seen = append(seen, r.URL.Path)
			w.Header().Set("X-Test", "1")
			next.ServeHTTP(w, r)
		})
	}})
	for _, path := range []string{"/healthz", "/.well-known/robotelos", "/v1/ws"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody))
		if rec.Header().Get("X-Test") != "1" {
			t.Errorf("%s was not wrapped", path)
		}
	}
	if len(seen) != 3 {
		t.Fatalf("middleware saw %v", seen)
	}
}

// Shutdown ends open streams, turns readiness off and returns promptly; clients
// that cannot reconnect see an error instead of hanging.
func TestShutdownDrainsOpenStreams(t *testing.T) {
	srv := newServer(t)
	l, err := serve.Start(srv, serve.Config{HTTPAddr: "127.0.0.1:0", GRPCAddr: "127.0.0.1:0", Tokens: devTokens})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	type open struct {
		name string
		conv *robotelos.Conversation
	}
	var opens []open
	for _, tr := range []struct{ name, url string }{{dial.WebSocket, l.WebSocketURL}, {dial.GRPC, l.GRPCAddr}, {dial.SSE, l.SSEURL}} {
		c, err := robotelos.Connect(ctx, robotelos.Options{Transport: tr.name, URL: tr.url, Token: "dev", Reconnect: robotelos.Reconnect{Disabled: true}})
		if err != nil {
			t.Fatalf("%s: %v", tr.name, err)
		}
		t.Cleanup(func() { _ = c.Close() })
		conv, err := c.Start(ctx, "mock", tr.name)
		if err != nil {
			t.Fatalf("%s: %v", tr.name, err)
		}
		opens = append(opens, open{tr.name, conv})
	}

	ended := make(chan string, len(opens))
	for _, o := range opens {
		go func() {
			_, err := o.conv.Next(ctx) // blocks until the stream ends
			if err != nil {
				ended <- o.name
			}
		}()
	}

	start := time.Now()
	sctx, scancel := context.WithTimeout(ctx, 10*time.Second)
	defer scancel()
	if err := l.Shutdown(sctx); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if d := time.Since(start); d > 8*time.Second {
		t.Fatalf("shutdown took %v", d)
	}
	for range opens {
		select {
		case <-ended:
		case <-time.After(5 * time.Second):
			t.Fatal("a stream was still open after shutdown")
		}
	}
	if !srv.Draining() {
		t.Fatal("the server should be draining")
	}
	// New connections are refused.
	if _, err := robotelos.Connect(ctx, robotelos.Options{
		Transport: dial.WebSocket, URL: l.WebSocketURL, Token: "dev",
		Reconnect: robotelos.Reconnect{Disabled: true},
	}); err == nil {
		t.Fatal("a stopped gateway must not accept connections")
	}
}

// While draining, readiness is off and new work is refused with Retry-After,
// but liveness stays up.
func TestDrainingTurnsReadinessOff(t *testing.T) {
	srv := newServer(t)
	h := serve.Handler(srv, serve.Config{Tokens: devTokens})
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody))
		return rec
	}
	if get("/readyz").Code != 200 {
		t.Fatal("ready before draining")
	}
	srv.Drain()
	if get("/readyz").Code != 503 || get("/healthz").Code != 200 {
		t.Fatal("draining: readyz 503, healthz 200")
	}
	rec := get("/v1/ws")
	if rec.Code != 503 || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("new work while draining: %d %v", rec.Code, rec.Header())
	}
}

// A connection that never finishes its handshake must not hold the drain past its deadline: gRPC's Stop waits for such
// a connection, so Shutdown returns at ctx's end and leaves it behind.
func TestShutdownReturnsAtItsDeadlineWithAHungConnection(t *testing.T) {
	srv := newServer(t)
	l, err := serve.Start(srv, serve.Config{HTTPAddr: "127.0.0.1:0", GRPCAddr: "127.0.0.1:0", Tokens: devTokens})
	if err != nil {
		t.Fatal(err)
	}
	var d net.Dialer
	conn, err := d.DialContext(t.Context(), "tcp", l.GRPCAddr) // sends no HTTP/2 preface
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	time.Sleep(50 * time.Millisecond) // let the server accept it

	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	start := time.Now()
	err = l.Shutdown(ctx)
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("Shutdown took %v with a hung connection, want about its 500ms deadline", elapsed)
	}
	if err == nil {
		t.Fatal("Shutdown cut at its deadline must say so")
	}
}

// hangHandshake opens a TCP connection to the gRPC port that never sends the HTTP/2 preface.
func hangHandshake(t *testing.T, addr string) {
	t.Helper()
	var d net.Dialer
	conn, err := d.DialContext(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	time.Sleep(50 * time.Millisecond) // let the server accept it
}

// openGRPCStream starts a conversation over gRPC and returns a channel that receives the error that ends its stream.
func openGRPCStream(t *testing.T, addr string) <-chan error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	c, err := robotelos.Connect(ctx, robotelos.Options{Transport: dial.GRPC, URL: addr, Token: "dev", Reconnect: robotelos.Reconnect{Disabled: true}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	conv, err := c.Start(ctx, "mock", "grpc")
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() {
		_, err := conv.Next(ctx) // blocks until the stream ends
		ended <- err
	}()
	return ended
}

// Close returns promptly even while a client holds a gRPC handshake open, which gRPC's Stop waits for. The Stop left
// behind finishes once the handshake times out and then ends the established gRPC stream.
func TestCloseReturnsPromptlyWithAHungHandshakeAndTheStreamEndsAtTheConnectionTimeout(t *testing.T) {
	const connTimeout = 2 * time.Second
	serve.SetGRPCConnectionTimeout(t, connTimeout)
	srv := newServer(t)
	l, err := serve.Start(srv, serve.Config{HTTPAddr: "127.0.0.1:0", GRPCAddr: "127.0.0.1:0", Tokens: devTokens})
	if err != nil {
		t.Fatal(err)
	}
	serve.SetGRPCCloseWait(l, 100*time.Millisecond)
	ended := openGRPCStream(t, l.GRPCAddr)
	hangHandshake(t, l.GRPCAddr)

	closed := make(chan error, 1)
	start := time.Now()
	go func() { closed <- l.Close() }()
	select {
	case err := <-closed:
		if err != nil {
			t.Fatalf("Close = %v", err)
		}
		if elapsed := time.Since(start); elapsed >= connTimeout/2 {
			t.Fatalf("Close took %v with a hung handshake, want about its 100ms wait", elapsed)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not return with a hung handshake")
	}
	select {
	case err := <-ended:
		if err == nil {
			t.Fatal("the stream ended without an error")
		}
	case <-time.After(connTimeout + 10*time.Second):
		t.Fatal("an established gRPC stream was still open after the handshake timed out")
	}
	select {
	case <-serve.GRPCStopped(l):
	case <-time.After(10 * time.Second):
		t.Fatal("the gRPC Stop that Close left behind did not finish")
	}
}

// Without a hung handshake, Stop finishes within Close's wait: the gRPC transports are closed when Close returns.
func TestCloseWithoutAHungHandshakeEndsStreamsBeforeItReturns(t *testing.T) {
	srv := newServer(t)
	l, err := serve.Start(srv, serve.Config{HTTPAddr: "127.0.0.1:0", GRPCAddr: "127.0.0.1:0", Tokens: devTokens})
	if err != nil {
		t.Fatal(err)
	}
	serve.SetGRPCCloseWait(l, 30*time.Second) // generous, so machine load cannot make Close give up on Stop
	ended := openGRPCStream(t, l.GRPCAddr)

	start := time.Now()
	if err := l.Close(); err != nil {
		t.Fatalf("Close = %v", err)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("Close took %v without a hung handshake", elapsed)
	}
	select {
	case <-serve.GRPCStopped(l):
	default:
		t.Fatal("Close returned before gRPC's Stop finished")
	}
	select {
	case err := <-ended:
		if err == nil {
			t.Fatal("the stream ended without an error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("an established gRPC stream was still open after Close")
	}
}

// When gRPC does not stop gracefully within its grace, Shutdown forces Stop and, if that hangs on a handshake too,
// returns at its own deadline with the deadline error.
func TestShutdownForcesStopAfterTheGraceAndReturnsAtItsDeadline(t *testing.T) {
	srv := newServer(t)
	l, err := serve.Start(srv, serve.Config{HTTPAddr: "127.0.0.1:0", GRPCAddr: "127.0.0.1:0", Tokens: devTokens})
	if err != nil {
		t.Fatal(err)
	}
	serve.SetGRPCGrace(l, 100*time.Millisecond)
	hangHandshake(t, l.GRPCAddr)

	ctx, cancel := context.WithTimeout(t.Context(), 600*time.Millisecond)
	defer cancel()
	start := time.Now()
	err = l.Shutdown(ctx)
	elapsed := time.Since(start)
	if elapsed < 500*time.Millisecond || elapsed > 3*time.Second {
		t.Fatalf("Shutdown took %v, want about its 600ms deadline past the 100ms grace", elapsed)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Shutdown = %v, want the deadline error", err)
	}
}
