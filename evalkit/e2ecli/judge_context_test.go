// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/models"
)

// Only the judge asks its Ollama server for a larger context window.
func TestOnlyTheJudgeAsksForALargerContextWindow(t *testing.T) {
	var mu sync.Mutex
	var chats []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			_ = json.NewEncoder(w).Encode(map[string]any{"models": []map[string]string{{"name": "m", "model": "m"}}})
		case "/api/show":
			_ = json.NewEncoder(w).Encode(map[string]any{"capabilities": []string{"completion"}})
		case "/api/chat":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			chats = append(chats, body)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"model": "m", "done": true, "message": map[string]string{"role": "assistant", "content": `{}`}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	numCtx := func() any {
		mu.Lock()
		defer mu.Unlock()
		options, _ := chats[len(chats)-1]["options"].(map[string]any)
		return options["num_ctx"]
	}
	schema := json.RawMessage(`{"type":"object"}`)
	j, err := judgeModel{name: "m", url: srv.URL}.open(context.Background(), Config{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := j.Model.Propose(context.Background(), "s", "u", schema); err != nil {
		t.Fatal(err)
	}
	if got := numCtx(); got != float64(16384) {
		t.Errorf("the judge sent num_ctx %v", got)
	}
	user, err := openOllama(context.Background(), models.Config{Provider: models.ProviderOllama, OllamaURL: srv.URL, Planner: models.Spec{Name: "m"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := user.Propose(context.Background(), "s", "u", schema); err != nil {
		t.Fatal(err)
	}
	if got := numCtx(); got != nil {
		t.Errorf("another call sent num_ctx %v", got)
	}
}
