// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpserver

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

// mcpEnv sets a valid configuration that listens on listen and trusts issuer.
func mcpEnv(t *testing.T, listen, issuer string) {
	t.Helper()
	t.Setenv("ROBOTELOS_MCP_CONFIG_FILE", "")
	for key, value := range validEnv(map[string]string{
		"ROBOTELOS_MCP_HTTP_ADDR": listen, "ROBOTELOS_MCP_OIDC_ISSUER": issuer,
		"ROBOTELOS_MCP_TLS_CERT_FILE": "", "ROBOTELOS_MCP_TLS_KEY_FILE": "", "ROBOTELOS_MCP_API_TLS": "",
	}) {
		t.Setenv(key, value)
	}
}

func occupiedLoopback(t *testing.T) string {
	t.Helper()
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l.Addr().String()
}

func discoveryIssuer(t *testing.T) string {
	t.Helper()
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/.well-known/openid-configuration" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		url := "http://" + r.Host
		_ = json.NewEncoder(w).Encode(map[string]string{"issuer": url, "jwks_uri": url + "/keys"})
	}))
	t.Cleanup(issuer.Close)
	return issuer.URL
}

// A configuration error exits 2 before anything listens: the listen address is occupied, so a listener opened
// first would have failed with 1. The case of a configuration file that cannot be read is one too.
func TestAConfigurationErrorExitsTwoBeforeAnyListenerOpens(t *testing.T) {
	listen := occupiedLoopback(t)
	mcpEnv(t, listen, discoveryIssuer(t))
	t.Setenv("ROBOTELOS_MCP_OIDC_AUDIENCE", "")
	if code := Execute(); code != 2 {
		t.Fatalf("Execute() = %d, want 2 for a missing variable", code)
	}
	mcpEnv(t, listen, discoveryIssuer(t))
	t.Setenv("ROBOTELOS_MCP_CONFIG_FILE", filepath.Join(t.TempDir(), "missing.yaml"))
	if code := Execute(); code != 2 {
		t.Fatalf("Execute() = %d, want 2 for a configuration file that cannot be read", code)
	}
}

// A failure after the configuration was accepted still exits 1: an occupied listener, and an OIDC issuer that
// cannot be reached.
func TestAFailureAfterTheConfigurationExitsOne(t *testing.T) {
	mcpEnv(t, occupiedLoopback(t), discoveryIssuer(t))
	if code := Execute(); code != 1 {
		t.Fatalf("Execute() = %d, want 1 for an occupied listener", code)
	}
	mcpEnv(t, "127.0.0.1:0", "http://"+closedLoopback(t))
	if code := Execute(); code != 1 {
		t.Fatalf("Execute() = %d, want 1 for an unreachable issuer", code)
	}
}

// closedLoopback returns a loopback address nothing listens on any more.
func closedLoopback(t *testing.T) string {
	t.Helper()
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	return addr
}

func TestExitStatusSeparatesConfigurationFromRunErrors(t *testing.T) {
	for _, c := range []struct {
		name string
		err  error
		want int
	}{
		{"success", nil, 0},
		{"configuration error", &configError{errors.New("missing required MCP server configuration: X")}, 2},
		{"run error", errors.New("serve MCP endpoint: listen"), 1},
	} {
		var buf bytes.Buffer
		if got := exitStatus(slog.New(slog.NewJSONHandler(&buf, nil)), c.err); got != c.want {
			t.Errorf("%s: exitStatus = %d, want %d", c.name, got, c.want)
		}
		if c.err == nil {
			continue
		}
		if !strings.Contains(buf.String(), `"msg":"MCP server stopped"`) || !strings.Contains(buf.String(), c.err.Error()) {
			t.Errorf("%s: log %q, want the line \"MCP server stopped\" with the error", c.name, buf.String())
		}
	}
}
