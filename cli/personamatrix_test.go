// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// The command line carries a persona matrix and the temperature of the model user to the runner, on a run and on a resume.
func TestRobotelosTestRunAndResumeTakeAPersonaMatrixAndAUserTemperature(t *testing.T) {
	var mu sync.Mutex
	var temperatures []any
	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/show":
			_ = json.NewEncoder(w).Encode(map[string]any{"capabilities": []string{"completion"}})
		case "/api/chat":
			var body struct{ Options map[string]any }
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			temperatures = append(temperatures, body.Options["temperature"])
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model": "qwen3:8b", "done": true, "done_reason": "stop",
				"message": map[string]string{"role": "assistant", "content": `{"action":"done","text":"","choice":"","facts_used":[]}`},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"models": []map[string]string{{"name": "qwen3:8b", "model": "qwen3:8b"}}})
		}
	}))
	t.Cleanup(ollama.Close)
	idle := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"conversation":"c","counts":{"runs_working":0}}`))
	}))
	t.Cleanup(idle.Close)
	url := startTarget(t)
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	t.Setenv("ROBOTELOS_E2E_USER_MODEL", "")
	t.Setenv("ROBOTELOS_E2E_USER_MODEL_URL", "")
	t.Setenv("ROBOTELOS_E2E_USER_PROMPT_FILE", "")
	specs := t.TempDir()
	writeSpec(t, specs, "played.json", `{"id":"played","version":1,"use_case":"c","goal":"g","persona":{"name":"P","tone":"Direct"},
	  "start":{"say":"hello","intent":"chat"},
	  "user":{"mode":"model","goal":"Book a table.","facts":[{"id":"party","about":"how many","value":"4"}]},
	  "success_criteria":[{"kind":"agent_said","value":"You said: hello"}],"stop_conditions":{"max_turns":4,"max_seconds":10}}`)
	rude := writeSpec(t, t.TempDir(), "rude.json", `{"name":"Rude","tone":"Aggressive"}`)
	job := filepath.Join(t.TempDir(), "job")

	code, out := testRun(t, "test", "run", specs, "--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms",
		"--inspect-url", idle.URL, "--job-dir", job, "--persona", "as-written,"+rude,
		"--user-model", "qwen3:8b", "--user-model-url", ollama.URL, "--user-seed", "7", "--user-temperature", "0.7")
	if code != 0 || !strings.Contains(out, "persona Rude") || !strings.Contains(out, "2 of 2 spec and persona pairs passed") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	mu.Lock()
	sent := append([]any(nil), temperatures...)
	mu.Unlock()
	if len(sent) == 0 {
		t.Fatal("the user model was never asked")
	}
	for _, temperature := range sent {
		if temperature != 0.7 {
			t.Errorf("the user model got temperature %v, want 0.7", temperature)
		}
	}
	if code, out := testRun(t, "test", "resume", job, "--user-temperature", "0.7", "--persona", "as-written,"+rude); code != 0 {
		t.Errorf("the same temperature and personas again: exit %d:\n%s", code, out)
	}
	if code, out := testRun(t, "test", "resume", job, "--user-temperature", "0.2"); code != 2 || !strings.Contains(out, "user temperature") {
		t.Errorf("another temperature: exit %d:\n%s", code, out)
	}
}
