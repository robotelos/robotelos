// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpservers

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

const secretMarker = "zq9X7kLmPw"

func configOf(t *testing.T, text string) map[string]string {
	t.Helper()
	var cfg map[string]string
	if json.Unmarshal([]byte(text), &cfg) != nil {
		return nil
	}
	return cfg
}

// FuzzNormalize: over any authentication type and settings, normalizing never panics, refuses with an invalid argument or
// answers a normal form that is its own normal form, drops every setting of "none", keeps api_key to a header that is a
// header name and basic_auth to a username, and gives the same pinned text to a spec and to its normal form.
func FuzzNormalize(f *testing.F) {
	f.Add("api_key", `{"header":"X-Key"}`, "sse", "https://x.test")
	f.Add("api_key", `{"header":"X Key\r\nInjected: 1"}`, "", "")
	f.Add("basic_auth", `{"username":"u"}`, "streamable_http", "https://x.test")
	f.Add("basic_auth", `{"username":"u","password":"pw"}`, "", "")
	f.Add("none", `{"anything":"goes"}`, "", "")
	f.Add("oauth2", `{}`, "", "")
	f.Fuzz(func(t *testing.T, authType, cfgJSON, transport, _ string) {
		in := Spec{Name: "n", Transport: transport, AuthType: authType, AuthConfig: configOf(t, cfgJSON)}
		got, err := in.normalize()
		if err != nil {
			if !errors.Is(err, core.ErrInvalid) {
				t.Fatalf("a refused spec must be an invalid argument: %v", err)
			}
			return
		}
		again, err := got.normalize()
		if err != nil || again.pinned() != got.pinned() {
			t.Fatalf("normalizing twice changed the spec: %q, %q, %v", got.pinned(), again.pinned(), err)
		}
		switch got.AuthType {
		case "none":
			if len(got.AuthConfig) != 0 {
				t.Fatalf("a server that does not authenticate kept settings: %v", got.AuthConfig)
			}
		case "api_key":
			if h, ok := got.AuthConfig["header"]; ok && !headerName.MatchString(h) {
				t.Fatalf("an api_key header that is not a header name: %q", h)
			}
			if len(got.AuthConfig) > 1 {
				t.Fatalf("an api_key server kept settings other than the header: %v", got.AuthConfig)
			}
		case "basic_auth":
			if strings.TrimSpace(got.AuthConfig["username"]) == "" || len(got.AuthConfig) != 1 {
				t.Fatalf("a basic_auth server without a username or with other settings: %v", got.AuthConfig)
			}
		}
		renamed := in
		renamed.Name, renamed.Title, renamed.Description = "other", "t", "d"
		if n2, err := renamed.normalize(); err != nil || n2.pinned() != got.pinned() {
			t.Fatalf("a name, a title or a description changed what a version holds: %v", err)
		}
	})
}

// FuzzCheckCredential: an accepted credential is one line of text, a refusal is an invalid argument that does not repeat
// the value.
func FuzzCheckCredential(f *testing.F) {
	f.Add("sk-123")
	f.Add("a\nb")
	f.Add("")
	f.Add("\x00")
	f.Add("\xff")
	f.Fuzz(func(t *testing.T, value string) {
		err := CheckCredential([]byte(secretMarker + value))
		if err == nil {
			if strings.ContainsAny(strings.TrimSpace(value), "\r\n\x00") {
				t.Fatalf("accepted a credential that is not one line of text: %q", value)
			}
			return
		}
		if !errors.Is(err, core.ErrInvalid) || strings.Contains(err.Error(), secretMarker) {
			t.Fatalf("a refusal must be an invalid argument that does not repeat the value: %v", err)
		}
	})
}

// FuzzAuthHeaders: the secret travels in the one header its authentication names and nowhere else; basic_auth is the
// base64 of "user:secret".
func FuzzAuthHeaders(f *testing.F) {
	f.Add("api_key", "X-Key", "", "sek")
	f.Add("api_key", "", "", "sek")
	f.Add("basic_auth", "", "bob", "pw:with:colons")
	f.Add("none", "h", "u", "sek")
	f.Fuzz(func(t *testing.T, authType, header, username, secret string) {
		secret = secretMarker + secret
		cfg := map[string]string{}
		if header != "" {
			cfg["header"] = header
		}
		if username != "" {
			cfg["username"] = username
		}
		h := authHeaders(authType, cfg, secret)
		switch authType {
		case "api_key":
			if len(h) != 1 {
				t.Fatalf("api_key sends %d headers", len(h))
			}
			for _, v := range h {
				if v != secret {
					t.Fatalf("the api key header carries %q, not the secret", v)
				}
			}
		case "basic_auth":
			value, ok := strings.CutPrefix(h["Authorization"], "Basic ")
			if len(h) != 1 || !ok {
				t.Fatalf("basic_auth headers = %v", h)
			}
			raw, err := base64.StdEncoding.DecodeString(value)
			if err != nil || string(raw) != cfg["username"]+":"+secret {
				t.Fatalf("basic_auth does not carry user:secret: %v", err)
			}
		default:
			if len(h) != 0 {
				t.Fatalf("a server that does not authenticate sends headers: %v", h)
			}
			for _, v := range h {
				if strings.Contains(v, secretMarker) {
					t.Fatal("the secret leaked into a header of a server that does not authenticate")
				}
			}
		}
	})
}

// FuzzBindingSpec: whatever the environment and the address are, normalizing never panics, refuses with an invalid argument
// or answers an environment that is dev, stg, prod or all and an address of 1 to 2048 characters, and normalizing that answer
// again changes nothing.
func FuzzBindingSpec(f *testing.F) {
	f.Add("dev", "https://x.test/mcp")
	f.Add("all", "https://x.test/mcp")
	f.Add("", "https://x.test/mcp")
	f.Add("ALL", "")
	f.Add("prod\x00", "https://x.test")
	f.Fuzz(func(t *testing.T, environment, url string) {
		got, err := BindingSpec{Environment: environment, URL: url}.normalize()
		if err != nil {
			if !errors.Is(err, core.ErrInvalid) {
				t.Fatalf("a refused binding must be an invalid argument: %v", err)
			}
			return
		}
		if got.Environment != AllEnvironments && !slices.Contains(Environments, got.Environment) {
			t.Fatalf("an accepted environment %q is none of dev, stg, prod, all", got.Environment)
		}
		if got.URL == "" || len(got.URL) > maxURLBytes {
			t.Fatalf("an accepted address of %d bytes", len(got.URL))
		}
		if again, err := got.normalize(); err != nil || again != got {
			t.Fatalf("normalizing twice changed the binding: %+v, %v", again, err)
		}
	})
}
