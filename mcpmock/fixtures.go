// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpmock

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Fixtures answers a call of a declared fixture tool. Match reports the fixture for the call and whether one
// matched; an error is a failure of the lookup, not an answer of the tool.
type Fixtures interface {
	Match(ctx context.Context, c Call) (Fixture, bool, error)
}

// Call is a tools/call request of a fixture tool. Input is the raw JSON of the arguments, as sent. Key is the
// idempotency key from _meta (IdempotencyKeyMeta), empty when the call has none.
type Call struct {
	Tool  string
	Input json.RawMessage
	Key   string
}

// Behavior is what a matched fixture does.
type Behavior string

const (
	// Result answers with the fixture's Text, as an error result when IsError is set.
	Result Behavior = "result"
	// Refusal answers with an error result carrying the fixture's Text, or RefusalText when it has none.
	Refusal Behavior = "refusal"
	// LostAnswer applies the call once and answers like Result, but the first answer is lost: the client sees the
	// request fail without an answer. A repeat with the same idempotency key, tool and canonical input answers with
	// the stored first answer and applies nothing. A call without a key, and a key reused with another tool or
	// input, is a protocol error. Only the /mcp path of FixtureHandler, HandlerWith and CountingHandlerWith can
	// lose an answer; elsewhere a LostAnswer fixture is a protocol error.
	LostAnswer Behavior = "lost_answer"
)

// RefusalText is the text of the error result a Refusal fixture answers with.
const RefusalText = "the call was refused by a fixture"

// Fixture is the answer to a matched call. IsError and StructuredContent apply to Result and LostAnswer; a Refusal always
// answers with an error result carrying its Text, or RefusalText when Text is empty.
type Fixture struct {
	Behavior Behavior
	Text     string
	IsError  bool
	// StructuredContent is the structured content a Result or LostAnswer answers with, next to its Text; nil answers none.
	StructuredContent any
	// Delay is how long the server waits after the match before it answers; zero answers at once. The wait ends with
	// the context of the call, and the call is then no effect. A delay below zero or above MaxDelay is a protocol
	// error, never clamped.
	Delay time.Duration
}

// MaxDelay bounds the Delay of a fixture, like MaxSlow bounds the slow tool.
const MaxDelay = MaxSlow

// ToolSpec declares a fixture tool. An empty Description is "Answered from fixtures."; an empty InputSchema is
// {"type":"object"}. A given InputSchema must be a JSON object whose type is "object", as MCP requires.
type ToolSpec struct {
	Name        string
	Description string
	InputSchema json.RawMessage
}

// FixtureHandlerTools is FixtureHandler for tools declared with a description and an input schema.
func FixtureHandlerTools(fixtures Fixtures, tools []ToolSpec) (http.Handler, *Counts, error) {
	counts := &Counts{}
	d := newDrops()
	server, err := newFixtureServer(fixtures, tools, counts, d)
	if err != nil {
		return nil, nil, err
	}
	countCalls(server, counts)
	return handlerFor(server, d), counts, nil
}

// specs declares tools by name only.
func specs(names []string) []ToolSpec {
	out := make([]ToolSpec, len(names))
	for i, name := range names {
		out[i] = ToolSpec{Name: name}
	}
	return out
}

// inputSchema returns the declared schema, or the default one, or an error for a schema MCP does not accept.
func (t ToolSpec) inputSchema() (json.RawMessage, error) {
	if len(bytes.TrimSpace(t.InputSchema)) == 0 {
		return json.RawMessage(`{"type":"object"}`), nil
	}
	var schema map[string]any
	if err := json.Unmarshal(t.InputSchema, &schema); err != nil {
		return nil, errors.New("the input schema is not a JSON object")
	}
	if schema["type"] != "object" {
		return nil, errors.New(`the input schema must have the type "object"`)
	}
	return t.InputSchema, nil
}

// defaultTools are the tools NewServer registers; a fixture tool may not take one of their names.
var defaultTools = map[string]bool{"echo": true, "add": true, "list-personas": true, "fail": true, "slow": true, "big": true}

// NewServerWith returns the server of NewServer with one more tool for each name in tools, answered from
// fixtures. It refuses a nil fixtures, an empty, duplicate or invalid tool name and a name of a default tool. Served
// on its own it cannot lose an answer, so a LostAnswer fixture is a protocol error there; use FixtureHandler.
func NewServerWith(fixtures Fixtures, tools []string) (*mcp.Server, error) {
	return newFixtureServer(fixtures, specs(tools), &Counts{}, nil)
}

// FixtureHandler is Handler for the server of NewServerWith, with Counts of its calls and effects. Its /mcp path
// can lose an answer, so it serves LostAnswer fixtures. Each handler keeps its own state of idempotency keys.
func FixtureHandler(fixtures Fixtures, tools []string) (http.Handler, *Counts, error) {
	return FixtureHandlerTools(fixtures, specs(tools))
}

// HandlerWith is FixtureHandler without the counts.
func HandlerWith(fixtures Fixtures, tools []string) (http.Handler, error) {
	handler, _, err := FixtureHandler(fixtures, tools)
	return handler, err
}

// CountingHandlerWith is CountingHandler for the server of FixtureHandler. Every tools/call is counted, a refused
// one and one without a fixture or a tool included; Counts.Effects of FixtureHandler counts the applied ones.
func CountingHandlerWith(fixtures Fixtures, tools []string) (http.Handler, func(tool string) int, error) {
	handler, counts, err := FixtureHandler(fixtures, tools)
	if err != nil {
		return nil, nil, err
	}
	return handler, counts.Calls, nil
}

// EffectObserver is implemented by a Fixtures that wants to see every call the server is about to apply
// (EventFixtures, or a store that records effects). The server calls ObserveEffect before it counts the effect in
// Counts.Effects; an error fails the call with a protocol error, and the call is then no effect and not counted. One
// observer serves one account: the call carries no account.
type EffectObserver interface {
	ObserveEffect(ctx context.Context, c Call) error
}

// ToolValidator is implemented by a Fixtures that checks the declared tools of the server being built. It runs
// after the tool names passed their own checks and may bind the Fixtures to that server; an error refuses the
// server.
type ToolValidator interface {
	ValidateTools(tools []string) error
}

// fixtureServer answers the fixture tools of one server. drops is nil when the server cannot lose an answer;
// observer is nil when the fixtures do not observe applied calls; store is the AnswerStore of the fixtures or an
// in-memory store of this server.
type fixtureServer struct {
	fixtures Fixtures
	counts   *Counts
	drops    *drops
	store    AnswerStore
	observer EffectObserver
}

func newFixtureServer(fixtures Fixtures, specs []ToolSpec, counts *Counts, d *drops) (*mcp.Server, error) {
	if fixtures == nil {
		return nil, errors.New("mcpmock: fixtures are nil")
	}
	tools := make([]string, len(specs))
	schemas := make([]json.RawMessage, len(specs))
	seen := make(map[string]bool, len(specs))
	for i, spec := range specs {
		name := spec.Name
		tools[i] = name
		if err := validToolName(name); err != nil {
			return nil, fmt.Errorf("mcpmock: fixture tool %q: %w", name, err)
		}
		if defaultTools[name] {
			return nil, fmt.Errorf("mcpmock: fixture tool %q: the name of a default tool", name)
		}
		if seen[name] {
			return nil, fmt.Errorf("mcpmock: fixture tool %q: declared twice", name)
		}
		seen[name] = true
		schema, err := spec.inputSchema()
		if err != nil {
			return nil, fmt.Errorf("mcpmock: fixture tool %q: %w", name, err)
		}
		schemas[i] = schema
	}
	if v, ok := fixtures.(ToolValidator); ok {
		if err := v.ValidateTools(tools); err != nil {
			return nil, fmt.Errorf("mcpmock: %w", err)
		}
	}
	fs := &fixtureServer{fixtures: fixtures, counts: counts, drops: d}
	fs.observer, _ = fixtures.(EffectObserver)
	if store, ok := fixtures.(AnswerStore); ok {
		fs.store = store
	} else {
		fs.store = newMemoryAnswers()
	}
	server := NewServer()
	for i, spec := range specs {
		description := spec.Description
		if description == "" {
			description = "Answered from fixtures."
		}
		server.AddTool(&mcp.Tool{Name: spec.Name, Description: description, InputSchema: schemas[i]}, fs.handler(spec.Name))
	}
	return server, nil
}

func (s *fixtureServer) handler(tool string) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var input json.RawMessage
		var meta map[string]any
		if req.Params != nil {
			input = req.Params.Arguments
			meta = req.Params.Meta
		}
		key, err := idempotencyKey(meta)
		if err != nil {
			return nil, err
		}
		canonical := canonicalOrRaw(input)
		c := Call{Tool: tool, Input: input, Key: key}
		if key != "" {
			a, r, err := s.store.Lookup(ctx, c, canonical)
			if err != nil || r != NotStored {
				return repeat(ctx, tool, canonical, a, r, err)
			}
		}
		fixture, ok, err := s.fixtures.Match(ctx, c)
		switch {
		case err != nil:
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: err.Error()}
		case !ok:
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("fixture_not_found: tool %q input %s", tool, digest(input))}
		}
		if err := wait(ctx, tool, fixture.Delay); err != nil {
			return nil, err
		}
		switch fixture.Behavior {
		case Result:
			if err := s.applied(ctx, c); err != nil {
				return nil, err
			}
			return &mcp.CallToolResult{IsError: fixture.IsError, StructuredContent: fixture.StructuredContent, Content: []mcp.Content{&mcp.TextContent{Text: fixture.Text}}}, nil
		case Refusal:
			reason := fixture.Text
			if reason == "" {
				reason = RefusalText
			}
			if err := s.applied(ctx, c); err != nil {
				return nil, err
			}
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: reason}}}, nil
		case LostAnswer:
			return s.lostAnswer(ctx, req, c, canonical, fixture)
		default:
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("unknown fixture behavior %q for tool %q", fixture.Behavior, tool)}
		}
	}
}

// lostAnswer applies a LostAnswer fixture: the call that the AnswerStore elects owner of the key counts the effect,
// flags its answer for dropping and reports the key dropped on every exit; another call under the key gets what the
// store answers (the stored answer once the owner is done, or a mismatch).
func (s *fixtureServer) lostAnswer(ctx context.Context, req *mcp.CallToolRequest, c Call, canonical string, fixture Fixture) (_ *mcp.CallToolResult, retErr error) {
	tool, key := c.Tool, c.Key
	var token string
	if req.Extra != nil && req.Extra.Header != nil {
		token = req.Extra.Header.Get(dropTokenHeader)
	}
	if s.drops == nil || token == "" || !s.drops.isLive(token) {
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("lost_answer_needs_streamable_http: tool %q is served where no answer can be lost (use /mcp of FixtureHandler)", tool)}
	}
	if key == "" {
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("idempotency_key_missing: tool %q has a lost-answer fixture, which needs _meta %q", tool, IdempotencyKeyMeta)}
	}
	stored := StoredAnswer{Tool: tool, Input: canonical, Text: fixture.Text, StructuredContent: fixture.StructuredContent, IsError: fixture.IsError}
	a, r, err := s.store.Claim(ctx, c, canonical, stored)
	if err != nil || r != Owner {
		return repeat(ctx, tool, canonical, a, r, err)
	}
	// The owner is done on every exit, so replays of the key may answer (see AnswerStore).
	defer func() {
		dropErr := s.store.Dropped(context.WithoutCancel(ctx), key)
		if dropErr != nil && retErr != nil {
			// The owner fails anyway: its protocol error carries the failed drop too.
			retErr = &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("%s; answer_store_failed: tool %q: %v", errorMessage(retErr), tool, dropErr)}
		}
		// After an applied and counted effect a Dropped error changes nothing: the answer is lost as the fixture
		// says, and a protocol error would claim that nothing happened. The store keeps the state of the key.
	}()
	if err := s.applied(ctx, c); err != nil {
		return nil, err
	}
	s.drops.flag(token)
	return &mcp.CallToolResult{IsError: fixture.IsError, StructuredContent: fixture.StructuredContent, Content: []mcp.Content{&mcp.TextContent{Text: fixture.Text}}}, nil
}

// wait holds a matched call for the delay of its fixture. A delay out of range is a protocol error; a context that
// ends first returns its error, before anything is applied.
func wait(ctx context.Context, tool string, delay time.Duration) error {
	if delay < 0 || delay > MaxDelay {
		return &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("fixture_delay_out_of_range: tool %q has a delay of %v, outside 0 to %v", tool, delay, MaxDelay)}
	}
	if delay == 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("mcpmock: fixture delay of tool %q: %w", tool, ctx.Err())
	}
}

// applied shows a call the server is about to apply to the observer of the fixtures, if any, and then counts it in
// Counts.Effects. An observer error is a protocol error, and the call is then not counted.
func (s *fixtureServer) applied(ctx context.Context, c Call) error {
	if s.observer != nil {
		if err := s.observer.ObserveEffect(ctx, c); err != nil {
			return &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("effect_observer_failed: tool %q: %v", c.Tool, err)}
		}
	}
	s.counts.addEffect(c.Tool)
	return nil
}

// errorMessage is the message of a JSON-RPC error, or the text of another error.
func errorMessage(err error) string {
	if rpc, ok := errors.AsType[*jsonrpc.Error](err); ok {
		return rpc.Message
	}
	return err.Error()
}

// canonicalOrRaw is the canonical form of an input, or its raw bytes when it is not valid JSON.
func canonicalOrRaw(input json.RawMessage) string {
	canonical, err := CanonicalInput(input)
	if err != nil {
		return string(input)
	}
	return string(canonical)
}

// digest names an input in an error without repeating it: a short hash of its canonical form, or of the raw bytes
// when it is not valid JSON.
func digest(input json.RawMessage) string {
	canonical, err := CanonicalInput(input)
	if err != nil {
		canonical = input
	}
	sum := sha256.Sum256(canonical)
	return "sha256:" + hex.EncodeToString(sum[:8])
}

// validToolName follows the rules of the MCP SDK, which only logs a name that breaks them.
func validToolName(name string) error {
	if name == "" {
		return errors.New("empty name")
	}
	if len(name) > 128 {
		return fmt.Errorf("name longer than 128 bytes (%d)", len(name))
	}
	for _, r := range name {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' && r != '-' && r != '.' {
			return fmt.Errorf("invalid character %q", r)
		}
	}
	return nil
}

// MemoryFixtures is a table of fixtures in memory. A call matches an entry of its tool whose input equals the
// call's input as canonical JSON (keys sorted, numbers as written, absent arguments, null and {} alike); the
// first entry added wins. It is safe for concurrent use.
type MemoryFixtures struct {
	mu      sync.RWMutex
	entries []memoryEntry
}

type memoryEntry struct {
	tool    string
	input   string
	fixture Fixture
}

// NewMemoryFixtures returns an empty table.
func NewMemoryFixtures() *MemoryFixtures {
	return &MemoryFixtures{}
}

// Add appends a fixture for the tool and the input. It refuses an input that is not one JSON value.
func (m *MemoryFixtures) Add(tool string, input json.RawMessage, fixture Fixture) error {
	canonical, err := CanonicalInput(input)
	if err != nil {
		return fmt.Errorf("mcpmock: fixture of tool %q: %w", tool, err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries = append(m.entries, memoryEntry{tool: tool, input: string(canonical), fixture: fixture})
	return nil
}

// Match implements Fixtures.
func (m *MemoryFixtures) Match(_ context.Context, c Call) (Fixture, bool, error) {
	canonical, err := CanonicalInput(c.Input)
	if err != nil {
		return Fixture{}, false, fmt.Errorf("mcpmock: input of tool %q: %w", c.Tool, err)
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, e := range m.entries {
		if e.tool == c.Tool && e.input == string(canonical) {
			return e.fixture, true, nil
		}
	}
	return Fixture{}, false, nil
}

// CanonicalInput returns one JSON value with sorted keys and numbers kept as written; an empty or null input is {}.
// It is the form the server passes to an AnswerStore and MemoryFixtures compares; a store backed by the database
// passes it as jsonb, where numbers are normalised (1, 1.0 and 1e0 are equal there, not here). It refuses what is not
// exactly one JSON value.
func CanonicalInput(input json.RawMessage) ([]byte, error) {
	if len(bytes.TrimSpace(input)) == 0 {
		return []byte("{}"), nil
	}
	dec := json.NewDecoder(bytes.NewReader(input))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("invalid JSON: more than one value")
	}
	if v == nil {
		return []byte("{}"), nil
	}
	out, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("canonical JSON: %w", err)
	}
	return out, nil
}
