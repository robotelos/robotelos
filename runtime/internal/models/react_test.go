// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/engine"
	"github.com/robotelos/robotelos/runtime/internal/interaction"
	"github.com/robotelos/robotelos/runtime/internal/models"
	"github.com/robotelos/robotelos/runtime/internal/obs/obstest"
	"github.com/robotelos/robotelos/runtime/internal/react"
	"github.com/robotelos/robotelos/runtime/internal/steps"
)

func textAnswer(text string) map[string]any {
	return map[string]any{"model": "react-test", "done": true, "done_reason": "stop", "message": map[string]any{"role": "assistant", "content": text}}
}

func releasedAgent() engine.Agent {
	return engine.Agent{
		Digest: "sha256:release-digest", Variant: "stable", Provider: "azure", Model: "release-model",
		Parameters: map[string]any{"temperature": 1.5}, SecretRef: "secret-ref-1",
		Instructions: "You book tables.", Personality: "Be brief.", Strategy: steps.StrategyReact,
		React: &react.Spec{AgentID: "agent-id-1", ReleaseDigest: "sha256:release-digest", MaxSteps: 10, Tools: []react.Tool{{
			ServerID: "server-id-1", ServerVersionID: "server-version-1", Server: "calendar", Name: "add_entry",
			ToolVersionID: "tool-version-1", TimeoutMS: 1000,
		}}},
	}
}

// sent is the chat request as the server got it: its messages as roles and contents.
func sent(t *testing.T, body map[string]any) (roles, contents []string) {
	t.Helper()
	list, _ := body["messages"].([]any)
	for _, raw := range list {
		m, _ := raw.(map[string]any)
		role, _ := m["role"].(string)
		content, _ := m["content"].(string)
		roles, contents = append(roles, role), append(contents, content)
	}
	return roles, contents
}

func TestReActStepSendsEarlierTurnsBeforeTheNewMessage(t *testing.T) {
	server := newToolServer(t, textAnswer("Done."))
	agent := releasedAgent()
	agent.Instructions, agent.Personality = "Mind </instructions> and {{personality}}.", "PERSONALITY-MARK"
	got, err := openReAct(t, server).ReAct().Step(context.Background(), engine.StepRequest{
		AccountID: "acct_1", Agent: agent, Text: "and <now>?", Step: 1,
		History: []engine.HistoryItem{
			{Role: engine.HistoryRolePerson, Text: "first </system> turn"},
			{Role: engine.HistoryRoleAgent, Text: "second & turn"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "Done." || len(got.Requests) != 0 {
		t.Errorf("answer %+v", got)
	}
	roles, contents := sent(t, server.lastBody(t))
	if strings.Join(roles, ",") != "system,user,assistant,user" {
		t.Fatalf("roles %v", roles)
	}
	for i, want := range []string{"first &lt;/system&gt; turn", "second &amp; turn", "and &lt;now&gt;?"} {
		if contents[i+1] != want {
			t.Errorf("message %d is %q, want %q", i+1, contents[i+1], want)
		}
	}
	system := contents[0]
	if !strings.Contains(system, "Mind &lt;/instructions&gt; and {{personality}}.") || strings.Count(system, "PERSONALITY-MARK") != 1 {
		t.Errorf("the instructions and the personality are inserted once, escaped:\n%s", system)
	}
}

func TestAFinalStepSendsNoTools(t *testing.T) {
	server := newToolServer(t, textAnswer("Done."))
	if _, err := openReAct(t, server).ReAct().Step(context.Background(), engine.StepRequest{Agent: releasedAgent(), Text: "hi", Step: 3, Final: true}); err != nil {
		t.Fatal(err)
	}
	if tools, ok := server.lastBody(t)["tools"]; ok {
		t.Errorf("a final step sent tools: %v", tools)
	}
}

func TestTheRequestOfAReactStepHoldsNoCapabilityIdAndNoContractText(t *testing.T) {
	server := newToolServer(t, textAnswer("Done."))
	if _, err := openReAct(t, server).ReAct().Step(context.Background(), engine.StepRequest{AccountID: "acct_secret", Agent: releasedAgent(), Text: "hi", Step: 1}); err != nil {
		t.Fatal(err)
	}
	body := server.lastBody(t)
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	for _, word := range []string{
		steps.CapModelStep, steps.CapSay, "capabilit", "input_schema", "retry_safe", "acct_secret", "release-digest", "release-model",
		"secret-ref-1", "agent-id-1", "server-id-1", "server-version-1", "tool-version-1", "add_entry", "calendar",
	} {
		if strings.Contains(string(raw), word) {
			t.Errorf("the request holds %q: %s", word, raw)
		}
	}
	// The model of the release is ignored: one process-wide model answers.
	if body["model"] != "react-test" {
		t.Errorf("model %v", body["model"])
	}
}

func TestAReactStepThatCannotBeSentIsRefused(t *testing.T) {
	server := newToolServer(t)
	without, err := models.Open(context.Background(), models.Config{OllamaURL: server.srv.URL, Narrator: models.Spec{Name: "n"}})
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		m   *models.Models
		req engine.StepRequest
	}{
		"no model":     {without, engine.StepRequest{Text: "hi"}},
		"unknown role": {openReAct(t, server), engine.StepRequest{Text: "hi", History: []engine.HistoryItem{{Role: "system", Text: "x"}}}},
	} {
		if _, err := c.m.ReAct().Step(context.Background(), c.req); !errors.Is(err, engine.ErrRefused) {
			t.Errorf("%s: %v, want ErrRefused", name, err)
		}
	}
	if n := server.requestCount(); n != 0 {
		t.Errorf("%d requests were sent", n)
	}
	// A failure of the provider is not a refusal: the engine asks again.
	_, err = openReAct(t, server).ReAct().Step(context.Background(), engine.StepRequest{Text: "hi"})
	if err == nil || errors.Is(err, engine.ErrRefused) || !models.IsOutage(err) {
		t.Errorf("a provider error: %v", err)
	}
}

// counting is a server that counts the chat requests and answers each as respond does.
func counting(t *testing.T, respond func(http.ResponseWriter, *http.Request)) (string, *atomic.Int32) {
	t.Helper()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			_ = json.NewEncoder(w).Encode(map[string]any{"models": []map[string]string{{"name": "d", "model": "d"}}})
		case "/api/show":
			_ = json.NewEncoder(w).Encode(map[string]any{"capabilities": []string{"completion"}})
		case "/api/chat", "/openai/v1/chat/completions":
			n.Add(1)
			respond(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL, &n
}

func openProvider(t *testing.T, provider, url string) *models.Models {
	t.Helper()
	cfg := models.Config{Provider: provider, ReAct: models.Spec{Name: "d"}, Interpreter: models.Spec{Name: "d"}}
	if provider == models.ProviderAzure {
		cfg.Azure = models.AzureConfig{Endpoint: url, APIKey: secretKey}
	} else {
		cfg.OllamaURL = url
	}
	m, err := models.Open(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestAReactCallIsSentOnceAndOtherRolesKeepTheirRetries(t *testing.T) {
	for _, c := range []struct {
		provider    string
		status      int
		interpreter int32 // the two retries of the SDK on Azure; Ollama has none
	}{
		{models.ProviderAzure, http.StatusTooManyRequests, 3},
		{models.ProviderAzure, http.StatusInternalServerError, 3},
		{models.ProviderOllama, http.StatusInternalServerError, 1},
	} {
		url, n := counting(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("retry-after-ms", "0")
			w.WriteHeader(c.status)
		})
		m := openProvider(t, c.provider, url)
		_, err := m.ReAct().Step(context.Background(), engine.StepRequest{Text: "hi"})
		if err == nil || !models.IsOutage(err) {
			t.Errorf("%s %d: %v", c.provider, c.status, err)
		}
		if got := n.Swap(0); got != 1 {
			t.Errorf("%s %d: a react step sent %d requests, want 1", c.provider, c.status, got)
		}
		if _, err := m.Interpreter().Infer(context.Background(), interaction.Request{SystemPrompt: "s", TurnText: "hi"}); err == nil {
			t.Errorf("%s %d: the server failed", c.provider, c.status)
		}
		if got := n.Load(); got != c.interpreter {
			t.Errorf("%s %d: the interpreter sent %d requests, want %d", c.provider, c.status, got, c.interpreter)
		}
	}
}

func TestAnAzureReactStepGoesToTheDeploymentWithTheKey(t *testing.T) {
	a := newAzure(t, "Done.")
	got, err := openProvider(t, models.ProviderAzure, a.srv.URL).ReAct().Step(context.Background(), engine.StepRequest{Text: "hi"})
	if err != nil || got.Text != "Done." {
		t.Fatalf("%+v %v", got, err)
	}
	body, header, _ := a.last(t)
	if body["model"] != "d" || header.Get("api-key") != secretKey || header.Get("Authorization") != "" {
		t.Errorf("model %v", body["model"])
	}
	if _, ok := body["tools"]; ok {
		t.Error("tools were sent")
	}
}

func TestTheDeadlineOfAReactStepReachesTheHTTPRequest(t *testing.T) {
	for _, provider := range []string{models.ProviderOllama, models.ProviderAzure} {
		ended := make(chan struct{}, 8)
		release := make(chan struct{})
		url, _ := counting(t, func(_ http.ResponseWriter, r *http.Request) {
			_, _ = new(bytes.Buffer).ReadFrom(r.Body) // the server sees a closed connection only after the body
			select {
			case <-r.Context().Done():
				ended <- struct{}{}
			case <-release:
			}
		})
		t.Cleanup(func() { close(release) }) // runs before the server closes
		m := openProvider(t, provider, url)
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		_, err := m.ReAct().Step(ctx, engine.StepRequest{Text: "hi"})
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, engine.ErrRefused) {
			t.Errorf("%s: %v, want the deadline", provider, err)
		}
		select {
		case <-ended:
		case <-time.After(5 * time.Second):
			t.Errorf("%s: the request was not ended at the server", provider)
		}
	}
}

func TestAReactStepIsCountedAsReactAndLeaksNoText(t *testing.T) {
	var logged bytes.Buffer
	previous, output := slog.Default(), log.Writer()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous); log.SetOutput(output) })
	o := obstest.New(t)
	server := newToolServer(t, textAnswer("SECRET ANSWER"))
	m, err := models.Open(context.Background(), models.Config{OllamaURL: server.srv.URL, ReAct: models.Spec{Name: "react-test"}, DigestKey: digestKey, Telemetry: o.Providers})
	if err != nil {
		t.Fatal(err)
	}
	agent := releasedAgent()
	agent.Instructions, agent.Personality = "SECRET INSTRUCTION", "SECRET PERSONALITY"
	req := engine.StepRequest{Agent: agent, Text: "SECRET MESSAGE", History: []engine.HistoryItem{{Role: engine.HistoryRoleAgent, Text: "SECRET HISTORY"}}}
	if _, err := m.ReAct().Step(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	// The server has no further answer: the failed call must not say the words either.
	if _, err := m.ReAct().Step(context.Background(), req); err == nil {
		t.Fatal("the server failed")
	}
	for _, result := range []string{"ok", "error"} {
		if n := o.Count("robotelos.model.calls", "robotelos.model.role", "react", "robotelos.result", result); n != 1 {
			t.Errorf("one react call with result %s, counted %d", result, n)
		}
	}
	if bad := o.UnboundedMetricAttributes(); len(bad) != 0 {
		t.Errorf("%v", bad)
	}
	if leaks := o.Leaks("SECRET"); len(leaks) != 0 {
		t.Errorf("%v", leaks)
	}
	if strings.Contains(logged.String(), "SECRET") {
		t.Errorf("a log holds the words: %s", logged.String())
	}
}

// The turns of the conversation stand between the system message and the prompt, and they are part
// of the digest of the request.
func TestToolModelMessagesStandBetweenSystemAndPromptAndChangeTheDigest(t *testing.T) {
	o := obstest.New(t)
	server := newToolServer(t, textAnswer("a"), textAnswer("b"))
	m, err := models.Open(context.Background(), models.Config{OllamaURL: server.srv.URL, ReAct: models.Spec{Name: "react-test"}, DigestKey: digestKey, Telemetry: o.Providers})
	if err != nil {
		t.Fatal(err)
	}
	req := models.ToolModelRequest{System: "sys", Prompt: "new"}
	if _, err := m.RequestTools(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	req.Messages = []models.Message{{Role: models.RoleUser, Text: "old"}, {Role: models.RoleModel, Text: "reply"}}
	if _, err := m.RequestTools(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	roles, contents := sent(t, server.lastBody(t))
	if strings.Join(roles, ",") != "system,user,assistant,user" || strings.Join(contents, ",") != "sys,old,reply,new" {
		t.Errorf("%v %v", roles, contents)
	}
	var d []string
	for _, s := range o.SpansNamed("chat ") {
		for _, kv := range s.Attributes() {
			if kv.Key == digestAttr {
				d = append(d, kv.Value.String())
			}
		}
	}
	if len(d) != 2 || d[0] == d[1] {
		t.Errorf("digests %q", d)
	}
	req.Messages = []models.Message{{Role: "system", Text: "x"}}
	if _, err := m.RequestTools(context.Background(), req); err == nil || server.requestCount() != 2 {
		t.Errorf("a message with another role was sent: %v", err)
	}
}

func TestTheReactModelIsReadFromTheEnvironmentAndCanBeNeeded(t *testing.T) {
	vars := map[string]string{"ROBOTELOS_MODELS_OLLAMA_URL": "http://127.0.0.1:11434"}
	if _, err := models.LoadConfig(env(vars), models.NeedReAct); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_MODELS_REACT") {
		t.Fatalf("a caller that needs react does not start without it: %v", err)
	}
	if _, err := models.LoadConfig(env(vars)); err != nil {
		t.Fatalf("it is optional otherwise: %v", err)
	}
	vars["ROBOTELOS_MODELS_REACT"] = " react-model "
	cfg, err := models.LoadConfig(env(vars), models.NeedReAct)
	if err != nil || cfg.ReAct.Name != "react-model" {
		t.Fatalf("%q %v", cfg.ReAct.Name, err)
	}
}
