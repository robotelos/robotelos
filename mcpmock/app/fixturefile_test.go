// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const jsonFixtures = `{
  "tools": [
    {"name": "book_table", "description": "Book a table.", "input_schema": {"type": "object", "properties": {"party": {"type": "integer"}}}},
    {"name": "cancel_booking"}
  ],
  "fixtures": [
    {"tool": "book_table", "input": {"party": 2}, "behavior": "result", "text": "booked #1"},
    {"tool": "book_table", "input": {"party": 9}, "behavior": "result", "text": "too many", "is_error": true},
    {"tool": "book_table", "input": {"party": 3}, "behavior": "refusal", "text": "fully booked"},
    {"tool": "book_table", "input": {"party": 4}, "behavior": "result", "text": "slowly booked", "delay": "300ms"},
    {"tool": "cancel_booking", "input": {"booking": "b-1"}, "behavior": "lost_answer", "text": "cancelled b-1"}
  ]
}`

const yamlFixtures = `# fixtures of the dinner test
tools:
  - name: book_table
    description: Book a table.
    input_schema:
      type: object
      properties:
        party: {type: integer}
fixtures:
  - tool: book_table
    input: {party: 2}
    behavior: result
    text: "booked #1"
  - tool: book_table
    input: {party: 3}
    behavior: refusal
`

func call(t *testing.T, timeout time.Duration, base string, args map[string]any) (*mcp.CallToolResult, error) {
	t.Helper()
	return callTool(t, timeout, base, "book_table", args)
}

// callTool connects to /mcp with the API key and calls the tool.
func callTool(t *testing.T, timeout time.Duration, base, tool string, args map[string]any) (*mcp.CallToolResult, error) {
	t.Helper()
	transport := &mcp.StreamableClientTransport{Endpoint: base + "/mcp", HTTPClient: &http.Client{Transport: headerTransport{"X-API-Key": fakeKey}}}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(t.Context(), transport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	ctx := t.Context()
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		return nil, fmt.Errorf("call %s: %w", tool, err)
	}
	return res, nil
}

func resultText(res *mcp.CallToolResult) string {
	if res == nil || len(res.Content) != 1 {
		return ""
	}
	if tc, ok := res.Content[0].(*mcp.TextContent); ok {
		return tc.Text
	}
	return ""
}

func withFixtures(t *testing.T, name, content string) map[string]string {
	t.Helper()
	values := apiKeyEnv(t)
	values["ROBOTELOS_MCPMOCK_FIXTURES_FILE"] = writeFile(t, name, content)
	return values
}

func TestAJSONFixtureFileDeclaresToolsAndTheirAnswers(t *testing.T) {
	base, _ := serve(t, withFixtures(t, "fixtures.json", jsonFixtures))
	for _, c := range []struct {
		party   int
		text    string
		isError bool
	}{{2, "booked #1", false}, {9, "too many", true}, {3, "fully booked", true}} {
		res, err := call(t, 0, base, map[string]any{"party": c.party})
		if err != nil || resultText(res) != c.text || res.IsError != c.isError {
			t.Fatalf("party %d: %+v, %v; want %q error=%v", c.party, res, err, c.text, c.isError)
		}
	}
	if got, err := echo(t, base, "/mcp", map[string]string{"X-API-Key": fakeKey}); err != nil || got != "hello" {
		t.Fatalf("the built-in tools stay: echo = %q, %v", got, err)
	}
}

func TestAYAMLFixtureFileIsReadLikeJSON(t *testing.T) {
	for _, name := range []string{"fixtures.yaml", "fixtures.yml"} {
		base, _ := serve(t, withFixtures(t, name, yamlFixtures))
		res, err := call(t, 0, base, map[string]any{"party": 2})
		if err != nil || resultText(res) != "booked #1" {
			t.Fatalf("%s: %+v, %v", name, res, err)
		}
		res, err = call(t, 0, base, map[string]any{"party": 3})
		if err != nil || !res.IsError || resultText(res) != "the call was refused by a fixture" {
			t.Fatalf("%s refusal: %+v, %v", name, res, err)
		}
	}
}

func TestAFixtureDelayFromTheFileIsHonouredAndEndsWithTheCall(t *testing.T) {
	base, _ := serve(t, withFixtures(t, "fixtures.json", jsonFixtures))
	start := time.Now()
	res, err := call(t, 0, base, map[string]any{"party": 4})
	if err != nil || resultText(res) != "slowly booked" || time.Since(start) < 300*time.Millisecond {
		t.Fatalf("delayed call = %+v, %v after %v; want the answer after 300ms", res, err, time.Since(start))
	}
	if res, err := call(t, 50*time.Millisecond, base, map[string]any{"party": 4}); err == nil {
		t.Fatalf("call cancelled during the delay = %+v, want an error", res)
	}
}

// Each invalid file stops the start with an error that names the setting, the file and, where there is one, the
// field.
func TestAnInvalidFixtureFileIsRefusedNamingTheFileAndTheField(t *testing.T) {
	cases := []struct {
		name, file, content string
		wants               []string
	}{
		{"unknown JSON field", "f.json", `{"tools":[{"name":"t","colour":"red"}]}`, []string{"colour"}},
		{"unknown fixture field", "f.json", `{"tools":[{"name":"t"}],"fixtures":[{"tool":"t","behaviour":"result"}]}`, []string{"behaviour"}},
		{"unknown YAML field", "f.yaml", "tools:\n  - name: t\n    colour: red\n", []string{"colour"}},
		{"invalid JSON", "f.json", `{"tools":[`, []string{"f.json"}},
		{"invalid YAML", "f.yaml", "tools: [\n", []string{"f.yaml"}},
		{"trailing JSON", "f.json", `{"tools":[{"name":"t"}]} {"tools":[]}`, []string{"after the first JSON value"}},
		{"second YAML document", "f.yml", "tools:\n  - name: t\n---\ntools: []\n", []string{"one YAML document"}},
		{"empty", "f.yaml", "", []string{"no tools"}},
		{"no tools", "f.json", `{"tools":[]}`, []string{"no tools"}},
		{"oversize", "f.json", `{"tools":[{"name":"t","description":"` + strings.Repeat("x", 1<<20) + `"}]}`, []string{"1 MiB"}},
		{"unknown extension", "f.toml", `tools = []`, []string{".json, .yaml or .yml"}},
		{"bad tool name", "f.json", `{"tools":[{"name":"a b"}]}`, []string{"tools[0].name"}},
		{"built-in tool name", "f.json", `{"tools":[{"name":"echo"}]}`, []string{"tools[0].name", "built-in"}},
		{"duplicate tool", "f.json", `{"tools":[{"name":"t"},{"name":"t"}]}`, []string{"tools[1].name"}},
		{"schema without object type", "f.json", `{"tools":[{"name":"t","input_schema":{"type":"string"}}]}`, []string{"tools[0].input_schema"}},
		{"fixture of an undeclared tool", "f.json", `{"tools":[{"name":"t"}],"fixtures":[{"tool":"u","behavior":"result"}]}`, []string{"fixtures[0].tool"}},
		{"unknown behavior", "f.json", `{"tools":[{"name":"t"}],"fixtures":[{"tool":"t","behavior":"explode"}]}`, []string{"fixtures[0].behavior"}},
		{"missing behavior", "f.json", `{"tools":[{"name":"t"}],"fixtures":[{"tool":"t"}]}`, []string{"fixtures[0].behavior"}},
		{"negative delay", "f.json", `{"tools":[{"name":"t"}],"fixtures":[{"tool":"t","behavior":"result","delay":"-1s"}]}`, []string{"fixtures[0].delay"}},
		{"delay over 30s", "f.yaml", "tools:\n  - name: t\nfixtures:\n  - tool: t\n    behavior: result\n    delay: 31s\n", []string{"fixtures[0].delay", "30s"}},
		{"unreadable delay", "f.json", `{"tools":[{"name":"t"}],"fixtures":[{"tool":"t","behavior":"result","delay":"soon"}]}`, []string{"fixtures[0].delay"}},
		{"input not an object", "f.json", `{"tools":[{"name":"t"}],"fixtures":[{"tool":"t","behavior":"result","input":[1]}]}`, []string{"fixtures[0].input"}},
		{"structured content not an object", "f.json", `{"tools":[{"name":"t"}],"fixtures":[{"tool":"t","behavior":"result","structured_content":[1]}]}`, []string{"fixtures[0].structured_content"}},
		{"structured content of a refusal", "f.json", `{"tools":[{"name":"t"}],"fixtures":[{"tool":"t","behavior":"refusal","structured_content":{}}]}`, []string{"fixtures[0].structured_content"}},
		{"event without a name", "f.json", eventFile(`"tool":"t","after_calls":1,"flips":"u","to":{"behavior":"result"}`), []string{"events[0].name"}},
		{"event of an undeclared tool", "f.json", eventFile(`"name":"e","tool":"x","after_calls":1,"flips":"u","to":{"behavior":"result"}`), []string{"events[0].tool"}},
		{"event that flips an undeclared tool", "f.json", eventFile(`"name":"e","tool":"t","after_calls":1,"flips":"x","to":{"behavior":"result"}`), []string{"events[0].flips"}},
		{"event that never fires", "f.json", eventFile(`"name":"e","tool":"t","flips":"u","to":{"behavior":"result"}`), []string{"events[0].after_calls"}},
		{"event with an input that is no object", "f.json", eventFile(`"name":"e","tool":"t","input":1,"after_calls":1,"flips":"u","to":{"behavior":"result"}`), []string{"events[0].input"}},
		{"event without an answer", "f.json", eventFile(`"name":"e","tool":"t","after_calls":1,"flips":"u"`), []string{"events[0].to.behavior"}},
		{"event to a lost answer", "f.json", eventFile(`"name":"e","tool":"t","after_calls":1,"flips":"u","to":{"behavior":"lost_answer"}`), []string{"events[0].to.behavior"}},
		{"event that flips its own tool", "f.json", eventFile(`"name":"e","tool":"t","after_calls":1,"flips":"t","to":{"behavior":"result"}`), []string{"events", "its own tool"}},
		{"unknown event field", "f.yaml", "tools:\n  - name: t\nevents:\n  - name: e\n    after: 1\n", []string{"after"}},
		{"duplicate fixture", "f.json", `{"tools":[{"name":"t"}],"fixtures":[{"tool":"t","behavior":"result","input":{"a":1}},{"tool":"t","behavior":"refusal","input":{"a":1}}]}`, []string{"fixtures[1]"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			values := withFixtures(t, c.file, c.content)
			err := refusal(t, values, append([]string{"ROBOTELOS_MCPMOCK_FIXTURES_FILE", c.file}, c.wants...)...)
			if strings.Contains(err.Error(), fakeKey) {
				t.Errorf("the error shows the secret: %v", err)
			}
		})
	}
	values := apiKeyEnv(t)
	values["ROBOTELOS_MCPMOCK_FIXTURES_FILE"] = "missing.json"
	wantConfigError(t, values, "ROBOTELOS_MCPMOCK_FIXTURES_FILE", "missing.json")
}

func eventFile(event string) string {
	return `{"tools":[{"name":"t"},{"name":"u"}],"events":[{` + event + `}]}`
}

const eveningJSON = `{
  "tools": [{"name": "book_table"}, {"name": "booking_status"}],
  "fixtures": [
    {"tool": "book_table", "input": {"party": 2}, "behavior": "result", "structured_content": {"booking": {"number": 7}, "state": "booked"}},
    {"tool": "booking_status", "behavior": "result", "structured_content": {"state": "booked"}}
  ],
  "events": [
    {"name": "the restaurant cancels", "tool": "book_table", "input": {"party": 2}, "after_calls": 2, "flips": "booking_status",
     "to": {"behavior": "result", "text": "cancelled", "structured_content": {"state": "cancelled"}}}
  ]
}`

const eveningYAML = `
tools:
  - name: book_table
  - name: booking_status
fixtures:
  - tool: book_table
    input: {party: 2}
    behavior: result
    structured_content: {booking: {number: 7}, state: booked}
  - tool: booking_status
    behavior: result
    structured_content: {state: booked}
events:
  - name: the restaurant cancels
    tool: book_table
    input: {party: 2}
    after_calls: 2
    flips: booking_status
    to:
      behavior: result
      text: cancelled
      structured_content: {state: cancelled}
`

func TestAFileGivesStructuredAnswersAndEvents(t *testing.T) {
	for name, content := range map[string]string{"evening.json": eveningJSON, "evening.yaml": eveningYAML} {
		t.Run(name, func(t *testing.T) {
			base, _ := serve(t, withFixtures(t, name, content))
			structured := func(tool string, args map[string]any) string {
				t.Helper()
				res, err := callTool(t, 0, base, tool, args)
				if err != nil {
					t.Fatal(err)
				}
				raw, err := json.Marshal(res.StructuredContent)
				if err != nil {
					t.Fatal(err)
				}
				return string(raw)
			}
			for i, state := range []string{"booked", "cancelled"} {
				if got := structured("book_table", map[string]any{"party": 2}); got != `{"booking":{"number":7},"state":"booked"}` {
					t.Fatalf("booking %d answers %s", i+1, got)
				}
				if got := structured("booking_status", nil); got != `{"state":"`+state+`"}` {
					t.Fatalf("after %d bookings the status is %s, want %s", i+1, got, state)
				}
			}
		})
	}
}
