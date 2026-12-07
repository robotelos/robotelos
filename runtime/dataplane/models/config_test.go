// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestTheModelConfigurationIsReadFromTheEnvironmentForWhatTheRoleNeeds(t *testing.T) {
	cfg, err := models.LoadConfig(env(map[string]string{
		"ROBOTELOS_MODELS_OLLAMA_URL": "http://127.0.0.1:11434", "ROBOTELOS_MODELS_INTERPRETER": "qwen3:8b",
		"ROBOTELOS_MODELS_NARRATOR": "qwen3:8b", "ROBOTELOS_MODELS_TIMEOUT": "45s",
	}), models.NeedInterpreter, models.NeedNarrator)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.OllamaURL != "http://127.0.0.1:11434" || cfg.Interpreter.Name != "qwen3:8b" || cfg.Narrator.Name != "qwen3:8b" || cfg.Timeout != 45*time.Second {
		t.Errorf("%+v", cfg)
	}
	if cfg.Planner.Name != "" {
		t.Errorf("a model that the role did not ask for stays unset: %+v", cfg.Planner)
	}
	// The planner is read when the role needs it.
	cfg, err = models.LoadConfig(env(map[string]string{
		"ROBOTELOS_MODELS_OLLAMA_URL": "http://ollama:11434", "ROBOTELOS_MODELS_NARRATOR": "n", "ROBOTELOS_MODELS_PLANNER": "p",
	}), models.NeedNarrator, models.NeedPlanner)
	if err != nil || cfg.Planner.Name != "p" || cfg.Timeout != 0 {
		t.Errorf("%+v %v", cfg, err)
	}
}

func TestEveryMissingOrBadSettingIsNamedAtOnce(t *testing.T) {
	_, err := models.LoadConfig(env(map[string]string{"ROBOTELOS_MODELS_TIMEOUT": "soon"}),
		models.NeedInterpreter, models.NeedNarrator, models.NeedPlanner)
	if err == nil {
		t.Fatal("a configuration without models must be refused, not answered with a mock")
	}
	for _, want := range []string{"ROBOTELOS_MODELS_OLLAMA_URL", "ROBOTELOS_MODELS_INTERPRETER", "ROBOTELOS_MODELS_NARRATOR", "ROBOTELOS_MODELS_PLANNER", "ROBOTELOS_MODELS_TIMEOUT"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error must name %s: %v", want, err)
		}
	}
	for name, url := range map[string]string{"no scheme": "ollama:11434", "a path only": "/x", "ftp": "ftp://h", "no host": "http://"} {
		if _, err := models.LoadConfig(env(map[string]string{"ROBOTELOS_MODELS_OLLAMA_URL": url, "ROBOTELOS_MODELS_NARRATOR": "n"}), models.NeedNarrator); err == nil {
			t.Errorf("%s: %q must be refused", name, url)
		}
	}
	if _, err := models.LoadConfig(env(map[string]string{"ROBOTELOS_MODELS_OLLAMA_URL": "http://h", "ROBOTELOS_MODELS_NARRATOR": "n", "ROBOTELOS_MODELS_TIMEOUT": "-5s"}), models.NeedNarrator); err == nil {
		t.Error("a negative timeout must be refused")
	}
}

// A role that needs only some models opens only those; the others fail where they are used.
func TestAModelThatWasNotConfiguredRefusesToAnswer(t *testing.T) {
	o := newOllama(t, `{}`)
	m, err := models.Open(context.Background(), models.Config{OllamaURL: o.srv.URL, Narrator: models.Spec{Name: "n"}})
	if err != nil {
		t.Fatalf("a role that needs the narrator only must be able to open: %v", err)
	}
	if _, err := m.Interpreter().Infer(context.Background(), interaction.Request{SystemPrompt: "s", TurnText: "x"}); err == nil {
		t.Error("an interpreter without a model must say so")
	}
	if _, err := models.Open(context.Background(), models.Config{Narrator: models.Spec{Name: "n"}}); err == nil {
		t.Error("without an address nothing can be opened")
	}
	if _, err := models.Open(context.Background(), models.Config{OllamaURL: o.srv.URL}); err == nil {
		t.Error("with no model at all there is nothing to open")
	}
}
