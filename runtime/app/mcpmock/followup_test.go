// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpmock

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// A HEAD, an OPTIONS, a trailing slash and a query string are refused like every other request without the
// credential.
func TestEveryMethodAndPathFormIsRefusedWithoutTheCredential(t *testing.T) {
	for mode, values := range map[string]map[string]string{"api_key": apiKeyEnv(t), "basic": basicEnv(t)} {
		t.Run(mode, func(t *testing.T) {
			base, _ := serve(t, values)
			for _, path := range []string{"/mcp", "/mcp/", "/mcp?sessionid=x", "/sse", "/sse/", "/sse?sessionid=x", "/health/", "/"} {
				for _, method := range []string{http.MethodHead, http.MethodOptions, http.MethodPatch} {
					if code, _, _ := status(t, method, base+path, nil); code != http.StatusUnauthorized {
						t.Errorf("%s %s without credential: %d, want 401", method, path, code)
					}
				}
			}
		})
	}
}

// The SSE transport posts messages to a session endpoint it announces on the stream. A POST there without the
// credential is refused, even with a live session id.
func TestAPostToALiveSSESessionNeedsTheCredential(t *testing.T) {
	base, _ := serve(t, apiKeyEnv(t))
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/sse", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-API-Key", fakeKey)
	req.Header.Set("Accept", "text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("authorized GET /sse = %d", resp.StatusCode)
	}
	var endpoint string
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		if line, ok := strings.CutPrefix(scanner.Text(), "data: "); ok && strings.Contains(line, "sessionid=") {
			endpoint = strings.TrimSpace(line)
			break
		}
	}
	if endpoint == "" {
		t.Fatal("the SSE stream announced no session endpoint")
	}
	if !strings.HasPrefix(endpoint, "http") {
		endpoint = base + endpoint
	}
	body := `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	for _, headers := range []map[string]string{{}, {"X-API-Key": "fake-wrong-key"}} {
		code, got, _ := status(t, http.MethodPost, endpoint, headers)
		if code != http.StatusUnauthorized || got != "unauthorized\n" {
			t.Errorf("POST %s with %v: %d %q, want 401", endpoint, headers, code, got)
		}
	}
	post, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	post.Header.Set("X-API-Key", fakeKey)
	post.Header.Set("Content-Type", "application/json")
	presp, err := http.DefaultClient.Do(post)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, presp.Body)
	_ = presp.Body.Close()
	if presp.StatusCode == http.StatusUnauthorized {
		t.Fatalf("the same POST with the key = %d; the session endpoint must accept it", presp.StatusCode)
	}
}

// A signal stops the server even while a client holds a stream open: after the grace period the server closes the
// connections and run returns nil, so the process exits 0.
func TestAStopWithAnOpenStreamClosesItAfterTheGracePeriod(t *testing.T) {
	old := shutdownGrace
	shutdownGrace = 300 * time.Millisecond
	t.Cleanup(func() { shutdownGrace = old })
	addr, stop := start(t, map[string]string{"ROBOTELOS_MCPMOCK_AUTH": "none", "ROBOTELOS_MCPMOCK_ADDR": "127.0.0.1:0"}, io.Discard)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+addr+"/sse", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /sse = %d", resp.StatusCode)
	}
	begin := time.Now()
	if err := stop(); err != nil {
		t.Fatalf("run = %v, want nil: a signal is a clean stop", err)
	}
	if elapsed := time.Since(begin); elapsed > 5*time.Second {
		t.Errorf("the stop took %v, want about the grace period", elapsed)
	}
	// The server closed the stream: reading it ends instead of waiting for more events.
	ended := make(chan struct{})
	go func() { _, _ = io.ReadAll(resp.Body); close(ended) }()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the open stream was not closed by the stop")
	}
}
