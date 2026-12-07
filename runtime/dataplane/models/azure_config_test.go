// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models_test

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/models"
)

const secretKey = "sk-test-0123456789abcdef"

func azureEnv(extra map[string]string) func(string) string {
	m := map[string]string{
		"ROBOTELOS_MODELS_PROVIDER":       "azure",
		"ROBOTELOS_MODELS_AZURE_ENDPOINT": "https://example-resource.openai.azure.com/",
		"ROBOTELOS_MODELS_AZURE_API_KEY":  secretKey,
		"ROBOTELOS_MODELS_NARRATOR":       "narrator-deployment",
	}
	maps.Copy(m, extra)
	return env(m)
}

func TestTheAzureProviderIsReadFromTheEnvironmentWithoutAnOllamaAddress(t *testing.T) {
	cfg, err := models.LoadConfig(azureEnv(map[string]string{"ROBOTELOS_MODELS_AZURE_API_VERSION": "preview"}), models.NeedNarrator)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Provider != models.ProviderAzure || cfg.Narrator.Name != "narrator-deployment" {
		t.Errorf("%+v", cfg)
	}
	if cfg.Azure.Endpoint != "https://example-resource.openai.azure.com" {
		t.Errorf("the endpoint is kept without its closing slash: %q", cfg.Azure.Endpoint)
	}
	if cfg.Azure.APIKey != secretKey || cfg.Azure.APIVersion != "preview" {
		t.Errorf("%+v", cfg.Azure)
	}
	if cfg.OllamaURL != "" {
		t.Errorf("an Azure configuration needs no Ollama address: %q", cfg.OllamaURL)
	}
}

func TestWithoutAProviderOllamaStaysTheDefault(t *testing.T) {
	cfg, err := models.LoadConfig(env(map[string]string{"ROBOTELOS_MODELS_OLLAMA_URL": "http://127.0.0.1:11434", "ROBOTELOS_MODELS_NARRATOR": "n"}), models.NeedNarrator)
	if err != nil || cfg.Provider != models.ProviderOllama {
		t.Errorf("%+v %v", cfg, err)
	}
}

func TestEveryMissingAzureSettingIsNamedAtOnceAndTheKeyIsNeverRepeated(t *testing.T) {
	_, err := models.LoadConfig(env(map[string]string{"ROBOTELOS_MODELS_PROVIDER": "azure"}), models.NeedNarrator)
	if err == nil {
		t.Fatal("an Azure configuration without endpoint, key and model must be refused")
	}
	for _, want := range []string{"ROBOTELOS_MODELS_AZURE_ENDPOINT", "ROBOTELOS_MODELS_AZURE_API_KEY", "ROBOTELOS_MODELS_NARRATOR"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error must name %s: %v", want, err)
		}
	}
	if strings.Contains(err.Error(), "ROBOTELOS_MODELS_OLLAMA_URL") {
		t.Errorf("Ollama is not in use: %v", err)
	}
	_, err = models.LoadConfig(azureEnv(map[string]string{"ROBOTELOS_MODELS_AZURE_ENDPOINT": "ftp://" + secretKey}), models.NeedNarrator)
	if err == nil || strings.Contains(err.Error(), secretKey) {
		t.Errorf("a bad setting is named, a secret is never printed: %v", err)
	}
}

func TestTheAzureEndpointMustBeHTTPSUnlessItIsOnThisMachine(t *testing.T) {
	for endpoint, ok := range map[string]bool{
		"https://r.openai.azure.com":   true,
		"http://127.0.0.1:8080":        true, // a test double on this machine
		"http://localhost:8080":        true,
		"http://r.openai.azure.com":    false, // the key would travel in the clear
		"r.openai.azure.com":           false,
		"https://":                     false,
		"https://r.openai.azure.com/x": false, // the path is the provider's, not the operator's
	} {
		_, err := models.LoadConfig(azureEnv(map[string]string{"ROBOTELOS_MODELS_AZURE_ENDPOINT": endpoint}), models.NeedNarrator)
		if (err == nil) != ok {
			t.Errorf("%q: accepted %v, want %v (%v)", endpoint, err == nil, ok, err)
		}
	}
}

func TestAnUnknownProviderIsRefused(t *testing.T) {
	if _, err := models.LoadConfig(azureEnv(map[string]string{"ROBOTELOS_MODELS_PROVIDER": "bedrock"}), models.NeedNarrator); err == nil ||
		!strings.Contains(err.Error(), "ROBOTELOS_MODELS_PROVIDER") {
		t.Errorf("%v", err)
	}
}

func TestPrintingAConfigNeverShowsTheKey(t *testing.T) {
	cfg, err := models.LoadConfig(azureEnv(nil), models.NeedNarrator)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{fmt.Sprintf("%v", cfg), fmt.Sprintf("%+v", cfg), fmt.Sprintf("%#v", cfg), cfg.Azure.String()} {
		if strings.Contains(s, secretKey) {
			t.Errorf("the key is in %q", s)
		}
	}
}
