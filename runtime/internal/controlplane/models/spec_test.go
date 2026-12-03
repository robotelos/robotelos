// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models

import (
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

func validSpec() Spec {
	return Spec{Name: "gpt", Provider: "openai", ProviderModelID: "gpt-4.1", AuthStrategy: "api_key"}
}

func TestSpecNormalizeDefaultsTheType(t *testing.T) {
	got, err := validSpec().normalize()
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if got.ModelType != "chat" {
		t.Fatalf("model type = %q, want chat", got.ModelType)
	}
}

func TestSpecNormalizeSortsAndDeduplicatesCapabilities(t *testing.T) {
	s := validSpec()
	s.Capabilities = []string{"vision", "streaming", "vision"}
	got, err := s.normalize()
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if strings.Join(got.Capabilities, ",") != "streaming,vision" {
		t.Fatalf("capabilities = %v, want sorted and unique", got.Capabilities)
	}
}

func TestSpecNormalizeKeepsEmptyLabelsAndConfigAsEmptyMaps(t *testing.T) {
	got, err := validSpec().normalize()
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if got.Labels == nil || got.AuthConfig == nil {
		t.Fatalf("labels and auth config must be non-nil, got %+v", got)
	}
}

func TestVersionConfigMatchesOnlyTheFieldsThatPinAVersion(t *testing.T) {
	w, o := int32(100), int32(10)
	stored := versionConfig{
		Provider: "openai", ProviderModelID: "gpt-4.1", AuthStrategy: "api_key", AuthConfig: `{"a":1,"b":"x"}`,
		ContextWindow: &w, MaxOutputTokens: &o, Capabilities: []string{"pdf", "vision"},
	}
	same := Spec{
		Provider: "openai", ProviderModelID: "gpt-4.1", AuthStrategy: "api_key", AuthConfig: map[string]any{"b": "x", "a": float64(1)},
		ContextWindow: &w, MaxOutputTokens: &o, Capabilities: []string{"pdf", "vision"}, Name: "renamed", Labels: map[string]string{"k": "v"},
	}
	if !stored.matches(same) {
		t.Fatal("a rename or new labels must not count as a new configuration")
	}
	w2 := int32(200)
	for name, change := range map[string]func(*Spec){
		"provider":       func(s *Spec) { s.Provider = "azure" },
		"model id":       func(s *Spec) { s.ProviderModelID = "x" },
		"auth strategy":  func(s *Spec) { s.AuthStrategy = "iam" },
		"auth config":    func(s *Spec) { s.AuthConfig = map[string]any{"a": float64(2), "b": "x"} },
		"context window": func(s *Spec) { s.ContextWindow = &w2 },
		"no window":      func(s *Spec) { s.ContextWindow = nil },
		"output tokens":  func(s *Spec) { s.MaxOutputTokens = nil },
		"capabilities":   func(s *Spec) { s.Capabilities = []string{"pdf"} },
	} {
		s := same
		change(&s)
		if stored.matches(s) {
			t.Errorf("a changed %s must be a new configuration", name)
		}
	}
	if (versionConfig{AuthConfig: `not json`}).matches(Spec{}) {
		t.Error("an unreadable stored config must never match")
	}
}

func TestSpecNormalizeAppliesTheProviderRulesOfTheOriginalTests(t *testing.T) {
	azure := func(config map[string]any) Spec {
		return Spec{Name: "az", Provider: "azure", ProviderModelID: "GPT4-UK", AuthStrategy: "api_key", AuthConfig: config}
	}
	for name, s := range map[string]Spec{
		"azure without any settings":            azure(nil),
		"azure with only a base URL":            azure(map[string]any{"baseURL": "https://x.openai.azure.com"}),
		"azure with only a deployment name":     azure(map[string]any{"deploymentName": "GPT4-UK"}),
		"azure with blank settings":             azure(map[string]any{"baseURL": " ", "deploymentName": ""}),
		"azure with settings of the wrong type": azure(map[string]any{"baseURL": 3, "deploymentName": true}),
		"anthropic image model":                 {Name: "a", ModelType: "image", Provider: "anthropic", ProviderModelID: "x", AuthStrategy: "api_key"},
	} {
		if _, err := s.normalize(); !errors.Is(err, core.ErrInvalid) {
			t.Errorf("%s: normalize error = %v, want ErrInvalid", name, err)
		}
	}
	for name, s := range map[string]Spec{
		"complete azure":           azure(map[string]any{"baseURL": "https://x.openai.azure.com/openai", "deploymentName": "GPT4-UK", "apiVersion": "2024-08-01-preview"}),
		"azure image model":        {Name: "a", ModelType: "image", Provider: "azure", ProviderModelID: "x", AuthStrategy: "api_key", AuthConfig: map[string]any{"baseURL": "https://x", "deploymentName": "d"}},
		"anthropic chat model":     {Name: "a", ModelType: "chat", Provider: "anthropic", ProviderModelID: "x", AuthStrategy: "api_key"},
		"embedding without a rule": {Name: "a", ModelType: "embedding", Provider: "anthropic", ProviderModelID: "x", AuthStrategy: "api_key"},
		"openai needs no settings": {Name: "a", Provider: "openai", ProviderModelID: "x", AuthStrategy: "api_key"},
	} {
		if _, err := s.normalize(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The credential is written at the intake, which asks the model's kind to judge the value against the model's
// authentication strategy: the checks the Control API used to make on a credential it received.
func TestCheckCredentialJudgesTheValueAgainstTheStrategy(t *testing.T) {
	refused := map[string]struct{ strategy, value string }{
		"api key with a line break inside":     {"api_key", "sk-one\nsk-two"},
		"api key that is a JSON object":        {"api_key", `{"baseURL":"https://x"}`},
		"iam credential that is not JSON":      {"iam", "AKIA..."},
		"service account that is a JSON array": {"service_account", `["a"]`},
		"oauth credential that is empty JSON":  {"oauth", `{}`},
		"an empty value":                       {"api_key", "  \n"},
		"a value that is not text":             {"api_key", "sk-\xff\xfe"},
		"a value with a NUL byte":              {"api_key", "sk-a\x00b"},
		"a value of 17 KiB":                    {"api_key", strings.Repeat("k", 17<<10)},
	}
	for name, c := range refused {
		if err := CheckCredential(c.strategy, []byte(c.value)); !errors.Is(err, core.ErrInvalid) {
			t.Errorf("%s: CheckCredential = %v, want ErrInvalid", name, err)
		}
	}
	accepted := map[string]struct{ strategy, value string }{
		"api key with surrounding space":  {"api_key", "  sk-key \n"},
		"iam credential as a JSON object": {"iam", `{"accessKey":"a","secretKey":"b"}`},
		"service account JSON":            {"service_account", `{"type":"service_account"}`},
	}
	for name, c := range accepted {
		if err := CheckCredential(c.strategy, []byte(c.value)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	// What a refusal says never repeats the value.
	err := CheckCredential("api_key", []byte("sk-one\nsk-two"))
	if err == nil || strings.Contains(err.Error(), "sk-one") {
		t.Fatalf("the refusal repeats the value: %v", err)
	}
}

func TestSpecNormalizeNeverLeavesCapabilitiesNil(t *testing.T) {
	// A nil slice is stored as NULL, which the column refuses: a request without capabilities must work.
	got, err := validSpec().normalize()
	if err != nil {
		t.Fatal(err)
	}
	if got.Capabilities == nil {
		t.Fatal("capabilities must be an empty list, not nil")
	}
}

func TestTheSecretReferenceOfAModelIsStableAndNamesTheModel(t *testing.T) {
	const id = "11111111-1111-1111-1111-111111111111"
	if got := SecretRefOf(id); got != "secret://models/"+id {
		t.Fatalf("SecretRefOf = %q", got)
	}
	if !strings.HasPrefix(SecretRefOf(id), "secret://") {
		t.Fatal("a reference must be a secret:// reference")
	}
}

// A local Ollama server takes no credential: auth strategy none belongs to provider ollama and to nothing else.
func TestSpecNormalizePairsAuthStrategyNoneWithProviderOllama(t *testing.T) {
	ollama := func(provider, auth string) Spec {
		return Spec{Name: "local", Provider: provider, ProviderModelID: "llama3", AuthStrategy: auth}
	}
	for name, s := range map[string]Spec{
		"none with openai":      ollama("openai", "none"),
		"none with azure":       ollama("azure", "none"),
		"ollama with api_key":   ollama("ollama", "api_key"),
		"ollama with iam":       ollama("ollama", "iam"),
		"ollama with oauth":     ollama("ollama", "oauth"),
		"ollama without a kind": ollama("ollama", ""),
	} {
		if _, err := s.normalize(); !errors.Is(err, core.ErrInvalid) {
			t.Errorf("%s: normalize error = %v, want ErrInvalid", name, err)
		}
	}
	// No base URL is required: the gateway takes the address of the Ollama server from its own configuration.
	got, err := ollama("ollama", "none").normalize()
	if err != nil {
		t.Fatalf("ollama with none: %v", err)
	}
	if got.AuthConfig == nil {
		t.Fatalf("auth config must be a non-nil map")
	}
	if _, err := (Spec{Name: "e", ModelType: "embedding", Provider: "ollama", ProviderModelID: "nomic", AuthStrategy: "none"}).normalize(); err != nil {
		t.Fatalf("ollama embedding model: %v", err)
	}
}

func TestCheckCredentialRefusesAnyValueForAuthStrategyNone(t *testing.T) {
	for name, value := range map[string]string{
		"a key":         "sk-key",
		"a JSON object": `{"token":"x"}`,
		"an empty one":  "",
	} {
		err := CheckCredential("none", []byte(value))
		if !errors.Is(err, core.ErrInvalid) {
			t.Errorf("%s: CheckCredential = %v, want ErrInvalid", name, err)
		}
		if err != nil && value != "" && strings.Contains(err.Error(), value) {
			t.Errorf("%s: the refusal repeats the value: %v", name, err)
		}
	}
}
