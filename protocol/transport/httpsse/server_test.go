// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package httpsse

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/memstore"
)

type gatedBody struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
	data    []byte
}

func (b *gatedBody) Read(p []byte) (int, error) {
	b.once.Do(func() { close(b.started) })
	<-b.release
	if len(b.data) == 0 {
		return 0, io.EOF
	}
	n := copy(p, b.data)
	b.data = b.data[n:]
	return n, nil
}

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
		return server.Principal{ID: "par_s", Account: "acct_s", Display: "S", Via: server.ViaDirect}, true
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
	owner := server.Principal{ID: "subject", Account: "acct_a", Via: server.ViaDirect}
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

func TestCanceledPOSTResponseIsNotSentToSSEStream(t *testing.T) {
	c := newServerConn(server.Principal{ID: "par_s", Account: "acct_s", Via: server.ViaDirect})
	// The POST handler retains the ID reservation, but clears the waiter after
	// the caller disconnects so a retry cannot receive this stale response.
	c.pending["req_1"] = &pendingRPC{}

	if err := c.Send(t.Context(), []byte(`{"id":"req_1","ok":true}`)); err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	if got := len(c.out); got != 0 {
		t.Fatalf("canceled POST response was queued on the SSE stream; queue len = %d", got)
	}
	if _, ok := c.pending["req_1"]; ok {
		t.Fatal("response did not release the canceled request ID reservation")
	}
}

func TestResponseWithoutIDIsNotSentToSSEStream(t *testing.T) {
	c := newServerConn(server.Principal{ID: "par_s", Account: "acct_s", Via: server.ViaDirect})
	if err := c.Send(t.Context(), []byte(`{"ok":false}`)); err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	if got := len(c.out); got != 0 {
		t.Fatalf("response without an ID was queued on the SSE stream; queue len = %d", got)
	}
}

func TestRPCRejectsTraceInjectionOverMessageLimit(t *testing.T) {
	h := newTestHandler(t)
	p := server.Principal{ID: "par_s", Account: "acct_s", Via: server.ViaDirect}
	c := newServerConn(p)
	h.conns["cn_s"] = c
	maxMessageBytes := h.srv.Limits().MaxMessageBytes
	const prefix = `{"id":"req_large","op":"test","body":"`
	const suffix = `"}`
	body := prefix + strings.Repeat("x", maxMessageBytes-len(prefix)-len(suffix)) + suffix
	if len(body) != maxMessageBytes {
		t.Fatalf("test body length = %d, want %d", len(body), maxMessageBytes)
	}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/rpc", strings.NewReader(body))
	r.Header.Set(ConnectionHeader, "cn_s")
	r.Header.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		h.rpc(w, r)
		close(done)
	}()
	select {
	case <-done:
	case <-c.in:
		// Complete the flawed path so the test fails promptly instead of leaving
		// a handler blocked waiting for the response.
		_ = c.Send(t.Context(), []byte(`{"id":"req_large","ok":true}`))
		<-done
	case <-time.After(time.Second):
		t.Fatal("RPC handler did not return")
	}
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("RPC status = %d, want %d", w.Code, http.StatusRequestEntityTooLarge)
	}
	if len(c.in) != 0 {
		t.Fatalf("oversized post-trace request entered the session queue: %d", len(c.in))
	}
}

func TestRPCRejectsReservedRequestID(t *testing.T) {
	h := newTestHandler(t)
	p := server.Principal{ID: "par_s", Account: "acct_s", Via: server.ViaDirect}
	c := newServerConn(p)
	c.pending["req_1"] = &pendingRPC{} // canceled POST, response not observed yet
	h.conns["cn_s"] = c
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/rpc", strings.NewReader(`{"id":"req_1","op":"test"}`))
	r.Header.Set(ConnectionHeader, "cn_s")
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		h.rpc(w, r)
		close(done)
	}()
	select {
	case <-done:
	case <-c.in:
		cancel()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("RPC handler did not return after cancellation")
		}
	case <-time.After(time.Second):
		t.Fatal("RPC handler did not return")
	}
	if w.Code != http.StatusConflict {
		t.Fatalf("RPC status = %d, want %d", w.Code, http.StatusConflict)
	}
	if len(c.in) != 0 {
		t.Fatalf("request with a reserved ID entered the session queue: %d", len(c.in))
	}
}

func TestRPCRejectsTooManyInFlightRequests(t *testing.T) {
	h := newTestHandler(t)
	p := server.Principal{ID: "par_s", Account: "acct_s", Via: server.ViaDirect}
	c := newServerConn(p)
	for i := range maxPendingRPCs {
		c.pending[fmt.Sprintf("req_%d", i)] = &pendingRPC{}
	}
	h.conns["cn_s"] = c
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/rpc", strings.NewReader(`{"id":"req_new","op":"test"}`))
	r.Header.Set(ConnectionHeader, "cn_s")
	w := httptest.NewRecorder()
	h.rpc(w, r)
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("RPC status = %d, want %d", w.Code, http.StatusTooManyRequests)
	}
	if len(c.in) != 0 {
		t.Fatalf("request entered the session queue at pending cap: %d", len(c.in))
	}
}

func TestRPCRejectsAtPendingCapBeforeReadingBody(t *testing.T) {
	h := newTestHandler(t)
	p := server.Principal{ID: "par_s", Account: "acct_s", Via: server.ViaDirect}
	c := newServerConn(p)
	for i := range maxPendingRPCs {
		c.pending[fmt.Sprintf("req_%d", i)] = &pendingRPC{}
	}
	h.conns["cn_s"] = c
	body := &gatedBody{started: make(chan struct{}), release: make(chan struct{}), data: []byte(`{"id":"req_new","op":"test"}`)}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/rpc", http.NoBody)
	r.Body = io.NopCloser(body)
	r.Header.Set(ConnectionHeader, "cn_s")
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		h.rpc(w, r)
		close(done)
	}()
	select {
	case <-done:
	case <-body.started:
		close(body.release)
		<-done
	case <-time.After(time.Second):
		t.Fatal("RPC handler neither rejected the request nor started reading its body")
	}
	select {
	case <-body.started:
		t.Fatal("RPC body was read after the connection reached its in-flight request cap")
	default:
	}
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("RPC status = %d, want %d", w.Code, http.StatusTooManyRequests)
	}
}

func TestRPCResponseWriteUsesConfiguredDeadline(t *testing.T) {
	h := newTestHandler(t)
	p := server.Principal{ID: "par_s", Account: "acct_s", Via: server.ViaDirect}
	c := newServerConn(p)
	h.conns["cn_s"] = c
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/rpc", strings.NewReader(`{"id":"req_1","op":"test"}`))
	r.Header.Set(ConnectionHeader, "cn_s")
	w := &stalledWriter{header: http.Header{}, okWrites: 0}
	done := make(chan struct{})
	start := time.Now()
	go func() {
		h.rpc(w, r)
		close(done)
	}()
	select {
	case <-c.in:
	case <-time.After(time.Second):
		t.Fatal("RPC was not queued")
	}
	if err := c.Send(t.Context(), []byte(`{"id":"req_1","ok":true}`)); err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("RPC response write did not honor its configured deadline")
	}
	w.mu.Lock()
	deadlines := w.deadlns
	w.mu.Unlock()
	if deadlines != 1 {
		t.Fatalf("SetWriteDeadline called %d times, want 1", deadlines)
	}
	if elapsed := time.Since(start); elapsed < 100*time.Millisecond || elapsed > time.Second {
		t.Fatalf("RPC response write returned in %v, want the 100ms configured deadline", elapsed)
	}
}

func TestRPCSlotRemainsReservedDuringResponseWrite(t *testing.T) {
	h := newTestHandler(t)
	h.SetKeepAlive(30*time.Millisecond, time.Second)
	p := server.Principal{ID: "par_s", Account: "acct_s", Via: server.ViaDirect}
	c := newServerConn(p)
	for i := range maxPendingRPCs - 1 {
		c.pending[fmt.Sprintf("req_%d", i)] = &pendingRPC{}
	}
	h.conns["cn_s"] = c
	first := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/rpc", strings.NewReader(`{"id":"req_first","op":"test"}`))
	first.Header.Set(ConnectionHeader, "cn_s")
	w := &stalledWriter{header: http.Header{}, okWrites: 0}
	firstDone := make(chan struct{})
	go func() {
		h.rpc(w, first)
		close(firstDone)
	}()
	select {
	case <-c.in:
	case <-time.After(time.Second):
		t.Fatal("first RPC was not queued")
	}
	if err := c.Send(t.Context(), []byte(`{"id":"req_first","ok":true}`)); err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	body := &gatedBody{started: make(chan struct{}), release: make(chan struct{}), data: []byte(`{"id":"req_second","op":"test"}`)}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	second := httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/rpc", http.NoBody)
	second.Body = io.NopCloser(body)
	second.Header.Set(ConnectionHeader, "cn_s")
	w2 := httptest.NewRecorder()
	secondDone := make(chan struct{})
	go func() {
		h.rpc(w2, second)
		close(secondDone)
	}()
	select {
	case <-secondDone:
	case <-body.started:
		close(body.release)
		cancel()
		<-secondDone
	case <-time.After(time.Second):
		t.Fatal("second RPC handler did not return or start reading")
	}
	select {
	case <-body.started:
		t.Fatal("response write released its in-flight slot before the write completed")
	default:
	}
	if w2.Code != http.StatusTooManyRequests {
		t.Fatalf("second RPC status = %d, want %d", w2.Code, http.StatusTooManyRequests)
	}
	select {
	case <-firstDone:
	case <-time.After(2 * time.Second):
		t.Fatal("first RPC response write did not finish under its deadline")
	}
}

func TestCanceledPOSTKeepsRequestIDReservedUntilResponse(t *testing.T) {
	h := newTestHandler(t)
	p := server.Principal{ID: "par_s", Account: "acct_s", Via: server.ViaDirect}
	c := newServerConn(p)
	h.conns["cn_s"] = c
	ctx, cancel := context.WithCancel(t.Context())
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/rpc", strings.NewReader(`{"id":"req_1","op":"test"}`))
	r.Header.Set(ConnectionHeader, "cn_s")
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		h.rpc(w, r)
		close(done)
	}()
	select {
	case <-c.in: // request is admitted to the session before caller cancellation
	case <-time.After(time.Second):
		cancel()
		t.Fatal("RPC request was not admitted")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("canceled RPC handler did not return")
	}
	c.mu.Lock()
	request, exists := c.pending["req_1"]
	c.mu.Unlock()
	if !exists || request == nil || request.waiter != nil {
		t.Fatalf("canceled request reservation = (%v, %+v), want present with nil waiter", exists, request)
	}
	if err := c.Send(t.Context(), []byte(`{"id":"req_1","ok":true}`)); err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	if got := len(c.out); got != 0 {
		t.Fatalf("late response was queued on SSE stream; queue len = %d", got)
	}
}

func TestAdmitRequestObservesPOSTContextCancellation(t *testing.T) {
	c := newServerConn(server.Principal{ID: "par_s", Account: "acct_s", Via: server.ViaDirect})
	ctx, cancel := context.WithCancel(t.Context())
	c.pending["req_1"] = &pendingRPC{waiter: make(chan []byte, 1), ctx: ctx}
	if !c.AdmitRequest("req_1") {
		t.Fatal("AdmitRequest rejected an active POST")
	}
	cancel()
	if c.AdmitRequest("req_1") {
		t.Fatal("AdmitRequest accepted an already-canceled POST")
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
