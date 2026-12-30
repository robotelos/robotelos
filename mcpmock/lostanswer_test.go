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
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// lostAnswerServer serves a table with a LostAnswer fixture of book_table for {"party":2}, a Result fixture of
// lookup and a LostAnswer fixture of cancel_booking, and returns a session over /mcp and the counts.
func lostAnswerServer(t *testing.T) (*mcp.ClientSession, *Counts) {
	t.Helper()
	f := fixtures(t, func(f *MemoryFixtures) error {
		if err := f.Add("book_table", json.RawMessage(`{"party":2}`), Fixture{Behavior: LostAnswer, Text: "booked #1"}); err != nil {
			return err
		}
		if err := f.Add("book_table", json.RawMessage(`{"party":3}`), Fixture{Behavior: LostAnswer, Text: "booked #2"}); err != nil {
			return err
		}
		if err := f.Add("cancel_booking", json.RawMessage(`{"party":2}`), Fixture{Behavior: LostAnswer, Text: "cancelled"}); err != nil {
			return err
		}
		return f.Add("lookup", nil, Fixture{Behavior: Result, Text: "found"})
	})
	handler, counts, err := FixtureHandler(f, []string{"book_table", "cancel_booking", "lookup"})
	if err != nil {
		t.Fatal(err)
	}
	return connect(t, handler), counts
}

func keyed(tool string, args map[string]any, key any) *mcp.CallToolParams {
	return &mcp.CallToolParams{Name: tool, Arguments: args, Meta: mcp.Meta{IdempotencyKeyMeta: key}}
}

// lostError asserts that a call failed in transport: an error, no result and no invalid-params error of the server.
func lostError(t *testing.T, res *mcp.CallToolResult, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("err = nil, result = %+v; want the answer lost", res)
	}
	var rpc *jsonrpc.Error
	if errors.As(err, &rpc) && rpc.Code == jsonrpc.CodeInvalidParams {
		t.Fatalf("err = %v, a protocol error; want a lost answer", err)
	}
	if res != nil {
		t.Fatalf("result = %+v next to the error, want none", res)
	}
}

func TestLostAnswerDropsTheFirstAnswerAndRepeatsItWithoutASecondEffect(t *testing.T) {
	session, counts := lostAnswerServer(t)
	ctx := context.Background()
	party2 := map[string]any{"party": 2}

	res, err := session.CallTool(ctx, keyed("book_table", party2, "k-1"))
	lostError(t, res, err)
	if got := counts.Effects("book_table"); got != 1 {
		t.Fatalf("effects after the lost answer = %d, want 1", got)
	}

	// The session is still usable, and the repeat under the same key answers with the first result.
	res, err = session.CallTool(ctx, keyed("book_table", party2, "k-1"))
	if err != nil {
		t.Fatalf("repeat: %v", err)
	}
	if res.IsError || text(t, res) != "booked #1" {
		t.Errorf("repeat = %v %q, want booked #1", res.IsError, text(t, res))
	}
	if calls, effects := counts.Calls("book_table"), counts.Effects("book_table"); calls != 2 || effects != 1 {
		t.Errorf("calls, effects = %d, %d; want 2, 1", calls, effects)
	}

	// A different key is a second effect, whose first answer is lost too.
	res, err = session.CallTool(ctx, keyed("book_table", party2, "k-2"))
	lostError(t, res, err)
	if got := counts.Effects("book_table"); got != 2 {
		t.Errorf("effects after another key = %d, want 2", got)
	}
}

func TestLostAnswerRefusesWhatItCannotRecognise(t *testing.T) {
	session, counts := lostAnswerServer(t)
	ctx := context.Background()
	party2 := map[string]any{"party": 2}

	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "book_table", Arguments: party2})
	protocolError(t, res, err, "idempotency_key_missing")
	res, err = session.CallTool(ctx, keyed("book_table", party2, 42))
	protocolError(t, res, err, "idempotency_key_not_a_string")
	res, err = session.CallTool(ctx, keyed("lookup", nil, true))
	protocolError(t, res, err, "idempotency_key_not_a_string")
	if got := counts.Effects("book_table"); got != 0 {
		t.Fatalf("effects of refused calls = %d, want 0", got)
	}

	res, err = session.CallTool(ctx, keyed("book_table", party2, "k-1"))
	lostError(t, res, err)
	// The same key with another input or another tool is never answered with the stored result.
	res, err = session.CallTool(ctx, keyed("book_table", map[string]any{"party": 3}, "k-1"))
	protocolError(t, res, err, "idempotency_key_reused_with_other_input")
	res, err = session.CallTool(ctx, keyed("cancel_booking", party2, "k-1"))
	protocolError(t, res, err, "idempotency_key_reused_with_other_input")
	res, err = session.CallTool(ctx, keyed("lookup", nil, "k-1"))
	protocolError(t, res, err, "idempotency_key_reused_with_other_input")
	if b, c, l := counts.Effects("book_table"), counts.Effects("cancel_booking"), counts.Effects("lookup"); b != 1 || c != 0 || l != 0 {
		t.Errorf("effects = %d, %d, %d; want 1, 0, 0", b, c, l)
	}
	if got := counts.Calls("book_table"); got != 4 {
		t.Errorf("calls = %d, want 4", got)
	}
}

func TestLostAnswerSameKeyConcurrentlyIsOneEffect(t *testing.T) {
	session, counts := lostAnswerServer(t)
	ctx := context.Background()
	const n = 8
	var mu sync.Mutex
	lost, answered := 0, 0
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			res, err := session.CallTool(ctx, keyed("book_table", map[string]any{"party": 2}, "k-same"))
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				var rpc *jsonrpc.Error
				if errors.As(err, &rpc) && rpc.Code == jsonrpc.CodeInvalidParams {
					t.Errorf("protocol error %v", err)
				}
				lost++
				return
			}
			if len(res.Content) != 1 {
				t.Errorf("content = %d items", len(res.Content))
				return
			}
			if tc, ok := res.Content[0].(*mcp.TextContent); !ok || tc.Text != "booked #1" {
				t.Errorf("answer = %v", res.Content[0])
			}
			answered++
		})
	}
	wg.Wait()
	if lost != 1 || answered != n-1 {
		t.Errorf("lost, answered = %d, %d; want 1, %d", lost, answered, n-1)
	}
	if calls, effects := counts.Calls("book_table"), counts.Effects("book_table"); calls != n || effects != 1 {
		t.Errorf("calls, effects = %d, %d; want %d, 1", calls, effects, n)
	}
}

func TestEffectsCountAppliedCallsOnly(t *testing.T) {
	f := fixtures(t, func(f *MemoryFixtures) error {
		if err := f.Add("lookup", nil, Fixture{Behavior: Result, Text: "found"}); err != nil {
			return err
		}
		return f.Add("cancel_booking", nil, Fixture{Behavior: Refusal})
	})
	handler, counts, err := FixtureHandler(f, []string{"lookup", "cancel_booking", "book_table"})
	if err != nil {
		t.Fatal(err)
	}
	session := connect(t, handler)
	ctx := context.Background()
	res, err := session.CallTool(ctx, keyed("lookup", nil, "k-1"))
	if err != nil || text(t, res) != "found" {
		t.Fatalf("lookup = %+v, %v", res, err)
	}
	// A Result fixture is applied again under the same key: only LostAnswer remembers keys.
	if res, err = session.CallTool(ctx, keyed("lookup", nil, "k-1")); err != nil || text(t, res) != "found" {
		t.Fatalf("lookup again = %+v, %v", res, err)
	}
	if res, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "cancel_booking"}); err != nil || !res.IsError {
		t.Fatalf("cancel_booking = %+v, %v", res, err)
	}
	res, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "book_table"})
	protocolError(t, res, err, "fixture_not_found")
	for tool, want := range map[string][2]int{"lookup": {2, 2}, "cancel_booking": {1, 1}, "book_table": {1, 0}} {
		if calls, effects := counts.Calls(tool), counts.Effects(tool); calls != want[0] || effects != want[1] {
			t.Errorf("%s: calls, effects = %d, %d; want %v", tool, calls, effects, want)
		}
	}
}

// forging adds a drop token header to every request, as a client trying to fake a drop would.
type forging struct{ value string }

func (f forging) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set(dropTokenHeader, f.value)
	res, err := http.DefaultTransport.RoundTrip(r)
	if err != nil {
		return nil, fmt.Errorf("forging round trip: %w", err)
	}
	return res, nil
}

func TestLostAnswerNeedsTheStreamableHandlerAndCannotBeFaked(t *testing.T) {
	f := fixtures(t, func(f *MemoryFixtures) error {
		if err := f.Add("book_table", nil, Fixture{Behavior: LostAnswer, Text: "booked"}); err != nil {
			return err
		}
		return f.Add("lookup", nil, Fixture{Behavior: Result, Text: "found"})
	})
	handler, counts, err := FixtureHandler(f, []string{"book_table", "lookup"})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	httpClient := &http.Client{Transport: forging{value: "forged"}}

	// Over /sse no answer can be dropped, and a header of the client does not change that.
	sse, err := client.Connect(ctx, &mcp.SSEClientTransport{Endpoint: server.URL + "/sse", HTTPClient: httpClient}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sse.Close() })
	res, err := sse.CallTool(ctx, keyed("book_table", nil, "k-1"))
	protocolError(t, res, err, "lost_answer_needs_streamable_http")

	// Over /mcp a header of the client neither drops a normal answer nor keeps a lost one.
	streamable, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: server.URL + "/mcp", HTTPClient: httpClient}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = streamable.Close() })
	if res, err = streamable.CallTool(ctx, keyed("lookup", nil, "k-2")); err != nil || text(t, res) != "found" {
		t.Fatalf("lookup = %+v, %v", res, err)
	}
	res, err = streamable.CallTool(ctx, keyed("book_table", nil, "k-1"))
	lostError(t, res, err)
	if got := counts.Effects("book_table"); got != 1 {
		t.Errorf("effects = %d, want 1", got)
	}
}

func TestBareServerRefusesALostAnswer(t *testing.T) {
	f := fixtures(t, func(f *MemoryFixtures) error {
		return f.Add("book_table", nil, Fixture{Behavior: LostAnswer, Text: "booked"})
	})
	server, err := NewServerWith(f, []string{"book_table"})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil))
	t.Cleanup(ts.Close)
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: ts.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	res, err := session.CallTool(context.Background(), keyed("book_table", nil, "k-1"))
	protocolError(t, res, err, "lost_answer_needs_streamable_http")
}

func TestFixtureHandlerValidatesLikeHandlerWith(t *testing.T) {
	if _, _, err := FixtureHandler(NewMemoryFixtures(), []string{"echo"}); err == nil {
		t.Error("FixtureHandler with a default tool name = nil error")
	}
	if _, _, err := FixtureHandler(nil, nil); err == nil {
		t.Error("FixtureHandler with nil fixtures = nil error")
	}
}

func TestNumbersWrittenDifferentlyDoNotMatch(t *testing.T) {
	f := fixtures(t, func(f *MemoryFixtures) error {
		return f.Add("t", json.RawMessage(`{"n":1}`), Fixture{Behavior: Result, Text: "one"})
	})
	for _, input := range []string{`{"n":1.0}`, `{"n":1e0}`} {
		if _, ok, err := f.Match(context.Background(), Call{Tool: "t", Input: json.RawMessage(input)}); err != nil || ok {
			t.Errorf("%s matched %s: ok = %v, err = %v", input, `{"n":1}`, ok, err)
		}
	}
	if _, ok, _ := f.Match(context.Background(), Call{Tool: "t", Input: json.RawMessage(`{"n":1}`)}); !ok {
		t.Error(`{"n":1} did not match itself`)
	}
}

type keyRecorder struct {
	mu   sync.Mutex
	keys []string
}

func (k *keyRecorder) Match(_ context.Context, c Call) (Fixture, bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.keys = append(k.keys, c.Key)
	return Fixture{Behavior: Result, Text: "ok"}, true, nil
}

func TestMatchSeesTheKey(t *testing.T) {
	rec := &keyRecorder{}
	session := connect(t, mustHandler(t, rec, []string{"lookup"}))
	ctx := context.Background()
	if _, err := session.CallTool(ctx, keyed("lookup", nil, "k-9")); err != nil {
		t.Fatal(err)
	}
	if _, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "lookup"}); err != nil {
		t.Fatal(err)
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.keys) != 2 || rec.keys[0] != "k-9" || rec.keys[1] != "" {
		t.Errorf("keys = %q, want [k-9 \"\"]", rec.keys)
	}
}

func TestARepeatOfALostAnswerCarriesItsStructuredContent(t *testing.T) {
	table := NewMemoryFixtures()
	if err := table.Add("book", nil, Fixture{Behavior: LostAnswer, StructuredContent: map[string]any{"booking": "R-1"}}); err != nil {
		t.Fatal(err)
	}
	handler, counts, err := FixtureHandler(table, []string{"book"})
	if err != nil {
		t.Fatal(err)
	}
	session := connect(t, handler)
	res, err := session.CallTool(t.Context(), keyed("book", nil, "k-1"))
	lostError(t, res, err)
	res, err = session.CallTool(t.Context(), keyed("book", nil, "k-1"))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := res.StructuredContent.(map[string]any); got["booking"] != "R-1" || counts.Effects("book") != 1 {
		t.Fatalf("the repeat answers %v after %d effects, want R-1 after one", res.StructuredContent, counts.Effects("book"))
	}
}
