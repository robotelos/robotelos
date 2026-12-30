// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The transports a server can speak.
const (
	TransportStreamableHTTP = "streamable_http"
	TransportSSE            = "sse"
)

var (
	// ErrUnreachable means no connection could be made, or it broke.
	ErrUnreachable = errors.New("the server cannot be reached")
	// ErrTimeout means the server did not answer within the limit.
	ErrTimeout = errors.New("the server did not answer in time")
	// ErrUnauthorized means the server refused the authentication it was given.
	ErrUnauthorized = errors.New("the server refused the authentication")
	// ErrRefused means the server answered, with a refusal of the call.
	ErrRefused = errors.New("the server refused the call")
	// ErrOutcomeUnknown means a call of a tool was sent and no answer says the tool did not run: the answer was
	// lost, or was an error that leaves open whether the tool ran. The call is not sent again.
	ErrOutcomeUnknown = errors.New("the call was sent and no answer says whether the tool ran")
	// ErrResponseTooLarge means the server sent more than the limit.
	ErrResponseTooLarge = errors.New("the answer of the server is too large")
	// ErrTooManyTools means the server offers more tools than the limit.
	ErrTooManyTools = errors.New("the server offers too many tools")
	// ErrRequestRefused means the request gate of the client refused an outgoing request; nothing of it was written.
	ErrRequestRefused = errors.New("the request to the MCP server is not allowed")
	// ErrNotSent means a call of a tool failed before its tools/call request was sent: the target was refused or
	// the session could not be opened (open sends only initialize). It is decided by position, never by the kind
	// of the error; it is matched in addition to the error's own class.
	ErrNotSent = errors.New("the call of the tool was not sent")
)

// notSentError marks err as ErrNotSent without changing its text.
type notSentError struct{ err error }

func (e *notSentError) Error() string   { return e.err.Error() }
func (e *notSentError) Unwrap() []error { return []error{e.err, ErrNotSent} }

// NotSent marks err as a failure before the tools/call request was sent; errors.Is matches both err and ErrNotSent.
// A nil err stays nil.
func NotSent(err error) error {
	if err == nil {
		return nil
	}
	return &notSentError{err: err}
}

// Limits bound what a server can make the platform wait for or read.
type Limits struct {
	Connect   time.Duration // opening a connection
	Operation time.Duration // discovering the tools, a health check
	Call      time.Duration // one call of a tool
	MaxBytes  int64         // bytes read from the server in one operation
	MaxTools  int           // tools of one server
}

// DefaultLimits are the limits of the platform.
func DefaultLimits() Limits {
	return Limits{Connect: 5 * time.Second, Operation: 30 * time.Second, Call: 60 * time.Second, MaxBytes: 8 << 20, MaxTools: 500}
}

// Target is a server to call: where, how, and the headers that carry its authentication.
type Target struct {
	URL       string
	Transport string
	Headers   map[string]string
}

// Tool is a tool a server offers.
type Tool struct {
	Name         string
	Title        string
	Description  string
	InputSchema  map[string]any
	OutputSchema map[string]any
	ReadOnly     bool
	Destructive  bool
}

// Discovery is what a server says about itself and its tools.
type Discovery struct {
	ServerName    string
	ServerVersion string
	Tools         []Tool
}

// CallResult is the answer of a tool. A tool that failed answers with IsError set; that is a result, not a failure
// of the call.
type CallResult struct {
	Text       string
	Structured any
	IsError    bool
}

// RequestGate judges one outgoing HTTP request against the URL of the server it belongs to, before anything of it is
// written. It sees every request of an operation: the ones to the server URL, the message address an SSE server names,
// and any other. An error refuses the request.
type RequestGate func(server *url.URL, request *http.Request) error

// Client calls MCP servers under a Policy and Limits.
type Client struct {
	policy Policy
	limits Limits
	gate   RequestGate
	name   string // the clientInfo name the server sees at initialize
}

// New constructs the client.
func New(policy Policy, limits Limits) *Client {
	return &Client{policy: policy, limits: limits, name: DefaultClientName}
}

// WithRequestGate returns a copy of the client that runs gate on every outgoing request. Without one (the control
// plane) only the Policy applies.
func (c *Client) WithRequestGate(gate RequestGate) *Client {
	out := *c
	out.gate = gate
	return &out
}

// DefaultClientName is the clientInfo name of a client built by New: the control plane's.
const DefaultClientName = "robotelos-control-plane"

// WithName returns a copy of the client that names itself name in the clientInfo of initialize, so that a server and
// its logs tell the callers apart (the engine is not the control plane). An empty name keeps the current one.
func (c *Client) WithName(name string) *Client {
	out := *c
	if name != "" {
		out.name = name
	}
	return &out
}

// session is one connection, closed after one operation.
type session struct {
	cs      *mcp.ClientSession
	flow    *flow
	cancel  context.CancelFunc
	secrets []string
}

// flow records what the transport saw, so an error can be named by its cause.
type flow struct {
	remaining atomic.Int64
	exceeded  atomic.Bool
	status    atomic.Int64
	// refused records a request the gate refused: the SDK does not always pass the error of a request on (an SSE POST).
	refused atomic.Bool
}

func (c *Client) open(ctx context.Context, target Target, limit time.Duration) (context.Context, *session, error) {
	if err := c.policy.CheckURL(target.URL); err != nil {
		return nil, nil, err
	}
	server, err := url.Parse(target.URL)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: it cannot be read", ErrInvalidURL)
	}
	f := &flow{}
	f.remaining.Store(c.limits.MaxBytes)
	secrets := make([]string, 0, len(target.Headers))
	for _, v := range target.Headers {
		if len(v) >= 4 {
			secrets = append(secrets, v)
			// A scheme and its token are shown apart, so the token alone is hidden too.
			if _, token, ok := strings.Cut(v, " "); ok && len(token) >= 4 {
				secrets = append(secrets, token)
			}
		}
	}
	transport := &http.Transport{
		Proxy:                  nil, // a proxy in the environment would be a way around the policy
		DialContext:            (&net.Dialer{Timeout: c.limits.Connect, Control: c.policy.dialControl}).DialContext,
		TLSHandshakeTimeout:    c.limits.Connect,
		MaxResponseHeaderBytes: 64 << 10,
		DisableKeepAlives:      true,
		ForceAttemptHTTP2:      true,
	}
	httpClient := &http.Client{
		Transport:     &guarded{next: transport, headers: target.Headers, flow: f, gate: c.gate, server: server},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	var mcpTransport mcp.Transport
	switch target.Transport {
	case TransportStreamableHTTP:
		mcpTransport = &mcp.StreamableClientTransport{Endpoint: target.URL, HTTPClient: httpClient, MaxRetries: -1}
	case TransportSSE:
		mcpTransport = &mcp.SSEClientTransport{Endpoint: target.URL, HTTPClient: httpClient}
	default:
		return nil, nil, fmt.Errorf("%w: the transport %q is not streamable_http or sse", ErrInvalidURL, target.Transport)
	}
	opCtx, cancel := context.WithTimeout(ctx, limit)
	s := &session{flow: f, cancel: cancel, secrets: secrets}
	client := mcp.NewClient(&mcp.Implementation{Name: c.name, Version: "1"}, nil)
	cs, err := await(opCtx, func() (*mcp.ClientSession, error) { return client.Connect(opCtx, mcpTransport, nil) })
	if err != nil {
		err = s.classify(ctx, opCtx, err)
		cancel()
		return nil, nil, err
	}
	s.cs = cs
	return opCtx, s, nil
}

// close ends the session. The context is cancelled first: closing waits for the server to finish what it was
// asked, and a call that ran out of time must not hold the caller until the server is done.
func (s *session) close() {
	s.cancel()
	if s.cs == nil {
		return
	}
	done := make(chan struct{})
	go func() { _ = s.cs.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
	}
}

// await runs an operation of the SDK and gives up when the context ends, without waiting for the server: the
// SDK can hold on to a call until the server is done with it, and the limit of the platform must not depend on that.
// The operation ends by itself, as its context is cancelled and its connection closed.
func await[T any](ctx context.Context, fn func() (T, error)) (T, error) {
	type outcome struct {
		value T
		err   error
	}
	ch := make(chan outcome, 1)
	go func() {
		v, err := fn()
		ch <- outcome{v, err}
	}()
	select {
	case o := <-ch:
		return o.value, o.err
	case <-ctx.Done():
		var zero T
		return zero, ctx.Err()
	}
}

// classify names the cause of a failure, and keeps what the server was given out of the message.
func (s *session) classify(parent, op context.Context, err error) error {
	switch {
	case parent.Err() != nil:
		return parent.Err()
	case errors.Is(err, ErrBlockedAddress):
		return fmt.Errorf("%w: %s", ErrBlockedAddress, s.redact(err.Error()))
	case errors.Is(err, ErrRequestRefused) || s.flow.refused.Load():
		return fmt.Errorf("%w: %s", ErrRequestRefused, s.redact(err.Error()))
	case s.flow.exceeded.Load():
		return ErrResponseTooLarge
	case op.Err() != nil || errors.Is(err, context.DeadlineExceeded):
		return ErrTimeout
	case s.flow.status.Load() == http.StatusUnauthorized || s.flow.status.Load() == http.StatusForbidden:
		return fmt.Errorf("%w (HTTP %d)", ErrUnauthorized, s.flow.status.Load())
	}
	return fmt.Errorf("%w: %s", ErrUnreachable, s.redact(err.Error()))
}

// refused is classify for a failure after the connection was made: a refusal of the server, unless it was a
// limit or the caller.
func (s *session) refused(parent, op context.Context, err error) error {
	switch {
	case parent.Err() != nil:
		return parent.Err()
	case s.flow.exceeded.Load():
		return ErrResponseTooLarge
	case op.Err() != nil || errors.Is(err, context.DeadlineExceeded):
		return ErrTimeout
	}
	return fmt.Errorf("%w: %s", ErrRefused, s.redact(err.Error()))
}

// callFailed is classify for a failed tools/call. The call was sent, so only an answer that says the tool did not run
// is a refusal: the POST of the call answered 401 or 403, or a JSON-RPC error whose code says the request was not
// taken. Any other failure leaves open whether the tool ran and is ErrOutcomeUnknown. status is the HTTP status of
// the POST of the call, 0 if it got none.
func (s *session) callFailed(parent, op context.Context, err error, status int64) error {
	switch {
	case parent.Err() != nil:
		return parent.Err()
	case s.flow.exceeded.Load():
		return ErrResponseTooLarge
	case op.Err() != nil || errors.Is(err, context.DeadlineExceeded):
		return ErrTimeout
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return fmt.Errorf("%w (HTTP %d)", ErrUnauthorized, status)
	case notTaken(err):
		return fmt.Errorf("%w: %s", ErrRefused, s.redact(err.Error()))
	}
	return fmt.Errorf("%w: %s", ErrOutcomeUnknown, s.redact(err.Error()))
}

// notTaken says whether err is an answer of the server that it did not take the request. The SDK puts the error of
// the server first in the chain; an error it makes itself leads with its own code (-32004, -32005) and a broken
// connection is ErrConnectionClosed, which can re-wrap an earlier answer, so neither counts.
func notTaken(err error) bool {
	if errors.Is(err, mcp.ErrConnectionClosed) {
		return false
	}
	var rpcErr *jsonrpc.Error
	if !errors.As(err, &rpcErr) {
		return false
	}
	switch rpcErr.Code {
	case jsonrpc.CodeParseError, jsonrpc.CodeInvalidRequest, jsonrpc.CodeMethodNotFound, jsonrpc.CodeInvalidParams:
		return true
	}
	return false
}

// callStatusKey marks the context of one tools/call, so the transport records the HTTP status of that call's POST
// and of no other request.
type callStatusKey struct{}

// callStatus holds the HTTP status of the first POST sent under the context of a call.
type callStatus struct{ status atomic.Int64 }

func (s *session) redact(text string) string {
	for _, secret := range s.secrets {
		text = strings.ReplaceAll(text, secret, "***")
	}
	return text
}

// guarded adds the authentication headers and counts what is read, so one operation cannot read without limit.
type guarded struct {
	next    http.RoundTripper
	headers map[string]string
	flow    *flow
	gate    RequestGate // nil: no gate
	server  *url.URL
}

func (g *guarded) RoundTrip(r *http.Request) (*http.Response, error) {
	if g.gate != nil {
		// Judged before the headers are added and before anything is written.
		if err := g.gate(g.server, r); err != nil {
			g.flow.refused.Store(true)
			if r.Body != nil {
				_ = r.Body.Close()
			}
			return nil, fmt.Errorf("%w: %w", ErrRequestRefused, err)
		}
	}
	r = r.Clone(r.Context())
	for k, v := range g.headers {
		r.Header.Set(k, v)
	}
	resp, err := g.next.RoundTrip(r)
	if err != nil {
		return nil, err //nolint:wrapcheck // the cause is named by classify, which reads the chain
	}
	g.flow.status.Store(int64(resp.StatusCode))
	if call, ok := r.Context().Value(callStatusKey{}).(*callStatus); ok && r.Method == http.MethodPost {
		call.status.CompareAndSwap(0, int64(resp.StatusCode))
	}
	resp.Body = &limitedBody{body: resp.Body, flow: g.flow}
	return resp, nil
}

type limitedBody struct {
	body io.ReadCloser
	flow *flow
}

func (b *limitedBody) Read(p []byte) (int, error) {
	if b.flow.remaining.Load() <= 0 {
		b.flow.exceeded.Store(true)
		return 0, ErrResponseTooLarge
	}
	n, err := b.body.Read(p)
	if b.flow.remaining.Add(-int64(n)) < 0 {
		b.flow.exceeded.Store(true)
		return n, ErrResponseTooLarge
	}
	return n, err //nolint:wrapcheck // io.EOF must reach the reader unchanged
}

func (b *limitedBody) Close() error { return b.body.Close() }

// Discover connects and lists the tools the server offers.
func (c *Client) Discover(ctx context.Context, target Target) (Discovery, error) {
	opCtx, s, err := c.open(ctx, target, c.limits.Operation)
	if err != nil {
		return Discovery{}, err
	}
	defer s.close()
	out := Discovery{}
	if init := s.cs.InitializeResult(); init != nil && init.ServerInfo != nil {
		out.ServerName, out.ServerVersion = init.ServerInfo.Name, init.ServerInfo.Version
	}
	tools, err := await(opCtx, func() ([]*mcp.Tool, error) {
		var all []*mcp.Tool
		for tool, err := range s.cs.Tools(opCtx, nil) {
			if err != nil {
				return nil, err
			}
			if len(all) >= c.limits.MaxTools {
				return nil, ErrTooManyTools
			}
			all = append(all, tool)
		}
		return all, nil
	})
	if errors.Is(err, ErrTooManyTools) {
		return Discovery{}, ErrTooManyTools
	}
	if err != nil {
		return Discovery{}, s.refused(ctx, opCtx, err)
	}
	for _, tool := range tools {
		out.Tools = append(out.Tools, toTool(tool))
	}
	return out, nil
}

// CheckHealth connects, pings, and says how long that took.
func (c *Client) CheckHealth(ctx context.Context, target Target) (time.Duration, error) {
	start := time.Now()
	opCtx, s, err := c.open(ctx, target, c.limits.Operation)
	if err != nil {
		return 0, err
	}
	defer s.close()
	if _, err := await(opCtx, func() (struct{}, error) { return struct{}{}, s.cs.Ping(opCtx, nil) }); err != nil {
		return 0, s.refused(ctx, opCtx, err)
	}
	return max(time.Since(start), time.Nanosecond), nil
}

// IdempotencyKeyMeta is the _meta field of a tools/call that carries the idempotency key of the call. A server
// that honours it can recognise a repeated call; no server is known to honour it yet.
const IdempotencyKeyMeta = "io.robotelos/idempotency-key"

// CallTool calls one tool. A tool that answers with an error is a result (IsError); an error here means the call
// itself failed, and a call that timed out may still have had its effect on the server.
func (c *Client) CallTool(ctx context.Context, target Target, name string, arguments map[string]any) (CallResult, error) {
	return c.callTool(ctx, target, name, arguments, "")
}

// CallToolKeyed is CallTool with an idempotency key, sent in _meta under IdempotencyKeyMeta. An empty key sends
// no _meta. The key is never part of an error.
func (c *Client) CallToolKeyed(ctx context.Context, target Target, name string, arguments map[string]any, idempotencyKey string) (CallResult, error) {
	return c.callTool(ctx, target, name, arguments, idempotencyKey)
}

func (c *Client) callTool(ctx context.Context, target Target, name string, arguments map[string]any, idempotencyKey string) (CallResult, error) {
	opCtx, s, err := c.open(ctx, target, c.limits.Call)
	if err != nil {
		// Only initialize was sent: the tool did not run.
		return CallResult{}, NotSent(err)
	}
	defer s.close()
	params := &mcp.CallToolParams{Name: name, Arguments: arguments}
	if idempotencyKey != "" {
		params.Meta = mcp.Meta{IdempotencyKeyMeta: idempotencyKey}
		if len(idempotencyKey) >= 4 {
			s.secrets = append(s.secrets, idempotencyKey)
		}
	}
	call := &callStatus{}
	callCtx := context.WithValue(opCtx, callStatusKey{}, call)
	result, err := await(opCtx, func() (*mcp.CallToolResult, error) {
		return s.cs.CallTool(callCtx, params)
	})
	if err != nil {
		return CallResult{}, s.callFailed(ctx, opCtx, err, call.status.Load())
	}
	var text []string
	for _, content := range result.Content {
		if t, ok := content.(*mcp.TextContent); ok {
			text = append(text, t.Text)
		}
	}
	return CallResult{Text: strings.Join(text, "\n"), Structured: structuredValue(result.StructuredContent), IsError: result.IsError}, nil
}

// structuredValue is the structured result as the platform holds it. The SDK says a structured result that is present
// and null with the raw text "null"; that is no value. Anything else is passed on as it is.
func structuredValue(v any) any {
	if raw, ok := v.(json.RawMessage); ok && string(raw) == "null" {
		return nil
	}
	return v
}

func toTool(t *mcp.Tool) Tool {
	out := Tool{Name: t.Name, Title: t.Title, Description: t.Description, InputSchema: asMap(t.InputSchema), OutputSchema: asMap(t.OutputSchema)}
	if t.Annotations != nil {
		out.ReadOnly = t.Annotations.ReadOnlyHint
		if t.Annotations.DestructiveHint != nil {
			out.Destructive = *t.Annotations.DestructiveHint
		}
		if out.Title == "" {
			out.Title = t.Annotations.Title
		}
	}
	return out
}

// asMap reads a schema the SDK holds as a value into a map. A schema that cannot be read is left out.
func asMap(v any) map[string]any {
	if v == nil {
		return nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	return out
}
