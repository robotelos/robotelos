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

// Fixture is the answer to a matched call. IsError applies to Result and LostAnswer; a Refusal always answers with
// an error result carrying its Text, or RefusalText when Text is empty.
type Fixture struct {
	Behavior Behavior
	Text     string
	IsError  bool
}

// defaultTools are the tools NewServer registers; a fixture tool may not take one of their names.
var defaultTools = map[string]bool{"echo": true, "add": true, "list-personas": true, "fail": true, "slow": true, "big": true}

// NewServerWith returns the server of NewServer with one more tool for each name in tools, answered from
// fixtures. It refuses a nil fixtures, an empty, duplicate or invalid tool name and a name of a default tool. Served
// on its own it cannot lose an answer, so a LostAnswer fixture is a protocol error there; use FixtureHandler.
func NewServerWith(fixtures Fixtures, tools []string) (*mcp.Server, error) {
	return newFixtureServer(fixtures, tools, &Counts{}, nil)
}

// FixtureHandler is Handler for the server of NewServerWith, with Counts of its calls and effects. Its /mcp path
// can lose an answer, so it serves LostAnswer fixtures. Each handler keeps its own state of idempotency keys.
func FixtureHandler(fixtures Fixtures, tools []string) (http.Handler, *Counts, error) {
	counts := &Counts{}
	d := newDrops()
	server, err := newFixtureServer(fixtures, tools, counts, d)
	if err != nil {
		return nil, nil, err
	}
	countCalls(server, counts)
	return handlerFor(server, d), counts, nil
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

// effectObserver is implemented by a Fixtures that wants to see every applied call (EventFixtures).
type effectObserver interface {
	observeEffect(c Call)
}

// toolValidator is implemented by a Fixtures that checks the declared tools of the server being built. It runs
// after the tool names passed their own checks and may bind the Fixtures to that server.
type toolValidator interface {
	validateTools(tools []string) error
}

// fixtureServer answers the fixture tools of one server. drops is nil when the server cannot lose an answer;
// observer is nil when the fixtures do not observe applied calls.
type fixtureServer struct {
	fixtures Fixtures
	counts   *Counts
	drops    *drops
	lost     lostAnswers
	observer effectObserver
}

func newFixtureServer(fixtures Fixtures, tools []string, counts *Counts, d *drops) (*mcp.Server, error) {
	if fixtures == nil {
		return nil, errors.New("mcpmock: fixtures are nil")
	}
	seen := make(map[string]bool, len(tools))
	for _, name := range tools {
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
	}
	if v, ok := fixtures.(toolValidator); ok {
		if err := v.validateTools(tools); err != nil {
			return nil, fmt.Errorf("mcpmock: %w", err)
		}
	}
	fs := &fixtureServer{fixtures: fixtures, counts: counts, drops: d}
	fs.observer, _ = fixtures.(effectObserver)
	server := NewServer()
	for _, name := range tools {
		server.AddTool(&mcp.Tool{Name: name, Description: "Answered from fixtures.", InputSchema: json.RawMessage(`{"type":"object"}`)},
			fs.handler(name))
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
		if key != "" {
			if e := s.lost.lookup(key); e != nil {
				return repeat(ctx, e, tool, canonical)
			}
		}
		c := Call{Tool: tool, Input: input, Key: key}
		fixture, ok, err := s.fixtures.Match(ctx, c)
		switch {
		case err != nil:
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: err.Error()}
		case !ok:
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("fixture_not_found: tool %q input %s", tool, digest(input))}
		}
		switch fixture.Behavior {
		case Result:
			s.applied(c)
			return &mcp.CallToolResult{IsError: fixture.IsError, Content: []mcp.Content{&mcp.TextContent{Text: fixture.Text}}}, nil
		case Refusal:
			reason := fixture.Text
			if reason == "" {
				reason = RefusalText
			}
			s.applied(c)
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: reason}}}, nil
		case LostAnswer:
			return s.lostAnswer(ctx, req, c, canonical, fixture)
		default:
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("unknown fixture behavior %q for tool %q", fixture.Behavior, tool)}
		}
	}
}

// lostAnswer applies a LostAnswer fixture: the first call under a key stores the answer, counts the effect and
// flags its answer for dropping; a concurrent call under the same key waits for that answer instead.
func (s *fixtureServer) lostAnswer(ctx context.Context, req *mcp.CallToolRequest, c Call, canonical string, fixture Fixture) (*mcp.CallToolResult, error) {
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
	e, owner := s.lost.claim(key, tool, canonical)
	if !owner {
		return repeat(ctx, e, tool, canonical)
	}
	e.text, e.isError = fixture.Text, fixture.IsError
	s.applied(c)
	close(e.done)
	s.drops.flag(token)
	return &mcp.CallToolResult{IsError: fixture.IsError, Content: []mcp.Content{&mcp.TextContent{Text: fixture.Text}}}, nil
}

// applied counts an applied call in Counts.Effects and shows it to the observer of the fixtures, if any.
func (s *fixtureServer) applied(c Call) {
	s.counts.addEffect(c.Tool)
	if s.observer != nil {
		s.observer.observeEffect(c)
	}
}

// canonicalOrRaw is the canonical form of an input, or its raw bytes when it is not valid JSON.
func canonicalOrRaw(input json.RawMessage) string {
	canonical, err := canonicalJSON(input)
	if err != nil {
		return string(input)
	}
	return string(canonical)
}

// digest names an input in an error without repeating it: a short hash of its canonical form, or of the raw bytes
// when it is not valid JSON.
func digest(input json.RawMessage) string {
	canonical, err := canonicalJSON(input)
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
	canonical, err := canonicalJSON(input)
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
	canonical, err := canonicalJSON(c.Input)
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

// canonicalJSON returns one JSON value with sorted keys and numbers kept as written; an empty or null input is {}.
func canonicalJSON(input json.RawMessage) ([]byte, error) {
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
