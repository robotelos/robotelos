//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"os"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// The report of a stop that the person asked for is written by the narrator from the facts the engine gives it. A real model must be able to
// write it, and when it cannot, the person is still told (found by the edge case "forget it, then something new": the report was tried again
// every second for more than two minutes and the next request waited behind it).
func TestLiveNarratorTellsThatTheWorkWasStopped(t *testing.T) {
	url := os.Getenv("ROBOTELOS_EVAL_OLLAMA_URL")
	if url == "" {
		t.Skip("set ROBOTELOS_EVAL_OLLAMA_URL to run this against a real model")
	}
	name := os.Getenv("ROBOTELOS_EVAL_MODEL")
	if name == "" {
		name = "qwen3:8b"
	}
	m, err := models.Open(context.Background(), models.Config{OllamaURL: url, Interpreter: models.Spec{Name: name}, Narrator: models.Spec{Name: name}, Planner: models.Spec{Name: name}})
	if err != nil {
		t.Fatal(err)
	}
	nar := &narrator.Narrator{Model: m.Narrator()}
	facts := []narrator.Fact{
		{ID: "f1", Kind: "user.message", Data: map[string]any{"text": "never mind, forget it"}},
		{ID: "f2", Kind: narrator.KindWorkCancelled, Data: map[string]any{"objective": "book a table for tonight at 19:00", "effects": []map[string]any{}}},
	}
	for i := range 3 {
		msg, err := nar.Compose(context.Background(), narrator.Input{Facts: facts})
		if err != nil {
			t.Errorf("try %d: the narrator could not write the report: %v", i+1, err)
			continue
		}
		t.Logf("try %d: %q", i+1, msg.Text)
	}
}
