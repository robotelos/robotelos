// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package websocket

import (
	"context"
	"encoding/json"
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

	"github.com/robotelos/robotelos/protocol"
	robotelosclient "github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/transport"
)

type disconnectBlockingStore struct {
	store.Store
	entered   chan struct{}
	cancelled chan struct{}
	once      sync.Once
}

func (s *disconnectBlockingStore) View(ctx context.Context, _ string, _ func(store.Reader) error) error {
	s.once.Do(func() { close(s.entered) })
	<-ctx.Done()
	close(s.cancelled)
	return ctx.Err()
}

func TestPeerDisconnectCancelsBlockedReadAfter(t *testing.T) {
	st := &disconnectBlockingStore{
		Store: memstore.New(), entered: make(chan struct{}), cancelled: make(chan struct{}),
	}
	srv, err := server.New(server.Config{Store: st})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	h := Handler(srv, func(*http.Request) (server.Principal, bool) {
		return server.Principal{ID: "par_a", Account: "acct", Via: server.ViaDirect}, true
	}, WithKeepAlive(0, 0))
	serveDone := make(chan struct{})
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r)
		close(serveDone)
	}))
	t.Cleanup(ts.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	conn, err := Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http"), "")
	if err != nil {
		t.Fatal(err)
	}
	c := robotelosclient.New(conn)
	t.Cleanup(func() { _ = c.Close() })
	if _, err := c.Initialize(ctx, protocol.InitializeRequest{ProtocolVersions: []string{"1"}}); err != nil {
		t.Fatal(err)
	}
	readDone := make(chan error, 1)
	go func() {
		_, err := c.ReadAfter(ctx, "conv_test", protocol.Cursor{}, 1)
		readDone <- err
	}()
	select {
	case <-st.entered:
	case <-time.After(time.Second):
		t.Fatal("read_after did not reach the blocked journal read")
	}
	_ = c.Close()
	select {
	case <-st.cancelled:
	case <-time.After(time.Second):
		t.Fatal("peer disconnect did not cancel the in-flight journal read")
	}
	select {
	case err := <-readDone:
		if err == nil {
			t.Fatal("client read_after succeeded after the peer disconnected")
		}
	case <-time.After(time.Second):
		t.Fatal("client read_after did not finish after the peer disconnected")
	}
	select {
	case <-serveDone:
	case <-time.After(time.Second):
		t.Fatal("WebSocket handler did not return after the peer disconnected")
	}
}

func TestWebSocketImmediateCloseReturnsNil(t *testing.T) {
	url, _ := keepAliveRig(t, WithKeepAlive(0, 0))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	conn, err := Dial(ctx, url, "")
	if err != nil {
		t.Fatal(err)
	}
	immediate, ok := conn.(transport.ImmediateCloser)
	if !ok {
		t.Fatal("WebSocket connection does not implement ImmediateCloser")
	}
	if err := immediate.CloseNow(); err != nil {
		t.Fatalf("CloseNow on a live WebSocket: %v", err)
	}
}

type pumpGateStore struct {
	store.Store
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

type admittedCommandStore struct {
	store.Store
	entered   chan struct{}
	release   chan struct{}
	completed chan struct{}
	enterOnce sync.Once
	doneOnce  sync.Once
}

func (s *admittedCommandStore) Create(ctx context.Context, key store.ReceiptKey, conversationID string, fn func(store.Tx) error) (*store.ReceiptRecord, error) {
	if key.CommandID == "cmd_admitted" {
		s.enterOnce.Do(func() { close(s.entered) })
		select {
		case <-ctx.Done():
			s.doneOnce.Do(func() { close(s.completed) })
			return nil, ctx.Err()
		case <-s.release:
		}
	}
	result, err := s.Store.Create(ctx, key, conversationID, fn)
	if key.CommandID == "cmd_admitted" {
		s.doneOnce.Do(func() { close(s.completed) })
	}
	return result, err
}

type pumpTestAgent struct{}

func (pumpTestAgent) Reply(context.Context, []protocol.Event) (protocol.AgentTurn, error) {
	return protocol.AgentTurn{}, nil
}

func (pumpTestAgent) Resume(context.Context, []protocol.Event, protocol.ApprovalRequest, bool) (protocol.AgentTurn, error) {
	return protocol.AgentTurn{}, nil
}

func (s *pumpGateStore) View(ctx context.Context, id string, fn func(store.Reader) error) error {
	s.once.Do(func() { close(s.entered) })
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.release:
		return s.Store.View(ctx, id, fn)
	}
}

type websocketPumpRig struct {
	conn            transport.Conn
	gate            *pumpGateStore
	done            chan struct{}
	maxMessageBytes int
}

func newWebSocketPumpRig(t *testing.T) *websocketPumpRig {
	t.Helper()
	gate := &pumpGateStore{Store: memstore.New(), entered: make(chan struct{}), release: make(chan struct{})}
	srv, err := server.New(server.Config{Store: gate})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	h := Handler(srv, func(*http.Request) (server.Principal, bool) {
		return server.Principal{ID: "par_a", Account: "acct", Via: server.ViaDirect}, true
	}, WithKeepAlive(0, 0))
	done := make(chan struct{})
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r)
		close(done)
	}))
	t.Cleanup(ts.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	conn, err := Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http"), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return &websocketPumpRig{conn: conn, gate: gate, done: done, maxMessageBytes: srv.Limits().MaxMessageBytes}
}

func (r *websocketPumpRig) send(t *testing.T, id, op string, body any) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := json.Marshal(protocol.Request{ID: id, Op: op, Body: raw})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.conn.Send(t.Context(), msg); err != nil {
		t.Fatalf("send %s: %v", id, err)
	}
}

func (r *websocketPumpRig) responseID(t *testing.T) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	raw, err := r.conn.Recv(ctx)
	if err != nil {
		t.Fatalf("receive response: %v", err)
	}
	var response struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return response.ID
}

func (r *websocketPumpRig) blockFirstRead(t *testing.T) {
	t.Helper()
	r.send(t, "init", protocol.OpInitialize, protocol.InitializeRequest{ProtocolVersions: []string{"1"}})
	if got := r.responseID(t); got != "init" {
		t.Fatalf("initialize response id = %q, want init", got)
	}
	r.send(t, "blocked", protocol.OpReadAfter, protocol.ReadAfterRequest{ConversationID: "conv_test"})
	select {
	case <-r.gate.entered:
	case <-time.After(time.Second):
		t.Fatal("first request did not reach the gated store read")
	}
}

func TestWebSocketPumpPreservesPipelinedRequestOrder(t *testing.T) {
	r := newWebSocketPumpRig(t)
	r.blockFirstRead(t)
	r.send(t, "second", protocol.OpGetReceipt, protocol.GetReceiptRequest{Command: protocol.Command{CommandID: "second"}})
	r.send(t, "third", protocol.OpGetReceipt, protocol.GetReceiptRequest{Command: protocol.Command{CommandID: "third"}})
	close(r.gate.release)
	for _, want := range []string{"blocked", "second", "third"} {
		if got := r.responseID(t); got != want {
			t.Fatalf("response id = %q, want %q", got, want)
		}
	}
	_ = r.conn.Close()
	select {
	case <-r.done:
	case <-time.After(time.Second):
		t.Fatal("WebSocket session did not finish after close")
	}
}

func TestWebSocketPumpClosesOnInputCountOverflow(t *testing.T) {
	r := newWebSocketPumpRig(t)
	r.blockFirstRead(t)
	for i := range 65 { // session queue depth is 64 requests
		raw, err := json.Marshal(protocol.Request{ID: fmt.Sprintf("queued-%d", i), Op: protocol.OpGetReceipt, Body: json.RawMessage(`{"command":{"command_id":"c"}}`)})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.conn.Send(t.Context(), raw); err != nil {
			break // the pump closes the connection after it observes the overflow
		}
	}
	select {
	case <-r.done:
	case <-time.After(5 * time.Second):
		t.Fatal("session did not close after input count overflow")
	}
}

func TestWebSocketPumpClosesOnInputByteOverflow(t *testing.T) {
	r := newWebSocketPumpRig(t)
	r.blockFirstRead(t)
	frame := func(id string) []byte {
		paddingBytes := r.maxMessageBytes*3/4 - 512
		if paddingBytes < 0 {
			t.Fatalf("MaxMessageBytes is too small for the test: %d", r.maxMessageBytes)
		}
		padding := strings.Repeat("x", paddingBytes)
		raw, err := json.Marshal(map[string]any{
			"id": id, "op": protocol.OpGetReceipt,
			"body":    map[string]any{"command": map[string]string{"command_id": "c"}},
			"padding": padding,
		})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	first := frame("large-one")
	second := frame("large-two")
	if len(first) >= r.maxMessageBytes || len(second) >= r.maxMessageBytes || len(first)+len(second) <= r.maxMessageBytes {
		t.Fatalf("test messages do not cross the byte budget: first=%d second=%d budget=%d", len(first), len(second), r.maxMessageBytes)
	}
	if err := r.conn.Send(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	_ = r.conn.Send(t.Context(), second) // may fail when the pump closes at the budget boundary
	select {
	case <-r.done:
	case <-time.After(5 * time.Second):
		t.Fatal("session did not close after input byte overflow")
	}
}

func TestWebSocketDisconnectCommitsAdmittedCommandAndDiscardsQueuedCommand(t *testing.T) {
	base := memstore.New()
	st := &admittedCommandStore{
		Store: base, entered: make(chan struct{}), release: make(chan struct{}), completed: make(chan struct{}),
	}
	principal := server.Principal{ID: "par_ws", Account: "acct_ws", Display: "WebSocket", Via: server.ViaDirect}
	srv, err := server.New(server.Config{
		Store: st, Workers: -1,
		Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: pumpTestAgent{}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	h := Handler(srv, func(*http.Request) (server.Principal, bool) { return principal, true }, WithKeepAlive(0, 0))
	serveDone := make(chan struct{})
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r)
		close(serveDone)
	}))
	t.Cleanup(ts.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	conn, err := Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http"), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	send := func(id, op string, body any) {
		t.Helper()
		bodyJSON, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		msg, err := json.Marshal(protocol.Request{ID: id, Op: op, Body: bodyJSON})
		if err != nil {
			t.Fatal(err)
		}
		if err := conn.Send(ctx, msg); err != nil {
			t.Fatalf("send %s: %v", id, err)
		}
	}
	responseID := func() string {
		t.Helper()
		readCtx, readCancel := context.WithTimeout(ctx, time.Second)
		defer readCancel()
		raw, err := conn.Recv(readCtx)
		if err != nil {
			t.Fatalf("receive response: %v", err)
		}
		var env protocol.Envelope
		if err := json.Unmarshal(raw, &env); err != nil {
			t.Fatal(err)
		}
		return env.ID
	}
	send("init", protocol.OpInitialize, protocol.InitializeRequest{ProtocolVersions: []string{"1"}})
	if got := responseID(); got != "init" {
		t.Fatalf("initialize response id = %q, want init", got)
	}
	admitted := protocol.Command{
		CommandID: "cmd_admitted", Type: protocol.CmdCreateConversation,
		Content: json.RawMessage(`{"kind":"direct","participants":[{"agent_id":"mock"}]}`),
	}
	queued := protocol.Command{
		CommandID: "cmd_discarded", Type: protocol.CmdCreateConversation,
		Content: json.RawMessage(`{"kind":"direct","participants":[{"agent_id":"mock"}]}`),
	}
	send("admitted", protocol.OpCommand, admitted)
	select {
	case <-st.entered:
	case <-time.After(time.Second):
		t.Fatal("durable command did not reach its gated transaction")
	}
	send("queued", protocol.OpCommand, queued)
	for i := range 64 {
		bodyJSON, err := json.Marshal(protocol.GetReceiptRequest{Command: protocol.Command{CommandID: fmt.Sprintf("unused-%d", i)}})
		if err != nil {
			t.Fatal(err)
		}
		msg, err := json.Marshal(protocol.Request{ID: fmt.Sprintf("filler-%d", i), Op: protocol.OpGetReceipt, Body: bodyJSON})
		if err != nil {
			t.Fatal(err)
		}
		if err := conn.Send(ctx, msg); err != nil {
			break
		}
	}
	// The read pump closes on the 65th queued frame while the admitted command
	// is still blocked in its transaction. The first queued create must remain
	// undispatched when the main request loop resumes.
	if _, err := conn.Recv(ctx); err == nil {
		t.Fatal("expected the input overflow to close the WebSocket")
	}
	close(st.release)
	select {
	case <-st.completed:
	case <-time.After(time.Second):
		t.Fatal("admitted command did not finish after the client disconnected")
	}
	select {
	case <-serveDone:
	case <-time.After(time.Second):
		t.Fatal("WebSocket session did not finish after the command completed")
	}
	if _, ok, err := base.Receipt(store.WithAccount(ctx, principal.Account), store.ReceiptKey{Sender: principal.ID, CommandID: "cmd_discarded"}); err != nil {
		t.Fatalf("look up discarded command receipt: %v", err)
	} else if ok {
		t.Fatal("command that remained in the closed session queue created a receipt")
	}

	reconnected, err := Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http"), "")
	if err != nil {
		t.Fatal(err)
	}
	client := robotelosclient.New(reconnected)
	t.Cleanup(func() { _ = client.Close() })
	if _, err := client.Initialize(ctx, protocol.InitializeRequest{ProtocolVersions: []string{"1"}}); err != nil {
		t.Fatalf("initialize after reconnect: %v", err)
	}
	receipt, err := client.GetReceipt(ctx, admitted)
	if err != nil {
		t.Fatalf("recover admitted command receipt after reconnect: %v", err)
	}
	if receipt.Disposition != protocol.Accepted || receipt.ConversationID == "" {
		t.Fatalf("recovered receipt = %+v, want accepted create receipt", receipt)
	}
}

// keepAliveRig serves the handler and reports when a connection's handler has returned.
func keepAliveRig(t *testing.T, opts ...Option) (url string, ended chan struct{}) {
	t.Helper()
	srv, err := server.New(server.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	h := Handler(srv, func(*http.Request) (server.Principal, bool) {
		return server.Principal{ID: "par_k", Account: "acct_k", Display: "K", Via: server.ViaDirect}, true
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
