// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpservers

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/mcpclient"
)

func TestNewRequiresItsDependencies(t *testing.T) {
	if _, err := New(nil, nil, nil); err == nil || !strings.Contains(err.Error(), "pool") {
		t.Fatalf("no pool: %v", err)
	}
}

func TestNormalizeAppliesTheDefaultsOfThePrototype(t *testing.T) {
	got, err := Spec{Name: "a"}.normalize()
	if err != nil || got.Transport != mcpclient.TransportSSE || got.AuthType != "none" || got.AuthConfig == nil {
		t.Fatalf("normalize = %+v, %v", got, err)
	}
	kept, err := Spec{Transport: "streamable_http", AuthType: "api_key"}.normalize()
	if err != nil || kept.Transport != "streamable_http" || kept.AuthType != "api_key" {
		t.Fatalf("normalize changed stated values: %+v, %v", kept, err)
	}
}

func TestNormalizeChecksWhatTheAuthTypeNeedsAndNothingElse(t *testing.T) {
	cases := []struct {
		name string
		spec Spec
		ok   bool
	}{
		{"none", Spec{AuthType: "none"}, true},
		{"none drops leftover settings", Spec{AuthType: "none", AuthConfig: map[string]string{"header": "X"}}, true},
		{"api_key without settings", Spec{AuthType: "api_key"}, true},
		{"api_key with a header", Spec{AuthType: "api_key", AuthConfig: map[string]string{"header": "X-Key"}}, true},
		{"api_key with a bad header", Spec{AuthType: "api_key", AuthConfig: map[string]string{"header": "X Key\r\nInjected"}}, false},
		{"api_key with a setting it does not use", Spec{AuthType: "api_key", AuthConfig: map[string]string{"username": "u"}}, false},
		{"basic_auth without a username", Spec{AuthType: "basic_auth"}, false},
		{"basic_auth with a blank username", Spec{AuthType: "basic_auth", AuthConfig: map[string]string{"username": "  "}}, false},
		{"basic_auth complete", Spec{AuthType: "basic_auth", AuthConfig: map[string]string{"username": "u"}}, true},
		{"basic_auth with a password in the settings", Spec{AuthType: "basic_auth", AuthConfig: map[string]string{"username": "u", "password": "pw"}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.spec.normalize()
			if tc.ok && err != nil {
				t.Fatalf("normalize = %v", err)
			}
			if !tc.ok && !errors.Is(err, core.ErrInvalid) {
				t.Fatalf("normalize = %v, want ErrInvalid", err)
			}
			if tc.spec.AuthType == "none" && len(got.AuthConfig) != 0 {
				t.Fatalf("a server without authentication keeps settings: %v", got.AuthConfig)
			}
		})
	}
}

func TestPinnedCoversWhatAVersionHoldsAndNothingElse(t *testing.T) {
	base, _ := Spec{Name: "a", Title: "t", Description: "d", Transport: "sse", AuthType: "none"}.normalize()
	same := base
	same.Name, same.Title, same.Description = "b", "other", "other"
	if base.pinned() != same.pinned() {
		t.Fatal("name, title and description must not change what a version holds")
	}
	for name, mutate := range map[string]func(*Spec){
		"transport": func(s *Spec) { s.Transport = "streamable_http" },
		"auth type": func(s *Spec) { s.AuthType = "api_key" },
		"auth cfg":  func(s *Spec) { s.AuthConfig = map[string]string{"header": "X"} },
		"forward":   func(s *Spec) { s.ForwardUserToken = true },
	} {
		changed := base
		mutate(&changed)
		if changed.pinned() == base.pinned() {
			t.Errorf("a change of %s must change what a version holds", name)
		}
	}
}

func TestDefinitionHashSeesEveryPartOfTheDefinition(t *testing.T) {
	base := mcpclient.Tool{Name: "t", Title: "T", Description: "d", InputSchema: map[string]any{"type": "object"}, ReadOnly: true}
	h := definitionHash(base, false)
	if h != definitionHash(base, false) || len(h) != 64 {
		t.Fatalf("hash is not stable: %q", h)
	}
	for name, mutate := range map[string]func(*mcpclient.Tool){
		"title":       func(x *mcpclient.Tool) { x.Title = "U" },
		"description": func(x *mcpclient.Tool) { x.Description = "e" },
		"input":       func(x *mcpclient.Tool) { x.InputSchema = map[string]any{"type": "string"} },
		"output":      func(x *mcpclient.Tool) { x.OutputSchema = map[string]any{"type": "string"} },
		"read only":   func(x *mcpclient.Tool) { x.ReadOnly = false },
		"destructive": func(x *mcpclient.Tool) { x.Destructive = true },
	} {
		changed := base
		mutate(&changed)
		if definitionHash(changed, false) == h {
			t.Errorf("a change of %s must change the hash", name)
		}
	}
	if definitionHash(base, true) == h {
		t.Error("a change of needs_approval must change the hash")
	}
}

func TestAuthHeaders(t *testing.T) {
	if got := authHeaders("none", nil, "x"); len(got) != 0 {
		t.Fatalf("none = %v", got)
	}
	if got := authHeaders("api_key", nil, "k"); got["X-API-Key"] != "k" {
		t.Fatalf("default header = %v", got)
	}
	if got := authHeaders("api_key", map[string]string{"header": "X-Key"}, "k"); got["X-Key"] != "k" || len(got) != 1 {
		t.Fatalf("named header = %v", got)
	}
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("user:pw"))
	if got := authHeaders("basic_auth", map[string]string{"username": "user"}, "pw"); got["Authorization"] != want {
		t.Fatalf("basic = %v", got)
	}
}

func TestOutcomeOfACall(t *testing.T) {
	cases := []struct {
		name       string
		res        mcpclient.CallResult
		err        error
		status     string
		hasResult  bool
		errContain string
	}{
		{"success", mcpclient.CallResult{Text: "ok"}, nil, "SUCCEEDED", true, ""},
		{"tool error", mcpclient.CallResult{Text: " boom ", IsError: true}, nil, "FAILED", true, "boom"},
		{"refused", mcpclient.CallResult{}, mcpclient.ErrRefused, "FAILED", false, "refused"},
		{"unauthorized wrapped", mcpclient.CallResult{}, fmt.Errorf("call: %w", mcpclient.ErrUnauthorized), "FAILED", false, "authentication"},
		{"timeout", mcpclient.CallResult{}, mcpclient.ErrTimeout, "UNKNOWN", false, "in time"},
		{"unreachable", mcpclient.CallResult{}, mcpclient.ErrUnreachable, "UNKNOWN", false, "reached"},
		{"too large", mcpclient.CallResult{}, mcpclient.ErrResponseTooLarge, "UNKNOWN", false, "large"},
		{"outcome unknown", mcpclient.CallResult{}, fmt.Errorf("%w: connection closed", mcpclient.ErrOutcomeUnknown), "UNKNOWN", false, "no answer"},
		{"anything else", mcpclient.CallResult{}, errors.New("weird"), "UNKNOWN", false, "weird"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			att := Attempt{Status: "PENDING"}
			att.applyOutcome(tc.res, tc.err)
			if att.Status != tc.status || (att.Result != nil) != tc.hasResult || !strings.Contains(att.Error, tc.errContain) {
				t.Fatalf("attempt = %+v", att)
			}
			if tc.status == "SUCCEEDED" && att.Error != "" {
				t.Fatalf("a success carries no error: %q", att.Error)
			}
		})
	}
}

func TestTheErrorsOfAnUnconfirmedOrArchivedCallAreFailedPreconditions(t *testing.T) {
	for name, err := range map[string]error{"approval": ErrApprovalRequired, "archived": ErrArchived} {
		if !errors.Is(err, core.ErrFailedPrecondition) {
			t.Errorf("%s: %v is not a failed precondition, so the API would answer it as an internal error", name, err)
		}
	}
}

func TestACredentialIsOneLineOfText(t *testing.T) {
	for name, tc := range map[string]struct {
		value string
		ok    bool
	}{
		"a key":           {"sk-abc123", true},
		"a key with edge": {"  sk-abc123\n", true}, // surrounding whitespace is trimmed by the check, the intake trims on store
		"a password":      {"correct horse battery staple", true},
		"empty":           {"   ", false},
		"two lines":       {"a\nb", false},
		"a return":        {"a\rb", false},
		"binary":          {"a\x00b", false},
		"invalid utf8":    {"\xff\xfe", false},
		"too long":        {strings.Repeat("k", maxCredentialBytes+1), false},
	} {
		err := CheckCredential([]byte(tc.value))
		if tc.ok && err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if !tc.ok {
			if !errors.Is(err, core.ErrInvalid) {
				t.Errorf("%s: %v, want ErrInvalid", name, err)
			} else if strings.Contains(err.Error(), "\x00") || (tc.value != "   " && strings.Contains(err.Error(), tc.value)) {
				t.Errorf("%s: the refusal repeats the value: %q", name, err)
			}
		}
	}
}

func TestTheReferenceOfABindingsCredential(t *testing.T) {
	id := "11111111-2222-3333-4444-555555555555"
	if got := SecretRefOf(id); got != "secret://mcp-bindings/"+id || !strings.HasPrefix(got, (CredentialKind{}).Prefix()) {
		t.Fatalf("reference = %q", got)
	}
}

func TestServerSpecRoundTrip(t *testing.T) {
	sv := Server{Name: "n", Title: "t", Description: "d", Transport: "sse", AuthType: "api_key", AuthConfig: map[string]string{"header": "H"}, ForwardUserToken: true}
	sp := sv.spec()
	if sp.Name != "n" || sp.AuthConfig["header"] != "H" || !sp.ForwardUserToken {
		t.Fatalf("spec = %+v", sp)
	}
}

func TestBindingSpecNormalize(t *testing.T) {
	for _, env := range append([]string{AllEnvironments}, Environments...) {
		if got, err := (BindingSpec{Environment: env, URL: "https://x.test"}).normalize(); err != nil || got.Environment != env {
			t.Fatalf("%s: %+v, %v", env, got, err)
		}
	}
	for name, in := range map[string]BindingSpec{
		"no environment":            {URL: "https://x.test"},
		"no address":                {Environment: "dev"},
		"a long address":            {Environment: "dev", URL: "https://x.test/" + strings.Repeat("a", maxURLBytes)},
		"an unknown stage":          {Environment: "qa", URL: "https://x.test"},
		"another spelling":          {Environment: "Prod", URL: "https://x.test"},
		"a spelling of the default": {Environment: "ALL", URL: "https://x.test"},
	} {
		if _, err := in.normalize(); !errors.Is(err, core.ErrInvalid) {
			t.Fatalf("%s: want an invalid argument, got %v", name, err)
		}
	}
}
