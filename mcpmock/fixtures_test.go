// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpmock

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func connect(t *testing.T, handler http.Handler) *mcp.ClientSession {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: server.URL + "/mcp"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func text(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if len(res.Content) != 1 {
		t.Fatalf("content = %d items, want 1", len(res.Content))
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("content = %T, want text", res.Content[0])
	}
	return tc.Text
}

func fixtures(t *testing.T, add func(*MemoryFixtures) error) *MemoryFixtures {
	t.Helper()
	f := NewMemoryFixtures()
	if err := add(f); err != nil {
		t.Fatal(err)
	}
	return f
}

// protocolError asserts that err is a JSON-RPC error of code invalid params whose message contains want, and not a
// tool result.
func protocolError(t *testing.T, res *mcp.CallToolResult, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("err = nil, result = %+v; want a protocol error", res)
	}
	var rpc *jsonrpc.Error
	if !errors.As(err, &rpc) {
		t.Fatalf("err = %T %v, want *jsonrpc.Error", err, err)
	}
	if rpc.Code != jsonrpc.CodeInvalidParams {
		t.Errorf("code = %d, want %d", rpc.Code, jsonrpc.CodeInvalidParams)
	}
	if !strings.Contains(rpc.Message, want) {
		t.Errorf("message = %q, want it to contain %q", rpc.Message, want)
	}
}

func TestFixtureResultIsServedForTheMatchingInput(t *testing.T) {
	f := fixtures(t, func(f *MemoryFixtures) error {
		if err := f.Add("book_table", json.RawMessage(`{"party":2,"time":"19:00"}`), Fixture{Behavior: Result, Text: "booked"}); err != nil {
			return err
		}
		return f.Add("book_table", json.RawMessage(`{"party":3}`), Fixture{Behavior: Result, Text: "full", IsError: true})
	})
	handler, err := HandlerWith(f, []string{"book_table"})
	if err != nil {
		t.Fatal(err)
	}
	session := connect(t, handler)
	ctx := context.Background()

	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "book_table", Arguments: map[string]any{"time": "19:00", "party": 2}})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError || text(t, res) != "booked" {
		t.Errorf("result = %v %q, want booked", res.IsError, text(t, res))
	}
	res, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "book_table", Arguments: map[string]any{"party": 3}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || text(t, res) != "full" {
		t.Errorf("result = %v %q, want an error result full", res.IsError, text(t, res))
	}
}

func TestFixtureToolIsListedNextToTheDefaults(t *testing.T) {
	handler, err := HandlerWith(NewMemoryFixtures(), []string{"book_table"})
	if err != nil {
		t.Fatal(err)
	}
	session := connect(t, handler)
	list, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, tool := range list.Tools {
		names[tool.Name] = true
	}
	for _, want := range []string{"book_table", "echo", "add", "list-personas", "fail", "slow", "big"} {
		if !names[want] {
			t.Errorf("tools/list misses %q: %v", want, names)
		}
	}
	// The defaults keep their behaviour.
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "echo", Arguments: map[string]any{"message": "hi"}})
	if err != nil || res.IsError || text(t, res) != "hi" {
		t.Errorf("echo = %+v, %v", res, err)
	}
}

func TestRefusalFixtureIsAnErrorResultCountedOnce(t *testing.T) {
	f := fixtures(t, func(f *MemoryFixtures) error {
		return f.Add("cancel_booking", nil, Fixture{Behavior: Refusal})
	})
	handler, count, err := CountingHandlerWith(f, []string{"cancel_booking"})
	if err != nil {
		t.Fatal(err)
	}
	session := connect(t, handler)
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "cancel_booking", Arguments: map[string]any{}})
	if err != nil {
		t.Fatalf("err = %v, want a refusal result", err)
	}
	if !res.IsError || text(t, res) != RefusalText {
		t.Errorf("result = %v %q, want IsError with %q", res.IsError, text(t, res), RefusalText)
	}
	if got := count("cancel_booking"); got != 1 {
		t.Errorf("count = %d, want 1", got)
	}
}

func TestNoFixtureIsAProtocolErrorAndCounted(t *testing.T) {
	handler, count, err := CountingHandlerWith(NewMemoryFixtures(), []string{"book_table"})
	if err != nil {
		t.Fatal(err)
	}
	session := connect(t, handler)
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "book_table", Arguments: map[string]any{"party": 2}})
	protocolError(t, res, err, `fixture_not_found: tool "book_table" input `)
	if got := count("book_table"); got != 1 {
		t.Errorf("count = %d, want 1", got)
	}
	// An unknown tool is counted too.
	_, _ = session.CallTool(context.Background(), &mcp.CallToolParams{Name: "nope"})
	if got := count("nope"); got != 1 {
		t.Errorf("count nope = %d, want 1", got)
	}
}

type failingFixtures struct{ err error }

func (f failingFixtures) Match(context.Context, Call) (Fixture, bool, error) {
	return Fixture{}, false, f.err
}

type fixedFixtures struct{ fixture Fixture }

func (f fixedFixtures) Match(context.Context, Call) (Fixture, bool, error) {
	return f.fixture, true, nil
}

func TestMatchErrorIsAProtocolError(t *testing.T) {
	handler, err := HandlerWith(failingFixtures{err: errors.New("fixture store down")}, []string{"book_table"})
	if err != nil {
		t.Fatal(err)
	}
	session := connect(t, handler)
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "book_table"})
	protocolError(t, res, err, "fixture store down")
}

func TestUnknownBehaviorIsAProtocolError(t *testing.T) {
	handler, err := HandlerWith(fixedFixtures{fixture: Fixture{Behavior: "explode"}}, []string{"book_table"})
	if err != nil {
		t.Fatal(err)
	}
	session := connect(t, handler)
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "book_table"})
	protocolError(t, res, err, `unknown fixture behavior "explode"`)
}

func TestDeclaredToolNamesAreValidated(t *testing.T) {
	for name, tools := range map[string][]string{
		"empty":       {""},
		"duplicate":   {"book_table", "book_table"},
		"invalid":     {"book table"},
		"too long":    {strings.Repeat("x", 129)},
		"overlapping": {"echo"},
	} {
		if _, err := NewServerWith(NewMemoryFixtures(), tools); err == nil {
			t.Errorf("%s: NewServerWith(%q) = nil error", name, tools)
		}
		if _, err := HandlerWith(NewMemoryFixtures(), tools); err == nil {
			t.Errorf("%s: HandlerWith(%q) = nil error", name, tools)
		}
		if _, _, err := CountingHandlerWith(NewMemoryFixtures(), tools); err == nil {
			t.Errorf("%s: CountingHandlerWith(%q) = nil error", name, tools)
		}
	}
	if _, err := NewServerWith(nil, []string{"book_table"}); err == nil {
		t.Error("nil fixtures: NewServerWith = nil error")
	}
}

func TestMemoryFixturesMatchCanonicalInput(t *testing.T) {
	f := fixtures(t, func(f *MemoryFixtures) error {
		if err := f.Add("t", json.RawMessage(`{}`), Fixture{Behavior: Result, Text: "empty"}); err != nil {
			return err
		}
		if err := f.Add("t", json.RawMessage(`{"b":[1,2],"a":{"y":1,"x":12345678901234567890}}`), Fixture{Behavior: Result, Text: "nested"}); err != nil {
			return err
		}
		if err := f.Add("t", json.RawMessage(`{"b":[1,2]}`), Fixture{Behavior: Result, Text: "first"}); err != nil {
			return err
		}
		return f.Add("t", json.RawMessage(`{"b":[1,2]}`), Fixture{Behavior: Result, Text: "second"})
	})
	ctx := context.Background()
	for _, tc := range []struct {
		input string
		want  string
		ok    bool
	}{
		{"", "empty", true},
		{"null", "empty", true},
		{" { } ", "empty", true},
		{`{"a":{"x":12345678901234567890,"y":1},"b":[1,2]}`, "nested", true},
		{`{"a":{"x":12345678901234567891,"y":1},"b":[1,2]}`, "", false}, // numbers stay exact
		{`{"b":[2,1]}`, "", false},
		{`{"b":[1,2]}`, "first", true}, // first match wins
	} {
		got, ok, err := f.Match(ctx, Call{Tool: "t", Input: json.RawMessage(tc.input)})
		if err != nil {
			t.Fatalf("%q: %v", tc.input, err)
		}
		if ok != tc.ok || got.Text != tc.want {
			t.Errorf("%q: got %q %v, want %q %v", tc.input, got.Text, ok, tc.want, tc.ok)
		}
	}
	if _, ok, _ := f.Match(ctx, Call{Tool: "other"}); ok {
		t.Error("another tool matched")
	}
	if _, _, err := f.Match(ctx, Call{Tool: "t", Input: json.RawMessage(`{"a":`)}); err == nil {
		t.Error("invalid input: err = nil")
	}
	if _, _, err := f.Match(ctx, Call{Tool: "t", Input: json.RawMessage(`{} {}`)}); err == nil {
		t.Error("trailing input: err = nil")
	}
	if err := NewMemoryFixtures().Add("t", json.RawMessage(`{"a":`), Fixture{Behavior: Result}); err == nil {
		t.Error("Add with invalid input: err = nil")
	}
}

func TestFixturesServeConcurrentCalls(t *testing.T) {
	f := NewMemoryFixtures()
	handler, count, err := CountingHandlerWith(f, []string{"lookup"})
	if err != nil {
		t.Fatal(err)
	}
	session := connect(t, handler)
	ctx := context.Background()
	const n = 16
	for i := range n {
		if err := f.Add("lookup", json.RawMessage(fmt.Sprintf(`{"id":%d}`, i)), Fixture{Behavior: Result, Text: strconv.Itoa(i)}); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			// Adding while serving is safe.
			_ = f.Add("unused", nil, Fixture{Behavior: Result})
			res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "lookup", Arguments: map[string]any{"id": i}})
			if err != nil {
				t.Error(err)
				return
			}
			if len(res.Content) != 1 {
				t.Errorf("lookup %d: content = %d items, want 1", i, len(res.Content))
				return
			}
			tc, ok := res.Content[0].(*mcp.TextContent)
			if !ok || tc.Text != strconv.Itoa(i) {
				t.Errorf("lookup %d = %v", i, res.Content[0])
			}
		})
	}
	wg.Wait()
	if got := count("lookup"); got != n {
		t.Errorf("count = %d, want %d", got, n)
	}
}

func TestRefusalFixtureCarriesItsOwnReasonWhenSet(t *testing.T) {
	f := fixtures(t, func(f *MemoryFixtures) error {
		return f.Add("cancel_booking", nil, Fixture{Behavior: Refusal, Text: "no table for 2 on that evening"})
	})
	session := connect(t, mustHandler(t, f, []string{"cancel_booking"}))
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "cancel_booking", Arguments: map[string]any{}})
	if err != nil {
		t.Fatalf("err = %v, want a refusal result", err)
	}
	if !res.IsError || text(t, res) != "no table for 2 on that evening" {
		t.Errorf("result = %v %q, want IsError with the fixture's own reason", res.IsError, text(t, res))
	}
}

func mustHandler(t *testing.T, f Fixtures, tools []string) http.Handler {
	t.Helper()
	h, err := HandlerWith(f, tools)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestFixtureResultCanCarryStructuredContent(t *testing.T) {
	f := fixtures(t, func(f *MemoryFixtures) error {
		return f.Add("freebusy", json.RawMessage(`{}`), Fixture{Behavior: Result, Text: "see structured", StructuredContent: map[string]any{"events": []any{map[string]any{"begin": "x"}}}})
	})
	handler, err := HandlerWith(f, []string{"freebusy"})
	if err != nil {
		t.Fatal(err)
	}
	session := connect(t, handler)
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "freebusy", Arguments: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(res.StructuredContent)
	if err != nil || string(got) != `{"events":[{"begin":"x"}]}` {
		t.Fatalf("structured content = %s, %v", got, err)
	}
	if text(t, res) != "see structured" {
		t.Fatalf("text = %q", text(t, res))
	}
}
