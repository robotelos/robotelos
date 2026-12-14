// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package serve is the server SDK's one-call listener: it exposes a
// server.Server over HTTP+SSE, WebSocket and gRPC with bearer-token
// authentication. For production, put TLS and a real authenticator in front
// or call the binding packages directly.
package serve

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel/metric"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/auth"
	"github.com/robotelos/robotelos/protocol/telemetry"
	"github.com/robotelos/robotelos/protocol/transport/grpcbind"
	"github.com/robotelos/robotelos/protocol/transport/httpsse"
	"github.com/robotelos/robotelos/protocol/transport/websocket"
)

// Config says where to listen. An empty GRPCAddr disables gRPC. Use
// "127.0.0.1:0" to pick a free port.
type Config struct {
	HTTPAddr string
	GRPCAddr string
	// Auth decides who a bearer token belongs to, for all three transports. Use
	// auth.JWT for tokens from your identity provider, or auth.Chain to combine
	// providers. To let clients refresh a token on an open connection, also set
	// server.Config.Reauthenticate to Auth.Authenticate when you build the server.
	Auth auth.Authenticator
	// Identity, when set, makes every transport accept the end user's own token in the X-Auth-Identity
	// header (x-auth-identity metadata on gRPC) next to the credential in Authorization, which a gateway
	// in front takes for its own. The token must verify and belong to the same account; its claims
	// (see auth.JWTConfig.LabelClaims) become the principal's Claims. Without Identity the header is
	// ignored.
	Identity auth.Authenticator
	// Tokens is a development shortcut for Auth: a fixed map from bearer token to
	// principal. It is used only when Auth is nil.
	Tokens map[string]server.Principal
	// Ready, if set, decides GET /readyz: a nil error means ready, anything else
	// answers 503 with the error text. GET /healthz always answers 200 while the
	// process serves, so an orchestrator can tell "alive" from "ready".
	Ready func(ctx context.Context) error
	// PublicURL is the address clients use to reach the HTTP listener, for example
	// https://gateway.example.com when a proxy terminates TLS. PublicGRPCAddr is the
	// same for gRPC (host:port). When empty, the discovery document is built from
	// the request: its Host, https if the request used TLS or X-Forwarded-Proto says
	// so, and the gRPC port from the listener.
	PublicURL      string
	PublicGRPCAddr string
	// Environment (one of protocol.EnvironmentLocal, Dev, Stg, Prod) and EffectsMode
	// (protocol.EffectsSandbox or EffectsReal) are stated in the discovery document
	// when set. Empty means the server does not say. Start validates them; Handler
	// cannot return an error, so a caller of Handler checks them with
	// protocol.ValidEnvironment and protocol.ValidEffectsMode.
	Environment string
	EffectsMode string
	// AllowedOrigins lists the origins whose web pages may open a WebSocket, for example
	// "app.example.com" or "*.example.com" (see websocket.WithOriginPatterns). Empty allows only the
	// host of the endpoint itself. Start refuses a pattern that is empty, malformed or allows every
	// origin; a caller of Handler checks them with websocket.ValidateOriginPatterns.
	AllowedOrigins []string
	// SSERouting optionally routes split HTTP requests to their stream owner.
	SSERouting *httpsse.ReplicaRouting
	// Middleware, if set, wraps every route (logging, metrics, CORS, rate
	// limits). It runs before authentication.
	Middleware func(http.Handler) http.Handler
	// MeterProvider receives the metrics of the transport layer; nil selects the
	// global provider.
	MeterProvider metric.MeterProvider
	// ReadHeaderTimeout, IdleTimeout and MaxHeaderBytes bound the HTTP server.
	// Zero values select 10 s, 120 s and the net/http default. There is no write
	// timeout: streams stay open by design.
	ReadHeaderTimeout time.Duration
	IdleTimeout       time.Duration
	MaxHeaderBytes    int
}

// httpAuth is the HTTP authentication of the configuration: the credential, and the end user's token
// when an Identity authenticator is set.
func (c Config) httpAuth() func(*http.Request) (server.Principal, bool) {
	if c.Identity != nil {
		return auth.HTTPWithIdentity(c.authenticator(), c.Identity)
	}
	return auth.HTTP(c.authenticator())
}

// The channel names the server records: the transports a connection can use.
const (
	channelWebSocket = "ws"
	channelSSE       = "sse"
	channelGRPC      = "grpc"
)

// tagged records the transport on the principal and, unless an identity came with the credential, the direct
// caller class. Whatever the authenticator set is overwritten: both are the server's to say.
func tagged(transport string, f func(*http.Request) (server.Principal, bool)) func(*http.Request) (server.Principal, bool) {
	return func(r *http.Request) (server.Principal, bool) {
		p, ok := f(r)
		return stamp(p, transport), ok
	}
}

func stamp(p server.Principal, transport string) server.Principal {
	p.Channel = transport
	if p.CallerClass != auth.CallerGateway {
		p.CallerClass = auth.CallerDirect
	}
	return p
}

func (c Config) grpcAuth() grpcbind.Authenticator {
	if c.Identity != nil {
		return grpcbind.FromAuthWithIdentity(c.authenticator(), c.Identity)
	}
	return grpcbind.FromAuth(c.authenticator())
}

func (c Config) authenticator() auth.Authenticator {
	if c.Auth != nil {
		return c.Auth
	}
	return auth.Static(c.Tokens) // no tokens: nobody gets in
}

// Handler returns the whole HTTP surface of a server as one http.Handler, to
// mount in the router you already use (net/http, chi, Echo, Gin):
//
//	GET  /healthz, /readyz            liveness and readiness
//	GET  /.well-known/robotelos          the transports on offer (discovery)
//	     /v1/stream, /v1/rpc          HTTP with SSE
//	     /v1/ws                       WebSocket
//
// The routes are absolute. To serve them under a prefix, strip it
// (http.StripPrefix) and set Config.PublicURL to the full public address
// including the prefix, so the discovery document points at the right URLs.
// HTTPAddr and GRPCAddr are ignored; gRPC is not part of the handler (it needs
// its own server: use Start, or grpcbind directly). When the server drains
// (server.Drain), /readyz answers 503 and the other routes refuse new work.
func Handler(srv *server.Server, cfg Config) http.Handler {
	return newHandler(srv, cfg, func() string { return "" })
}

// counted wraps an HTTP authentication function so that a refusal is counted as
// a connection that was not accepted.
func counted(m *telemetry.Metrics, transport string, f func(*http.Request) (server.Principal, bool)) func(*http.Request) (server.Principal, bool) {
	return func(r *http.Request) (server.Principal, bool) {
		p, ok := f(r)
		if !ok {
			m.Count(r.Context(), m.Connections, 1, telemetry.KeyTransport.String(transport), telemetry.KeyResult.String("unauthenticated"))
		}
		return p, ok
	}
}

func newHandler(srv *server.Server, cfg Config, grpcPort func() string) http.Handler {
	m, _ := telemetry.New(cfg.MeterProvider)
	sse := httpsse.NewRoutedHandler(srv, counted(m, "sse", tagged(channelSSE, cfg.httpAuth())), cfg.SSERouting)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if srv.Draining() {
			http.Error(w, "draining", http.StatusServiceUnavailable)
			return
		}
		if cfg.Ready != nil {
			ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
			defer cancel()
			if err := cfg.Ready(ctx); err != nil {
				http.Error(w, "not ready: "+err.Error(), http.StatusServiceUnavailable)
				return
			}
		}
		_, _ = w.Write([]byte("ready\n"))
	})
	mux.HandleFunc("GET "+protocol.DiscoveryPath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "public, max-age=60")
		_ = json.NewEncoder(w).Encode(discovery(cfg, r, grpcPort()))
	})
	work := http.NewServeMux()
	work.Handle("/v1/stream", sse)
	work.Handle("/v1/rpc", sse)
	if cfg.SSERouting != nil {
		work.Handle(httpsse.OwnerRPCPath, sse)
	}
	work.Handle("/v1/ws", websocket.Handler(srv, counted(m, "ws", tagged(channelWebSocket, cfg.httpAuth())), websocket.WithOriginPatterns(cfg.AllowedOrigins...)))
	// New work is refused while draining; clients retry elsewhere.
	mux.Handle("/v1/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if srv.Draining() {
			w.Header().Set("Retry-After", "1")
			http.Error(w, "draining", http.StatusServiceUnavailable)
			return
		}
		work.ServeHTTP(w, r)
	}))
	var h http.Handler = mux
	if cfg.Middleware != nil {
		h = cfg.Middleware(h)
	}
	return h
}

// Listener is a running set of listeners.
type Listener struct {
	WebSocketURL string // ws://host:port/v1/ws
	SSEURL       string // http://host:port
	GRPCAddr     string // host:port, empty if gRPC is off

	srv       *server.Server
	grpcGrace time.Duration
	http      *http.Server
	grpc      *grpc.Server
	grpcConns *trackedListener
}

func newHTTPServer(h http.Handler, cfg Config) *http.Server {
	rht, idle := cfg.ReadHeaderTimeout, cfg.IdleTimeout
	if rht <= 0 {
		rht = 10 * time.Second
	}
	if idle <= 0 {
		idle = 120 * time.Second
	}
	return &http.Server{Handler: h, ReadHeaderTimeout: rht, IdleTimeout: idle, MaxHeaderBytes: cfg.MaxHeaderBytes}
}

// Start listens and serves in the background.
func Start(srv *server.Server, cfg Config) (*Listener, error) {
	if cfg.Environment != "" && !protocol.ValidEnvironment(cfg.Environment) {
		return nil, fmt.Errorf("serve: Environment %q is not one of local, dev, stg, prod", cfg.Environment)
	}
	if cfg.EffectsMode != "" && !protocol.ValidEffectsMode(cfg.EffectsMode) {
		return nil, fmt.Errorf("serve: EffectsMode %q is not one of sandbox, real", cfg.EffectsMode)
	}
	if err := websocket.ValidateOriginPatterns(cfg.AllowedOrigins); err != nil {
		return nil, fmt.Errorf("serve: %w", err)
	}
	httpLis, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", cfg.HTTPAddr)
	if err != nil {
		return nil, fmt.Errorf("listen http: %w", err)
	}
	grpcPort := ""
	handler := newHandler(srv, cfg, func() string { return grpcPort })
	l := &Listener{
		WebSocketURL: fmt.Sprintf("ws://%s/v1/ws", httpLis.Addr()),
		SSEURL:       fmt.Sprintf("http://%s", httpLis.Addr()),
		srv:          srv,
		grpcGrace:    2 * time.Second,
		http:         newHTTPServer(handler, cfg),
	}
	if cfg.GRPCAddr != "" {
		grpcLis, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", cfg.GRPCAddr)
		if err != nil {
			_ = httpLis.Close()
			return nil, fmt.Errorf("listen grpc: %w", err)
		}
		l.GRPCAddr = grpcLis.Addr().String()
		_, grpcPort, _ = net.SplitHostPort(l.GRPCAddr)
		l.grpcConns = newTrackedListener(grpcLis)
		l.grpc = grpc.NewServer(append(grpcbind.ServerOptions(srv), grpc.ConnectionTimeout(grpcConnectionTimeout))...)
		gm, _ := telemetry.New(cfg.MeterProvider)
		gauth := cfg.grpcAuth()
		grpcbind.Register(l.grpc, srv, func(md metadata.MD) (server.Principal, bool) {
			p, ok := gauth(md)
			p = stamp(p, channelGRPC)
			if !ok {
				gm.Count(context.Background(), gm.Connections, 1, telemetry.KeyTransport.String("grpc"), telemetry.KeyResult.String("unauthenticated"))
			}
			return p, ok
		})
		go func() { _ = l.grpc.Serve(l.grpcConns) }()
	}
	// Serve HTTP last: the handlers read grpcPort, which is final by now.
	go func() { _ = l.http.Serve(httpLis) }()
	return l, nil
}

// Shutdown stops the listeners gracefully. It drains the server first
// (server.Drain): /readyz turns to 503 and new connections are refused, so a
// load balancer moves on; open streams end and their clients reconnect to
// another replica, resuming from their cursor. Then it waits for in-flight
// requests and for gRPC to finish, until ctx ends; if ctx ends first the
// listeners are closed at once and ctx's error is returned. Agent work is
// not cancelled, and committed commands stay committed. It does not close the
// server.Server.
func (l *Listener) Shutdown(ctx context.Context) error {
	l.srv.Drain()
	done := make(chan struct{})
	if l.grpc != nil {
		go func() { l.grpc.GracefulStop(); close(done) }()
	} else {
		close(done)
	}
	err := l.http.Shutdown(ctx)
	if l.grpc != nil {
		// The streams ended with Drain; give gRPC a moment for the connections to
		// wind down, then close them. A client that keeps its connection open must
		// not hold the process.
		// Stop is not waited for past ctx: it waits for connections still in their handshake, which a client can hold
		// open; such a Stop is left behind in its goroutine.
		grace := time.NewTimer(l.grpcGrace)
		defer grace.Stop()
		stopped := make(chan struct{})
		forceStop := func() { go func() { l.grpc.Stop(); close(stopped) }() }
		select {
		case <-done:
		case <-grace.C:
			forceStop()
			select {
			case <-stopped:
			case <-ctx.Done():
				if err == nil {
					err = ctx.Err()
				}
			}
		case <-ctx.Done():
			forceStop()
			if err == nil {
				err = ctx.Err()
			}
		}
	}
	if err != nil {
		_ = l.http.Close()
	}
	return err
}

// Close stops the listeners at once, ending open streams, and returns within
// about half a second. It does not close the server.Server.
//
// gRPC's Stop first waits for connections still in their handshake, which a
// client can hold open, and only then closes the established ones. So Close
// gives Stop a short wait and then closes every gRPC connection itself: that
// ends the open gRPC streams and the hung handshakes, and lets Stop finish in
// the background. Close does not wait for the stream handlers to return.
func (l *Listener) Close() error {
	err := l.http.Close()
	if l.grpc == nil {
		return err
	}
	stopped := make(chan struct{})
	go func() { l.grpc.Stop(); close(stopped) }()
	wait := time.NewTimer(grpcCloseWait)
	defer wait.Stop()
	select {
	case <-stopped:
	case <-wait.C:
		l.grpcConns.closeAll()
	}
	return err
}

// grpcCloseWait is how long Close lets gRPC's Stop work before it closes the
// connections itself; well under the grace Shutdown gives gRPC.
const grpcCloseWait = 500 * time.Millisecond

// grpcConnectionTimeout bounds a gRPC connection's handshake, so a Stop left
// waiting for one ends; gRPC's default is 120 s.
const grpcConnectionTimeout = 10 * time.Second

// trackedListener remembers the connections it accepted until they close, so
// Close can end them when gRPC's Stop is stuck on a handshake.
type trackedListener struct {
	net.Listener
	mu     sync.Mutex
	conns  map[*trackedConn]struct{}
	closed bool
}

func newTrackedListener(lis net.Listener) *trackedListener {
	return &trackedListener{Listener: lis, conns: map[*trackedConn]struct{}{}}
}

func (t *trackedListener) Accept() (net.Conn, error) {
	c, err := t.Listener.Accept()
	if err != nil {
		// Unwrapped on purpose: gRPC's Serve retries an error that asserts Temporary() by type, not by errors.As.
		return nil, err //nolint:wrapcheck // see above
	}
	tc := &trackedConn{Conn: c, owner: t}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		_ = c.Close() // accepted after closeAll: its handshake fails at once
		return tc, nil
	}
	t.conns[tc] = struct{}{}
	return tc, nil
}

// closeAll closes every connection accepted so far and every later one.
func (t *trackedListener) closeAll() {
	t.mu.Lock()
	t.closed = true
	conns := make([]*trackedConn, 0, len(t.conns))
	for c := range t.conns {
		conns = append(conns, c)
	}
	t.mu.Unlock()
	for _, c := range conns {
		_ = c.Close()
	}
}

type trackedConn struct {
	net.Conn
	owner *trackedListener
	once  sync.Once
}

func (c *trackedConn) Close() error {
	c.once.Do(func() {
		c.owner.mu.Lock()
		delete(c.owner.conns, c)
		c.owner.mu.Unlock()
	})
	return c.Conn.Close()
}

// discovery builds the document for one request.
func discovery(cfg Config, r *http.Request, grpcPort string) protocol.Discovery {
	base := strings.TrimRight(cfg.PublicURL, "/")
	if base == "" {
		scheme := "http"
		if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
			scheme = "https"
		}
		base = scheme + "://" + r.Host
	}
	ws := "ws" + strings.TrimPrefix(base, "http") + "/v1/ws"
	d := protocol.Discovery{
		ProtocolVersions: []string{protocol.Version},
		Transports: []protocol.DiscoveredTransport{
			{Transport: "ws", URL: ws},
			{Transport: "sse", URL: base},
		},
		Environment: cfg.Environment,
		EffectsMode: cfg.EffectsMode,
	}
	grpcAddr := cfg.PublicGRPCAddr
	if grpcAddr == "" && grpcPort != "" {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		grpcAddr = net.JoinHostPort(host, grpcPort)
	}
	if grpcAddr != "" {
		d.Transports = append(d.Transports, protocol.DiscoveredTransport{Transport: "grpc", URL: grpcAddr})
	}
	return d
}
