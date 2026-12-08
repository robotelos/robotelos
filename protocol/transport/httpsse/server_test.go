// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package httpsse

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/memstore"
)

// stalledWriter is a response whose peer stops reading after okWrites writes: a later write
// blocks until the write deadline, as a full socket buffer does, and then fails.
type stalledWriter struct {
	header   http.Header
	okWrites int

	mu       sync.Mutex
	writes   int
	deadline time.Time
	deadlns  int
}

func (w *stalledWriter) Header() http.Header { return w.header }
func (w *stalledWriter) WriteHeader(int)     {}
func (w *stalledWriter) Flush()              {}

func (w *stalledWriter) SetWriteDeadline(t time.Time) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.deadline = t
	w.deadlns++
	return nil
}

func (w *stalledWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	w.writes++
	stall, d := w.writes > w.okWrites, w.deadline
	w.mu.Unlock()
	if !stall {
		return len(p), nil
	}
	if d.IsZero() {
		time.Sleep(3 * time.Second) // nothing limits this write: the test sees a handler that does not return
		return 0, errors.New("stalled")
	}
	time.Sleep(time.Until(d))
	return 0, os.ErrDeadlineExceeded
}

func streamUntilReturn(t *testing.T, okWrites int, h *Handler) (*stalledWriter, time.Duration) {
	t.Helper()
	w := &stalledWriter{header: http.Header{}, okWrites: okWrites}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/stream", http.NoBody)
	done := make(chan struct{})
	start := time.Now()
	go func() { h.stream(w, r); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the stream did not end although its client stopped reading")
	}
	return w, time.Since(start)
}

func newTestHandler(t *testing.T) *Handler {
	t.Helper()
	srv, err := server.New(server.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	h := NewHandler(srv, func(*http.Request) (server.Principal, bool) {
		return server.Principal{ID: "par_s", Account: "acct_s", Display: "S"}, true
	})
	h.SetKeepAlive(30*time.Millisecond, 100*time.Millisecond)
	return h
}

// A ping that cannot be written ends the stream within the write limit.
func TestStreamEndsWhenAPingCannotBeWritten(t *testing.T) {
	w, took := streamUntilReturn(t, 1, newTestHandler(t)) // the first write, the connection event, succeeds
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.deadlns < 2 {
		t.Fatalf("write deadline set %d times, want it set before each write", w.deadlns)
	}
	if took < 100*time.Millisecond {
		t.Fatalf("the stream ended after %v, before the write limit", took)
	}
}

// The connection event is written under the limit as well.
func TestStreamEndsWhenTheFirstWriteStalls(t *testing.T) {
	streamUntilReturn(t, 0, newTestHandler(t))
}

func TestSetKeepAliveDefaults(t *testing.T) {
	srv, err := server.New(server.Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	h := NewHandler(srv, func(*http.Request) (server.Principal, bool) { return server.Principal{}, false })
	if h.pingEvery != DefaultPingInterval || h.writeTimeout != DefaultWriteTimeout {
		t.Fatalf("defaults: %v %v", h.pingEvery, h.writeTimeout)
	}
}

func TestRPCBindsStreamToAuthenticatedAccountAndSubject(t *testing.T) {
	h := newTestHandler(t)
	owner := server.Principal{ID: "subject", Account: "acct_a"}
	h.conns["test-stream"] = newServerConn(owner)
	h.auth = BearerTokens(map[string]server.Principal{
		"renewed":       {ID: owner.ID, Account: owner.Account, Display: "Updated", ExpiresAt: time.Now().Add(time.Hour)},
		"other-account": {ID: owner.ID, Account: "acct_b"},
		"other-subject": {ID: "other", Account: owner.Account},
	})
	for _, tc := range []struct {
		token  string
		status int
	}{
		{"renewed", http.StatusBadRequest},
		{"other-account", http.StatusNotFound},
		{"other-subject", http.StatusNotFound},
		{"invalid", http.StatusUnauthorized},
	} {
		t.Run(tc.token, func(t *testing.T) {
			// A malformed body reaches validation only after authentication and stream ownership.
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/rpc", http.NoBody)
			req.Header.Set("Authorization", "Bearer "+tc.token)
			req.Header.Set(ConnectionHeader, "test-stream")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d", rec.Code, tc.status)
			}
		})
	}
}

func TestRPCReachesStreamOwnerThroughAnotherGateway(t *testing.T) {
	st := memstore.New()
	auth := BearerTokens(map[string]server.Principal{
		"token":         {ID: "par_s", Account: "acct_s"},
		"other-account": {ID: "par_s", Account: "acct_other"},
		"other-subject": {ID: "par_other", Account: "acct_s"},
	})
	newReplica := func(name string) *Handler {
		t.Helper()
		srv, err := server.New(server.Config{Store: st})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(srv.Close)
		routing, err := NewReplicaRouting(name, "gateway-peers.data.svc.cluster.local", 8787)
		if err != nil {
			t.Fatal(err)
		}
		return NewRoutedHandler(srv, auth, routing)
	}
	owner, other := newReplica("gateway-0"), newReplica("gateway-1")
	ownerHTTP := httptest.NewServer(owner)
	defer ownerHTTP.Close()
	peer := other.routing.transport.(*http.Transport)
	peer.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != "gateway-0.gateway-peers.data.svc.cluster.local.:8787" {
			t.Errorf("unexpected owner address %q", addr)
			return nil, errors.New("unknown test peer")
		}
		return (&net.Dialer{}).DialContext(ctx, network, ownerHTTP.Listener.Addr().String())
	}
	defer peer.CloseIdleConnections()

	var switched, dropReceipt atomic.Bool
	lost := make(chan protocol.Receipt, 1)
	lb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && !switched.Load() {
			owner.ServeHTTP(w, r) // the stable Service may select a separate pod for each request
			return
		}
		if dropReceipt.CompareAndSwap(true, false) {
			recorded := httptest.NewRecorder()
			other.ServeHTTP(recorded, r)
			var env struct {
				Result protocol.Receipt
			}
			if recorded.Code != http.StatusOK || json.Unmarshal(recorded.Body.Bytes(), &env) != nil {
				t.Errorf("owner did not produce the receipt: %d %s", recorded.Code, recorded.Body)
			}
			lost <- env.Result
			http.Error(w, "lost response", http.StatusBadGateway)
			return
		}
		other.ServeHTTP(w, r)
	}))
	defer lb.Close()

	dial := func() (*client.Client, string) {
		t.Helper()
		conn, err := Dial(t.Context(), lb.URL, "token", nil)
		if err != nil {
			t.Fatal(err)
		}
		c := client.New(conn)
		t.Cleanup(func() { _ = c.Close() })
		if _, err := c.Initialize(t.Context(), protocol.InitializeRequest{ProtocolVersions: []string{"1"}}); err != nil {
			_ = c.Close()
			t.Fatalf("initialize through load balancer: %v", err)
		}
		return c, conn.(*clientConn).connID
	}

	first, oldID := dial()
	defer func() { _ = first.Close() }()
	checkRPC := func(methodPath, id, token string, want int) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, lb.URL+methodPath, strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set(ConnectionHeader, id)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != want {
			t.Fatalf("RPC status = %d, want %d", resp.StatusCode, want)
		}
	}
	checkRPC("/v1/rpc", oldID, "invalid", http.StatusUnauthorized)
	checkRPC("/v1/rpc", oldID, "other-account", http.StatusNotFound)
	checkRPC("/v1/rpc", oldID, "other-subject", http.StatusNotFound)
	checkRPC("/v1/rpc", oldID, "token", http.StatusBadRequest)
	checkRPC(OwnerRPCPath, oldID, "token", http.StatusNotFound) // a peer hop cannot itself relay

	dropReceipt.Store(true)
	if _, err := first.CreateGroup(t.Context(), "create-once", "group"); err == nil {
		t.Fatal("client received the response scheduled to be dropped")
	}
	before := <-lost
	if before.ConversationID == "" {
		t.Fatal("owner did not commit the conversation")
	}
	switched.Store(true)
	_ = first.Close()
	owner.srv.Close()
	ownerHTTP.Close()
	checkRPC("/v1/rpc", oldID, "token", http.StatusServiceUnavailable)

	second, newID := dial()
	defer func() { _ = second.Close() }()
	if oldID == newID {
		t.Fatal("reconnect reused the expired connection ID")
	}
	after, err := second.CreateGroup(t.Context(), "create-once", "group")
	if err != nil || after.ConversationID != before.ConversationID {
		t.Fatalf("retry returned conversation %q, want %q (error: %v)", after.ConversationID, before.ConversationID, err)
	}
	if _, err := second.Subscribe(t.Context(), after.ConversationID, nil); err != nil {
		t.Fatalf("subscribe after changing owners: %v", err)
	}
}
