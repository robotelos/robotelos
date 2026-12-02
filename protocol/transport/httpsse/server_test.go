// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package httpsse

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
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
