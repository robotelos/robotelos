// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models_test

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/prompts"
)

// azure is a fake Azure OpenAI endpoint (the v1 API): it records the chat requests with their
// headers and answers like a chat completion.
type azure struct {
	mu      sync.Mutex
	bodies  []map[string]any
	headers []http.Header
	queries []string
	paths   []string
	answer  string
	status  int
	srv     *httptest.Server
}

func newAzure(t *testing.T, answer string) *azure {
	t.Helper()
	a := &azure{answer: answer, status: 200}
	a.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		a.paths = append(a.paths, r.URL.Path)
		a.mu.Unlock()
		if r.Method != http.MethodPost || r.URL.Path != "/openai/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		a.mu.Lock()
		a.bodies = append(a.bodies, body)
		a.headers = append(a.headers, r.Header.Clone())
		a.queries = append(a.queries, r.URL.RawQuery)
		status, answer := a.status, a.answer
		a.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "chatcmpl-1", "object": "chat.completion", "created": 1, "model": "my-deployment",
			"choices": []map[string]any{{"index": 0, "finish_reason": "stop", "message": map[string]string{"role": "assistant", "content": answer}}},
		})
	}))
	t.Cleanup(a.srv.Close)
	return a
}

func (a *azure) last(t *testing.T) (map[string]any, http.Header, string) {
	t.Helper()
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.bodies) == 0 {
		t.Fatalf("no chat request reached the endpoint; paths seen: %v", a.paths)
	}
	n := len(a.bodies) - 1
	return a.bodies[n], a.headers[n], a.queries[n]
}

func openAzure(t *testing.T, a *azure, version string, temperature float64) *models.Models {
	t.Helper()
	m, err := models.Open(context.Background(), models.Config{
		Provider:    models.ProviderAzure,
		Azure:       models.AzureConfig{Endpoint: a.srv.URL, APIKey: secretKey, APIVersion: version},
		Interpreter: models.Spec{Name: "my-deployment"},
		Narrator:    models.Spec{Name: "my-deployment", Temperature: temperature},
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestAnAzureCallGoesToTheDeploymentWithTheKeyInTheApiKeyHeaderAndTheSchemaAsResponseFormat(t *testing.T) {
	a := newAzure(t, interpretation)
	m := openAzure(t, a, "", 0)
	raw, err := m.Interpreter().Infer(context.Background(), interaction.Request{SystemPrompt: "SYSTEM PROMPT", TurnText: "book a table"})
	if err != nil || string(raw) != interpretation {
		t.Fatalf("%s %v", raw, err)
	}
	body, h, query := a.last(t)
	if body["model"] != "my-deployment" {
		t.Errorf("the model is the deployment name: %v", body["model"])
	}
	if h.Get("Api-Key") != secretKey {
		t.Errorf("Azure takes the key in the api-key header")
	}
	if h.Get("Authorization") != "" {
		t.Errorf("a key in a bearer header is a token Azure would refuse: %q", h.Get("Authorization"))
	}
	if query != "" {
		t.Errorf("no api-version was configured, none is sent: %q", query)
	}
	rf, _ := body["response_format"].(map[string]any)
	js, _ := rf["json_schema"].(map[string]any)
	if rf["type"] != "json_schema" || js["name"] == "" || js["schema"] == nil {
		t.Errorf("the answer is limited by the schema of the call: %v", body["response_format"])
	}
	if _, set := body["temperature"]; set {
		t.Errorf("a temperature of zero is not sent: models that reason refuse the parameter: %v", body["temperature"])
	}
	msgs, _ := body["messages"].([]any)
	if len(msgs) != 2 {
		t.Fatalf("a system and a user message: %v", msgs)
	}
	if first, _ := msgs[0].(map[string]any); first["content"] != "SYSTEM PROMPT" {
		t.Errorf("%v", first)
	}
}

func TestAnAzureNarratorSendsItsTemperatureAndTheConfiguredApiVersion(t *testing.T) {
	a := newAzure(t, `{"text":"Done.","asserts":[{"kind":"REPLY","fact":"f1"}]}`)
	m := openAzure(t, a, "preview", 0.3)
	req := narrator.Request{Prompt: prompts.Narrator(), Facts: []narrator.Fact{{ID: "f1", Kind: narrator.KindUserMessage, Data: map[string]any{"text": "hi"}}}}
	if _, err := m.Narrator().Generate(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	body, _, query := a.last(t)
	if body["temperature"] != 0.3 {
		t.Errorf("%v", body["temperature"])
	}
	if query != "api-version=preview" {
		t.Errorf("%q", query)
	}
}

func TestAnAzureOutageIsToldApartFromABadRequest(t *testing.T) {
	a := newAzure(t, "")
	a.status = http.StatusTooManyRequests
	m := openAzure(t, a, "", 0)
	_, err := m.Interpreter().Infer(context.Background(), interaction.Request{SystemPrompt: "s", TurnText: "t"})
	if err == nil || !models.IsOutage(err) {
		t.Errorf("a 429 is an outage a circuit breaker counts: %v", err)
	}
}

func TestOpeningAnAzureModelWithoutItsSettingsIsRefused(t *testing.T) {
	_, err := models.Open(context.Background(), models.Config{Provider: models.ProviderAzure, Narrator: models.Spec{Name: "d"}})
	if err == nil {
		t.Error("no endpoint and no key must not start model access")
	}
}

func schemaOf(t *testing.T, body map[string]any) (strict bool, schema map[string]any) {
	t.Helper()
	rf, _ := body["response_format"].(map[string]any)
	js, _ := rf["json_schema"].(map[string]any)
	schema, _ = js["schema"].(map[string]any)
	strict, _ = js["strict"].(bool)
	return strict, schema
}

// Without strict mode Azure does not hold the model to a constant: the interpreter answered
// without its "format" member in every call. A schema that strict mode can hold is therefore sent
// strict: every member required, nothing else allowed, an optional member nullable.
func TestASchemaThatStrictModeCanHoldIsSentStrictAndNormalized(t *testing.T) {
	a := newAzure(t, interpretation)
	m := openAzure(t, a, "", 0)
	asked := []interaction.OpenField{{Field: "at", Format: "local-date-time"}}
	if _, err := m.Interpreter().Infer(context.Background(), interaction.Request{SystemPrompt: "s", TurnText: "t", OpenFields: asked}); err != nil {
		t.Fatal(err)
	}
	body, _, _ := a.last(t)
	strict, schema := schemaOf(t, body)
	if !strict {
		t.Fatalf("the interpreter schema has nothing strict mode refuses, so it is sent strict: %v", body["response_format"])
	}
	if v, ok := schema["additionalProperties"].(bool); !ok || v {
		t.Errorf("strict mode needs additionalProperties false: %v", schema)
	}
	if req, _ := schema["required"].([]any); len(req) != 3 {
		t.Errorf("every member is required: %v", schema["required"])
	}
	acts, _ := schema["properties"].(map[string]any)["acts"].(map[string]any)
	item, _ := acts["items"].(map[string]any)
	if req, _ := item["required"].([]any); len(req) != 5 || item["additionalProperties"] != any(false) { // key, kind, question, objective and the values of an answer
		t.Errorf("the members of an act are all required too: %v", item)
	}
	q, _ := item["properties"].(map[string]any)["question"].(map[string]any)
	if types, _ := q["type"].([]any); len(types) != 2 || types[1] != "null" {
		t.Errorf("an optional member may be null, so that the model can leave it out: %v", q)
	}
	// The day of a value: an optional object, whose weekday is an optional member with fixed values.
	values, _ := item["properties"].(map[string]any)["values"].(map[string]any)
	value, _ := values["items"].(map[string]any)["properties"].(map[string]any)
	day, _ := value["day"].(map[string]any)
	weekday, _ := day["properties"].(map[string]any)["weekday"].(map[string]any)
	enum, _ := weekday["enum"].([]any)
	if types, _ := day["type"].([]any); len(types) != 2 || types[1] != "null" || len(enum) != 8 || enum[7] != nil {
		t.Errorf("an optional day and its weekday may be null: %v", day)
	}
}

// A day and a time are members of a value only while a date is asked, as the part of the prompt that explains them: offered on every
// turn, strict mode makes the model write them (or null) for values that hold no date.
func TestTheDayAndTimeOfAValueAreInTheSchemaOnlyWhileADateIsAsked(t *testing.T) {
	for _, tc := range []struct {
		name    string
		fields  []interaction.OpenField
		members []string
	}{
		{"nothing is asked", nil, []string{"field", "value"}},
		{"no date is asked", []interaction.OpenField{{Field: "name"}}, []string{"field", "value"}},
		{"only a date is asked", []interaction.OpenField{{Field: "date", Format: "date"}}, []string{"day", "field", "value"}},
		{"two dates are asked", []interaction.OpenField{{Field: "from", Format: "date"}, {Field: "to", Format: "date"}}, []string{"day", "field", "value"}},
		{"a date beside a plain field", []interaction.OpenField{{Field: "name"}, {Field: "at", Format: "date"}}, []string{"day", "field", "time", "value"}},
		{"a local date-time", []interaction.OpenField{{Field: "at", Format: "local-date-time"}}, []string{"day", "field", "time", "value"}},
		{"a date and a local date-time", []interaction.OpenField{{Field: "d", Format: "date"}, {Field: "at", Format: "local-date-time"}}, []string{"day", "field", "time", "value"}},
	} {
		a := newAzure(t, interpretation)
		m := openAzure(t, a, "", 0)
		if _, err := m.Interpreter().Infer(context.Background(), interaction.Request{SystemPrompt: "s", TurnText: "t", OpenFields: tc.fields}); err != nil {
			t.Fatal(err)
		}
		body, _, _ := a.last(t)
		strict, schema := schemaOf(t, body)
		acts, _ := schema["properties"].(map[string]any)["acts"].(map[string]any)
		item, _ := acts["items"].(map[string]any)
		values, _ := item["properties"].(map[string]any)["values"].(map[string]any)
		value, _ := values["items"].(map[string]any)
		props, _ := value["properties"].(map[string]any)
		required, _ := value["required"].([]any)
		if got := slices.Sorted(maps.Keys(props)); !strict || !slices.Equal(got, tc.members) || len(required) != len(tc.members) {
			t.Errorf("%s: strict %v, members %v, required %v; want %v", tc.name, strict, got, required, tc.members)
		}
	}
}

// A schema with bounds that strict mode refuses (counts, lengths) is sent as it is, not strict.
func TestASchemaWithBoundsIsSentAsItIsAndNotStrict(t *testing.T) {
	a := newAzure(t, `{"a":["x"]}`)
	m, err := models.Open(context.Background(), models.Config{
		Provider: models.ProviderAzure, Azure: models.AzureConfig{Endpoint: a.srv.URL, APIKey: secretKey},
		Planner: models.Spec{Name: "my-deployment"},
	})
	if err != nil {
		t.Fatal(err)
	}
	schema := json.RawMessage(`{"type":"object","required":["a"],"properties":{"a":{"type":"array","minItems":1,"items":{"type":"string","maxLength":9}}}}`)
	if _, err := m.Propose(context.Background(), models.ProposeRequest{System: "s", User: "u", Schema: schema}); err != nil {
		t.Fatal(err)
	}
	body, _, _ := a.last(t)
	strict, got := schemaOf(t, body)
	if strict {
		t.Error("strict mode refuses minItems and maxLength: the request would fail")
	}
	if _, ok := got["additionalProperties"]; ok {
		t.Errorf("the schema is sent untouched: %v", got)
	}
}
