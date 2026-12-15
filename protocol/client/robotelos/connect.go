// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package robotelos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/protocol/telemetry"
	"github.com/robotelos/robotelos/protocol/transport"
)

// Options says where to connect.
//
// With Transport set, Connect uses exactly that transport at URL. With Transport
// empty, URL is the server's base address (https://host or http://host:port);
// Connect reads its discovery document (/.well-known/robotelos) and tries the
// transports it lists, in the order of Prefer, until one connects.
//
// When the connection is lost, the client connects again by itself (see
// Reconnect) the next time you use it, and open conversations resume where they
// stopped.
type Options struct {
	Transport  string // dial.WebSocket, dial.GRPC or dial.SSE; empty: discover
	URL        string
	Token      string
	ClientName string // shown to the server; defaults to "robotelos-go"
	// Ephemeral asks for live frames (progress). A client that never reads them must leave
	// this off: every client that asks counts as a listener, and a producer spends a model
	// call on a line for a listener. Kind (for example "voice" or "text") tells the server
	// what sort of client this is.
	Ephemeral bool
	Kind      string
	// Capabilities say what this client can show; the server sends it accordingly (a client that
	// cannot render widgets is sent their plain text only). Nil reports nothing, and the server sends
	// such a client everything. They are reported again after every reconnect.
	Capabilities *protocol.ClientCapabilities
	Prefer       []string // order of preference when discovering; default ws, grpc, sse
	HTTP         *http.Client

	// Reconnect controls what happens when the connection is lost. The zero value
	// reconnects: up to 6 attempts, waiting 200 ms, doubling up to 5 s.
	Reconnect Reconnect

	// MeterProvider and TracerProvider receive the client's metrics and spans; nil
	// selects the global OpenTelemetry providers.
	MeterProvider  metric.MeterProvider
	TracerProvider trace.TracerProvider
}

// Reconnect is the policy for a lost connection.
type Reconnect struct {
	Disabled    bool          // report the loss to the caller instead
	MaxAttempts int           // connection attempts per loss; 0 means 6
	Backoff     time.Duration // first wait; 0 means 200 ms; it doubles each attempt
	MaxBackoff  time.Duration // 0 means 5 s
}

func (r Reconnect) attempts() int {
	if r.MaxAttempts > 0 {
		return r.MaxAttempts
	}
	return 6
}

func (r Reconnect) wait(attempt int) time.Duration {
	d, limit := r.Backoff, r.MaxBackoff
	if d <= 0 {
		d = 200 * time.Millisecond
	}
	if limit <= 0 {
		limit = 5 * time.Second
	}
	for i := 0; i < attempt && d < limit; i++ {
		d *= 2
	}
	return min(d, limit)
}

// Client is a connected, initialized client.
type Client struct {
	metrics *telemetry.Metrics
	tracer  trace.Tracer
	policy  Reconnect
	redial  func(ctx context.Context) (*client.Client, string, string, error) // nil: cannot reconnect

	mu        sync.Mutex
	c         *client.Client
	principal string
	transport string
	closed    bool
}

// Connect opens a connection and negotiates the protocol.
func Connect(ctx context.Context, o Options) (*Client, error) {
	redial := func(ctx context.Context) (*client.Client, string, string, error) { return dialOne(ctx, o) }
	if o.Transport == "" {
		base, err := url.Parse(o.URL)
		if err != nil {
			return nil, fmt.Errorf("robotelos: url: %w", err)
		}
		redial = func(ctx context.Context) (*client.Client, string, string, error) {
			return dialDiscovered(ctx, o, base)
		}
	}
	cl, principal, tr, err := redial(ctx)
	if err != nil {
		return nil, err
	}
	m, _ := telemetry.New(o.MeterProvider)
	c := &Client{c: cl, principal: principal, transport: tr, policy: o.Reconnect, metrics: m, tracer: telemetry.Tracer(o.TracerProvider)}
	if !o.Reconnect.Disabled {
		c.redial = redial
	}
	return c, nil
}

// dialDiscovered reads the discovery document and tries the transports in order.
func dialDiscovered(ctx context.Context, o Options, base *url.URL) (*client.Client, string, string, error) {
	d, err := Discover(ctx, o.URL, o.HTTP)
	if err != nil {
		return nil, "", "", err
	}
	prefer := o.Prefer
	if len(prefer) == 0 {
		prefer = []string{dial.WebSocket, dial.GRPC, dial.SSE}
	}
	var failures []error
	for _, want := range prefer {
		for _, t := range d.Transports {
			if t.Transport != want {
				continue
			}
			// The token goes only to the host the caller named. A discovery document
			// that points elsewhere cannot make the client send credentials there.
			if !sameHost(base.Host, t.URL) {
				failures = append(failures, fmt.Errorf("%s: %s is a different host than %s; refused", t.Transport, t.URL, base.Host))
				continue
			}
			one := o
			one.Transport, one.URL = t.Transport, t.URL
			cl, principal, tr, err := dialOne(ctx, one)
			if err == nil {
				return cl, principal, tr, nil
			}
			failures = append(failures, fmt.Errorf("%s: %w", t.Transport, err))
		}
	}
	if len(failures) == 0 {
		return nil, "", "", errors.New("robotelos: the server offers no transport this client supports")
	}
	return nil, "", "", fmt.Errorf("robotelos: no transport worked: %w", errors.Join(failures...))
}

func dialOne(ctx context.Context, o Options) (*client.Client, string, string, error) {
	conn, err := dial.Conn(ctx, dial.Options{Transport: o.Transport, URL: o.URL, Token: o.Token})
	if err != nil {
		return nil, "", "", fmt.Errorf("robotelos: connect: %w", err)
	}
	cl, principal, err := initialize(ctx, conn, o.ClientName, o.Ephemeral, o.Kind, o.Capabilities)
	if err != nil {
		return nil, "", "", err
	}
	return cl, principal, o.Transport, nil
}

func initialize(ctx context.Context, conn transport.Conn, clientName string, ephemeral bool, kind string, caps *protocol.ClientCapabilities) (*client.Client, string, error) {
	if clientName == "" {
		clientName = "robotelos-go"
	}
	cl := client.New(conn)
	req := protocol.InitializeRequest{Client: protocol.ClientInfo{Name: clientName, Kind: kind}}
	if caps != nil || ephemeral {
		var merged protocol.ClientCapabilities
		if caps != nil {
			merged = *caps
		}
		if ephemeral {
			merged.Delivery = &protocol.DeliveryCapabilities{Ephemeral: true}
		}
		req.Capabilities = merged.Raw()
	}
	res, err := cl.Initialize(ctx, req)
	if err != nil {
		_ = cl.Close()
		return nil, "", fmt.Errorf("robotelos: initialize: %w", err)
	}
	return cl, res.Principal, nil
}

// Transport is the transport this client is using now.
func (c *Client) Transport() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.transport
}

// Discover fetches the transports a server offers. It sends no credentials.
func Discover(ctx context.Context, baseURL string, hc *http.Client) (protocol.Discovery, error) {
	var d protocol.Discovery
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return d, fmt.Errorf("robotelos: discovery needs an http(s) base URL, got %q", baseURL)
	}
	u.Path, u.RawQuery = strings.TrimRight(u.Path, "/")+protocol.DiscoveryPath, ""
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), http.NoBody)
	if err != nil {
		return d, fmt.Errorf("robotelos: discovery request: %w", err)
	}
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return d, fmt.Errorf("robotelos: discovery: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return d, fmt.Errorf("robotelos: discovery: %s answered %s", u, resp.Status)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&d); err != nil {
		return d, fmt.Errorf("robotelos: discovery: %w", err)
	}
	return d, nil
}

// sameHost reports whether target (a URL or host:port) names the same host
// name as base (a host or host:port). Ports may differ: gRPC has its own.
func sameHost(base, target string) bool {
	host := func(s string) string {
		if u, err := url.Parse(s); err == nil && u.Host != "" {
			s = u.Host
		}
		if h, _, err := net.SplitHostPort(s); err == nil {
			return strings.ToLower(h)
		}
		return strings.ToLower(s)
	}
	return host(base) == host(target)
}

// Wrap initializes a lower-level client you already have and returns the
// friendly client around it. A wrapped client cannot reconnect, because it does
// not know how it was connected.
func Wrap(ctx context.Context, c *client.Client) (*Client, error) {
	res, err := c.Initialize(ctx, protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "robotelos-go"}})
	if err != nil {
		return nil, fmt.Errorf("robotelos: initialize: %w", err)
	}
	return withTelemetry(&Client{c: c, principal: res.Principal}), nil
}

// withTelemetry gives a client built without Options the global providers.
func withTelemetry(c *Client) *Client {
	c.metrics, _ = telemetry.New(nil)
	c.tracer = telemetry.Tracer(nil)
	return c
}

// FromConn does the same for a connection you opened yourself, for example an
// in-memory pipe in a test. It cannot reconnect either.
// Pass WithEphemeral to ask for live frames and WithKind to say what sort of client this is.
func FromConn(ctx context.Context, conn transport.Conn, clientName string, opts ...ConnOption) (*Client, error) {
	var c connConfig
	for _, o := range opts {
		o(&c)
	}
	cl, principal, err := initialize(ctx, conn, clientName, c.ephemeral, c.kind, c.caps)
	if err != nil {
		return nil, err
	}
	return withTelemetry(&Client{c: cl, principal: principal}), nil
}

// Principal is your participant id on this server.
func (c *Client) Principal() string { return c.principal }

// Low returns the protocol-level client of the current connection. After a
// reconnect it is a different object.
func (c *Client) Low() *client.Client { return c.current() }

func (c *Client) current() *client.Client {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.c
}

// Close ends the connection for good: the client does not reconnect afterwards.
func (c *Client) Close() error {
	c.mu.Lock()
	c.closed = true
	cl := c.c
	c.mu.Unlock()
	return cl.Close()
}

// ErrClosed is returned by a client that was closed.
var ErrClosed = errors.New("robotelos: client is closed")

// reconnect replaces the connection that failed (broken) with a new one. If
// another caller already did, it does nothing. It tries the policy's number of
// times with a growing wait.
func (c *Client) reconnect(ctx context.Context, broken *client.Client) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.closed:
		return ErrClosed
	case c.c != broken:
		return nil // replaced meanwhile
	case c.redial == nil:
		return errors.New("robotelos: the connection was lost and this client cannot reconnect")
	}
	_ = broken.Close()
	var last error
	for attempt := range c.policy.attempts() {
		if attempt > 0 {
			select {
			case <-time.After(c.policy.wait(attempt - 1)):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		cl, principal, tr, err := c.redial(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			c.metrics.Count(ctx, c.metrics.ClientReconnects, 1, telemetry.KeyTransport.String(c.transport), telemetry.KeyResult.String("failed"))
			last = err
			continue
		}
		if principal != c.principal {
			_ = cl.Close()
			return fmt.Errorf("robotelos: after reconnecting the server named a different principal (%s, was %s)", principal, c.principal)
		}
		c.c, c.transport = cl, tr
		c.metrics.Count(ctx, c.metrics.ClientReconnects, 1, telemetry.KeyTransport.String(tr), telemetry.KeyResult.String("ok"))
		return nil
	}
	return fmt.Errorf("robotelos: could not reconnect after %d attempts: %w", c.policy.attempts(), last)
}

// call runs fn on the current connection. A failure the server marks as
// retryable is repeated after its retry_after_ms; a lost connection is replaced
// (when the policy allows) and fn repeated. fn must reuse its command id, which
// is what makes the repeat safe.
func (c *Client) call(ctx context.Context, op string, fn func(context.Context, *client.Client) error) (err error) {
	const tries = 4
	lastRetryable := false
	started := time.Now()
	ctx, span := c.tracerOrNoop().Start(ctx, "robotelos.client."+op, trace.WithSpanKind(trace.SpanKindClient))
	defer func() {
		result := "ok"
		if err != nil {
			result = "error"
		}
		c.metrics.Seconds(ctx, c.metrics.ClientDuration, time.Since(started),
			telemetry.KeyOp.String(op), telemetry.KeyResult.String(result))
		telemetry.EndSpan(span, err)
	}()
	for i := range tries {
		if i > 0 {
			reason := "connection"
			if lastRetryable {
				reason = "retryable"
			}
			c.metrics.Count(ctx, c.metrics.ClientRetries, 1, telemetry.KeyReason.String(reason))
		}
		cl := c.current()
		if err = fn(ctx, cl); err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return err
		}
		if pe, ok := errors.AsType[*protocol.Error](err); ok {
			if !pe.Retryable {
				return err
			}
			lastRetryable = true
			wait := time.Duration(pe.RetryAfterMs) * time.Millisecond
			if wait <= 0 {
				wait = time.Duration(100<<i) * time.Millisecond
			}
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return ctx.Err()
			}
			continue
		}
		// Not an answer from the server: the connection failed.
		lastRetryable = false
		if rerr := c.reconnect(ctx, cl); rerr != nil {
			return fmt.Errorf("%w (%w)", rerr, err)
		}
	}
	return err
}

// tracerOrNoop returns the client's tracer, or the global one for a client made
// with Wrap or FromConn, which has none of its own.
func (c *Client) tracerOrNoop() trace.Tracer {
	if c.tracer != nil {
		return c.tracer
	}
	return telemetry.Tracer(nil)
}

type connConfig struct {
	ephemeral bool
	kind      string
	caps      *protocol.ClientCapabilities
}

// ConnOption configures FromConn.
type ConnOption func(*connConfig)

// WithEphemeral asks the server for live frames. Only a client that reads them should.
func WithEphemeral() ConnOption { return func(c *connConfig) { c.ephemeral = true } }

// WithCapabilities reports what the client can show (see Options.Capabilities).
func WithCapabilities(c protocol.ClientCapabilities) ConnOption {
	return func(cfg *connConfig) { cfg.caps = &c }
}

// WithKind names the sort of client, for example "voice" or "text".
func WithKind(kind string) ConnOption { return func(c *connConfig) { c.kind = kind } }

// DescribesTarget reports whether the discovery document d lists targetURL (the address a caller
// dials: ws://host/v1/ws, https://host, or host:port for gRPC) as one of its own transports. A
// document that does not list it is a statement about some other server. Scheme, host and port
// must be equal, the host in any letter case, and a trailing slash does not matter.
func DescribesTarget(d protocol.Discovery, targetURL string) bool {
	want := normalizeAddress(targetURL)
	if want == "" {
		return false
	}
	for _, t := range d.Transports {
		if normalizeAddress(t.URL) == want {
			return true
		}
	}
	return false
}

// normalizeAddress lower-cases the scheme and host of a URL and drops a trailing slash. A bare
// host:port is only lower-cased.
func normalizeAddress(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if u, err := url.Parse(s); err == nil && u.Host != "" && u.Scheme != "" {
		return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host) + strings.TrimRight(u.Path, "/")
	}
	return strings.ToLower(strings.TrimRight(s, "/"))
}

// HasServerFeature reports whether the server of the current connection advertised the feature at initialize. After a reconnect it
// reports the new connection's server.
func (c *Client) HasServerFeature(name string) bool {
	return slices.Contains(c.current().ServerFeatures(), name)
}
