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

	"github.com/robotelos/robotelos/evalkit/internal/simuser"
	"github.com/robotelos/robotelos/evalkit/trials"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
)

// The model that plays the users asks for the window of the runtime, so a server that serves both keeps one copy of the model. The judge
// never asks for less than what it is given to read.
func TestTheUserAndTheJudgeAskForTheContextWindow(t *testing.T) {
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
	temperature, seed := 0.0, int64(1)
	for name, tc := range map[string]struct {
		env         string
		user, judge float64
	}{
		"the default": {"", 16384, 16384},
		"larger":      {"32768", 32768, 32768},
		"smaller":     {"8192", 8192, 16384},
	} {
		t.Setenv(models.EnvNumCtx, tc.env)
		j, err := judgeModel{name: "m", url: srv.URL}.open(context.Background(), Config{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := j.Model.Propose(context.Background(), "s", "u", schema); err != nil {
			t.Fatal(err)
		}
		if got := numCtx(); got != tc.judge {
			t.Errorf("%s: the judge sent num_ctx %v, want %v", name, got, tc.judge)
		}
		var user simuser.Model
		c := Config{openUserModel: func(ctx context.Context, cfg models.Config) (simuser.Model, error) {
			m, err := openOllama(ctx, cfg)
			user = m
			return m, err
		}}
		if _, err := modelUsers(context.Background(), c, trials.UserModel{Model: "m", URL: srv.URL, Temperature: &temperature, Seed: &seed}, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := user.Propose(context.Background(), "s", "u", schema); err != nil {
			t.Fatal(err)
		}
		if got := numCtx(); got != tc.user {
			t.Errorf("%s: the user sent num_ctx %v, want %v", name, got, tc.user)
		}
	}
	t.Setenv(models.EnvNumCtx, "big")
	if _, err := (judgeModel{name: "m", url: srv.URL}).open(context.Background(), Config{}); err == nil {
		t.Error("the judge opens with a window that is no number")
	}
	if _, err := modelUsers(context.Background(), Config{}, trials.UserModel{Model: "m", URL: srv.URL, Temperature: &temperature, Seed: &seed}, ""); err == nil {
		t.Error("the user opens with a window that is no number")
	}
}
