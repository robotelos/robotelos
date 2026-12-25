// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpmock

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// A fixture with a delay answers only after the delay; the zero delay answers at once.
func TestAFixtureDelayIsHonouredBeforeTheAnswer(t *testing.T) {
	f := fixtures(t, func(f *MemoryFixtures) error {
		if err := f.Add("book_table", json.RawMessage(`{"party":2}`), Fixture{Behavior: Result, Text: "booked", Delay: 300 * time.Millisecond}); err != nil {
			return err
		}
		return f.Add("book_table", json.RawMessage(`{"party":3}`), Fixture{Behavior: Result, Text: "at once"})
	})
	handler, counts, err := FixtureHandler(f, []string{"book_table"})
	if err != nil {
		t.Fatal(err)
	}
	session := connect(t, handler)

	start := time.Now()
	res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "book_table", Arguments: map[string]any{"party": 2}})
	if err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed < 300*time.Millisecond {
		t.Errorf("answered after %v, want at least the delay of 300ms", elapsed)
	}
	if got := text(t, res); got != "booked" {
		t.Errorf("text = %q, want booked", got)
	}
	res, err = session.CallTool(t.Context(), &mcp.CallToolParams{Name: "book_table", Arguments: map[string]any{"party": 3}})
	if err != nil || text(t, res) != "at once" {
		t.Fatalf("undelayed call = %+v, %v", res, err)
	}
	if got := counts.Effects("book_table"); got != 2 {
		t.Errorf("effects = %d, want 2", got)
	}
}

// A call whose context ends during the delay returns without the answer and is no effect.
func TestAFixtureDelayEndsWithTheContextOfTheCallAndAppliesNothing(t *testing.T) {
	f := fixtures(t, func(f *MemoryFixtures) error {
		return f.Add("book_table", nil, Fixture{Behavior: Result, Text: "booked", Delay: time.Second})
	})
	handler, counts, err := FixtureHandler(f, []string{"book_table"})
	if err != nil {
		t.Fatal(err)
	}
	session := connect(t, handler)
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "book_table"})
	if err == nil {
		t.Fatalf("call = %+v, want an error after the context ended", res)
	}
	if elapsed := time.Since(start); elapsed > 900*time.Millisecond {
		t.Errorf("returned after %v; the delay was not cut short", elapsed)
	}
	if got := counts.Calls("book_table"); got != 1 {
		t.Fatalf("calls = %d, want 1", got)
	}
	// Past the end of the delay, a server that ignored the cancellation would have applied the call.
	time.Sleep(time.Until(start.Add(1500 * time.Millisecond)))
	if got := counts.Effects("book_table"); got != 0 {
		t.Errorf("effects = %d, want 0 for a call cancelled during its delay", got)
	}
}

// A delay outside 0 to MaxDelay is a protocol error, never a silent clamp, and no effect.
func TestAFixtureDelayOutOfRangeIsAProtocolError(t *testing.T) {
	for name, delay := range map[string]time.Duration{"negative": -time.Millisecond, "too long": MaxDelay + time.Millisecond} {
		t.Run(name, func(t *testing.T) {
			f := fixtures(t, func(f *MemoryFixtures) error {
				return f.Add("book_table", nil, Fixture{Behavior: Result, Text: "booked", Delay: delay})
			})
			handler, counts, err := FixtureHandler(f, []string{"book_table"})
			if err != nil {
				t.Fatal(err)
			}
			res, err := connect(t, handler).CallTool(t.Context(), &mcp.CallToolParams{Name: "book_table"})
			protocolError(t, res, err, "fixture_delay_out_of_range")
			if got := counts.Effects("book_table"); got != 0 {
				t.Errorf("effects = %d, want 0", got)
			}
		})
	}
}

// Declared tools carry the description and input schema they were declared with.
func TestDeclaredToolsCarryTheirDescriptionAndInputSchema(t *testing.T) {
	f := fixtures(t, func(f *MemoryFixtures) error {
		return f.Add("book_table", json.RawMessage(`{"party":2}`), Fixture{Behavior: Result, Text: "booked"})
	})
	schema := json.RawMessage(`{"type":"object","properties":{"party":{"type":"integer"}},"required":["party"]}`)
	handler, _, err := FixtureHandlerTools(f, []ToolSpec{
		{Name: "book_table", Description: "Book a table.", InputSchema: schema},
		{Name: "plain"},
	})
	if err != nil {
		t.Fatal(err)
	}
	session := connect(t, handler)
	list, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]*mcp.Tool{}
	for _, tool := range list.Tools {
		byName[tool.Name] = tool
	}
	book, plain := byName["book_table"], byName["plain"]
	if book == nil || plain == nil || byName["echo"] == nil {
		t.Fatalf("tools = %v; want book_table, plain and the default tools", byName)
	}
	if book.Description != "Book a table." {
		t.Errorf("description = %q", book.Description)
	}
	got, err := json.Marshal(book.InputSchema)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), `"required":["party"]`) {
		t.Errorf("input schema = %s, want the declared one", got)
	}
	if plain.Description != "Answered from fixtures." {
		t.Errorf("default description = %q", plain.Description)
	}
	res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "book_table", Arguments: map[string]any{"party": 2}})
	if err != nil || text(t, res) != "booked" {
		t.Fatalf("call = %+v, %v", res, err)
	}
}

// A declared input schema that is not an object schema is refused when the server is built, not with a panic.
func TestADeclaredInputSchemaMustBeAnObjectSchema(t *testing.T) {
	for name, schema := range map[string]string{
		"not JSON":       `{`,
		"not an object":  `[1]`,
		"no object type": `{"type":"string"}`,
		"type missing":   `{"properties":{}}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := FixtureHandlerTools(NewMemoryFixtures(), []ToolSpec{{Name: "t", InputSchema: json.RawMessage(schema)}})
			if err == nil || !strings.Contains(err.Error(), `fixture tool "t"`) || !strings.Contains(err.Error(), "input schema") {
				t.Fatalf("err = %v, want a refusal of the input schema of tool t", err)
			}
		})
	}
	if _, _, err := FixtureHandlerTools(NewMemoryFixtures(), []ToolSpec{{Name: "echo"}}); err == nil {
		t.Fatal("a declared tool may not take the name of a default tool")
	}
}
