// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/models"
)

func envOf(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

const testKey = "sk-test-9f8e7d6c5b4a"

func TestTheModelOfARunIsGivenToEveryRoleAndTheProviderComesFromTheEnvironment(t *testing.T) {
	cfg, err := modelConfig(envOf(nil), "http://127.0.0.1:11434", "qwen3:8b")
	if err != nil || cfg.Provider != models.ProviderOllama || cfg.OllamaURL != "http://127.0.0.1:11434" ||
		cfg.Interpreter.Name != "qwen3:8b" || cfg.Narrator.Name != "qwen3:8b" || cfg.Planner.Name != "qwen3:8b" {
		t.Errorf("%+v %v", cfg, err)
	}

	// Azure: the same variables as the runtime, the model of the run is the deployment, no --url.
	cfg, err = modelConfig(envOf(map[string]string{
		"ROBOTELOS_MODELS_PROVIDER": "azure", "ROBOTELOS_MODELS_AZURE_ENDPOINT": "https://r.openai.azure.com", "ROBOTELOS_MODELS_AZURE_API_KEY": testKey,
	}), "", "my-deployment")
	if err != nil || cfg.Provider != models.ProviderAzure || cfg.Narrator.Name != "my-deployment" || cfg.Planner.Name != "my-deployment" ||
		cfg.Azure.Endpoint != "https://r.openai.azure.com" || cfg.Azure.APIKey != testKey {
		t.Errorf("%+v %v", cfg, err)
	}
}

func TestARunWithoutItsModelOrItsServerIsRefusedAndNoSecretIsPrinted(t *testing.T) {
	if _, err := modelConfig(envOf(nil), "http://h", ""); err == nil || !strings.Contains(err.Error(), "--model") {
		t.Errorf("a run needs a model: %v", err)
	}
	if _, err := modelConfig(envOf(nil), "", "m"); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_MODELS_OLLAMA_URL") {
		t.Errorf("Ollama needs its address, by flag or by variable: %v", err)
	}
	_, err := modelConfig(envOf(map[string]string{"ROBOTELOS_MODELS_PROVIDER": "azure", "ROBOTELOS_MODELS_AZURE_API_KEY": testKey}), "", "m")
	if err == nil || !strings.Contains(err.Error(), "ROBOTELOS_MODELS_AZURE_ENDPOINT") || strings.Contains(err.Error(), testKey) {
		t.Errorf("name the missing endpoint, never the key: %v", err)
	}
}

// The flags win over the environment; an empty --url is no address and falls back to it.
func TestTheFlagsWinOverTheEnvironmentAndAnEmptyURLFallsBackToIt(t *testing.T) {
	env := envOf(map[string]string{
		models.EnvOllamaURL: "http://from-env:11434", models.EnvInterpreter: "env-model", models.EnvNarrator: "env-model", models.EnvPlanner: "env-model",
	})
	cfg, err := modelConfig(env, "http://from-flag:11434", "flag-model")
	if err != nil || cfg.OllamaURL != "http://from-flag:11434" ||
		cfg.Interpreter.Name != "flag-model" || cfg.Narrator.Name != "flag-model" || cfg.Planner.Name != "flag-model" {
		t.Errorf("the flags must win: %+v %v", cfg, err)
	}
	cfg, err = modelConfig(env, "", "flag-model")
	if err != nil || cfg.OllamaURL != "http://from-env:11434" {
		t.Errorf("an empty --url must fall back to %s: %+v %v", models.EnvOllamaURL, cfg, err)
	}
}
