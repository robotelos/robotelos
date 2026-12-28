// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/prompts"
)

// The token counts the fake states with every answer.
const (
	fakePromptTokens = 11
	fakeAnswerTokens = 7
)

// ollama is a fake Ollama server: it lists one model, claims no special capability and
// records the chat requests it gets.
type ollama struct {
	mu      sync.Mutex
	chats   []map[string]any
	answer  string
	tokens  int // how many the server says the answer has
	status  int
	srv     *httptest.Server
	unknown []string // paths nobody expected
}

func newOllama(t *testing.T, answer string) *ollama {
	t.Helper()
	o := &ollama{answer: answer, status: 200, tokens: fakeAnswerTokens}
	o.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			_ = json.NewEncoder(w).Encode(map[string]any{"models": []map[string]string{{"name": "qwen3:8b", "model": "qwen3:8b"}}})
		case "/api/show":
			_ = json.NewEncoder(w).Encode(map[string]any{"capabilities": []string{"completion"}})
		case "/api/chat":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			o.mu.Lock()
			o.chats = append(o.chats, body)
			status, answer, tokens := o.status, o.answer, o.tokens
			o.mu.Unlock()
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model": "qwen3:8b", "done": true, "done_reason": "stop",
				"prompt_eval_count": fakePromptTokens, "eval_count": tokens,
				"message": map[string]string{"role": "assistant", "content": answer},
			})
		default:
			o.mu.Lock()
			o.unknown = append(o.unknown, r.URL.Path)
			o.mu.Unlock()
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(o.srv.Close)
	return o
}

func (o *ollama) chat(t *testing.T) map[string]any {
	t.Helper()
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.chats) == 0 {
		t.Fatal("no chat request reached the server")
	}
	return o.chats[len(o.chats)-1]
}

func open(t *testing.T, o *ollama) *models.Models {
	t.Helper()
	m, err := models.Open(context.Background(), models.Config{
		OllamaURL:   o.srv.URL,
		Interpreter: models.Spec{Name: "qwen3:8b"},
		Narrator:    models.Spec{Name: "qwen3:8b"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

const interpretation = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"SOCIAL"}]}`

func TestTheInterpreterGetsItsPromptTheRenderedTurnAndAnAnswerLimitedToItsSchema(t *testing.T) {
	o := newOllama(t, interpretation)
	m := open(t, o)
	req := interaction.Request{SystemPrompt: "SYSTEM PROMPT", TurnText: "book a table", Capabilities: []string{"a.b"}}
	raw, err := m.Interpreter().Infer(context.Background(), req)
	if err != nil || string(raw) != interpretation {
		t.Fatalf("%s %v", raw, err)
	}
	body := o.chat(t)
	if body["model"] != "qwen3:8b" {
		t.Errorf("model %v", body["model"])
	}
	if think, ok := body["think"].(bool); !ok || think {
		t.Errorf("thinking must be switched off: %v", body["think"])
	}
	if opts, _ := body["options"].(map[string]any); opts["temperature"] != 0.0 {
		t.Errorf("a classification runs at temperature 0: %v", body["options"])
	}
	schema, ok := body["format"].(map[string]any)
	if !ok {
		t.Fatalf("the answer must be limited to the schema, format was %v", body["format"])
	}
	disp := schema["properties"].(map[string]any)["disposition"].(map[string]any)["enum"].([]any)
	if len(disp) != 3 {
		t.Errorf("the disposition must be limited to its three values: %v", disp)
	}
	msgs := body["messages"].([]any)
	system, user := msgs[0].(map[string]any), msgs[len(msgs)-1].(map[string]any)
	if system["role"] != "system" || system["content"] != "SYSTEM PROMPT" {
		t.Errorf("system message %v", system)
	}
	if user["content"] != interaction.Render(req) {
		t.Errorf("the user message is not the rendering of the request:\n%v", user["content"])
	}
}

// Only dates are open: the schema offers the day and not the time, so that the model cannot write a time to a date (which the engine refuses).
func TestTheOllamaSchemaHasNoTimeWhileOnlyDatesAreOpen(t *testing.T) {
	for _, tc := range []struct {
		name   string
		fields []interaction.OpenField
		time   bool
	}{
		{"only a date", []interaction.OpenField{{Field: "date", Format: "date"}}, false},
		{"a date beside a plain field", []interaction.OpenField{{Field: "date", Format: "date"}, {Field: "time"}}, true},
		{"a local date-time", []interaction.OpenField{{Field: "at", Format: "local-date-time"}}, true},
	} {
		o := newOllama(t, interpretation)
		m := open(t, o)
		if _, err := m.Interpreter().Infer(context.Background(), interaction.Request{SystemPrompt: "s", TurnText: "t", OpenFields: tc.fields}); err != nil {
			t.Fatal(err)
		}
		schema, _ := o.chat(t)["format"].(map[string]any)
		acts, _ := schema["properties"].(map[string]any)["acts"].(map[string]any)
		item, _ := acts["items"].(map[string]any)
		values, _ := item["properties"].(map[string]any)["values"].(map[string]any)
		value, _ := values["items"].(map[string]any)
		props, _ := value["properties"].(map[string]any)
		if _, has := props["time"]; has != tc.time {
			t.Errorf("%s: time member %v, want %v", tc.name, has, tc.time)
		}
		if _, has := props["day"]; !has {
			t.Errorf("%s: no day member", tc.name)
		}
	}
}

func TestTheNarratorGetsItsFactsAndAnAnswerLimitedToMessagesWithAsserts(t *testing.T) {
	o := newOllama(t, `{"text":"Hi!","asserts":[{"kind":"REPLY","fact":"f1"}]}`)
	m := open(t, o)
	req := narrator.Request{
		Prompt: prompts.Narrator(),
		Facts:  []narrator.Fact{{ID: "f1", Kind: narrator.KindUserMessage, Data: map[string]any{"text": "hello"}}},
	}
	raw, err := m.Narrator().Generate(context.Background(), req)
	if err != nil || !strings.Contains(string(raw), `"text":"Hi!"`) {
		t.Fatalf("%s %v", raw, err)
	}
	body := o.chat(t)
	schema, ok := body["format"].(map[string]any)
	if !ok {
		t.Fatalf("format %v", body["format"])
	}
	kinds := schema["properties"].(map[string]any)["asserts"].(map[string]any)["items"].(map[string]any)["properties"].(map[string]any)["kind"].(map[string]any)["enum"].([]any)
	if len(kinds) != 1 || kinds[0] != narrator.AssertReply {
		t.Errorf("a user message alone must limit the assert kinds to a reply: %v", kinds)
	}
	msgs := body["messages"].([]any)
	if user := msgs[len(msgs)-1].(map[string]any); user["content"] != narrator.Render(req) {
		t.Errorf("the user message is not the narrator's rendering:\n%v", user["content"])
	}
	if system := msgs[0].(map[string]any); system["content"] != prompts.Narrator().Text {
		t.Error("the system message is not the narrator prompt")
	}
}

func TestAServerFailureIsOneErrorAndNotRetriedBehindTheEnginesBack(t *testing.T) {
	o := newOllama(t, `{}`)
	o.status = 500
	m := open(t, o)
	if _, err := m.Interpreter().Infer(context.Background(), interaction.Request{SystemPrompt: "s", TurnText: "x"}); err == nil {
		t.Fatal("an HTTP 500 must be an error, not an empty answer")
	}
	o.mu.Lock()
	n := len(o.chats)
	o.mu.Unlock()
	if n != 1 {
		t.Errorf("the model was called %d times: retries belong to the caller (ADR 0009, decision 7)", n)
	}
}

func TestOnlyTheChatRequestIsTouched(t *testing.T) {
	o := newOllama(t, interpretation)
	m := open(t, o)
	if _, err := m.Interpreter().Infer(context.Background(), interaction.Request{SystemPrompt: "s", TurnText: "x"}); err != nil {
		t.Fatal(err)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.unknown) != 0 {
		t.Errorf("unexpected requests: %v", o.unknown)
	}
}

func TestAnIncompleteConfigurationIsRefused(t *testing.T) {
	for name, c := range map[string]models.Config{
		"no address": {Interpreter: models.Spec{Name: "m"}, Narrator: models.Spec{Name: "m"}},
	} {
		if _, err := models.Open(context.Background(), c); err == nil {
			t.Errorf("%s: must be refused", name)
		}
	}
}

func TestProposeSendsTheSchemaAsGivenAndUnwrapsTheAnswer(t *testing.T) {
	o := newOllama(t, `{"answer":{"status":"PLAN","n":1}}`)
	m, err := models.Open(context.Background(), models.Config{
		OllamaURL: o.srv.URL, Interpreter: models.Spec{Name: "qwen3:8b"}, Narrator: models.Spec{Name: "qwen3:8b"},
		Planner: models.Spec{Name: "qwen3:8b", Temperature: 0},
	})
	if err != nil {
		t.Fatal(err)
	}
	schema := json.RawMessage(`{"type":"object","properties":{"answer":{"type":"object"}}}`)
	raw, err := m.Propose(context.Background(), models.ProposeRequest{System: "SYS", User: "USR", Schema: schema, Unwrap: "answer"})
	if err != nil || string(raw) != `{"status":"PLAN","n":1}` {
		t.Fatalf("the answer must be unwrapped: %s %v", raw, err)
	}
	body := o.chat(t)
	format, ok := body["format"].(map[string]any)
	if !ok || format["type"] != "object" {
		t.Errorf("the schema must go to the server as the format: %v", body["format"])
	}
	msgs := body["messages"].([]any)
	if msgs[0].(map[string]any)["content"] != "SYS" || msgs[len(msgs)-1].(map[string]any)["content"] != "USR" {
		t.Errorf("messages %v", msgs)
	}
	if think, ok := body["think"].(bool); !ok || think {
		t.Errorf("thinking must be off: %v", body["think"])
	}
}

func TestProposeRefusesWhatItCannotUseInsteadOfGuessing(t *testing.T) {
	o := newOllama(t, `{"other":1}`)
	withPlanner, err := models.Open(context.Background(), models.Config{
		OllamaURL: o.srv.URL, Interpreter: models.Spec{Name: "m"}, Narrator: models.Spec{Name: "m"}, Planner: models.Spec{Name: "m"},
	})
	if err != nil {
		t.Fatal(err)
	}
	schema := json.RawMessage(`{"type":"object"}`)
	if _, err := withPlanner.Propose(context.Background(), models.ProposeRequest{System: "s", User: "u", Schema: schema, Unwrap: "answer"}); err == nil {
		t.Error("an answer without the wrapper member must be an error, not an empty plan")
	}
	if _, err := withPlanner.Propose(context.Background(), models.ProposeRequest{System: "s", User: "u"}); err == nil {
		t.Error("a request without a schema must be refused: the planner's answer is always limited")
	}
	withoutPlanner := open(t, o)
	if _, err := withoutPlanner.Propose(context.Background(), models.ProposeRequest{System: "s", User: "u", Schema: schema}); err == nil {
		t.Error("with no planner model configured, Propose must say so")
	}
	o.mu.Lock()
	o.status, o.answer = 500, `{}`
	o.mu.Unlock()
	if _, err := withPlanner.Propose(context.Background(), models.ProposeRequest{System: "s", User: "u", Schema: schema}); err == nil {
		t.Error("a server failure must be an error")
	}
}

func plannerCall(t *testing.T, request string) json.RawMessage {
	t.Helper()
	reg, err := taskplanner.NewRegistry(taskplanner.CapabilityDef{
		ID: "reminder.create", Version: "1", Description: "Creates a reminder for the user at a local date and time.",
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"text", "at"},
			"properties": map[string]any{
				"text": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 200.0},
				"at":   map[string]any{"type": "string", "format": "local-date-time"},
			},
		},
		Outputs: []string{"status"}, Kind: taskplanner.KindAction, Approval: taskplanner.AskUnattended,
		Outcome: &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"created"`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{
		"kind": "plan", "promptVersion": "x", "catalogDigest": reg.Digest(),
		"input": taskplanner.PlanningInput{
			Catalog: reg.List(), Now: time.Date(2026, 11, 16, 13, 5, 0, 0, time.UTC), Zone: "Europe/Berlin", Request: request,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestThePlannerRendersTheFrozenCallAndLimitsTheAnswerToTheCatalog(t *testing.T) {
	answer := `{"answer":{"planFormat":"semantic-v2","status":"UNSUPPORTED","reason":"No capability can send email."}}`
	o := newOllama(t, answer)
	m, err := models.Open(context.Background(), models.Config{
		OllamaURL: o.srv.URL, Interpreter: models.Spec{Name: "qwen3:8b"}, Narrator: models.Spec{Name: "qwen3:8b"}, Planner: models.Spec{Name: "qwen3:8b"},
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := m.Planner().Complete(context.Background(), engine.ModelRequest{Kind: "plan", Input: plannerCall(t, "Mail my landlord")})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"status":"UNSUPPORTED"`) || strings.Contains(string(raw), `"answer"`) {
		t.Errorf("the answer must come back unwrapped: %s", raw)
	}
	body := o.chat(t)
	msgs := body["messages"].([]any)
	system, user := msgs[0].(map[string]any)["content"].(string), msgs[len(msgs)-1].(map[string]any)["content"].(string)
	if !strings.Contains(system, "reminder.create: Creates a reminder") || !strings.Contains(system, "at: local date and time") {
		t.Errorf("the system message must hold the catalog:\n%s", system)
	}
	if !strings.Contains(user, "<request>Mail my landlord</request>") || !strings.Contains(user, "now: 2026-11-16 14:05 (Monday)") {
		t.Errorf("the user message must hold the request and the local time:\n%s", user)
	}
	format, ok := body["format"].(map[string]any)
	if !ok {
		t.Fatalf("format %v", body["format"])
	}
	if req := format["required"].([]any); len(req) != 1 || req[0] != "answer" {
		t.Errorf("the answer schema has a wrapper at the root: %v", format["required"])
	}
}

// The question for the rhythm of a schedule holds the words of the person and offers two answers, the translation first.
func TestThePlannerAsksForTheRhythmOfASchedule(t *testing.T) {
	o := newOllama(t, `{"answer":{"english":"every second Friday","rhythm":"other"}}`)
	m, err := models.Open(context.Background(), models.Config{
		OllamaURL: o.srv.URL, Interpreter: models.Spec{Name: "m"}, Narrator: models.Spec{Name: "m"}, Planner: models.Spec{Name: "m"},
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := m.Planner().Complete(context.Background(), engine.ModelRequest{Kind: "rhythm", Input: json.RawMessage(`{"input":{"request":"Jeden zweiten Freitag"}}`)})
	if err != nil || string(raw) != `{"english":"every second Friday","rhythm":"other"}` {
		t.Fatalf("%s, %v", raw, err)
	}
	body := o.chat(t)
	msgs := body["messages"].([]any)
	if user := msgs[len(msgs)-1].(map[string]any)["content"].(string); !strings.Contains(user, "<request>Jeden zweiten Freitag</request>") {
		t.Errorf("the user message must hold the request:\n%s", user)
	}
	for name, input := range map[string]string{"unreadable": `{`, "no request": `{"input":{}}`} {
		if _, err := m.Planner().Complete(context.Background(), engine.ModelRequest{Kind: "rhythm", Input: json.RawMessage(input)}); err == nil {
			t.Errorf("a call that is %s must be an error, not a request to the model", name)
		}
	}
}

// The question which earlier thing is meant offers the numbers of the list and shows the model nothing of the call but its input.
func TestThePlannerAsksWhichThingIsMeant(t *testing.T) {
	o := newOllama(t, `{"answer":{"english":"to the dinner","thing":"1"}}`)
	m, err := models.Open(context.Background(), models.Config{
		OllamaURL: o.srv.URL, Interpreter: models.Spec{Name: "m"}, Narrator: models.Spec{Name: "m"}, Planner: models.Spec{Name: "m"},
	})
	if err != nil {
		t.Fatal(err)
	}
	const call = `{"thingIds":["thing_a"],"input":{"request":"Taxi zum Essen","zone":"UTC","capability":"taxi.book","things":[{"type":"reservation","starts":"2031-03-04T19:30"}]}}`
	raw, err := m.Planner().Complete(context.Background(), engine.ModelRequest{Kind: "refer", Input: json.RawMessage(call)})
	if err != nil || string(raw) != `{"english":"to the dinner","thing":"1"}` {
		t.Fatalf("%s, %v", raw, err)
	}
	body := o.chat(t)
	msgs := body["messages"].([]any)
	user := msgs[len(msgs)-1].(map[string]any)["content"].(string)
	if !strings.Contains(user, "<request>Taxi zum Essen</request>") || !strings.Contains(user, `<thing number="1">`) || strings.Contains(user, "thing_a") {
		t.Errorf("the user message must hold the request and the list, without identifiers:\n%s", user)
	}
	for name, input := range map[string]string{"unreadable": `{`, "without a list": `{"input":{"request":"x"}}`} {
		if _, err := m.Planner().Complete(context.Background(), engine.ModelRequest{Kind: "refer", Input: json.RawMessage(input)}); err == nil {
			t.Errorf("a call that is %s must be an error, not a request to the model", name)
		}
	}
}

func TestThePlannerRefusesACallItCannotReadAndAKindItDoesNotKnow(t *testing.T) {
	o := newOllama(t, `{}`)
	m, err := models.Open(context.Background(), models.Config{
		OllamaURL: o.srv.URL, Interpreter: models.Spec{Name: "m"}, Narrator: models.Spec{Name: "m"}, Planner: models.Spec{Name: "m"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Planner().Complete(context.Background(), engine.ModelRequest{Kind: "plan", Input: json.RawMessage(`{`)}); err == nil {
		t.Error("an unreadable call must be an error")
	}
	if _, err := m.Planner().Complete(context.Background(), engine.ModelRequest{Kind: "dream", Input: plannerCall(t, "x")}); err == nil {
		t.Error("an unknown kind must be an error")
	}
	if _, err := m.Planner().Complete(context.Background(), engine.ModelRequest{Kind: "plan", Input: json.RawMessage(`{"input":{}}`)}); err == nil {
		t.Error("a call without a catalog must be an error, not a request to the model")
	}
}

// An outage reaches the caller of the model as an outage, through the library in between, so that a
// breaker around the agent can count it.
func TestAnOutageOfTheServerStaysRecognisableThroughTheLibrary(t *testing.T) {
	o := newOllama(t, `{}`)
	m := open(t, o)
	req := interaction.Request{SystemPrompt: "s", TurnText: "x"}

	o.mu.Lock()
	o.status = 503
	o.mu.Unlock()
	if _, err := m.Interpreter().Infer(context.Background(), req); !models.IsOutage(err) {
		t.Errorf("a 503 must be an outage: %v", err)
	}

	o.mu.Lock()
	o.status = 400
	o.mu.Unlock()
	if _, err := m.Interpreter().Infer(context.Background(), req); err == nil || models.IsOutage(err) {
		t.Errorf("a 400 is an error but not an outage: %v", err)
	}

	o.srv.Close()
	withFact := narrator.Request{Facts: []narrator.Fact{{ID: "f1", Kind: narrator.KindUserMessage}}}
	if _, err := m.Narrator().Generate(context.Background(), withFact); !models.IsOutage(err) {
		t.Errorf("a server that cannot be reached must be an outage: %v", err)
	}
}

func TestTheInterpreterSchemaOffersEveryActKind(t *testing.T) {
	o := newOllama(t, interpretation)
	m := open(t, o)
	if _, err := m.Interpreter().Infer(context.Background(), interaction.Request{SystemPrompt: "s", TurnText: "t"}); err != nil {
		t.Fatal(err)
	}
	schema, _ := o.chat(t)["format"].(map[string]any)
	acts, _ := schema["properties"].(map[string]any)["acts"].(map[string]any)
	item, _ := acts["items"].(map[string]any)
	kind, _ := item["properties"].(map[string]any)["kind"].(map[string]any)
	offered := map[string]bool{}
	for _, k := range kind["enum"].([]any) {
		offered[k.(string)] = true
	}
	for _, want := range []string{"SOCIAL", "ACKNOWLEDGEMENT", "QUESTION", "REQUEST_WORK", "ANSWER_INPUT", "CANCEL_WORK", "APPROVE", "REJECT", "AMEND_WORK"} {
		if !offered[want] {
			t.Errorf("the model must be able to say %s: %v", want, offered)
		}
	}
}

// The schema of the narrator's answer offers exactly the kinds of assertion that the facts of the call
// allow (narrator.AllowedAsserts), in their fixed order: a model limited by the schema cannot pick a kind
// the facts do not support.
func TestTheNarratorSchemaOffersExactlyTheAssertionKindsTheFactsAllow(t *testing.T) {
	for _, facts := range [][]narrator.Fact{
		{{ID: "f1", Kind: narrator.KindUserMessage, Data: map[string]any{"text": "hello"}}},
		{{ID: "f1", Kind: narrator.KindUserMessage}, {ID: "f2", Kind: narrator.KindPlanNeedsInput}, {ID: "f3", Kind: narrator.KindWorkAccepted}},
	} {
		o := newOllama(t, `{"text":"Hi!","asserts":[{"kind":"REPLY","fact":"f1"}]}`)
		m := open(t, o)
		if _, err := m.Narrator().Generate(context.Background(), narrator.Request{Prompt: prompts.Narrator(), Facts: facts}); err != nil {
			t.Fatal(err)
		}
		schema, _ := o.chat(t)["format"].(map[string]any)
		asserts, _ := schema["properties"].(map[string]any)["asserts"].(map[string]any)
		item, _ := asserts["items"].(map[string]any)
		kind, _ := item["properties"].(map[string]any)["kind"].(map[string]any)
		var offered []string
		for _, k := range kind["enum"].([]any) {
			offered = append(offered, k.(string))
		}
		if want := narrator.AllowedAsserts(facts); strings.Join(offered, ",") != strings.Join(want, ",") || len(want) == 0 {
			t.Errorf("offered %v, want %v", offered, want)
		}
	}
}

// Facts that allow no kind of assertion are an error of the request: nothing is sent to the provider,
// and it is not an outage, so a breaker does not count it.
func TestTheNarratorSendsNothingForFactsThatAllowNoKind(t *testing.T) {
	o := newOllama(t, `{"text":"Hi!","asserts":[{"kind":"REPLY","fact":"f1"}]}`)
	m := open(t, o)
	for _, facts := range [][]narrator.Fact{nil, {{ID: "f1", Kind: "something.else"}}} {
		_, err := m.Narrator().Generate(context.Background(), narrator.Request{Prompt: prompts.Narrator(), Facts: facts})
		if err == nil || models.IsOutage(err) {
			t.Errorf("facts %v: want an error that is not an outage, got %v", facts, err)
		}
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.chats) != 0 {
		t.Errorf("no request may reach the provider, got %d", len(o.chats))
	}
}

// The chooser is held to a schema made for the request: one ref of the works it is shown, or none. A model cannot name a piece of work that
// is not open.
func TestTheChooserGetsASchemaThatOffersOnlyTheRefsOfTheRequest(t *testing.T) {
	o := newOllama(t, `{"ref":"g2"}`)
	m := open(t, o)
	req := interaction.ChooseRequest{
		SystemPrompt: "SYSTEM PROMPT", TurnText: "forget the hotel", Act: interaction.ActCancelWork,
		Candidates: []interaction.Candidate{{Ref: "g1", Objective: "a taxi", Status: "ACTIVE"}, {Ref: "g2", Objective: "a hotel", Status: "ACTIVE"}},
	}
	raw, err := m.Chooser().Choose(context.Background(), req)
	if err != nil || !strings.Contains(string(raw), `"g2"`) {
		t.Fatalf("%s %v", raw, err)
	}
	body := o.chat(t)
	schema, ok := body["format"].(map[string]any)
	if !ok {
		t.Fatalf("format %v", body["format"])
	}
	enum := schema["properties"].(map[string]any)["ref"].(map[string]any)["enum"].([]any)
	if len(enum) != 3 || enum[0] != "g1" || enum[1] != "g2" || enum[2] != "none" {
		t.Errorf("the refs of the request and none: %v", enum)
	}
	msgs := body["messages"].([]any)
	if user := msgs[1].(map[string]any); user["content"] != interaction.RenderChoose(req) {
		t.Errorf("the user message is not the rendering of the request:\n%v", user["content"])
	}
}

// The contact details a person asked for are read as one yes or no for each kind, from their words alone.
func TestTheContactsModelAnswersEachKind(t *testing.T) {
	o := newOllama(t, `{"link":true,"email":false,"phone":true,"account":false}`)
	kinds, err := open(t, o).Contacts().Contacts(context.Background(), "How do I <reach> them?")
	if err != nil || strings.Join(kinds, ",") != "link,phone" {
		t.Fatalf("%v %v", kinds, err)
	}
	body := o.chat(t)
	schema, ok := body["format"].(map[string]any)
	if !ok || len(schema["required"].([]any)) != 4 {
		t.Errorf("format %v", body["format"])
	}
	if user := body["messages"].([]any)[1].(map[string]any); user["content"] != narrator.RenderWords("How do I <reach> them?") {
		t.Errorf("the model read %v", user["content"])
	}
	if _, err := open(t, newOllama(t, `none`)).Contacts().Contacts(context.Background(), "x"); err == nil {
		t.Error("an answer that is no object was taken")
	}
}

func TestTheContextSizeOfASpecIsSentAndOnlyThen(t *testing.T) {
	o := newOllama(t, `{"a":1}`)
	for name, want := range map[string]int{"set": 16384, "not set": 0} {
		m, err := models.Open(context.Background(), models.Config{OllamaURL: o.srv.URL, Planner: models.Spec{Name: "qwen3:8b", NumCtx: want}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.Propose(context.Background(), models.ProposeRequest{System: "s", User: "u", Schema: json.RawMessage(`{"type":"object"}`)}); err != nil {
			t.Fatal(err)
		}
		options, _ := o.chat(t)["options"].(map[string]any)
		got, sent := options["num_ctx"]
		if sent != (want != 0) || (sent && got != float64(want)) {
			t.Errorf("%s: num_ctx %v (sent %v) in %v", name, got, sent, options)
		}
	}
}

// Every structured call says how long its answer may be, and one that is cut off there has failed, however good it looks so far.
func TestAModelThatDoesNotStopIsCutOff(t *testing.T) {
	for role, ask := range map[string]func(*models.Models) error{
		"interpreter": func(m *models.Models) error {
			_, err := m.Interpreter().Infer(context.Background(), interaction.Request{SystemPrompt: "s", TurnText: "t"})
			return err
		},
		"narrator": func(m *models.Models) error {
			_, err := m.Narrator().Generate(context.Background(), narrator.Request{Prompt: prompts.Narrator(), Facts: []narrator.Fact{{ID: "f1", Kind: narrator.KindUserMessage, Data: map[string]any{"text": "Hi"}}}})
			return err
		},
		"planner": func(m *models.Models) error {
			_, err := m.Propose(context.Background(), models.ProposeRequest{System: "s", User: "u", Schema: json.RawMessage(`{"type":"object"}`)})
			return err
		},
	} {
		o := newOllama(t, interpretation)
		spec := models.Spec{Name: "qwen3:8b"}
		m, err := models.Open(context.Background(), models.Config{OllamaURL: o.srv.URL, Interpreter: spec, Narrator: spec, Planner: spec})
		if err != nil {
			t.Fatal(err)
		}
		if err := ask(m); err != nil {
			t.Fatalf("%s: %v", role, err)
		}
		limit, _ := o.chat(t)["options"].(map[string]any)["num_predict"].(float64)
		if limit < 1000 || limit > 4096 {
			t.Errorf("%s: the answer may have %v tokens", role, limit)
		}
		for tokens, want := range map[int]error{int(limit) - 1: nil, int(limit): models.ErrEndless} {
			o.mu.Lock()
			o.tokens = tokens
			o.mu.Unlock()
			if err := ask(m); !errors.Is(err, want) {
				t.Errorf("%s: an answer of %d tokens: %v, want %v", role, tokens, err, want)
			}
		}
	}
}
