//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dataplane

import (
	"strings"
	"testing"
)

func envOf(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

// The live specs run against the model the environment names: an Ollama server or an Azure
// deployment. The key is passed on to the data plane and to nothing else.
func TestTheLiveModelIsChosenFromTheEnvironment(t *testing.T) {
	azure := map[string]string{
		"ROBOTELOS_MODELS_PROVIDER":       "azure",
		"ROBOTELOS_MODELS_AZURE_ENDPOINT": "https://example.openai.azure.com",
		"ROBOTELOS_MODELS_AZURE_API_KEY":  "not-a-real-key",
		"ROBOTELOS_EVAL_MODEL":            "GPT4-UK",
	}
	env, label, ok := liveModels(envOf(azure))
	if !ok {
		t.Fatal("an Azure endpoint, a key and a deployment are enough")
	}
	for k, want := range map[string]string{
		"ROBOTELOS_MODELS_PROVIDER": "azure", "ROBOTELOS_MODELS_AZURE_ENDPOINT": "https://example.openai.azure.com",
		"ROBOTELOS_MODELS_AZURE_API_KEY": "not-a-real-key",
		"ROBOTELOS_MODELS_INTERPRETER":   "GPT4-UK", "ROBOTELOS_MODELS_NARRATOR": "GPT4-UK", "ROBOTELOS_MODELS_PLANNER": "GPT4-UK",
	} {
		if env[k] != want {
			t.Errorf("%s = %q, want %q", k, env[k], want)
		}
	}
	if !strings.Contains(label, "GPT4-UK") || strings.Contains(label, "not-a-real-key") {
		t.Errorf("the label names the model and never the key: %q", label)
	}

	for name, drop := range map[string]string{"no key": "ROBOTELOS_MODELS_AZURE_API_KEY", "no endpoint": "ROBOTELOS_MODELS_AZURE_ENDPOINT", "no deployment": "ROBOTELOS_EVAL_MODEL"} {
		m := map[string]string{}
		for k, v := range azure {
			if k != drop {
				m[k] = v
			}
		}
		if _, _, ok := liveModels(envOf(m)); ok {
			t.Errorf("%s: Azure is not enough without it", name)
		}
	}

	env, label, ok = liveModels(envOf(map[string]string{"ROBOTELOS_EVAL_OLLAMA_URL": "http://127.0.0.1:11434"}))
	if !ok || env["ROBOTELOS_MODELS_OLLAMA_URL"] != "http://127.0.0.1:11434" || env["ROBOTELOS_MODELS_INTERPRETER"] != "qwen3:8b" || !strings.Contains(label, "qwen3:8b") {
		t.Errorf("Ollama with the default model: %v %q %v", env, label, ok)
	}
	if _, _, ok := liveModels(envOf(nil)); ok {
		t.Error("with nothing set there is no live model")
	}
}
