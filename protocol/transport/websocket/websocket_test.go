// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package websocket

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	ws "github.com/coder/websocket"

	"github.com/robotelos/robotelos/protocol/server"
)

// keepAliveRig serves the handler and reports when a connection's handler has returned.
func keepAliveRig(t *testing.T, opts ...Option) (url string, ended chan struct{}) {
	t.Helper()
	srv, err := server.New(server.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	h := Handler(srv, func(*http.Request) (server.Principal, bool) {
		return server.Principal{ID: "par_k", Account: "acct_k", Display: "K"}, true
	}, opts...)
	ended = make(chan struct{})
	var once sync.Once // several connections may come and go; the first end is the one reported
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r)
		once.Do(func() { close(ended) })
	}))
	t.Cleanup(ts.Close)
	return "ws" + strings.TrimPrefix(ts.URL, "http"), ended
}

// A client that never reads cannot answer a ping, so the server drops it after the pong timeout.
func TestSilentClientIsDroppedAfterAMissedPong(t *testing.T) {
	url, ended := keepAliveRig(t, WithKeepAlive(40*time.Millisecond, 80*time.Millisecond))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, _, err := ws.Dial(ctx, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.CloseNow() }()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the server kept a connection that answers no ping")
	}
}

// A client that reads answers pings with pongs and stays connected well past the pong timeout.
func TestLiveClientIsKept(t *testing.T) {
	url, ended := keepAliveRig(t, WithKeepAlive(40*time.Millisecond, 80*time.Millisecond))
	ctx := t.Context()
	c, _, err := ws.Dial(ctx, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.CloseNow() }()
	go func() { _, _, _ = c.Read(ctx) }() // reading is what answers a ping
	select {
	case <-ended:
		t.Fatal("the server dropped a client that answers its pings")
	case <-time.After(600 * time.Millisecond):
	}
}

// With the ping turned off a silent client is not dropped.
func TestPingCanBeTurnedOff(t *testing.T) {
	url, ended := keepAliveRig(t, WithKeepAlive(0, 0))
	ctx := t.Context()
	c, _, err := ws.Dial(ctx, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.CloseNow() }()
	select {
	case <-ended:
		t.Fatal("the server pinged although the ping is off")
	case <-time.After(400 * time.Millisecond):
	}
}

// keepAlive ends when its context ends, without waiting for the next tick and without a
// last ping: the client counts the pings it receives, and an ended keepAlive sends none.
//
// A ping on an ended context is not deterministic in the library: it may write the frame or
// close the connection. Each round is therefore repeated on a fresh socket, so that the missing
// stop is caught every time, while the correct code never touches the socket and passes every round.
func TestKeepAliveStopsWhenItsContextEnds(t *testing.T) {
	for i := range 25 {
		t.Run(strconv.Itoa(i), keepAliveStopsRound)
	}
}

func keepAliveStopsRound(t *testing.T) {
	accepted := make(chan *ws.Conn, 1)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := ws.Accept(w, r, nil)
		if err != nil {
			return
		}
		accepted <- c
		<-r.Context().Done()
	}))
	t.Cleanup(ts.Close)
	var pings atomic.Int32
	cl, _, err := ws.Dial(t.Context(), "ws"+strings.TrimPrefix(ts.URL, "http"), &ws.DialOptions{
		OnPingReceived: func(context.Context, []byte) bool { pings.Add(1); return true },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cl.CloseNow() }()
	srvConn := <-accepted
	defer func() { _ = srvConn.CloseNow() }()

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { keepAlive(ctx, srvConn, time.Hour, time.Second); close(done) }()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("keepAlive kept running after its context ended")
	}
	// Frames arrive in the order they were written, so a ping sent before keepAlive returned
	// reaches the client before this marker. No waiting for time to pass.
	if err := srvConn.Write(t.Context(), ws.MessageText, []byte("end")); err != nil {
		t.Fatal(err)
	}
	rctx, rcancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer rcancel()
	if _, _, err := cl.Read(rctx); err != nil {
		t.Fatal(err)
	}
	if n := pings.Load(); n != 0 {
		t.Fatalf("keepAlive sent %d ping(s) after its context ended", n)
	}
}

func dialFrom(t *testing.T, url, origin string) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	h := http.Header{}
	if origin != "" {
		h.Set("Origin", origin)
	}
	c, _, err := ws.Dial(ctx, url, &ws.DialOptions{HTTPHeader: h})
	if err == nil {
		_ = c.CloseNow()
		return nil
	}
	return fmt.Errorf("dial from origin %q: %w", origin, err)
}

// A page on another origin cannot open a socket unless that origin is allowed: a browser sends
// the Origin header, and a request from a script or a server (no header) is not affected.
func TestCrossOriginIsRefusedByDefault(t *testing.T) {
	url, _ := keepAliveRig(t, WithKeepAlive(0, 0))
	if err := dialFrom(t, url, "https://app.example.com"); err == nil {
		t.Fatal("a cross origin socket was accepted without being allowed")
	}
	if err := dialFrom(t, url, ""); err != nil {
		t.Fatalf("a client that sends no Origin must connect: %v", err)
	}
}

func TestAllowedOriginsConnect(t *testing.T) {
	url, _ := keepAliveRig(t, WithKeepAlive(0, 0), WithOriginPatterns("app.example.com", "*.partner.test", "https://secure.example.org"))
	for origin, want := range map[string]bool{
		"https://app.example.com":      true,
		"http://app.example.com":       true, // a host pattern does not care about the scheme
		"https://x.partner.test":       true,
		"https://evil.example.com":     false,
		"https://app.example.com.evil": false,
		"https://secure.example.org":   true,
		"http://secure.example.org":    false, // a pattern with a scheme does
		"https://other.example.org":    false,
		"https://deep.x.partner.test":  true, // * matches across dots: every subdomain
	} {
		if err := dialFrom(t, url, origin); (err == nil) != want {
			t.Errorf("origin %q: accepted=%v, want %v (%v)", origin, err == nil, want, err)
		}
	}
	if err := dialFrom(t, url, ""); err != nil {
		t.Fatalf("no Origin must still connect: %v", err)
	}
}

// Patterns are checked when the server starts, not when the first browser fails: an empty pattern,
// a bare * (which would allow every origin, and the library itself advises against it) and a
// malformed pattern are refused.
func TestValidateOriginPatterns(t *testing.T) {
	for _, ok := range [][]string{nil, {"app.example.com"}, {"*.example.com", "https://a.example.org"}, {"localhost:5173"}} {
		if err := ValidateOriginPatterns(ok); err != nil {
			t.Errorf("%v refused: %v", ok, err)
		}
	}
	for _, bad := range [][]string{{""}, {"  "}, {"*"}, {"app.example.com", "*"}, {"[unclosed"}, {"https://*"}, {"*://*"}} {
		if err := ValidateOriginPatterns(bad); err == nil {
			t.Errorf("%v was accepted", bad)
		}
	}
}
