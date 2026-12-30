// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport"
	"github.com/robotelos/robotelos/protocol/transport/websocket"
)

// gatedServer serves srv over WebSocket. gate sees the number of each upgrade request, starting at 1, and returns the
// status to answer it with, or 0 to let it through.
func gatedServer(t *testing.T, srv *server.Server, gate func(n int32) int) (url string, requests *atomic.Int32) {
	t.Helper()
	requests = new(atomic.Int32)
	h := websocket.Handler(srv, func(*http.Request) (server.Principal, bool) { return alice, true })
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status := gate(requests.Add(1)); status != 0 {
			http.Error(w, http.StatusText(status), status)
			return
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	return "ws" + strings.TrimPrefix(ts.URL, "http"), requests
}

// webSocketDialer opens a connection and initializes a client on it, as an application does.
func webSocketDialer(url string, opts ...websocket.DialOption) client.DialFunc {
	return func(ctx context.Context) (*client.Client, error) {
		conn, err := websocket.Dial(ctx, url, "tok-alice", opts...)
		if err != nil {
			return nil, err
		}
		c := client.New(conn)
		if _, err := c.Initialize(ctx, protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "e2e"}}); err != nil {
			_ = c.Close()
			return nil, err
		}
		return c, nil
	}
}

func pipeWriter(t *testing.T, srv *server.Server) *client.Client {
	t.Helper()
	a, b := transport.Pipe()
	go func() { _ = srv.Serve(context.Background(), b, alice) }()
	c := client.New(a)
	t.Cleanup(func() { _ = c.Close() })
	start(t, c)
	return c
}

func shortBackoff(int) time.Duration { return 5 * time.Millisecond }

func TestFollowEndsWhenTheLoginIsRefused(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			url, requests := gatedServer(t, newMockServer(t), func(int32) int { return status })
			fctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			err := client.Follow(fctx, webSocketDialer(url), "conv_any", client.FollowOptions{Backoff: shortBackoff},
				func(*client.Subscription, []protocol.Frame, bool) error { return nil })
			if refused, ok := errors.AsType[*transport.RefusedError](err); !ok || refused.Status != status {
				t.Errorf("Follow ended with %v, want a refusal with status %d", err, status)
			}
			if n := requests.Load(); n != 1 {
				t.Errorf("the server was asked %d times, want once", n)
			}
		})
	}
}

// A login can also be refused later, when a connection that worked is lost and dialed again.
func TestFollowEndsWhenTheLoginIsRefusedOnAReconnect(t *testing.T) {
	srv := newMockServer(t)
	conv := newConversation(t, pipeWriter(t, srv), "mock")
	url, requests := gatedServer(t, srv, func(n int32) int {
		if n == 1 {
			return 0
		}
		return http.StatusUnauthorized
	})
	var current *client.Client
	dial := func(ctx context.Context) (*client.Client, error) {
		c, err := webSocketDialer(url)(ctx)
		current = c
		return c, err
	}
	fctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	err := client.Follow(fctx, dial, conv, client.FollowOptions{Backoff: shortBackoff},
		func(*client.Subscription, []protocol.Frame, bool) error { return current.Close() })
	if _, ok := errors.AsType[*transport.RefusedError](err); !ok {
		t.Errorf("Follow ended with %v, want a refusal", err)
	}
	if n := requests.Load(); n != 2 {
		t.Errorf("the server was asked %d times, want twice", n)
	}
}

// A server that is overloaded says nothing about the login: Follow tries until it is back.
func TestFollowKeepsTryingWhileTheServerIsUnavailable(t *testing.T) {
	srv := newMockServer(t)
	conv := newConversation(t, pipeWriter(t, srv), "mock")
	url, requests := gatedServer(t, srv, func(n int32) int {
		if n <= 3 {
			return http.StatusServiceUnavailable
		}
		return 0
	})
	done := errors.New("done")
	var backoffs []int
	fctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	err := client.Follow(fctx, webSocketDialer(url), conv, client.FollowOptions{
		Backoff: func(n int) time.Duration { backoffs = append(backoffs, n); return shortBackoff(n) },
	}, func(*client.Subscription, []protocol.Frame, bool) error { return done })
	if !errors.Is(err, done) {
		t.Fatalf("Follow ended with %v before the server was back", err)
	}
	if n := requests.Load(); n != 4 {
		t.Errorf("the server was asked %d times, want 4", n)
	}
	if len(backoffs) != 3 || backoffs[0] != 0 || backoffs[2] != 2 {
		t.Errorf("backoff was asked for attempts %v, want [0 1 2]", backoffs)
	}
}

func TestFollowKeepsTryingWhileTheServerIsDown(t *testing.T) {
	lis, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	url := "ws://" + lis.Addr().String()
	_ = lis.Close()
	fctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stop := time.AfterFunc(20*time.Second, cancel)
	defer stop.Stop()
	attempts := 0
	err = client.Follow(fctx, webSocketDialer(url), "conv_any", client.FollowOptions{Backoff: func(n int) time.Duration {
		attempts++
		if attempts == 3 {
			cancel()
		}
		return shortBackoff(n)
	}}, func(*client.Subscription, []protocol.Frame, bool) error { return nil })
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Follow ended with %v, want only the end of its context", err)
	}
	if attempts != 3 {
		t.Errorf("%d attempts, want 3", attempts)
	}
}

// A command is not retried against a server that refuses the login.
func TestReliableDialsOnceWhenTheLoginIsRefused(t *testing.T) {
	url, requests := gatedServer(t, newMockServer(t), func(int32) int { return http.StatusForbidden })
	r := client.NewReliable(webSocketDialer(url), fastPolicy())
	defer func() { _ = r.Close() }()
	_, err := r.SendText(t.Context(), "conv_any", "cmd-1", "hello")
	if refused, ok := errors.AsType[*transport.RefusedError](err); !ok || refused.Status != http.StatusForbidden {
		t.Errorf("the command ended with %v, want a refusal with status 403", err)
	}
	if n := requests.Load(); n != 1 {
		t.Errorf("the server was asked %d times, want once", n)
	}
}
