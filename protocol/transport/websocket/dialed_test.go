// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package websocket

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	ws "github.com/coder/websocket"
	"go.uber.org/goleak"

	"github.com/robotelos/robotelos/protocol/transport"
)

// acceptingServer hands each accepted socket to serve, whose context ends with the server. stop ends both.
func acceptingServer(t *testing.T, onPing func(), serve func(ctx context.Context, c *ws.Conn)) (url string, stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := ws.Accept(w, r, &ws.AcceptOptions{OnPingReceived: func(context.Context, []byte) bool {
			if onPing != nil {
				onPing()
			}
			return true
		}})
		if err != nil {
			return
		}
		defer func() { _ = c.CloseNow() }()
		serve(ctx, c)
	}))
	stop = func() { cancel(); ts.Close() }
	t.Cleanup(stop)
	return "ws" + strings.TrimPrefix(ts.URL, "http"), stop
}

func echo(ctx context.Context, c *ws.Conn) {
	for {
		kind, b, err := c.Read(ctx)
		if err != nil {
			return
		}
		if err := c.Write(ctx, kind, b); err != nil {
			return
		}
	}
}

func withHandshakeTimeout(d time.Duration) DialOption {
	return func(o *dialOptions) { o.handshakeTimeout = d }
}

func limited(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// The server does not read, so no ping is answered, and it does not close either. The context of the dial has ended long
// before, as in an application that limits the dial: the ping must not depend on it.
func TestDialedConnectionEndsWhenTheServerGoesSilent(t *testing.T) {
	url, _ := acceptingServer(t, nil, func(ctx context.Context, _ *ws.Conn) { <-ctx.Done() })
	dialCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	c, err := Dial(dialCtx, url, "", WithClientKeepAlive(30*time.Millisecond, 100*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = transport.CloseImmediately(c) }()
	cancel()
	ended := make(chan error, 1)
	go func() {
		_, err := c.Recv(context.Background())
		ended <- err
	}()
	select {
	case err := <-ended:
		if !errors.Is(err, transport.ErrClosed) {
			t.Errorf("Recv ended with %v, want transport.ErrClosed", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the connection to a silent server was kept")
	}
}

// Nothing but pings passes for several intervals, and then the first message still arrives.
func TestIdleDialedConnectionStaysOpen(t *testing.T) {
	const want = 6
	var pings atomic.Int32
	enough := make(chan struct{})
	url, _ := acceptingServer(t, func() {
		if pings.Add(1) == want {
			close(enough)
		}
	}, func(ctx context.Context, c *ws.Conn) {
		ctx = c.CloseRead(ctx) // reading is what answers a ping
		select {
		case <-enough:
			_ = c.Write(ctx, ws.MessageText, []byte("hello"))
			<-ctx.Done()
		case <-ctx.Done():
		}
	})
	c, err := Dial(t.Context(), url, "", WithClientKeepAlive(20*time.Millisecond, 3*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	msg, err := c.Recv(limited(t))
	if err != nil || string(msg) != "hello" {
		t.Fatalf("after %d pings: %q, %v", pings.Load(), msg, err)
	}
}

func TestClientPingCanBeTurnedOff(t *testing.T) {
	var pings atomic.Int32
	url, _ := acceptingServer(t, func() { pings.Add(1) }, echo)
	for _, interval := range []time.Duration{0, -time.Second} {
		c, err := Dial(t.Context(), url, "", WithClientKeepAlive(interval, time.Millisecond))
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(150 * time.Millisecond) // nothing happens, so there is nothing to wait for
		if err := c.Send(limited(t), []byte("x")); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Recv(limited(t)); err != nil {
			t.Fatalf("interval %v: %v", interval, err)
		}
		_ = c.Close()
	}
	if n := pings.Load(); n != 0 {
		t.Errorf("%d pings although the ping is off", n)
	}
}

func TestDialOptionDefaults(t *testing.T) {
	want := dialOptions{pingInterval: 30 * time.Second, pongTimeout: 10 * time.Second, handshakeTimeout: 10 * time.Second}
	if got := newDialOptions(nil); got != want {
		t.Errorf("without options: %+v, want %+v", got, want)
	}
	want.pingInterval = time.Second
	if got := newDialOptions([]DialOption{WithClientKeepAlive(time.Second, 0)}); got != want {
		t.Errorf("a pong timeout of zero: %+v, want the default %+v", got, want)
	}
}

// An endpoint that takes the TCP connection and then says nothing must not hold a redial for ever.
func TestHandshakeHasATimeLimit(t *testing.T) {
	lis, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lis.Close() }() // the backlog completes the TCP handshake, nobody accepts
	started := time.Now()
	c, err := Dial(limited(t), "ws://"+lis.Addr().String(), "", withHandshakeTimeout(200*time.Millisecond))
	if err == nil {
		_ = c.Close()
		t.Fatal("the dial succeeded")
	}
	if took := time.Since(started); took > 5*time.Second {
		t.Errorf("the dial ended after %v, want about 200ms", took)
	}
	if _, refused := errors.AsType[*transport.RefusedError](err); refused {
		t.Errorf("a silent endpoint was reported as a refusal: %v", err)
	}
}

func TestHandshakeLimitDoesNotEndAnOpenConnection(t *testing.T) {
	const limit = time.Second
	url, _ := acceptingServer(t, nil, echo)
	c, err := Dial(t.Context(), url, "", withHandshakeTimeout(limit), WithClientKeepAlive(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	time.Sleep(limit + 200*time.Millisecond) // the limit has to pass while the connection is open
	if err := c.Send(limited(t), []byte("still here")); err != nil {
		t.Fatal(err)
	}
	if msg, err := c.Recv(limited(t)); err != nil || string(msg) != "still here" {
		t.Fatalf("after the limit: %q, %v", msg, err)
	}
}

// The interval is an hour, so only the end of the connection can end the ping, not a ping that fails.
func TestDialedConnectionLeavesNoGoroutine(t *testing.T) {
	for name, end := range map[string]func(t *testing.T, c transport.Conn){
		"Close": func(t *testing.T, c transport.Conn) {
			t.Helper()
			if err := c.Close(); err != nil {
				t.Error(err)
			}
		},
		"CloseNow": func(t *testing.T, c transport.Conn) {
			t.Helper()
			if err := transport.CloseImmediately(c); err != nil {
				t.Error(err)
			}
		},
		"the reader ended first": func(t *testing.T, c transport.Conn) {
			t.Helper()
			if err := c.Send(limited(t), []byte("bye")); err != nil {
				t.Fatal(err)
			}
			if _, err := c.Recv(limited(t)); !errors.Is(err, transport.ErrClosed) {
				t.Errorf("Recv ended with %v, want transport.ErrClosed", err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			before := goleak.IgnoreCurrent()
			status := make(chan ws.StatusCode, 1)
			url, stop := acceptingServer(t, nil, func(ctx context.Context, c *ws.Conn) {
				_, _, err := c.Read(ctx)
				status <- ws.CloseStatus(err)
				_ = c.Close(ws.StatusGoingAway, "")
			})
			c, err := Dial(t.Context(), url, "", WithClientKeepAlive(time.Hour, time.Hour))
			if err != nil {
				t.Fatal(err)
			}
			end(t, c)
			if got := <-status; name == "Close" && got != ws.StatusNormalClosure {
				t.Errorf("the server saw close status %v, want a normal closure", got)
			}
			stop()
			goleak.VerifyNone(t, before)
		})
	}
}

// pingWaiting dials a server that blocks inside its first ping until release is closed, so the client's ping is waiting
// for a pong that does not come while the test ends the connection. The pong timeout is long, so only the end of the
// connection can end the ping.
func pingWaiting(t *testing.T) (c transport.Conn, release, stop func()) {
	t.Helper()
	pinged := make(chan struct{})
	released := make(chan struct{})
	var once, releaseOnce sync.Once
	release = func() { releaseOnce.Do(func() { close(released) }) }
	t.Cleanup(release)
	url, stop := acceptingServer(t, func() {
		once.Do(func() { close(pinged) })
		<-released
	}, echo)
	c, err := Dial(t.Context(), url, "", WithClientKeepAlive(20*time.Millisecond, time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-pinged:
	case <-time.After(5 * time.Second):
		t.Fatal("the server saw no ping")
	}
	return c, release, stop
}

func recvEnds(t *testing.T, c transport.Conn) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := c.Recv(ctx); err == nil || ctx.Err() != nil {
		t.Errorf("Recv after the close: %v, want an error that is not the time limit", err)
	}
}

// CloseNow while the ping waits for a pong must not wait for the pong.
func TestCloseNowWhileThePingIsWaiting(t *testing.T) {
	before := goleak.IgnoreCurrent()
	c, release, stop := pingWaiting(t)
	started := time.Now()
	if err := transport.CloseImmediately(c); err != nil {
		t.Errorf("CloseNow: %v", err)
	}
	if took := time.Since(started); took > 2*time.Second {
		t.Errorf("CloseNow took %v, want under 2s", took)
	}
	recvEnds(t, c)
	release()
	stop()
	goleak.VerifyNone(t, before)
}

// Close and CloseNow race while the ping waits: both return, and nothing is left behind.
func TestCloseAndCloseNowTogetherWhileThePingIsWaiting(t *testing.T) {
	before := goleak.IgnoreCurrent()
	c, release, stop := pingWaiting(t)
	errs := make(chan error, 2)
	go func() { errs <- c.Close() }()
	go func() { errs <- transport.CloseImmediately(c) }()
	for range 2 {
		select {
		case err := <-errs:
			if err != nil && !errors.Is(err, transport.ErrClosed) {
				t.Errorf("close returned %v, want nil or transport.ErrClosed", err)
			}
		case <-time.After(15 * time.Second):
			t.Fatal("a close did not return")
		}
	}
	recvEnds(t, c)
	release()
	stop()
	goleak.VerifyNone(t, before)
}
