// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpserver

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func env(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func validEnv(extra map[string]string) map[string]string {
	values := map[string]string{
		"ROBOTELOS_MCP_PUBLIC_URL":    "http://127.0.0.1:8791",
		"ROBOTELOS_MCP_API_ADDR":      "127.0.0.1:8787",
		"ROBOTELOS_MCP_OIDC_ISSUER":   "http://127.0.0.1:8081/realms/robotelos",
		"ROBOTELOS_MCP_OIDC_AUDIENCE": "robotelos-api",
	}
	maps.Copy(values, extra)
	return values
}

func TestLoadConfigDefaultsToLoopbackWithoutTLS(t *testing.T) {
	cfg, err := loadConfig(env(validEnv(nil)))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.listenAddress != "127.0.0.1:8791" || cfg.apiTLS || cfg.listenTLS() {
		t.Fatalf("cfg = %+v, want a loopback listener and a cleartext loopback API", cfg)
	}
	if cfg.audience != "robotelos-api" || cfg.issuer == "" || cfg.publicURL == "" || cfg.apiAddress != "127.0.0.1:8787" {
		t.Fatalf("cfg = %+v", cfg)
	}
}

func TestLoadConfigFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.yaml")
	raw := `ROBOTELOS_MCP_PUBLIC_URL: http://127.0.0.1:8791
ROBOTELOS_MCP_API_ADDR: 127.0.0.1:8787
ROBOTELOS_MCP_API_TLS: false
ROBOTELOS_MCP_OIDC_ISSUER: http://127.0.0.1:8081/realms/robotelos
ROBOTELOS_MCP_OIDC_AUDIENCE: from-file
`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	e := map[string]string{"ROBOTELOS_MCP_CONFIG_FILE": path, "ROBOTELOS_MCP_OIDC_AUDIENCE": "from-env"}
	cfg, err := loadConfig(env(e))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.audience != "from-env" || cfg.listenAddress != "127.0.0.1:8791" || cfg.apiAddress != "127.0.0.1:8787" || cfg.apiTLS {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	e["ROBOTELOS_MCP_API_ADDR"] = "api.example.com:8787"
	if _, err := loadConfig(env(e)); err == nil || !strings.Contains(err.Error(), "TLS cannot be disabled") {
		t.Fatalf("expected remote plaintext refusal, got %v", err)
	}
}

func TestLoadConfigRequiresTheEssentials(t *testing.T) {
	for _, key := range []string{"ROBOTELOS_MCP_PUBLIC_URL", "ROBOTELOS_MCP_API_ADDR", "ROBOTELOS_MCP_OIDC_ISSUER", "ROBOTELOS_MCP_OIDC_AUDIENCE"} {
		values := validEnv(nil)
		delete(values, key)
		if _, err := loadConfig(env(values)); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("without %s: err = %v, want it named", key, err)
		}
	}
}

func TestLoadConfigNeverSendsTokensOverCleartextOffLoopback(t *testing.T) {
	// The MCP endpoint receives bearer tokens.
	if _, err := loadConfig(env(validEnv(map[string]string{"ROBOTELOS_MCP_HTTP_ADDR": ":8791"}))); err == nil || !strings.Contains(err.Error(), "TLS") {
		t.Errorf("public listener without TLS: err = %v", err)
	}
	cfg, err := loadConfig(env(validEnv(map[string]string{
		"ROBOTELOS_MCP_HTTP_ADDR": ":8791", "ROBOTELOS_MCP_TLS_CERT_FILE": "c.pem", "ROBOTELOS_MCP_TLS_KEY_FILE": "k.pem",
	})))
	if err != nil || !cfg.listenTLS() {
		t.Fatalf("public listener with TLS: cfg = %+v, err = %v", cfg, err)
	}
	// The API receives the forwarded token.
	cfg, err = loadConfig(env(validEnv(map[string]string{"ROBOTELOS_MCP_API_ADDR": "api.internal:8787"})))
	if err != nil || !cfg.apiTLS {
		t.Fatalf("remote API: cfg = %+v, err = %v; want TLS on by default", cfg, err)
	}
	if _, err := loadConfig(env(validEnv(map[string]string{"ROBOTELOS_MCP_API_ADDR": "api.internal:8787", "ROBOTELOS_MCP_API_TLS": "false"}))); err == nil {
		t.Error("cleartext to a remote API was accepted")
	}
	cfg, err = loadConfig(env(validEnv(map[string]string{"ROBOTELOS_MCP_API_TLS": "true"})))
	if err != nil || !cfg.apiTLS {
		t.Fatalf("forced TLS to loopback: cfg = %+v, err = %v", cfg, err)
	}
}

func TestLoadConfigValidatesTheRest(t *testing.T) {
	for name, extra := range map[string]map[string]string{
		"cert without key":    {"ROBOTELOS_MCP_TLS_CERT_FILE": "c.pem"},
		"key without cert":    {"ROBOTELOS_MCP_TLS_KEY_FILE": "k.pem"},
		"bad listen address":  {"ROBOTELOS_MCP_HTTP_ADDR": "nope"},
		"bad API address":     {"ROBOTELOS_MCP_API_ADDR": "nope"},
		"bad TLS flag":        {"ROBOTELOS_MCP_API_TLS": "maybe"},
		"relative public URL": {"ROBOTELOS_MCP_PUBLIC_URL": "/mcp"},
	} {
		if _, err := loadConfig(env(validEnv(extra))); err == nil {
			t.Errorf("%s: accepted an invalid configuration", name)
		}
	}
}
