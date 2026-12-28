// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
)

type toolServer struct {
	mu        sync.Mutex
	bodies    []map[string]any
	responses []map[string]any
	srv       *httptest.Server
}

func newToolServer(t *testing.T, responses ...map[string]any) *toolServer {
	t.Helper()
	s := &toolServer{responses: responses}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			_ = json.NewEncoder(w).Encode(map[string]any{"models": []map[string]string{{"name": "react-test", "model": "react-test"}}})
		case "/api/show":
			_ = json.NewEncoder(w).Encode(map[string]any{"capabilities": []string{"completion"}})
		case "/api/chat":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, "bad request", http.StatusBadRequest)
				return
			}
			s.mu.Lock()
			s.bodies = append(s.bodies, body)
			if len(s.responses) == 0 {
				s.mu.Unlock()
				http.Error(w, "no scripted response", http.StatusInternalServerError)
				return
			}
			answer := s.responses[0]
			s.responses = s.responses[1:]
			s.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(answer)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *toolServer) requestCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.bodies)
}

func (s *toolServer) lastBody(t *testing.T) map[string]any {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.bodies) == 0 {
		t.Fatal("no request reached the fake provider")
	}
	return s.bodies[len(s.bodies)-1]
}

func openReAct(t *testing.T, s *toolServer) *models.Models {
	t.Helper()
	m, err := models.Open(context.Background(), models.Config{
		OllamaURL: s.srv.URL,
		ReAct:     models.Spec{Name: "react-test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestReActReturnsToolRequestsWithoutRunningThemAndFeedsRecordedResultsBack(t *testing.T) {
	server := newToolServer(t,
		map[string]any{
			"model": "react-test", "done": true, "done_reason": "stop",
			"message": map[string]any{"role": "assistant", "content": "Looking that up.", "tool_calls": []any{
				map[string]any{"function": map[string]any{"name": "lookup_weather", "arguments": map[string]any{"city": "Berlin"}}},
			}},
		},
		map[string]any{"model": "react-test", "done": true, "done_reason": "stop", "message": map[string]any{"role": "assistant", "content": "It is sunny in Berlin."}},
	)
	m := openReAct(t, server)
	tool := models.ToolSpec{
		ID: "weather.lookup.v1", Name: "lookup_weather", Description: "Look up current weather.",
		InputSchema: json.RawMessage(`{"type":"object","required":["city"],"properties":{"city":{"type":"string"}},"additionalProperties":false}`),
	}
	request := models.ToolModelRequest{System: "Use registered tools when needed.", Prompt: "What is the weather in Berlin?", Tools: []models.ToolSpec{tool}}
	first, err := m.RequestTools(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if first.Text != "Looking that up." || len(first.Requests) != 1 {
		t.Fatalf("first result = %+v, want one tool request and the text said with it", first)
	}
	call := first.Requests[0]
	if call.CallID == "" || call.ToolID != tool.ID || call.Name != tool.Name || string(call.Input) != `{"city":"Berlin"}` {
		t.Fatalf("normalized tool request = %+v", call)
	}
	if server.requestCount() != 1 {
		t.Fatalf("Genkit made %d provider calls, want one", server.requestCount())
	}
	// The request has no executable callback. A Genkit auto-dispatch would fail the
	// call instead of returning the model's request.

	result := models.ToolResult{CallID: call.CallID, ToolID: call.ToolID, Name: call.Name, Output: json.RawMessage(`{"temperature_c":18}`)}
	request.History = []models.ToolExchange{{Requests: []models.ToolCall{call}, Results: []models.ToolResult{result}}}
	second, err := m.RequestTools(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if second.Text != "It is sunny in Berlin." || len(second.Requests) != 0 {
		t.Fatalf("second result = %+v", second)
	}
	body := server.lastBody(t)
	messages, _ := body["messages"].([]any)
	if len(messages) < 4 {
		t.Fatalf("the recorded request/result pair was not sent in the conversation: %#v", messages)
	}
	last, _ := messages[len(messages)-1].(map[string]any)
	if last["role"] != "tool" {
		t.Fatalf("recorded result role = %v, want tool", last["role"])
	}
	if got := last["content"]; got == nil {
		t.Fatal("recorded result content is missing")
	}
}

// The model boundary hands on a request for an unknown tool and arguments that break the schema: the engine
// settles the first as not linked, and the MCP server judges the second.
func TestReActHandsOnAnUnknownToolAndArgumentsThatBreakTheSchema(t *testing.T) {
	for _, tc := range []struct {
		name string
		call map[string]any
		tool string
		id   string
	}{
		{name: "unknown tool", call: map[string]any{"function": map[string]any{"name": "not_registered", "arguments": map[string]any{"city": "Berlin"}}}, tool: "not_registered"},
		{name: "invalid arguments", call: map[string]any{"function": map[string]any{"name": "lookup_weather", "arguments": map[string]any{"city": 5}}}, tool: "lookup_weather", id: "weather.lookup.v1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := newToolServer(t, map[string]any{
				"model": "react-test", "done": true, "done_reason": "stop",
				"message": map[string]any{"role": "assistant", "content": "", "tool_calls": []any{tc.call}},
			})
			m := openReAct(t, server)
			got, err := m.RequestTools(context.Background(), models.ToolModelRequest{
				System: "Use registered tools.", Prompt: "Check Berlin.", Tools: []models.ToolSpec{{
					ID: "weather.lookup.v1", Name: "lookup_weather", Description: "Look up current weather.",
					InputSchema: json.RawMessage(`{"type":"object","required":["city"],"properties":{"city":{"type":"string"}},"additionalProperties":false}`),
				}},
			})
			if err != nil || len(got.Requests) != 1 || got.Requests[0].Name != tc.tool || got.Requests[0].ToolID != tc.id {
				t.Fatalf("%+v, %v, want the request handed on with the id of its tool, if it has one", got, err)
			}
		})
	}
}

// A ReAct step is observed like the other model calls: tokens under role react, a digest that
// follows the conversation on the span only, and none of the words of the step.
func TestAReActStepRecordsItsTokensAndDigestAndNeverItsContent(t *testing.T) {
	o := obstest.New(t)
	answer := func() map[string]any {
		return map[string]any{
			"model": "react-test", "done": true, "done_reason": "stop", "prompt_eval_count": 17, "eval_count": 4,
			"message": map[string]any{"role": "assistant", "content": "SECRET ANSWER"},
		}
	}
	server := newToolServer(t, answer(), answer(), answer())
	m, err := models.Open(context.Background(), models.Config{
		OllamaURL: server.srv.URL, ReAct: models.Spec{Name: "react-test"}, DigestKey: digestKey, Telemetry: o.Providers,
	})
	if err != nil {
		t.Fatal(err)
	}
	request := models.ToolModelRequest{
		System: "SECRET SYSTEM WORDS", Prompt: "call Anna",
		Tools: []models.ToolSpec{{ID: "weather.lookup.v1", Name: "lookup_weather", InputSchema: json.RawMessage(`{"type":"object","properties":{}}`)}},
	}
	withHistory := request
	withHistory.History = []models.ToolExchange{{
		Requests: []models.ToolCall{{CallID: "c1", ToolID: "weather.lookup.v1", Name: "lookup_weather", Input: json.RawMessage(`{}`)}},
		Results:  []models.ToolResult{{CallID: "c1", ToolID: "weather.lookup.v1", Name: "lookup_weather", Output: json.RawMessage(`{"city":"Berlin"}`)}},
	}}
	for _, r := range []models.ToolModelRequest{request, request, withHistory} {
		if _, err := m.RequestTools(context.Background(), r); err != nil {
			t.Fatal(err)
		}
	}
	// The server has no further answer: this call fails and states no tokens.
	if _, err := m.RequestTools(context.Background(), request); err == nil {
		t.Fatal("the server failed")
	}

	// Three successful steps are three values per direction; the failed fourth records none.
	wantTokens(t, tokens(o, "react", "input"), "input", 3, 3*17)
	wantTokens(t, tokens(o, "react", "output"), "output", 3, 3*4)
	var d []string
	for _, s := range o.SpansNamed("chat ") {
		for _, kv := range s.Attributes() {
			if kv.Key == digestAttr {
				d = append(d, kv.Value.String())
			}
		}
	}
	if len(d) != 4 || len(d[0]) != 32 || d[1] != d[0] || d[2] == d[0] || d[3] != d[0] {
		t.Errorf("equal steps share a digest, a recorded result changes it: %q", d)
	}
	if bad := o.UnboundedMetricAttributes(); len(bad) != 0 {
		t.Errorf("%v", bad)
	}
	if leaks := o.Leaks("SECRET SYSTEM WORDS", "SECRET ANSWER", "Anna", "Berlin", "lookup_weather", digestKey); len(leaks) != 0 {
		t.Errorf("the words of the step are in the telemetry: %v", leaks)
	}
}

func TestReActRefusesUnmatchedRecordedResultsBeforeCallingProvider(t *testing.T) {
	server := newToolServer(t)
	m := openReAct(t, server)
	_, err := m.RequestTools(context.Background(), models.ToolModelRequest{
		System: "system", Prompt: "prompt",
		Tools: []models.ToolSpec{{ID: "weather.lookup.v1", Name: "lookup_weather", InputSchema: json.RawMessage(`{"type":"object"}`)}},
		History: []models.ToolExchange{{
			Requests: []models.ToolCall{{CallID: "call-1", ToolID: "weather.lookup.v1", Name: "lookup_weather", Input: json.RawMessage(`{}`)}},
			Results:  []models.ToolResult{{CallID: "wrong-call", ToolID: "weather.lookup.v1", Name: "lookup_weather", Output: json.RawMessage(`{"ok":true}`)}},
		}},
	})
	if err == nil {
		t.Fatal("a result for another tool call was accepted")
	}
	if server.requestCount() != 0 {
		t.Fatalf("invalid history reached the model %d times", server.requestCount())
	}
}

// A direction that the provider states as zero is not recorded: the histogram holds no data point for
// it, while the other direction is recorded.
func TestADirectionOfZeroTokensIsNotRecorded(t *testing.T) {
	o := obstest.New(t)
	server := newToolServer(t, map[string]any{
		"model": "react-test", "done": true, "done_reason": "stop", "prompt_eval_count": 9, "eval_count": 0,
		"message": map[string]any{"role": "assistant", "content": "ok"},
	})
	m, err := models.Open(context.Background(), models.Config{OllamaURL: server.srv.URL, ReAct: models.Spec{Name: "react-test"}, Telemetry: o.Providers})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.RequestTools(context.Background(), models.ToolModelRequest{System: "s", Prompt: "p"}); err != nil {
		t.Fatal(err)
	}
	wantTokens(t, tokens(o, "react", "input"), "input", 1, 9)
	if h := tokens(o, "react", "output"); h.Points != 0 {
		t.Errorf("zero output tokens are not recorded: %+v", h)
	}
}
