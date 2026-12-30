// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpserver

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/version"
)

func TestMCPStartupReportsAnOccupiedListener(t *testing.T) {
	var listen net.ListenConfig
	listener, err := listen.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	issuer := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/.well-known/openid-configuration" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		url := "http://" + r.Host
		_ = json.NewEncoder(w).Encode(map[string]string{"issuer": url, "jwks_uri": url + "/keys"})
	}))
	issuer.Start()
	defer issuer.Close()
	t.Setenv("ROBOTELOS_MCP_CONFIG_FILE", "")
	for key, value := range validEnv(map[string]string{
		"ROBOTELOS_MCP_HTTP_ADDR":     listener.Addr().String(),
		"ROBOTELOS_MCP_OIDC_ISSUER":   issuer.URL,
		"ROBOTELOS_MCP_TLS_CERT_FILE": "",
		"ROBOTELOS_MCP_TLS_KEY_FILE":  "",
		"ROBOTELOS_MCP_API_TLS":       "",
	}) {
		t.Setenv(key, value)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := run(t.Context(), logger); err == nil || !strings.Contains(err.Error(), "serve MCP endpoint: listen") {
		t.Fatalf("run() = %v, want occupied listener failure", err)
	}
}

func TestRunLogsTheBuildAtStart(t *testing.T) {
	ov, oc := version.Version, version.Commit
	version.Version, version.Commit = "7.8.9", "0123456789abcdef"
	t.Cleanup(func() { version.Version, version.Commit = ov, oc })
	// Without configuration run fails in loadConfig, after it has logged its first line.
	t.Setenv("ROBOTELOS_MCP_CONFIG_FILE", "")
	for _, key := range []string{"ROBOTELOS_MCP_API_ADDR", "ROBOTELOS_MCP_OIDC_AUDIENCE", "ROBOTELOS_MCP_OIDC_ISSUER", "ROBOTELOS_MCP_PUBLIC_URL"} {
		t.Setenv(key, "")
	}
	var buf bytes.Buffer
	if err := run(t.Context(), slog.New(slog.NewJSONHandler(&buf, nil))); err == nil {
		t.Fatal("run() succeeded without configuration")
	}
	first, _, _ := strings.Cut(buf.String(), "\n")
	var rec map[string]any
	if err := json.Unmarshal([]byte(first), &rec); err != nil {
		t.Fatalf("the first log line %q is not JSON: %v", first, err)
	}
	if rec["version"] != "7.8.9" || rec["commit"] != "0123456789abcdef" {
		t.Fatalf("the first log line %v lacks the version and the commit", rec)
	}
}
