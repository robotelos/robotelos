// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/trace"

	protocoltelemetry "github.com/robotelos/robotelos/protocol/telemetry"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/internal/models/modelstest"
	"github.com/robotelos/robotelos/runtime/internal/obs/obstest"
)

func spanAttr(t *testing.T, o *obstest.Observer, name string) map[attribute.Key]string {
	t.Helper()
	spans := o.SpansNamed(name)
	if len(spans) != 1 {
		t.Fatalf("%d spans named %q", len(spans), name)
	}
	out := map[attribute.Key]string{}
	for _, kv := range spans[0].Attributes() {
		out[kv.Key] = kv.Value.String()
	}
	if spans[0].SpanKind() != trace.SpanKindClient {
		t.Errorf("a call to a model is a client span: %v", spans[0].SpanKind())
	}
	return out
}

// A call to a model is a span of the GenAI convention and two numbers, and none of the words that
// went into the prompt or came out of the model is in any of them.
func TestACallToAModelIsASpanAndMetricsAndNeverContent(t *testing.T) {
	o := obstest.New(t)
	srv := newOllama(t, interpretation)
	m, err := models.Open(context.Background(), models.Config{
		OllamaURL: srv.srv.URL, Interpreter: models.Spec{Name: "qwen3:8b"}, Telemetry: o.Providers,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Interpreter().Infer(context.Background(), interaction.Request{SystemPrompt: "SECRET SYSTEM WORDS", TurnText: "book a table for Anna at 19:00"}); err != nil {
		t.Fatal(err)
	}

	at := spanAttr(t, o, "chat qwen3:8b")
	if at["gen_ai.operation.name"] != "chat" || at["gen_ai.request.model"] != "qwen3:8b" || at["robotelos.model.role"] != "interpreter" || at["robotelos.model.provider"] != "ollama" {
		t.Errorf("%v", at)
	}
	if n := o.Count("robotelos.model.calls", "robotelos.model.role", "interpreter", "robotelos.model.provider", "ollama", "robotelos.result", "ok"); n != 1 {
		t.Errorf("one call, counted: %d", n)
	}
	if _, ok := o.Metric("robotelos.model.duration"); !ok {
		t.Error("and timed")
	}
	if bad := o.UnboundedMetricAttributes(); len(bad) != 0 {
		t.Errorf("%v", bad)
	}
	if leaks := o.Leaks("SECRET SYSTEM WORDS", "book a table", "Anna", "19:00", "RESPOND", "interaction-v1"); len(leaks) != 0 {
		t.Errorf("the words of the call are in the telemetry: %v", leaks)
	}
}

func TestAFailedCallIsAnErrorTypeAndNeverTheTextOfTheError(t *testing.T) {
	o := obstest.New(t)
	srv := newOllama(t, interpretation)
	srv.status = http.StatusInternalServerError
	m, err := models.Open(context.Background(), models.Config{
		OllamaURL: srv.srv.URL, Interpreter: models.Spec{Name: "qwen3:8b"}, Telemetry: o.Providers,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Interpreter().Infer(context.Background(), interaction.Request{SystemPrompt: "s", TurnText: "call Anna now"}); err == nil {
		t.Fatal("the server failed")
	}
	if n := o.Count("robotelos.model.calls", "robotelos.result", "error"); n != 1 {
		t.Errorf("%d", n)
	}
	if n := o.Count("robotelos.model.calls", "robotelos.result", "error", "error.type", "unavailable"); n != 1 {
		t.Errorf("an outage is told from a bad request by its type: %d", n)
	}
	if leaks := o.Leaks("Anna", "call Anna"); len(leaks) != 0 {
		t.Errorf("%v", leaks)
	}
	if spans := o.SpansNamed("chat "); len(spans) != 1 || spans[0].Status().Code.String() != "Error" {
		t.Errorf("the span says it failed: %v", spans)
	}
}

// tokenUsage is the GenAI histogram of the tokens of one call per direction.
const tokenUsage = "gen_ai.client.token.usage"

// tokenBounds are the bucket bounds of tokenUsage: powers of 4 from 1 to 67108864.
var tokenBounds = []float64{1, 4, 16, 64, 256, 1024, 4096, 16384, 65536, 262144, 1048576, 4194304, 16777216, 67108864}

// tokens reads tokenUsage of one role and direction from ollama.
func tokens(o *obstest.Observer, role, direction string) obstest.Int64Histogram {
	return o.Histogram(tokenUsage, "robotelos.model.role", role, "robotelos.model.provider", "ollama", "gen_ai.token.type", direction)
}

// wantTokens checks that one direction holds calls values that add up to sum, in {token} with
// tokenBounds.
func wantTokens(t *testing.T, h obstest.Int64Histogram, what string, calls uint64, sum int64) {
	t.Helper()
	if h.Points != 1 || h.Count != calls || h.Sum != sum {
		t.Errorf("%s: %d points, %d values, sum %d; want 1 point, %d values, sum %d", what, h.Points, h.Count, h.Sum, calls, sum)
	}
	if h.Unit != "{token}" {
		t.Errorf("%s: unit %q", what, h.Unit)
	}
	if !slices.Equal(h.Bounds, tokenBounds) {
		t.Errorf("%s: bounds %v", what, h.Bounds)
	}
}

// tokenAttributeKeys lists the attribute keys of every data point of tokenUsage.
func tokenAttributeKeys(t *testing.T, o *obstest.Observer) [][]string {
	t.Helper()
	met, ok := o.Metric(tokenUsage)
	if !ok {
		t.Fatalf("no %s", tokenUsage)
	}
	hist, ok := met.Data.(metricdata.Histogram[int64])
	if !ok {
		t.Fatalf("%s is a %T, want an int64 histogram", tokenUsage, met.Data)
	}
	var out [][]string
	for _, dp := range hist.DataPoints {
		var keys []string
		for _, kv := range dp.Attributes.ToSlice() {
			keys = append(keys, string(kv.Key))
		}
		sort.Strings(keys)
		out = append(out, keys)
	}
	return out
}

func hasKey(kvs []attribute.KeyValue, key attribute.Key) bool {
	for _, kv := range kvs {
		if kv.Key == key {
			return true
		}
	}
	return false
}

// The tokens that the provider states are on the span, counted by role, provider and direction, and
// added to the turn that asked. A call that failed is a call and has no tokens.
func TestAModelCallRecordsItsTokensAndNeverItsContent(t *testing.T) {
	o := obstest.New(t)
	srv := newOllama(t, interpretation)
	m, err := models.Open(context.Background(), models.Config{
		OllamaURL: srv.srv.URL, Interpreter: models.Spec{Name: "qwen3:8b"}, Telemetry: o.Providers,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, usage := protocoltelemetry.WithModelUsage(context.Background())
	req := interaction.Request{SystemPrompt: "SECRET SYSTEM WORDS", TurnText: "book a table for Anna at 19:00"}
	if _, err := m.Interpreter().Infer(ctx, req); err != nil {
		t.Fatal(err)
	}

	at := spanAttr(t, o, "chat qwen3:8b")
	if at["gen_ai.usage.input_tokens"] != strconv.Itoa(fakePromptTokens) || at["gen_ai.usage.output_tokens"] != strconv.Itoa(fakeAnswerTokens) {
		t.Errorf("the span states the tokens: %v", at)
	}
	wantTokens(t, tokens(o, "interpreter", "input"), "input", 1, fakePromptTokens)
	wantTokens(t, tokens(o, "interpreter", "output"), "output", 1, fakeAnswerTokens)
	want := []string{"gen_ai.token.type", "robotelos.model.provider", "robotelos.model.role"}
	for _, keys := range tokenAttributeKeys(t, o) {
		if !slices.Equal(keys, want) {
			t.Errorf("the token histogram carries exactly role, provider and direction: %v", keys)
		}
	}
	if _, ok := o.Metric("robotelos.model.tokens"); ok {
		t.Error("the counter robotelos.model.tokens is replaced by the histogram")
	}

	srv.mu.Lock()
	srv.status = http.StatusInternalServerError
	srv.mu.Unlock()
	if _, err := m.Interpreter().Infer(ctx, req); err == nil {
		t.Fatal("the server failed")
	}
	// A failed call records no value: still one value per direction.
	wantTokens(t, tokens(o, "interpreter", "input"), "input after a failure", 1, fakePromptTokens)
	wantTokens(t, tokens(o, "interpreter", "output"), "output after a failure", 1, fakeAnswerTokens)
	if calls, sum := usage.Totals(); calls != 2 || sum != fakePromptTokens+fakeAnswerTokens {
		t.Errorf("the turn counts both calls and the tokens of one: %d calls, %d tokens", calls, sum)
	}
	if spans := o.SpansNamed("chat "); len(spans) != 2 || hasKey(spans[1].Attributes(), "gen_ai.usage.input_tokens") || hasKey(spans[1].Attributes(), "gen_ai.usage.output_tokens") {
		t.Errorf("a failed call states no tokens: %v", spans)
	}
	if bad := o.UnboundedMetricAttributes(); len(bad) != 0 {
		t.Errorf("%v", bad)
	}
	if leaks := o.Leaks("SECRET SYSTEM WORDS", "book a table", "Anna", "19:00", "RESPOND", "interaction-v1"); len(leaks) != 0 {
		t.Errorf("the words of the call are in the telemetry: %v", leaks)
	}
}

// The fake of the composed tests states tokens too.
func TestTheSharedFakeStatesTokens(t *testing.T) {
	o := obstest.New(t)
	url, _ := modelstest.Server(t, modelstest.Script{Interpreter: func(string) string { return interpretation }})
	m, err := models.Open(context.Background(), models.Config{OllamaURL: url, Interpreter: models.Spec{Name: "fake"}, Telemetry: o.Providers})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Interpreter().Infer(context.Background(), interaction.Request{SystemPrompt: "classify one finalized user turn", TurnText: "hi"}); err != nil {
		t.Fatal(err)
	}
	wantTokens(t, tokens(o, "interpreter", "input"), "input", 1, modelstest.PromptTokens)
	wantTokens(t, tokens(o, "interpreter", "output"), "output", 1, modelstest.AnswerTokens)
}

// The planner's answer is unwrapped after the call. An answer without the wrapper member is an error
// of Propose, but the call itself succeeded and its tokens were spent, so they are recorded.
func TestAnUnwrapFailureStillRecordsTheTokensOfTheCall(t *testing.T) {
	o := obstest.New(t)
	srv := newOllama(t, `{"other":1}`)
	m, err := models.Open(context.Background(), models.Config{
		OllamaURL: srv.srv.URL, Planner: models.Spec{Name: "qwen3:8b"}, Telemetry: o.Providers,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Propose(context.Background(), models.ProposeRequest{System: "s", User: "u", Schema: json.RawMessage(`{"type":"object"}`), Unwrap: "answer"}); err == nil {
		t.Fatal("an answer without the wrapper member must be an error")
	}
	wantTokens(t, tokens(o, "planner", "input"), "input", 1, fakePromptTokens)
	wantTokens(t, tokens(o, "planner", "output"), "output", 1, fakeAnswerTokens)
}

// Azure states its usage in its own shape; the plugin gives the same numbers.
func TestAnAzureCallRecordsItsTokens(t *testing.T) {
	o := obstest.New(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "chatcmpl-1", "object": "chat.completion", "created": 1, "model": "d",
			"choices": []map[string]any{{"index": 0, "finish_reason": "stop", "message": map[string]string{"role": "assistant", "content": interpretation}}},
			"usage":   map[string]int{"prompt_tokens": 13, "completion_tokens": 5, "total_tokens": 18},
		})
	}))
	t.Cleanup(srv.Close)
	m, err := models.Open(context.Background(), models.Config{
		Provider: models.ProviderAzure, Azure: models.AzureConfig{Endpoint: srv.URL, APIKey: secretKey},
		Interpreter: models.Spec{Name: "d"}, Telemetry: o.Providers,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Interpreter().Infer(context.Background(), interaction.Request{SystemPrompt: "s", TurnText: "hi"}); err != nil {
		t.Fatal(err)
	}
	wantTokens(t, o.Histogram(tokenUsage, "robotelos.model.provider", "azure", "gen_ai.token.type", "input"), "input", 1, 13)
	wantTokens(t, o.Histogram(tokenUsage, "robotelos.model.provider", "azure", "gen_ai.token.type", "output"), "output", 1, 5)
}

const (
	digestAttr = "robotelos.model.request.digest"
	digestKey  = "0123456789abcdef0123456789abcdef"
)

// digests proposes each request once and returns the digest on each span ("" for none).
func digests(t *testing.T, key models.DigestKey, model string, temperature float64, reqs ...models.ProposeRequest) []string {
	t.Helper()
	o := obstest.New(t)
	srv := newOllama(t, `{}`)
	m, err := models.Open(context.Background(), models.Config{
		OllamaURL: srv.srv.URL, Planner: models.Spec{Name: model, Temperature: temperature}, DigestKey: key, Telemetry: o.Providers,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range reqs {
		if _, err := m.Propose(context.Background(), r); err != nil {
			t.Fatal(err)
		}
	}
	var out []string
	for _, s := range o.SpansNamed("chat ") {
		d := ""
		for _, kv := range s.Attributes() {
			if kv.Key == digestAttr {
				d = kv.Value.String()
			}
		}
		out = append(out, d)
	}
	if bad := o.UnboundedMetricAttributes(); len(bad) != 0 {
		t.Errorf("%v", bad)
	}
	for _, d := range out {
		if d == "" {
			continue
		}
		for _, leak := range o.Leaks(d) {
			if strings.HasPrefix(leak, "metric ") {
				t.Errorf("the digest is on a metric: %s", leak)
			}
		}
	}
	if leaks := o.Leaks("Anna", "SECRET SYSTEM WORDS", digestKey); len(leaks) != 0 {
		t.Errorf("%v", leaks)
	}
	return out
}

func TestTwoEqualRequestsShareADigestThatDoesNotGiveTheTextAway(t *testing.T) {
	base := models.ProposeRequest{System: "SECRET SYSTEM WORDS", User: "call Anna", Schema: json.RawMessage(`{"type":"object"}`)}
	spaced, other, shifted, schema := base, base, base, base
	spaced.Schema = json.RawMessage(`{ "type" : "object" }`)
	other.User = "call Anne"
	shifted.System, shifted.User = base.System+"c", strings.TrimPrefix(base.User, "c")
	schema.Schema = json.RawMessage(`{"type":"array"}`)

	d := digests(t, digestKey, "m", 0, base, base, spaced, other, shifted, schema)
	if len(d) != 6 || len(d[0]) != 32 || strings.Trim(d[0], "0123456789abcdef") != "" {
		t.Fatalf("a digest is 128 bits in hex: %q", d)
	}
	if d[1] != d[0] || d[2] != d[0] {
		t.Errorf("equal requests, the schema compacted, share a digest: %q", d)
	}
	if d[3] == d[0] || d[4] == d[0] || d[5] == d[0] {
		t.Errorf("another user text, a moved boundary and another schema differ: %q", d)
	}
	for name, got := range map[string][]string{
		"model":       digests(t, digestKey, "n", 0, base),
		"temperature": digests(t, digestKey, "m", 0.5, base),
		"key":         digests(t, "another-key-of-thirty-two-bytes!", "m", 0, base),
	} {
		if len(got) != 1 || got[0] == "" || got[0] == d[0] {
			t.Errorf("another %s gives another digest: %q", name, got)
		}
	}
}

func TestWithoutAKeyThereIsNoDigest(t *testing.T) {
	d := digests(t, "", "m", 0, models.ProposeRequest{System: "s", User: "u", Schema: json.RawMessage(`{"type":"object"}`)})
	if len(d) != 1 || d[0] != "" {
		t.Errorf("%q", d)
	}
}

func TestTheDigestKeyIsReadFromTheEnvironmentAndAShortOneRefused(t *testing.T) {
	vars := map[string]string{"ROBOTELOS_MODELS_OLLAMA_URL": "http://127.0.0.1:11434"}
	cfg, err := models.LoadConfig(env(vars))
	if err != nil || cfg.DigestKey != "" {
		t.Fatalf("the key is optional: %v", err)
	}
	vars["ROBOTELOS_MODELS_DIGEST_KEY"] = digestKey
	if cfg, err = models.LoadConfig(env(vars)); err != nil || cfg.DigestKey != digestKey {
		t.Fatalf("the key is read: %v", err)
	}
	short := digestKey[:31]
	vars["ROBOTELOS_MODELS_DIGEST_KEY"] = short
	_, err = models.LoadConfig(env(vars))
	if err == nil || !strings.Contains(err.Error(), "ROBOTELOS_MODELS_DIGEST_KEY") {
		t.Fatalf("a short key is refused by name: %v", err)
	}
	if strings.Contains(err.Error(), short) {
		t.Error("the error repeats the key")
	}
}

func TestTheDigestKeyNeverAppearsWhenAConfigurationIsPrinted(t *testing.T) {
	cfg := models.Config{DigestKey: digestKey}
	var logged bytes.Buffer
	slog.New(slog.NewJSONHandler(&logged, nil)).Info("m", "key", cfg.DigestKey)
	slog.New(slog.NewTextHandler(&logged, nil)).Info("m", "key", cfg.DigestKey)
	for _, s := range []string{
		fmt.Sprint(cfg), fmt.Sprintf("%+v", cfg), fmt.Sprintf("%#v", cfg),
		cfg.DigestKey.String(), fmt.Sprintf("%q %#v", cfg.DigestKey, cfg.DigestKey), logged.String(),
	} {
		if strings.Contains(s, digestKey) {
			t.Errorf("the key is printed: %s", s)
		}
	}
}
