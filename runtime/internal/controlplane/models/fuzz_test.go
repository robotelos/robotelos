// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

// secretMarker leads every fuzzed credential, so a refusal that repeats the value is found whatever the value is.
const secretMarker = "zq9X7kLmPw"

// FuzzCheckCredential: whatever arrives at the intake, the check answers nil or an invalid argument that does not
// repeat the value, and answers the same twice.
func FuzzCheckCredential(f *testing.F) {
	f.Add("api_key", "sk-123")
	f.Add("api_key", "{\"a\":1}")
	f.Add("api_key", "a\nb")
	f.Add("service_account", "{\"private_key\":\"x\"}")
	f.Add("service_account", "[]")
	f.Add("aws", "")
	f.Add("api_key", "\x00")
	f.Add("api_key", "\xff\xfe")
	f.Add("none", "sk-123")
	f.Add("none", "{\"a\":1}")
	f.Fuzz(func(t *testing.T, strategy, value string) {
		marked := []byte(secretMarker + value)
		err := CheckCredential(strategy, marked)
		if again := CheckCredential(strategy, marked); (err == nil) != (again == nil) {
			t.Fatalf("the same credential was judged twice differently: %v, %v", err, again)
		}
		if err == nil {
			return
		}
		if !errors.Is(err, core.ErrInvalid) {
			t.Fatalf("a refused credential must be an invalid argument: %v", err)
		}
		if strings.Contains(err.Error(), secretMarker) {
			t.Fatalf("the refusal repeats the credential: %q", err.Error())
		}
	})
}

// FuzzCheckCredentialAcceptsOnlyWhatItsStrategyMeans: an accepted api_key is one line of text that is not an object,
// an accepted value of another strategy is a JSON object with a field.
func FuzzCheckCredentialAcceptsOnlyWhatItsStrategyMeans(f *testing.F) {
	f.Add("api_key", "sk-1")
	f.Add("oauth", "{\"token\":\"x\"}")
	f.Fuzz(func(t *testing.T, strategy, value string) {
		if CheckCredential(strategy, []byte(value)) != nil {
			return
		}
		trimmed := strings.TrimSpace(value)
		if trimmed == "" || len(trimmed) > maxCredentialBytes {
			t.Fatalf("accepted an empty or too long credential (%d bytes)", len(trimmed))
		}
		if strategy == "api_key" {
			if strings.ContainsAny(trimmed, "\r\n") || strings.HasPrefix(trimmed, "{") {
				t.Fatalf("accepted %q as an api key", trimmed)
			}
			return
		}
		var fields map[string]any
		if err := json.Unmarshal([]byte(trimmed), &fields); err != nil || len(fields) == 0 {
			t.Fatalf("accepted %q as a %s credential", trimmed, strategy)
		}
	})
}

// FuzzNormalize: normalizing never panics, answers an invalid argument or a spec in its normal form, and is idempotent.
func FuzzNormalize(f *testing.F) {
	f.Add("gpt", "", "openai", "gpt-4.1", "api_key", "{}", "vision,streaming,vision")
	f.Add("m", "image", "anthropic", "claude", "api_key", "{}", "")
	f.Add("m", "chat", "azure", "d", "api_key", `{"baseURL":"https://x.test","deploymentName":"d"}`, "b,a")
	f.Add("m", "chat", "azure", "d", "api_key", `{"baseURL":5}`, "")
	f.Add("", "", "", "", "", "null", "\x00,é")
	f.Add("local", "", "ollama", "llama3", "none", "{}", "")
	f.Add("local", "", "ollama", "llama3", "api_key", "{}", "")
	f.Add("local", "", "openai", "gpt-4.1", "none", "{}", "")
	f.Fuzz(func(t *testing.T, name, modelType, provider, providerModel, auth, authConfig, capabilities string) {
		var cfg map[string]any
		if json.Unmarshal([]byte(authConfig), &cfg) != nil {
			cfg = nil
		}
		in := Spec{
			Name: name, ModelType: modelType, Provider: provider, ProviderModelID: providerModel, AuthStrategy: auth,
			AuthConfig: cfg, Capabilities: strings.Split(capabilities, ","),
		}
		got, err := in.normalize()
		if err != nil {
			if !errors.Is(err, core.ErrInvalid) {
				t.Fatalf("a refused spec must be an invalid argument: %v", err)
			}
			return
		}
		if got.ModelType == "" || got.Capabilities == nil || got.Labels == nil || got.AuthConfig == nil {
			t.Fatalf("a normalized spec has a hole: %+v", got)
		}
		if !slices.IsSorted(got.Capabilities) || len(slices.Compact(slices.Clone(got.Capabilities))) != len(got.Capabilities) {
			t.Fatalf("capabilities are not a sorted set: %v", got.Capabilities)
		}
		again, err := got.normalize()
		if err != nil || !sameSpec(got, again) {
			t.Fatalf("normalizing twice changed the spec: %+v, %+v, %v", got, again, err)
		}
		// What the stored version would say of itself matches the spec it was made from.
		stored, merr := json.Marshal(got.AuthConfig)
		if merr != nil {
			return
		}
		vc := versionConfig{
			Provider: got.Provider, ProviderModelID: got.ProviderModelID, AuthStrategy: got.AuthStrategy, AuthConfig: string(stored),
			ContextWindow: got.ContextWindow, MaxOutputTokens: got.MaxOutputTokens, Capabilities: got.Capabilities,
		}
		if !vc.matches(got) {
			t.Fatalf("a spec does not match the version made from it: %+v", got)
		}
	})
}

func sameSpec(a, b Spec) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return bytes.Equal(ja, jb)
}
