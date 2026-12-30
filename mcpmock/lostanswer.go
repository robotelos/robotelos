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

// StoredAnswer is the answer an AnswerStore keeps for an idempotency key: the tool and the canonical input of the
// call that claimed the key, and the answer of its LostAnswer fixture.
type StoredAnswer struct {
	Tool    string
	Input   string
	Text    string
	IsError bool
	// StructuredContent is the structured content of the fixture; a store that cannot keep it must refuse a claim that has one.
	StructuredContent any
}

// ClaimResult is what an AnswerStore found for an idempotency key.
type ClaimResult int

const (
	// NotStored means the key has no answer yet. Only Lookup reports it.
	NotStored ClaimResult = iota + 1
	// Owner means the caller's Claim stored its answer, so the caller applies the call. Only Claim reports it.
	Owner
	// Replay means the key holds the answer of the same request (same tool, same input), which is returned.
	Replay
	// Mismatch means the key holds the answer of another tool or another input.
	Mismatch
)

// AnswerStore keeps the answers of LostAnswer fixtures per idempotency key. FixtureHandler uses the Fixtures as its
// AnswerStore when it implements one, and an in-memory store of the handler otherwise. One store serves one account:
// the methods carry no account, so a store shared by accounts must be scoped by its constructor.
//
// The store decides whether a call is the same request as the one stored: the in-memory store compares the canonical
// input strings, a store backed by the database may compare the inputs as jsonb. A key reused with another tool or
// input is Mismatch, which the server answers with the protocol error idempotency_key_reused_with_other_input.
//
// Lookup runs before the fixture is matched for every call with a key: NotStored lets the call go on; Replay and
// Mismatch answer it. Claim runs for a LostAnswer fixture: Owner elects the caller, which applies the call; Replay
// and Mismatch answer it like Lookup. Replay may only be reported once the owner of the key called Dropped, so a
// replay never overtakes the effect; a store waits for it (honouring ctx) or reports an error.
//
// The server calls Dropped(ctx, key) on every exit of an owner, whatever its outcome, meaning "the owner is done,
// replays may answer", so a store that gates replays on it releases the key on every normal exit. A failed Dropped, or a crash between Claim and Dropped, leaves such a key blocked: the store then needs its own recovery rule (for example a lease or a timeout). This includes an owner whose
// EffectObserver failed after its Claim: that call fails with a protocol error and is not counted as an effect, the
// claim stays, and a repeat replays the stored answer without an effect. Dropped runs with a context that is not
// cancelled with the call. A Dropped error does not change what the owner returns: after an applied and counted
// effect the answer is lost as the fixture says (a protocol error would claim that nothing happened), and an owner
// that fails anyway carries the Dropped error in its protocol error. The store keeps the state of the key after a
// failed Dropped. An error of Lookup or Claim fails the call with a protocol error and makes the caller no owner.
// The in-memory store never leaves a key half claimed when it reports one. A store backed by the database cannot
// promise that: a Claim error after its statement was sent is ambiguous, and the key may have been claimed without an
// owner that applies the call or calls Dropped. Such a store recovers the key by a lease, and the replay then answers
// with the stored answer without an effect.
type AnswerStore interface {
	Lookup(ctx context.Context, c Call, canonicalInput string) (StoredAnswer, ClaimResult, error)
	Claim(ctx context.Context, c Call, canonicalInput string, a StoredAnswer) (StoredAnswer, ClaimResult, error)
	Dropped(ctx context.Context, key string) error
}

// memoryAnswers is the in-memory AnswerStore: single flight per key, a caller that is not the owner waits until the
// owner called Dropped.
type memoryAnswers struct {
	mu    sync.Mutex
	byKey map[string]*memoryAnswer
}

type memoryAnswer struct {
	answer StoredAnswer
	done   chan struct{}
	closed bool // guarded by memoryAnswers.mu
}

func newMemoryAnswers() *memoryAnswers {
	return &memoryAnswers{byKey: map[string]*memoryAnswer{}}
}

// Lookup implements AnswerStore.
func (m *memoryAnswers) Lookup(ctx context.Context, c Call, canonicalInput string) (StoredAnswer, ClaimResult, error) {
	m.mu.Lock()
	e := m.byKey[c.Key]
	m.mu.Unlock()
	if e == nil {
		return StoredAnswer{}, NotStored, nil
	}
	return e.await(ctx, c.Tool, canonicalInput)
}

// Claim implements AnswerStore.
func (m *memoryAnswers) Claim(ctx context.Context, c Call, canonicalInput string, a StoredAnswer) (StoredAnswer, ClaimResult, error) {
	m.mu.Lock()
	e := m.byKey[c.Key]
	if e == nil {
		m.byKey[c.Key] = &memoryAnswer{answer: a, done: make(chan struct{})}
		m.mu.Unlock()
		return a, Owner, nil
	}
	m.mu.Unlock()
	return e.await(ctx, c.Tool, canonicalInput)
}

// Dropped implements AnswerStore. A second call for a key does nothing; an unknown key is an error.
func (m *memoryAnswers) Dropped(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.byKey[key]
	if e == nil {
		return fmt.Errorf("mcpmock: idempotency key %q was never claimed", key)
	}
	if !e.closed {
		e.closed = true
		close(e.done)
	}
	return nil
}

// await answers a call under a stored key: Mismatch at once for another tool or input, else Replay once the owner
// is done. The answer is written before the entry is published and never changed.
func (e *memoryAnswer) await(ctx context.Context, tool, canonicalInput string) (StoredAnswer, ClaimResult, error) {
	if e.answer.Tool != tool || e.answer.Input != canonicalInput {
		return StoredAnswer{}, Mismatch, nil
	}
	select {
	case <-e.done:
		return e.answer, Replay, nil
	case <-ctx.Done():
		return StoredAnswer{}, 0, fmt.Errorf("mcpmock: waiting for the answer of the key: %w", ctx.Err())
	}
}

// repeat answers a call from what the store found under its key: the stored answer for Replay, the protocol error
// idempotency_key_reused_with_other_input for Mismatch. A store error is a protocol error, except that a call whose
// context ended returns that context's error.
func repeat(ctx context.Context, tool, canonicalInput string, a StoredAnswer, r ClaimResult, err error) (*mcp.CallToolResult, error) {
	switch {
	case err != nil && ctx.Err() != nil:
		return nil, ctx.Err()
	case err != nil:
		return nil, storeError(tool, err)
	case r == Replay:
		return &mcp.CallToolResult{IsError: a.IsError, StructuredContent: a.StructuredContent, Content: []mcp.Content{&mcp.TextContent{Text: a.Text}}}, nil
	case r == Mismatch:
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("idempotency_key_reused_with_other_input: tool %q input %s", tool, digest([]byte(canonicalInput)))}
	default:
		return nil, storeError(tool, fmt.Errorf("unexpected claim result %d", r))
	}
}

// storeError is the protocol error of a failed AnswerStore.
func storeError(tool string, err error) error {
	return &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("answer_store_failed: tool %q: %v", tool, err)}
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
