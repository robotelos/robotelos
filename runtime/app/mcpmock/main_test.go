// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpmock

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

// occupiedLoopback returns a loopback address something already listens on.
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

// clearEnv empties every setting, so Execute sees only what a test sets.
func clearEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"ADDR", "AUTH", "API_KEY_HEADER", "BASIC_USERNAME", "CREDENTIAL_FILE", "TLS_CERT_FILE", "TLS_KEY_FILE", "FIXTURES_FILE"} {
		t.Setenv("ROBOTELOS_MCPMOCK_"+key, "")
	}
}

// A configuration error exits 2 before anything listens: the address is occupied, so a listener opened first would
// have failed with 1.
func TestAConfigurationErrorExitsTwoBeforeAnyListenerOpens(t *testing.T) {
	clearEnv(t)
	t.Setenv("ROBOTELOS_MCPMOCK_ADDR", occupiedLoopback(t))
	if code := Execute(); code != 2 {
		t.Fatalf("Execute() = %d, want 2 for the default mode without a credential file", code)
	}
}

func TestAFailureAfterTheConfigurationExitsOne(t *testing.T) {
	clearEnv(t)
	t.Setenv("ROBOTELOS_MCPMOCK_ADDR", occupiedLoopback(t))
	t.Setenv("ROBOTELOS_MCPMOCK_AUTH", "none")
	if code := Execute(); code != 1 {
		t.Fatalf("Execute() = %d, want 1 for an occupied listener", code)
	}
}

func TestExitStatusSeparatesConfigurationFromRunErrors(t *testing.T) {
	for _, c := range []struct {
		err  error
		want int
	}{{nil, 0}, {&configError{errors.New("ROBOTELOS_MCPMOCK_AUTH: x")}, 2}, {errors.New("serve: x"), 1}} {
		var buf bytes.Buffer
		if got := exitStatus(slog.New(slog.NewJSONHandler(&buf, nil)), c.err); got != c.want {
			t.Errorf("exitStatus(%v) = %d, want %d", c.err, got, c.want)
		}
		if c.err != nil && !strings.Contains(buf.String(), "mock MCP server stopped") {
			t.Errorf("log %q, want the stop line", buf.String())
		}
	}
}

// start runs the server in the background and returns its address and a function that stops it and returns what
// run returned.
func start(t *testing.T, values map[string]string, logs io.Writer) (string, func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	ready := make(chan string, 1)
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, slog.New(slog.NewJSONHandler(logs, nil)), env(values), func(addr string) { ready <- addr })
	}()
	select {
	case addr := <-ready:
		return addr, func() error {
			cancel()
			select {
			case err := <-done:
				return err
			case <-time.After(15 * time.Second):
				t.Fatal("the server did not stop")
				return nil
			}
		}
	case err := <-done:
		cancel()
		t.Fatalf("run returned before it listened: %v", err)
	case <-time.After(15 * time.Second):
		cancel()
		t.Fatal("the server did not start")
	}
	return "", nil
}

func get(t *testing.T, client *http.Client, url string) (int, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("get: %w", err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode, nil
}

func TestModeNoneStartsOnLoopbackAndStopsWithTheContext(t *testing.T) {
	addr, stop := start(t, map[string]string{"ROBOTELOS_MCPMOCK_AUTH": "none", "ROBOTELOS_MCPMOCK_ADDR": "127.0.0.1:0"}, io.Discard)
	if code, err := get(t, http.DefaultClient, "http://"+addr+"/health"); err != nil || code != http.StatusOK {
		t.Fatalf("/health = %d, %v", code, err)
	}
	if err := stop(); err != nil {
		t.Fatalf("run = %v, want nil after the context ended", err)
	}
}

// With certificate and key files the server speaks only HTTPS, with the given certificate.
func TestWithCertificateFilesTheServerServesHTTPS(t *testing.T) {
	cert, key, ca := tlsFiles(t)
	values := apiKeyEnv(t)
	values["ROBOTELOS_MCPMOCK_ADDR"] = "127.0.0.1:0"
	values["ROBOTELOS_MCPMOCK_TLS_CERT_FILE"] = cert
	values["ROBOTELOS_MCPMOCK_TLS_KEY_FILE"] = key
	addr, stop := start(t, values, io.Discard)
	defer func() { _ = stop() }()
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: ca.Pool(), MinVersion: tls.VersionTLS12}}}
	if code, err := get(t, client, "https://"+addr+"/health"); err != nil || code != http.StatusOK {
		t.Fatalf("https /health = %d, %v", code, err)
	}
	if code, err := get(t, client, "https://"+addr+"/mcp"); err != nil || code != http.StatusUnauthorized {
		t.Fatalf("https /mcp without key = %d, %v; want 401", code, err)
	}
	if code, err := get(t, http.DefaultClient, "http://"+addr+"/health"); err == nil && code == http.StatusOK {
		t.Fatal("plain http was answered by a TLS server")
	}
}

// Start, a refused call, a served call and the stop write their logs; the secret is in none of them.
func TestTheSecretIsInNoLogLineFromStartToStop(t *testing.T) {
	logs := &syncBuffer{}
	values := withFixtures(t, "fixtures.json", jsonFixtures)
	values["ROBOTELOS_MCPMOCK_ADDR"] = "127.0.0.1:0"
	addr, stop := start(t, values, logs)
	base := "http://" + addr
	_, _, _ = status(t, http.MethodPost, base+"/mcp", map[string]string{"X-API-Key": "fake-wrong"})
	if got, err := echo(t, base, "/mcp", map[string]string{"X-API-Key": fakeKey}); err != nil || got != "hello" {
		t.Fatalf("echo = %q, %v", got, err)
	}
	if err := stop(); err != nil {
		t.Fatal(err)
	}
	out := logs.String()
	for _, want := range []string{"mock MCP server listening", "request refused", "book_table"} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %q: %s", want, out)
		}
	}
	if strings.Contains(out, fakeKey) || strings.Contains(out, "fake-wrong") {
		t.Errorf("the log shows a credential: %s", out)
	}
}
