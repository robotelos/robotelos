// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models_test

import (
	"context"
	"encoding/json"
	"maps"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

func ollamaEnv(url string, more map[string]string) func(string) string {
	m := map[string]string{
		"ROBOTELOS_MODELS_OLLAMA_URL": url, "ROBOTELOS_MODELS_INTERPRETER": "qwen3:8b", "ROBOTELOS_MODELS_NARRATOR": "qwen3:8b",
		"ROBOTELOS_MODELS_PLANNER": "qwen3:8b", "ROBOTELOS_MODELS_REACT": "qwen3:8b",
	}
	maps.Copy(m, more)
	return env(m)
}

// Ollama cuts a prompt that is longer than its window without an error, so every kind of call of a configured process names the window.
func TestEveryCallOfAConfiguredProcessAsksOllamaForTheContextWindow(t *testing.T) {
	for name, tc := range map[string]struct {
		env  map[string]string
		want float64
	}{
		"the default":           {nil, 16384},
		"set by the operator":   {map[string]string{"ROBOTELOS_MODELS_NUM_CTX": " 32768 "}, 32768},
		"the smallest accepted": {map[string]string{"ROBOTELOS_MODELS_NUM_CTX": "4096"}, 4096},
	} {
		o := newOllama(t, `{"a":1}`)
		cfg, err := models.LoadConfig(ollamaEnv(o.srv.URL, tc.env))
		if err != nil {
			t.Fatal(err)
		}
		m, err := models.Open(context.Background(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		calls := map[string]func() error{
			"planner": func() error {
				_, err := m.Propose(ctx, models.ProposeRequest{System: "s", User: "u", Schema: json.RawMessage(`{"type":"object"}`)})
				return err
			},
			"react": func() error {
				_, err := m.RequestTools(ctx, models.ToolModelRequest{System: "s", Prompt: "p", NoTools: true})
				return err
			},
			"released agent": func() error {
				_, err := m.Complete(ctx, "", models.Spec{Name: "qwen3:8b"}, "s", []models.Message{{Role: models.RoleUser, Text: "hi"}})
				return err
			},
			// The fake's answer is no message, no choice and no interpretation; only what was sent counts here.
			"chooser": func() error {
				_, _ = m.Chooser().Choose(ctx, interaction.ChooseRequest{
					SystemPrompt: "s", TurnText: "x", Act: interaction.ActCancelWork,
					Candidates: []interaction.Candidate{{Ref: "g1", Objective: "a taxi", Status: "ACTIVE"}},
				})
				return nil
			},
			"narrator": func() error {
				_, _ = m.Narrator().Generate(ctx, narrator.Request{Facts: []narrator.Fact{{ID: "f1", Kind: narrator.KindUserMessage}}})
				return nil
			},
			"interpreter": func() error {
				_, _ = m.Interpreter().Infer(ctx, interaction.Request{SystemPrompt: "s", TurnText: "x"})
				return nil
			},
		}
		sent := 0
		for role, call := range calls {
			if err := call(); err != nil {
				t.Fatalf("%s, %s: %v", name, role, err)
			}
			o.mu.Lock()
			chats := len(o.chats)
			o.mu.Unlock()
			if chats <= sent {
				t.Fatalf("%s, %s: nothing was sent", name, role)
			}
			sent = chats
			options, _ := o.chat(t)["options"].(map[string]any)
			if options["num_ctx"] != tc.want {
				t.Errorf("%s, %s: num_ctx %v, want %v", name, role, options["num_ctx"], tc.want)
			}
		}
	}
}

func TestAContextWindowThatCannotWorkIsRefusedByName(t *testing.T) {
	for _, v := range []string{"big", "16k", "0", "-1", "4095", "8192.5"} {
		_, err := models.LoadConfig(ollamaEnv("http://h", map[string]string{"ROBOTELOS_MODELS_NUM_CTX": v}))
		if err == nil || !strings.Contains(err.Error(), "ROBOTELOS_MODELS_NUM_CTX") {
			t.Errorf("%q: the error must name the variable: %v", v, err)
		}
	}
}

// Azure has no such setting: a value left over from Ollama neither reaches it nor stops the start.
func TestAzureGetsNoContextWindow(t *testing.T) {
	cfg, err := models.LoadConfig(ollamaEnv("", map[string]string{
		"ROBOTELOS_MODELS_PROVIDER": "azure", "ROBOTELOS_MODELS_AZURE_ENDPOINT": "https://x.openai.azure.com",
		"ROBOTELOS_MODELS_AZURE_API_KEY": "k", "ROBOTELOS_MODELS_NUM_CTX": "32768",
	}))
	if err != nil || cfg.NumCtx != 0 {
		t.Errorf("num_ctx %d, %v", cfg.NumCtx, err)
	}
}
