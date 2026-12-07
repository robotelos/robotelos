// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
)

func options(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	o, _ := body["options"].(map[string]any)
	if o == nil {
		t.Fatalf("a request without options: %v", body)
	}
	return o
}

func TestASeedIsSentOnlyWhenOneIsSet(t *testing.T) {
	o := newOllama(t, `{}`)
	seed := 0 // 0 is a seed like any other
	m, err := models.Open(context.Background(), models.Config{
		OllamaURL: o.srv.URL, Planner: models.Spec{Name: "qwen3:8b"}, Interpreter: models.Spec{Name: "qwen3:8b"},
	})
	if err != nil {
		t.Fatal(err)
	}
	propose := func(m *models.Models) map[string]any {
		t.Helper()
		if _, err := m.Propose(context.Background(), models.ProposeRequest{System: "s", User: "u", Schema: json.RawMessage(`{"type":"object"}`)}); err != nil {
			t.Fatal(err)
		}
		return options(t, o.chat(t))
	}
	without := func(who string, got map[string]any) {
		t.Helper()
		if v, sent := got["seed"]; sent {
			t.Errorf("%s sent a seed: %v", who, v)
		}
	}
	without("the planner", propose(m))
	if got := propose(m.WithPlannerSeed(42)); got["seed"] != 42.0 || got["temperature"] != 0.0 {
		t.Errorf("seeded planner: %v", got)
	}
	if got := propose(m.WithPlannerSeed(seed)); got["seed"] != 0.0 {
		t.Errorf("seed 0: %v", got)
	}
	without("the planner after a seeded copy", propose(m))
	seeded := m.WithPlannerSeed(42)
	// The seed is of the planner's calls only.
	_, _ = seeded.Interpreter().Infer(context.Background(), interaction.Request{SystemPrompt: "s"})
	without("the interpreter", options(t, o.chat(t)))

	configured, err := models.Open(context.Background(), models.Config{OllamaURL: o.srv.URL, Planner: models.Spec{Name: "qwen3:8b", Seed: &seed}})
	if err != nil {
		t.Fatal(err)
	}
	if got := propose(configured); got["seed"] != 0.0 {
		t.Errorf("a configured seed: %v", got)
	}
}

func TestAReActStepSendsNoSeed(t *testing.T) {
	server := newToolServer(t, map[string]any{"model": "react-test", "done": true, "done_reason": "stop", "message": map[string]any{"role": "assistant", "content": "ok"}})
	if _, err := openReAct(t, server).RequestTools(context.Background(), models.ToolModelRequest{System: "s", Prompt: "p"}); err != nil {
		t.Fatal(err)
	}
	if v, sent := options(t, server.lastBody(t))["seed"]; sent {
		t.Errorf("sent a seed: %v", v)
	}
}
