// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package httpsse

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robotelos/robotelos/protocol/server"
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

type pausedSSEWriter struct {
	header    http.Header
	writes    chan string
	gate      chan struct{}
	dataGate  <-chan struct{}
	dataError error
	flushes   int
}

func (w *pausedSSEWriter) Header() http.Header { return w.header }
func (*pausedSSEWriter) WriteHeader(int)       {}
func (*pausedSSEWriter) Flush()                {}

func (w *pausedSSEWriter) FlushError() error {
	w.flushes++
	if w.flushes > 1 {
		return w.dataError
	}
	return nil
}

func (w *pausedSSEWriter) Write(p []byte) (int, error) {
	w.writes <- string(p)
	<-w.gate
	if w.dataGate != nil && strings.HasPrefix(string(p), "data:") {
		<-w.dataGate
	}
	return len(p), nil
}

func startPausedStream(t *testing.T, dataGate <-chan struct{}, dataError error) (context.Context, *pausedSSEWriter, *serverConn) {
	t.Helper()
	h := newTestHandler(t)
	streamCtx, stop := context.WithCancel(t.Context())
	t.Cleanup(stop)
	w := &pausedSSEWriter{
		header: http.Header{}, writes: make(chan string, 3), gate: make(chan struct{}),
		dataGate: dataGate, dataError: dataError,
	}
	req := httptest.NewRequestWithContext(streamCtx, http.MethodGet, "/v1/stream", http.NoBody)
	go h.ServeHTTP(w, req)
	if got := <-w.writes; !strings.HasPrefix(got, "event: connection") {
		t.Fatalf("first stream write = %q", got)
	}
	h.mu.Lock()
	var conn *serverConn
	for _, candidate := range h.conns {
		conn = candidate
	}
	h.mu.Unlock()
	if conn == nil {
		t.Fatal("stream has no connection")
	}
	return streamCtx, w, conn
}

func TestStreamSkipsQueuedPushFromCanceledGeneration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		streamCtx, w, conn := startPausedStream(t, nil, nil)
		old, retire := context.WithCancel(streamCtx)
		defer retire()
		if err := conn.Send(old, []byte(`{"push":"old"}`)); err != nil {
			t.Fatal(err)
		}
		retire()
		if err := conn.Send(streamCtx, []byte(`{"push":"current"}`)); err != nil {
			t.Fatal(err)
		}
		close(w.gate)
		if got := <-w.writes; got != "data: {\"push\":\"current\"}\n\n" {
			t.Fatalf("first data write = %q, want current generation", got)
		}
	})
}

func TestTerminalPushWaitsForItsSSEWrite(t *testing.T) {
	failed := errors.New("SSE flush failed")
	for _, flushErr := range []error{nil, failed} {
		synctest.Test(t, func(t *testing.T) {
			dataGate := make(chan struct{})
			streamCtx, w, conn := startPausedStream(t, dataGate, flushErr)
			generation, retire := context.WithCancel(streamCtx)
			defer retire()
			result := make(chan error, 1)
			go func() {
				result <- conn.SendGeneration(generation, []byte(`{"push":"resnapshot_required"}`), true)
			}()
			close(w.gate)
			got := <-w.writes
			synctest.Wait()
			select {
			case err := <-result:
				close(dataGate)
				t.Fatalf("terminal push returned before its write completed: %v", err)
			default:
			}
			close(dataGate)
			if got != "data: {\"push\":\"resnapshot_required\"}\n\n" {
				t.Fatalf("terminal write = %q", got)
			}
			if err := <-result; !errors.Is(err, flushErr) {
				t.Fatalf("terminal write result = %v, want %v", err, flushErr)
			}
		})
	}
}
