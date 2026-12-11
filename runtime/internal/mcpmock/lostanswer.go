// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpmock

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// IdempotencyKeyMeta is the _meta field of a tools/call that carries the idempotency key of the call. It is the
// same field as mcpclient.IdempotencyKeyMeta (a test there checks it); it is repeated here because the tests of
// mcpclient import this package. The mock treats the value as opaque.
const IdempotencyKeyMeta = "io.robotelos/idempotency-key"

// dropTokenHeader carries the token of one POST to /mcp from the HTTP handler to the tool handler. The handler
// sets it on every such request and removes it from every other request, so a client cannot choose it.
const dropTokenHeader = "X-Robotelos-Mcpmock-Drop-Token"

// Counts counts, per tool name, the tools/call requests the server received (Calls) and the calls it applied
// (Effects). A call is applied when a Result or Refusal fixture answers it, or when a LostAnswer fixture answers it
// for the first time under its key; a repeat under the same key, a call without a fixture and a protocol error are
// not. It is safe for concurrent use.
type Counts struct {
	mu      sync.Mutex
	calls   map[string]int
	effects map[string]int
}

// Calls returns the number of tools/call requests of the tool that reached the server.
func (c *Counts) Calls(tool string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls[tool]
}

// Effects returns the number of calls of the tool the server applied.
func (c *Counts) Effects(tool string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.effects[tool]
}

func (c *Counts) addCall(tool string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.calls == nil {
		c.calls = map[string]int{}
	}
	c.calls[tool]++
}

func (c *Counts) addEffect(tool string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.effects == nil {
		c.effects = map[string]int{}
	}
	c.effects[tool]++
}

// drops is the registry of the POST requests to /mcp in flight. A tool handler flags the token of its request,
// and the HTTP handler of that request then drops the answer.
type drops struct {
	mu   sync.Mutex
	live map[string]*atomic.Bool
}

func newDrops() *drops {
	return &drops{live: map[string]*atomic.Bool{}}
}

// wrap serves next with a fresh token per request. An answer whose token was flagged is discarded, and the
// connection is then aborted, so the client sees the request fail without an answer.
func (d *drops) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := rand.Text()
		r = r.Clone(r.Context())
		r.Header.Set(dropTokenHeader, token)
		flag := &atomic.Bool{}
		d.mu.Lock()
		d.live[token] = flag
		d.mu.Unlock()
		defer func() {
			d.mu.Lock()
			delete(d.live, token)
			d.mu.Unlock()
		}()
		next.ServeHTTP(&dropWriter{w: w, drop: flag}, r)
		if flag.Load() {
			panic(http.ErrAbortHandler)
		}
	})
}

// isLive reports whether the token belongs to a request in flight.
func (d *drops) isLive(token string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.live[token] != nil
}

// flag marks the answer of the request with the token for dropping.
func (d *drops) flag(token string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if f := d.live[token]; f != nil {
		f.Store(true)
	}
}

// dropWriter discards everything once its request is flagged. It has no Unwrap on purpose: a write through the
// underlying writer would deliver the answer.
type dropWriter struct {
	w    http.ResponseWriter
	drop *atomic.Bool
}

func (d *dropWriter) Header() http.Header { return d.w.Header() }

func (d *dropWriter) Write(p []byte) (int, error) {
	if d.drop.Load() {
		return len(p), nil
	}
	return d.w.Write(p)
}

func (d *dropWriter) WriteHeader(status int) {
	if !d.drop.Load() {
		d.w.WriteHeader(status)
	}
}

func (d *dropWriter) Flush() {
	if d.drop.Load() {
		return
	}
	if f, ok := d.w.(http.Flusher); ok {
		f.Flush()
	}
}

// lostAnswers keeps, per idempotency key, the call a LostAnswer fixture applied and its answer.
type lostAnswers struct {
	mu    sync.Mutex
	byKey map[string]*lostEntry
}

type lostEntry struct {
	tool  string
	input string
	done  chan struct{}
	// text and isError are written before done is closed and read after.
	text    string
	isError bool
}

func (l *lostAnswers) lookup(key string) *lostEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.byKey[key]
}

// claim returns the entry of the key, and whether the caller created it and so applies the call.
func (l *lostAnswers) claim(key, tool, input string) (*lostEntry, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if e := l.byKey[key]; e != nil {
		return e, false
	}
	if l.byKey == nil {
		l.byKey = map[string]*lostEntry{}
	}
	e := &lostEntry{tool: tool, input: input, done: make(chan struct{})}
	l.byKey[key] = e
	return e, true
}

// repeat answers a call under a key already used: with the stored answer when the call is the same request, and
// with a protocol error otherwise.
func repeat(ctx context.Context, e *lostEntry, tool, input string) (*mcp.CallToolResult, error) {
	if e.tool != tool || e.input != input {
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("idempotency_key_reused_with_other_input: tool %q input %s", tool, digest([]byte(input)))}
	}
	select {
	case <-e.done:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return &mcp.CallToolResult{IsError: e.isError, Content: []mcp.Content{&mcp.TextContent{Text: e.text}}}, nil
}

// idempotencyKey reads the key from _meta: empty when absent, an error when it is not a string.
func idempotencyKey(meta map[string]any) (string, error) {
	v, ok := meta[IdempotencyKeyMeta]
	if !ok {
		return "", nil
	}
	key, ok := v.(string)
	if !ok {
		return "", &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("idempotency_key_not_a_string: _meta %q is a %T", IdempotencyKeyMeta, v)}
	}
	return key, nil
}
