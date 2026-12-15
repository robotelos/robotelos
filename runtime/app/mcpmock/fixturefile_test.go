// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpmock

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/robotelos/robotelos/runtime/controlplane/mcpclient"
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

// call connects to /mcp with the API key and calls book_table.
func call(t *testing.T, timeout time.Duration, base string, args map[string]any) (*mcp.CallToolResult, error) {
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
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "book_table", Arguments: args})
	if err != nil {
		return nil, fmt.Errorf("call book_table: %w", err)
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

// A lost answer loaded from a file and served behind the API key is an unknown outcome for the platform's client,
// and the repeat under the same key returns the first answer.
func TestALostAnswerFromTheFileBehindAuthIsAnUnknownOutcome(t *testing.T) {
	base, _ := serve(t, withFixtures(t, "fixtures.json", jsonFixtures))
	policy, err := mcpclient.ParsePolicy(true, "localhost")
	if err != nil {
		t.Fatal(err)
	}
	client := mcpclient.New(policy, mcpclient.Limits{Connect: 2 * time.Second, Operation: 5 * time.Second, Call: 5 * time.Second, MaxBytes: 1 << 20, MaxTools: 100})
	target := mcpclient.Target{URL: base + "/mcp", Transport: mcpclient.TransportStreamableHTTP, Headers: map[string]string{"X-API-Key": fakeKey}}
	got, err := client.CallToolKeyed(t.Context(), target, "cancel_booking", map[string]any{"booking": "b-1"}, "fake-key-1")
	if !errors.Is(err, mcpclient.ErrOutcomeUnknown) || errors.Is(err, mcpclient.ErrRefused) || got != (mcpclient.CallResult{}) {
		t.Fatalf("first call = %+v, %v; want ErrOutcomeUnknown without a result", got, err)
	}
	got, err = client.CallToolKeyed(t.Context(), target, "cancel_booking", map[string]any{"booking": "b-1"}, "fake-key-1")
	if err != nil || got.Text != "cancelled b-1" {
		t.Fatalf("repeat = %+v, %v; want the first answer", got, err)
	}
}
