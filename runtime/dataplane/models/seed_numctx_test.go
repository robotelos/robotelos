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
)

func TestASeedAndAContextWindowAreBothSentToOllama(t *testing.T) {
	var mu sync.Mutex
	var options map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			_ = json.NewEncoder(w).Encode(map[string]any{"models": []map[string]string{{"name": "m", "model": "m"}}})
		case "/api/show":
			_ = json.NewEncoder(w).Encode(map[string]any{"capabilities": []string{"completion"}})
		case "/api/chat":
			var body struct {
				Options map[string]any `json:"options"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			options = body.Options
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"model": "m", "done": true, "message": map[string]string{"role": "assistant", "content": `{}`}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	seed := 42
	m, err := models.Open(context.Background(), models.Config{
		Provider: models.ProviderOllama, OllamaURL: srv.URL,
		Planner: models.Spec{Name: "m", Temperature: 0.5, Seed: &seed, NumCtx: 16384},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Propose(context.Background(), models.ProposeRequest{System: "s", User: "u", Schema: json.RawMessage(`{"type":"object"}`)}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if options["seed"] != float64(42) || options["num_ctx"] != float64(16384) || options["temperature"] != 0.5 {
		t.Errorf("options %v", options)
	}
}
