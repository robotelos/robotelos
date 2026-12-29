// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package httpsse binds the message layer to HTTP and Server-Sent Events:
// a client opens GET /v1/stream (pushes arrive as SSE) and sends each request
// as POST /v1/rpc, whose body is the response (proposal section 12.3).
package httpsse

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/auth"
	"github.com/robotelos/robotelos/protocol/transport"
)

// ConnectionHeader names the connection a POST belongs to.
const ConnectionHeader = "Robotelos-Connection"

// Authenticator maps an HTTP request to a principal. A false result yields 401.
type Authenticator func(r *http.Request) (server.Principal, bool)

// BearerTokens authenticates by a static map from bearer token to principal.
func BearerTokens(tokens map[string]server.Principal) Authenticator {
	return func(r *http.Request) (server.Principal, bool) {
		const prefix = "Bearer "
		h := r.Header.Get("Authorization")
		if len(h) <= len(prefix) || h[:len(prefix)] != prefix {
			return server.Principal{}, false
		}
		p, ok := tokens[h[len(prefix):]]
		return auth.Direct(p), ok
	}
}

// Handler serves the HTTP+SSE binding of a RoboCoP server.
type Handler struct {
	srv  *server.Server
	auth Authenticator
	mux  *http.ServeMux

	routing *ReplicaRouting

	mu    sync.Mutex
	conns map[string]*serverConn

	// streamMaxAge, when positive, ends every SSE stream after that long. The
	// client reconnects and resumes from its cursor. This keeps proxies and load
	// balancers from holding connections forever and exercises resume constantly.
	streamMaxAge time.Duration

	// pingEvery is how often an idle stream gets a comment line, and writeTimeout how
	// long one write to the client may take. A client whose TCP connection lives but
	// that no longer reads would otherwise block the stream, and with it the delivery
	// to that session, for ever.
	pingEvery, writeTimeout time.Duration
}

// Defaults of the stream's ping and write limit.
const (
	DefaultPingInterval = 15 * time.Second
	DefaultWriteTimeout = 10 * time.Second
	maxPendingRPCs      = 64
)

// SetKeepAlive sets the interval of the idle ping and the limit for one write to the
// client; zero or less selects the default. Call it before serving.
func (h *Handler) SetKeepAlive(pingEvery, writeTimeout time.Duration) {
	h.pingEvery, h.writeTimeout = pingEvery, writeTimeout
}

// SetStreamMaxAge makes the server close each SSE stream after d (0 disables).
// Call it before serving.
func (h *Handler) SetStreamMaxAge(d time.Duration) { h.streamMaxAge = d }

// NewHandler returns the binding's http.Handler.
func NewHandler(srv *server.Server, auth Authenticator) *Handler {
	return NewRoutedHandler(srv, auth, nil)
}

// NewRoutedHandler serves an SSE binding with optional gateway owner routing.
func NewRoutedHandler(srv *server.Server, auth Authenticator, routing *ReplicaRouting) *Handler {
	h := &Handler{
		srv: srv, auth: auth, routing: routing, mux: http.NewServeMux(), conns: map[string]*serverConn{},
		pingEvery: DefaultPingInterval, writeTimeout: DefaultWriteTimeout,
	}
	h.mux.HandleFunc("GET /v1/stream", h.stream)
	h.mux.HandleFunc("POST /v1/rpc", h.rpc)
	if routing != nil {
		h.mux.HandleFunc("POST "+OwnerRPCPath, h.rpc)
	}
	return h
}

// ServeHTTP implements http.Handler.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) { h.mux.ServeHTTP(w, r) }

func (h *Handler) httpError(w http.ResponseWriter, message string, status int) {
	h.setWriteDeadline(w)
	http.Error(w, message, status)
}

// serverConn adapts one SSE stream plus its POSTs to transport.Conn.
type serverConn struct {
	principal server.Principal
	in        chan []byte
	out       chan streamPush
	done      chan struct{}
	once      sync.Once

	mu      sync.Mutex
	pending map[string]*pendingRPC
	reading int
}

var _ transport.RequestAdmission = (*serverConn)(nil)

type pendingRPC struct {
	waiter            chan []byte
	ctx               context.Context
	responseDelivered bool
}

type streamPush struct {
	ctx     context.Context
	body    []byte
	written chan error // only set for a terminal push
}

func newServerConn(p server.Principal) *serverConn {
	return &serverConn{
		principal: p,
		in:        make(chan []byte, 64),
		out:       make(chan streamPush, 256),
		done:      make(chan struct{}),
		pending:   map[string]*pendingRPC{},
	}
}

// Send routes a response to the POST waiting for it and everything else to the stream.
func (c *serverConn) Send(ctx context.Context, msg []byte) error {
	return c.SendGeneration(ctx, msg, false)
}

// SendGeneration implements transport.GenerationSender.
func (c *serverConn) SendGeneration(ctx context.Context, msg []byte, terminal bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var env protocol.Envelope
	if json.Unmarshal(msg, &env) == nil && env.Kind() == "response" {
		c.mu.Lock()
		request := c.pending[env.ID]
		var waiter chan []byte
		if request != nil {
			if request.waiter == nil {
				delete(c.pending, env.ID)
			} else if !request.responseDelivered {
				request.responseDelivered = true
				waiter = request.waiter
			}
		}
		c.mu.Unlock()
		if env.ID != "" && waiter != nil {
			waiter <- append([]byte(nil), msg...)
		}
		// A response has exactly one route: the POST waiting for its id. If that
		// POST was canceled, dropping its now-unobserved response must not leak
		// it into the independent server-push SSE stream.
		return nil
	}
	push := streamPush{ctx: ctx, body: append([]byte(nil), msg...)}
	if terminal {
		push.written = make(chan error, 1)
	}
	select {
	case c.out <- push:
	case <-c.done:
		return transport.ErrClosed
	case <-ctx.Done():
		return ctx.Err()
	}
	if !terminal {
		return nil
	}
	var stopped error
	select {
	case err := <-push.written:
		return err
	case <-c.done:
		stopped = transport.ErrClosed
	case <-ctx.Done():
		stopped = ctx.Err()
	}
	// A failed write can publish its result and immediately close the stream.
	// Prefer a completed result to the accompanying shutdown.
	select {
	case err := <-push.written:
		return err
	default:
		return stopped
	}
}

// AdmitRequest is the linearization point for connection-scoped request side
// effects. It observes context cancellation directly, even if the HTTP handler
// has not yet run its cancellation cleanup.
func (c *serverConn) AdmitRequest(id string) bool {
	c.mu.Lock()
	request := c.pending[id]
	active := request != nil && request.waiter != nil && (request.ctx == nil || request.ctx.Err() == nil)
	c.mu.Unlock()
	return active
}

// reserveRPCRead caps aggregate POST work per connection before reading any
// caller-controlled bytes. The reservation transfers to pending when the
// request has been parsed and admitted to the session queue.
func (c *serverConn) reserveRPCRead() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.pending)+c.reading >= maxPendingRPCs {
		return false
	}
	c.reading++
	return true
}

func (c *serverConn) releaseRPCRead() {
	c.mu.Lock()
	if c.reading > 0 {
		c.reading--
	}
	c.mu.Unlock()
}

func (c *serverConn) finishRPC(id string, request *pendingRPC) {
	c.mu.Lock()
	if c.pending[id] == request {
		delete(c.pending, id)
	}
	c.mu.Unlock()
}

func (c *serverConn) abandonRPC(id string, request *pendingRPC) {
	c.mu.Lock()
	if c.pending[id] == request {
		if request.responseDelivered {
			delete(c.pending, id)
		} else {
			// Reserve the ID and capacity until its late response arrives, so a
			// retry cannot receive the abandoned request's response.
			request.waiter = nil
		}
	}
	c.mu.Unlock()
}

func (c *serverConn) Recv(ctx context.Context) ([]byte, error) {
	select {
	case m := <-c.in:
		return m, nil
	case <-c.done:
		return nil, transport.ErrClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (c *serverConn) Close() error {
	c.once.Do(func() { close(c.done) })
	return nil
}

func (h *Handler) stream(w http.ResponseWriter, r *http.Request) {
	p, ok := h.auth(r)
	if !ok {
		h.httpError(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	_, ok = w.(http.Flusher)
	if !ok {
		h.httpError(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	conn := newServerConn(p)
	id := protocol.NewID("cn")
	if h.routing != nil {
		id = h.routing.owner + "." + id
	}
	h.mu.Lock()
	h.conns[id] = conn
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.conns, id)
		h.mu.Unlock()
		_ = conn.Close()
	}()

	// write sends one chunk within the write limit. A client that stopped reading makes
	// it fail, and the stream ends; the client reconnects and resumes from its cursor.
	rc := http.NewResponseController(w)
	write := func(format string, args ...any) error {
		if h.writeTimeout > 0 {
			_ = rc.SetWriteDeadline(time.Now().Add(h.writeTimeout)) // not every writer supports it
		}
		if _, err := fmt.Fprintf(w, format, args...); err != nil {
			return err
		}
		if err := rc.Flush(); err != nil {
			return fmt.Errorf("flush stream: %w", err)
		}
		return nil
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	if write("event: connection\ndata: {\"connection_id\":%q}\n\n", id) != nil {
		return
	}

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go func() {
		_ = h.srv.Serve(server.WithTrace(server.WithTransport(ctx, "sse"), r.Header.Get("traceparent"), r.Header.Get("tracestate")), conn, p)
		cancel()
	}()

	ping := time.NewTicker(h.pingEvery)
	defer ping.Stop()
	var rotate <-chan time.Time
	if h.streamMaxAge > 0 {
		t := time.NewTimer(h.streamMaxAge)
		defer t.Stop()
		rotate = t.C
	}
	for {
		select {
		case push := <-conn.out:
			if push.ctx.Err() != nil {
				continue
			}
			err := write("data: %s\n\n", push.body)
			if push.written != nil {
				push.written <- err
			}
			if err != nil {
				return
			}
		case <-ping.C:
			if write(": ping\n\n") != nil {
				return
			}
		case <-rotate:
			return
		case <-ctx.Done():
			return
		case <-conn.done:
			return
		}
	}
}

func (h *Handler) rpc(w http.ResponseWriter, r *http.Request) {
	p, ok := h.auth(r)
	if !ok {
		h.httpError(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	id := r.Header.Get(ConnectionHeader)
	var owner string
	if h.routing != nil {
		var valid bool
		owner, valid = h.routing.destination(id)
		if !valid || (r.URL.Path == OwnerRPCPath && owner != h.routing.owner) {
			h.httpError(w, "unknown connection", http.StatusNotFound)
			return
		}
	}
	var conn *serverConn
	remote := h.routing != nil && owner != h.routing.owner
	if !remote {
		h.mu.Lock()
		conn = h.conns[id]
		h.mu.Unlock()
		if conn == nil || !conn.principal.SameIdentity(p) {
			h.httpError(w, "unknown connection", http.StatusNotFound)
			return
		}
		if !conn.reserveRPCRead() {
			h.httpError(w, "too many requests in flight", http.StatusTooManyRequests)
			return
		}
	}
	if remote {
		select {
		case h.routing.inFlight <- struct{}{}:
			defer func() { <-h.routing.inFlight }()
		default:
			h.httpError(w, "gateway route busy", http.StatusServiceUnavailable)
			return
		}
		writer := http.NewResponseController(w)
		_ = writer.SetReadDeadline(time.Now().Add(DefaultWriteTimeout))
		defer func() { _ = writer.SetReadDeadline(time.Time{}) }()
	}
	readReserved := !remote
	defer func() {
		if readReserved {
			conn.releaseRPCRead()
		}
	}()
	maxBytes := h.srv.Limits().MaxMessageBytes
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, int64(maxBytes)))
	if err != nil {
		h.httpError(w, "message too large or unreadable", http.StatusRequestEntityTooLarge)
		return
	}
	if remote {
		h.routing.relay(w, r, owner, body)
		return
	}
	var env protocol.Envelope
	if json.Unmarshal(body, &env) != nil || env.ID == "" {
		h.httpError(w, "malformed request", http.StatusBadRequest)
		return
	}
	// The header is a default for a request that has no traceparent of its own. The envelope
	// keeps its baggage; baggage is never read from a header.
	if tp := r.Header.Get("traceparent"); tp != "" && (env.Trace == nil || env.Trace.Traceparent == "") {
		env.Trace = server.MergeTrace(env.Trace, &protocol.Trace{Traceparent: tp, Tracestate: r.Header.Get("tracestate")})
		if b, err := json.Marshal(env); err == nil {
			body = b
		}
	}
	if len(body) > maxBytes {
		h.httpError(w, "message too large after trace propagation", http.StatusRequestEntityTooLarge)
		return
	}
	ch := make(chan []byte, 1)
	conn.mu.Lock()
	conn.reading--
	readReserved = false
	if _, exists := conn.pending[env.ID]; exists {
		conn.mu.Unlock()
		h.httpError(w, "request id already in flight", http.StatusConflict)
		return
	}
	if len(conn.pending) >= maxPendingRPCs {
		conn.mu.Unlock()
		h.httpError(w, "too many requests in flight", http.StatusTooManyRequests)
		return
	}
	request := &pendingRPC{waiter: ch, ctx: r.Context()}
	conn.pending[env.ID] = request
	conn.mu.Unlock()
	dropBeforeEnqueue := func() {
		conn.mu.Lock()
		if conn.pending[env.ID] == request {
			delete(conn.pending, env.ID)
		}
		conn.mu.Unlock()
	}
	select {
	case conn.in <- body:
	case <-conn.done:
		dropBeforeEnqueue()
		h.httpError(w, "connection closed", http.StatusGone)
		return
	case <-r.Context().Done():
		dropBeforeEnqueue()
		return
	}
	select {
	case resp := <-ch:
		defer conn.finishRPC(env.ID, request)
		w.Header().Set("Content-Type", "application/json")
		h.setWriteDeadline(w)
		_, _ = w.Write(resp)
	case <-conn.done:
		conn.finishRPC(env.ID, request)
		h.httpError(w, "connection closed", http.StatusGone)
	case <-r.Context().Done():
		conn.abandonRPC(env.ID, request)
	}
}

func (h *Handler) setWriteDeadline(w http.ResponseWriter) {
	if h.writeTimeout > 0 {
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(h.writeTimeout))
	}
}

// readEvents parses an SSE stream, calling fn with each event name and data.
func readEvents(r io.Reader, fn func(event, data string) bool) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	var event, data string
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if data != "" && !fn(event, data) {
				return nil
			}
			event, data = "", ""
		case line[0] == ':':
		case len(line) > 6 && line[:6] == "event:":
			event = trimSpace(line[6:])
		case len(line) > 5 && line[:5] == "data:":
			if data != "" {
				data += "\n"
			}
			data += trimSpace(line[5:])
		}
	}
	return sc.Err()
}

func trimSpace(s string) string {
	if s != "" && s[0] == ' ' {
		return s[1:]
	}
	return s
}
