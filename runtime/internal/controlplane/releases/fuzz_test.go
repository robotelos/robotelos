// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package releases_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/releases"
)

// FuzzCompile feeds arbitrary text into every free-text field and parameter. Whatever it
// is, Compile either refuses it with one of its two documented errors, or returns an
// artifact that is valid JSON, verifies against its own digest, is reproduced exactly by a
// second compile, and in which a credential-named parameter is a secret reference.
func FuzzCompile(f *testing.F) {
	f.Add("You are helpful.", "skill", "tool", "top_p", "0.9")
	f.Add("", "", "", "apiKey", "sk-live-123")
	f.Add("\u0000\"\\<>&", "é世", "n", "token", "secret://x")
	f.Fuzz(func(t *testing.T, prompt, skill, toolName, paramKey, paramValue string) {
		src := baseSource()
		src.Prompt.Content = prompt
		src.Skills[0].Content = skill
		src.Tools[0].Definition = map[string]any{"name": toolName}
		src.Model.Parameters = map[string]any{paramKey: paramValue}

		a, err := releases.Compile(src)
		if err != nil {
			if !errors.Is(err, releases.ErrInvalidSource) && !errors.Is(err, releases.ErrSecretInRelease) {
				t.Fatalf("undocumented error: %v", err)
			}
			return
		}
		if !json.Valid(a.Bytes) {
			t.Fatalf("artifact is not valid JSON: %q", a.Bytes)
		}
		if err := releases.Verify(a.Bytes, a.Digest); err != nil {
			t.Fatalf("artifact does not verify: %v", err)
		}
		again, err := releases.Compile(src)
		if err != nil || again.Digest != a.Digest || !bytes.Equal(again.Bytes, a.Bytes) {
			t.Fatalf("second compile differs: %v", err)
		}
		var doc struct {
			Model struct {
				Parameters map[string]any `json:"parameters"`
			} `json:"model"`
		}
		if err := json.Unmarshal(a.Bytes, &doc); err != nil {
			t.Fatal(err)
		}
		for k, v := range doc.Model.Parameters {
			s, isString := v.(string)
			normalized := strings.ToLower(strings.NewReplacer("_", "", "-", "", ".", "").Replace(k))
			named := strings.Contains(normalized, "secret") || strings.Contains(normalized, "password") ||
				strings.Contains(normalized, "apikey") || strings.HasSuffix(normalized, "token")
			if isString && named && !strings.HasPrefix(s, releases.SecretRefPrefix) {
				t.Fatalf("credential-named parameter %q holds a value, not a reference", k)
			}
		}
	})
}

// FuzzVerify: no byte string verifies against a digest that is not its own.
func FuzzVerify(f *testing.F) {
	f.Add([]byte(`{"kind":"AgentRelease"}`))
	f.Add([]byte(""))
	f.Fuzz(func(t *testing.T, artifact []byte) {
		digest := releases.Digest(artifact)
		if !releases.ValidDigest(digest) {
			t.Fatalf("Digest produced an invalid digest %q", digest)
		}
		if err := releases.Verify(artifact, digest); err != nil {
			t.Fatalf("own digest does not verify: %v", err)
		}
		if err := releases.Verify(append([]byte("x"), artifact...), digest); !errors.Is(err, releases.ErrDigestMismatch) {
			t.Fatalf("a different artifact verified: %v", err)
		}
	})
}

// FuzzCompileSchema3 feeds arbitrary text into what schema 3 added: the settings of an MCP server, the output contract, the messages of a prompt and the features of a skill. Whatever it is, Compile refuses with
// one of its two documented errors without repeating the text, or writes a document that is valid JSON, verifies, is
// reproduced exactly, and carries no credential-named setting of a server that is not a secret reference.
func FuzzCompileSchema3(f *testing.F) {
	f.Add("X-Key", "header", "secret://mcp-bindings/b1", "api_key", "yes,no", "enum")
	f.Add("sk-live-123", "apiKey", "secret://mcp-bindings/b1", "api_key", "a", "enum")
	f.Add("u", "password", "hunter2", "basic_auth", "", "object")
	f.Add("v", "k", "", "none", "", "text")
	f.Add("\u0000", "token", "secret://", "api_key", "é", "array")
	f.Fuzz(func(t *testing.T, value, key, _, authType, enum, mode string) {
		const marker = "zq9X7kLmPw"
		src := schema3Source()
		src.Tools[0].Server.AuthType = authType
		src.Tools[0].Server.AuthConfig = map[string]any{key: marker + value}
		src.Prompt.Output = &releases.OutputContract{Mode: mode, EnumValues: strings.Split(enum, ","), Strict: true}
		src.Prompt.Messages = []any{map[string]any{"role": "system", "content": marker + value}}
		src.Skills[0].Features = map[string]any{"note": marker + value}

		a, err := releases.Compile(src)
		if err != nil {
			if !errors.Is(err, releases.ErrInvalidSource) && !errors.Is(err, releases.ErrSecretInRelease) {
				t.Fatalf("undocumented error: %v", err)
			}
			if strings.Contains(err.Error(), marker) {
				t.Fatalf("the refusal repeats the text: %q", err.Error())
			}
			return
		}
		if !json.Valid(a.Bytes) {
			t.Fatalf("artifact is not valid JSON: %q", a.Bytes)
		}
		if err := releases.Verify(a.Bytes, a.Digest); err != nil {
			t.Fatalf("artifact does not verify: %v", err)
		}
		if again, err := releases.Compile(src); err != nil || !bytes.Equal(again.Bytes, a.Bytes) {
			t.Fatalf("second compile differs: %v", err)
		}
		var doc struct {
			Tools []struct {
				Server struct {
					AuthConfig map[string]any `json:"authConfig"`
				} `json:"server"`
			} `json:"tools"`
		}
		if err := json.Unmarshal(a.Bytes, &doc); err != nil {
			t.Fatal(err)
		}
		server := doc.Tools[0].Server
		if strings.Contains(string(a.Bytes), `"url"`) && strings.Contains(strings.Split(string(a.Bytes), `"tools":`)[1], `"url"`) {
			t.Fatal("a server of a tool carries an address")
		}
		for k, v := range server.AuthConfig {
			s, isString := v.(string)
			normalized := strings.ToLower(strings.NewReplacer("_", "", "-", "", ".", "").Replace(k))
			named := strings.Contains(normalized, "secret") || strings.Contains(normalized, "password") ||
				strings.Contains(normalized, "apikey") || strings.HasSuffix(normalized, "token")
			if isString && named && !strings.HasPrefix(s, releases.SecretRefPrefix) {
				t.Fatalf("credential-named setting %q of a server holds a value, not a reference", k)
			}
		}
	})
}
