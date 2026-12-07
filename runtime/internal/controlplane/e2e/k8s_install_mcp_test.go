// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration && k8sinstall

package e2e_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/internal/repo"
)

// register asks Keycloak to register a public client the way an MCP client does on first use.
func register(t *testing.T, redirect string) int {
	t.Helper()
	client := &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			if host, port, err := net.SplitHostPort(address); err == nil && strings.HasSuffix(host, ".localhost") {
				address = net.JoinHostPort("127.0.0.1", port)
			}
			return (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, network, address)
		},
	}}
	body, err := json.Marshal(map[string]any{
		"client_name": "install-test", "redirect_uris": []string{redirect}, "token_endpoint_auth_method": "none",
		"grant_types": []string{"authorization_code", "refresh_token"}, "response_types": []string{"code"},
	})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, installIssuer+"/clients-registrations/openid-connect", strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("register a client: %v", err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

// TestInstallMCPServerServesAnMCPClient covers what Claude needs from an installation: the MCP endpoint over TLS
// with the installation's CA, a refusal without a token, a client registering itself from this machine only, and
// tool calls with a token of the installation's identity provider, which reach the Control API.
func TestInstallMCPServerServesAnMCPClient(t *testing.T) {
	ui := requireInstall(t)
	signIn(t, ui, "admin@robotelos.ai") // creates the account on a fresh installation
	endpoint := envOr("ROBOTELOS_INSTALL_MCP", "https://127.0.0.1:8791") + "/mcp"
	pem, err := os.ReadFile(envOr("ROBOTELOS_INSTALL_MCP_CA", repo.Path(t, ".k8s-install", "mcp-ca.crt")))
	if err != nil {
		t.Fatalf("the CA of the MCP server: %v", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		t.Fatal("the CA file of the MCP server holds no certificate")
	}
	client := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool}}}

	var token, session string
	rpc := func(id int, method string, params any) (int, map[string]any) {
		message := map[string]any{"jsonrpc": "2.0", "method": method, "params": params}
		if id > 0 {
			message["id"] = id
		}
		body, err := json.Marshal(message)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, endpoint, strings.NewReader(string(body)))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if session != "" {
			req.Header.Set("Mcp-Session-Id", session)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		defer func() { _ = resp.Body.Close() }()
		if v := resp.Header.Get("Mcp-Session-Id"); v != "" {
			session = v
		}
		raw, _ := io.ReadAll(resp.Body)
		for line := range strings.SplitSeq(string(raw), "\n") {
			if data, ok := strings.CutPrefix(line, "data:"); ok {
				raw = []byte(data)
				break
			}
		}
		var out map[string]any
		_ = json.Unmarshal(raw, &out)
		result, _ := out["result"].(map[string]any)
		return resp.StatusCode, result
	}

	if code, _ := rpc(1, "tools/list", map[string]any{}); code != http.StatusUnauthorized {
		t.Fatalf("a call without a token = %d, want 401", code)
	}
	if code := register(t, "http://127.0.0.1:41000/callback"); code != http.StatusCreated {
		t.Fatalf("registering a client with a redirect to this machine = %d, want 201", code)
	}
	if code := register(t, "https://client.example.com/callback"); code != http.StatusForbidden {
		t.Fatalf("registering a client with a redirect elsewhere = %d, want 403", code)
	}

	token = deviceToken(t, "admin@robotelos.ai")
	code, result := rpc(2, "initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "install-test", "version": "0"}})
	if code != http.StatusOK || result == nil {
		t.Fatalf("initialize = %d %v", code, result)
	}
	rpc(0, "notifications/initialized", map[string]any{})
	_, result = rpc(3, "tools/list", map[string]any{})
	if tools, _ := result["tools"].([]any); len(tools) == 0 {
		t.Fatalf("tools/list = %v", result)
	}
	// This call goes on to the Control API over TLS with the caller's token.
	_, result = rpc(4, "tools/call", map[string]any{"name": "list_accounts", "arguments": map[string]any{}})
	structured, _ := result["structuredContent"].(map[string]any)
	failed, _ := result["isError"].(bool)
	if accounts, _ := structured["accounts"].([]any); len(accounts) == 0 || failed {
		t.Fatalf("list_accounts = %v", result)
	}
}
