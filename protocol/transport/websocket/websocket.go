// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package websocket binds the message layer to WebSocket: one socket per
// connection, each text frame one message in either direction (proposal
// section 12.3). Authentication happens at the upgrade request.
package websocket

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path"
	"strings"
	"time"

	ws "github.com/coder/websocket"

	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport"
)

// Authenticator maps the upgrade request to a principal. False yields 401.
type Authenticator func(r *http.Request) (server.Principal, bool)

type conn struct{ c *ws.Conn }

var _ transport.SessionInputPump = conn{}

func (conn) SessionInputPump() {}

func (w conn) Send(ctx context.Context, msg []byte) error {
	if err := w.c.Write(ctx, ws.MessageText, msg); err != nil {
		return mapErr(err)
	}
	return nil
}

func (w conn) Recv(ctx context.Context) ([]byte, error) {
	_, b, err := w.c.Read(ctx)
	if err != nil {
		return nil, mapErr(err)
	}
	return b, nil
}

func (w conn) Close() error {
	_ = w.c.Close(ws.StatusNormalClosure, "")
	return nil
}

func (w conn) CloseNow() error { return mapErr(w.c.CloseNow()) }

// mapErr turns the end of the socket into transport.ErrClosed.
func mapErr(err error) error {
	if err == nil {
		return nil
	}
	var ce ws.CloseError
	if errors.As(err, &ce) || errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) {
		return transport.ErrClosed
	}
	return fmt.Errorf("websocket: %w", err)
}

// Option configures Handler.
type Option func(*options)

type options struct {
	pingInterval, pongTimeout time.Duration
	originPatterns            []string
}

// Defaults for a server that sets no WithKeepAlive and a client that sets no WithClientKeepAlive.
const (
	DefaultPingInterval = 30 * time.Second
	DefaultPongTimeout  = 10 * time.Second
)

// WithKeepAlive sets how often the server pings an idle socket and how long it waits for
// the pong before it drops the connection. A half-open connection (a client that vanished
// without a close, a NAT that forgot the flow) is otherwise held until a write fails. An
// interval of zero or less turns the ping off; a timeout of zero or less selects the default.
func WithKeepAlive(interval, pongTimeout time.Duration) Option {
	return func(o *options) { o.pingInterval, o.pongTimeout = interval, pongTimeout }
}

// WithOriginPatterns allows browsers on other origins to open a socket. Without it only a page
// served from the same host as the endpoint can. Each pattern is matched against the host of the
// Origin header (for example "app.example.com" or "*.example.com"), or against "scheme://host" when
// it contains a scheme. A * matches any characters except a slash, dots included, so "*.example.com"
// allows every subdomain at any depth. A request without an Origin header, from a script or a server, is not
// affected. Check the patterns with ValidateOriginPatterns when the server starts.
func WithOriginPatterns(patterns ...string) Option {
	return func(o *options) { o.originPatterns = patterns }
}

// ValidateOriginPatterns refuses what would not do what it seems to: an empty pattern, a malformed
// one, and one that allows every origin ("*", "https://*"). Allowing every origin lets any web page
// use the credentials of a signed-in user, so that must be a choice made loudly, not a pattern.
func ValidateOriginPatterns(patterns []string) error {
	for _, p := range patterns {
		p = strings.TrimSpace(p)
		if p == "" {
			return errors.New("allowed origin: an empty pattern")
		}
		if _, err := path.Match(p, "x"); err != nil {
			return fmt.Errorf("allowed origin %q: %w", p, err)
		}
		host := p
		if i := strings.LastIndex(p, "://"); i >= 0 {
			host = p[i+len("://"):]
		}
		if host == "*" {
			return fmt.Errorf("allowed origin %q would allow every origin", p)
		}
	}
	return nil
}

// keepAlive pings c every interval until ctx ends. A ping that gets no pong within timeout
// drops the connection, which ends the session's read.
func keepAlive(ctx context.Context, c *ws.Conn, interval, timeout time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		pctx, cancel := context.WithTimeout(ctx, timeout)
		err := c.Ping(pctx)
		cancel()
		if err != nil {
			if ctx.Err() == nil {
				_ = c.CloseNow() // no pong: the peer is gone, a close handshake would wait for it
			}
			return
		}
	}
}

// Handler upgrades requests and serves the RoboCoP message layer on the socket.
func Handler(srv *server.Server, auth Authenticator, opts ...Option) http.Handler {
	o := options{pingInterval: DefaultPingInterval, pongTimeout: DefaultPongTimeout}
	for _, opt := range opts {
		opt(&o)
	}
	if o.pongTimeout <= 0 {
		o.pongTimeout = DefaultPongTimeout
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := auth(r)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		c, err := ws.Accept(w, r, &ws.AcceptOptions{OriginPatterns: o.originPatterns})
		if err != nil {
			return // Accept already replied
		}
		c.SetReadLimit(int64(srv.Limits().MaxMessageBytes))
		ctx := server.WithTrace(server.WithTransport(r.Context(), "ws"), r.Header.Get("traceparent"), r.Header.Get("tracestate"))
		if o.pingInterval > 0 {
			kctx, stop := context.WithCancel(ctx)
			defer stop()
			go keepAlive(kctx, c, o.pingInterval, o.pongTimeout)
		}
		_ = srv.Serve(ctx, conn{c}, p)
	})
}

// noRedirect keeps the bearer token with the address it was given for: a redirect could lead
// to a plain-text one. The 3xx response then fails the handshake.
func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// Dial connects to a WebSocket endpoint (ws:// or wss://) with a bearer token. It does not
// follow redirects. When the server answers 401 or 403 the error holds a transport.RefusedError.
// The handshake has 10 s in all (connect, TLS, answer), or less if the context ends earlier, so that an endpoint that
// says nothing cannot hold a redial.
//
// The client pings the server (see WithClientKeepAlive) and drops the connection when no pong comes in time. Only a
// reader sees a pong, so call Recv continuously: a connection that nobody reads is dropped as if the server were gone.
//
// A ping that falls due while one Send blocks for more than 5 s (a large message on a slow line), or for longer than the
// pong timeout if that is shorter, fails and ends the connection. A longer pong timeout does not change the 5 s; a longer
// interval makes it rarer; turning the ping off avoids it. The interrupted Send has an unknown outcome: Follow does not
// send it again, Reliable does, with the same command id.
func Dial(ctx context.Context, url, token string, opts ...DialOption) (transport.Conn, error) {
	o := newDialOptions(opts)
	c, resp, err := ws.Dial(ctx, url, &ws.DialOptions{
		// The timeout covers the handshake only: the library takes it off the client before the socket is open.
		HTTPClient: &http.Client{CheckRedirect: noRedirect, Timeout: o.handshakeTimeout},
		HTTPHeader: http.Header{"Authorization": {"Bearer " + token}},
	})
	if err != nil {
		if resp != nil && (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) {
			err = &transport.RefusedError{Status: resp.StatusCode}
		}
		return nil, fmt.Errorf("dial websocket: %w", err)
	}
	c.SetReadLimit(1 << 20)
	if o.pingInterval <= 0 {
		return conn{c}, nil
	}
	return newDialedConn(ctx, c, o.pingInterval, o.pongTimeout), nil
}
