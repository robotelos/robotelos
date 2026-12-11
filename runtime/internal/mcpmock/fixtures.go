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

// Call is a tools/call request of a fixture tool. Input is the raw JSON of the arguments, as sent.
type Call struct {
	Tool  string
	Input json.RawMessage
}

// Behavior is what a matched fixture does.
type Behavior string

const (
	// Result answers with the fixture's Text, as an error result when IsError is set.
	Result Behavior = "result"
	// Refusal answers with an error result carrying the fixture's Text, or RefusalText when it has none.
	Refusal Behavior = "refusal"
)

// RefusalText is the text of the error result a Refusal fixture answers with.
const RefusalText = "the call was refused by a fixture"

// Fixture is the answer to a matched call. IsError applies to Result only; a Refusal always answers with an error
// result carrying its Text, or RefusalText when Text is empty.
type Fixture struct {
	Behavior Behavior
	Text     string
	IsError  bool
}

// defaultTools are the tools NewServer registers; a fixture tool may not take one of their names.
var defaultTools = map[string]bool{"echo": true, "add": true, "list-personas": true, "fail": true, "slow": true, "big": true}

// NewServerWith returns the server of NewServer with one more tool for each name in tools, answered from
// fixtures. It refuses a nil fixtures, an empty, duplicate or invalid tool name and a name of a default tool.
func NewServerWith(fixtures Fixtures, tools []string) (*mcp.Server, error) {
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
	server := NewServer()
	for _, name := range tools {
		server.AddTool(&mcp.Tool{Name: name, Description: "Answered from fixtures.", InputSchema: json.RawMessage(`{"type":"object"}`)},
			fixtureHandler(fixtures, name))
	}
	return server, nil
}

// HandlerWith is Handler for the server of NewServerWith.
func HandlerWith(fixtures Fixtures, tools []string) (http.Handler, error) {
	server, err := NewServerWith(fixtures, tools)
	if err != nil {
		return nil, err
	}
	return handlerFor(server), nil
}

// CountingHandlerWith is CountingHandler for the server of NewServerWith. Every tools/call is counted, a refused
// one and one without a fixture or a tool included.
func CountingHandlerWith(fixtures Fixtures, tools []string) (http.Handler, func(tool string) int, error) {
	server, err := NewServerWith(fixtures, tools)
	if err != nil {
		return nil, nil, err
	}
	handler, count := counting(server)
	return handler, count, nil
}

func fixtureHandler(fixtures Fixtures, tool string) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var input json.RawMessage
		if req.Params != nil {
			input = req.Params.Arguments
		}
		fixture, ok, err := fixtures.Match(ctx, Call{Tool: tool, Input: input})
		switch {
		case err != nil:
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: err.Error()}
		case !ok:
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("fixture_not_found: tool %q input %s", tool, digest(input))}
		}
		switch fixture.Behavior {
		case Result:
			return &mcp.CallToolResult{IsError: fixture.IsError, Content: []mcp.Content{&mcp.TextContent{Text: fixture.Text}}}, nil
		case Refusal:
			reason := fixture.Text
			if reason == "" {
				reason = RefusalText
			}
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: reason}}}, nil
		default:
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("unknown fixture behavior %q for tool %q", fixture.Behavior, tool)}
		}
	}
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
