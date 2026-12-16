// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpmock

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// syncBuffer is a log sink that the handler may write from several goroutines.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// serve starts the handler NewHandler builds for the settings and returns its URL and its log.
func serve(t *testing.T, values map[string]string) (string, *syncBuffer) {
	t.Helper()
	logs := &syncBuffer{}
	handler, err := NewHandler(env(values), slog.New(slog.NewJSONHandler(logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server.URL, logs
}

func apiKeyEnv(t *testing.T) map[string]string {
	t.Helper()
	return map[string]string{"ROBOTELOS_MCPMOCK_CREDENTIAL_FILE": writeFile(t, "key", fakeKey+"\n")}
}

func basicEnv(t *testing.T) map[string]string {
	t.Helper()
	return map[string]string{
		"ROBOTELOS_MCPMOCK_AUTH": "basic", "ROBOTELOS_MCPMOCK_BASIC_USERNAME": fakeUser,
		"ROBOTELOS_MCPMOCK_CREDENTIAL_FILE": writeFile(t, "pw", fakePassword+"\n"),
	}
}

func basic(user, password string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+password))
}

// headerTransport adds fixed headers to every request.
type headerTransport map[string]string

func (h headerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	for k, v := range h {
		r.Header.Set(k, v)
	}
	resp, err := http.DefaultTransport.RoundTrip(r)
	if err != nil {
		return nil, fmt.Errorf("round trip: %w", err)
	}
	return resp, nil
}

// echo calls the echo tool over the transport of path with the headers and returns its text.
func echo(t *testing.T, base, path string, headers map[string]string) (string, error) {
	t.Helper()
	httpClient := &http.Client{Transport: headerTransport(headers)}
	var transport mcp.Transport = &mcp.StreamableClientTransport{Endpoint: base + path, HTTPClient: httpClient}
	if path == "/sse" {
		transport = &mcp.SSEClientTransport{Endpoint: base + path, HTTPClient: httpClient}
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(t.Context(), transport, nil)
	if err != nil {
		return "", fmt.Errorf("echo: %w", err)
	}
	defer func() { _ = session.Close() }()
	res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "echo", Arguments: map[string]any{"message": "hello"}})
	if err != nil {
		return "", fmt.Errorf("echo: %w", err)
	}
	return res.Content[0].(*mcp.TextContent).Text, nil
}

// status sends one request and returns its status, body and WWW-Authenticate header.
func status(t *testing.T, method, url string, headers map[string]string) (int, string, string) {
	t.Helper()
	// A server that does not refuse a GET of /sse streams forever: the timeout turns that into a failure, not a hang.
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, url, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<10))
	return resp.StatusCode, string(body), resp.Header.Get("WWW-Authenticate")
}

func TestAnAPIKeyInTheConfiguredHeaderIsAccepted(t *testing.T) {
	base, _ := serve(t, apiKeyEnv(t))
	for _, path := range []string{"/mcp", "/sse"} {
		if got, err := echo(t, base, path, map[string]string{"X-API-Key": fakeKey}); err != nil || got != "hello" {
			t.Fatalf("%s: echo = %q, %v; want hello", path, got, err)
		}
	}
	values := apiKeyEnv(t)
	values["ROBOTELOS_MCPMOCK_API_KEY_HEADER"] = "Api-Key-2"
	base, _ = serve(t, values)
	if got, err := echo(t, base, "/mcp", map[string]string{"Api-Key-2": fakeKey}); err != nil || got != "hello" {
		t.Fatalf("named header: echo = %q, %v", got, err)
	}
	if code, _, _ := status(t, http.MethodPost, base+"/mcp", map[string]string{"X-API-Key": fakeKey}); code != http.StatusUnauthorized {
		t.Fatalf("the key in the default header while another is configured: %d, want 401", code)
	}
}

func TestBasicCredentialsAreAccepted(t *testing.T) {
	base, _ := serve(t, basicEnv(t))
	for _, path := range []string{"/mcp", "/sse"} {
		if got, err := echo(t, base, path, map[string]string{"Authorization": basic(fakeUser, fakePassword)}); err != nil || got != "hello" {
			t.Fatalf("%s: echo = %q, %v; want hello", path, got, err)
		}
	}
}

// Every method on every MCP path, and a path that does not exist, is refused with a fixed 401 without the right
// credential; the body says nothing more.
func TestAMissingWrongOrWrongLengthCredentialGets401(t *testing.T) {
	modes := map[string]struct {
		values    func(*testing.T) map[string]string
		bad       []map[string]string
		challenge string
	}{
		"api_key": {apiKeyEnv, []map[string]string{
			{},
			{"X-API-Key": "fake-api-key-for-tests-0009"},
			{"X-API-Key": fakeKey + "x"},
			{"X-API-Key": "short"},
			{"X-API-Key": "Bearer " + fakeKey},
			{"Authorization": "Bearer " + fakeKey},
		}, ""},
		"basic": {basicEnv, []map[string]string{
			{},
			{"Authorization": basic(fakeUser, "fake-wrong-password")},
			{"Authorization": basic(fakeUser, fakePassword+"x")},
			{"Authorization": basic("someone", fakePassword)},
			{"Authorization": basic(fakeUser, "")},
			{"Authorization": "Bearer " + fakePassword},
			{"Authorization": "Basic not-base64"},
		}, `Basic realm="robotelos-mcpmock"`},
	}
	for mode, m := range modes {
		t.Run(mode, func(t *testing.T) {
			base, _ := serve(t, m.values(t))
			for _, path := range []string{"/mcp", "/sse", "/elsewhere"} {
				for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete, http.MethodPut} {
					for i, headers := range m.bad {
						code, body, challenge := status(t, method, base+path, headers)
						if code != http.StatusUnauthorized || body != "unauthorized\n" || challenge != m.challenge {
							t.Errorf("%s %s with credential %d: %d %q challenge %q; want 401 %q challenge %q", method, path, i, code, body, challenge, "unauthorized\n", m.challenge)
						}
					}
				}
			}
			if got, err := echo(t, base, "/mcp", m.bad[1]); err == nil {
				t.Errorf("echo with a wrong credential = %q, want a refusal", got)
			}
		})
	}
}

// Two values of the key header are refused, so a proxy that appends a header cannot smuggle a second guess.
func TestTwoValuesOfTheKeyHeaderAreRefused(t *testing.T) {
	base, _ := serve(t, apiKeyEnv(t))
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, base+"/mcp", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Add("X-API-Key", "fake-guess")
	req.Header.Add("X-API-Key", fakeKey)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
}

// bodyProbe records whether anyone read the request body.
type bodyProbe struct{ read bool }

func (b *bodyProbe) Read(_ []byte) (int, error) {
	b.read = true
	return 0, io.EOF
}

// The refusal comes before the body is read, so an unauthenticated client cannot make the server parse anything.
func TestARefusalDoesNotReadTheBody(t *testing.T) {
	handler, err := NewHandler(env(apiKeyEnv(t)), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	probe := &bodyProbe{}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/mcp", probe)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || probe.read {
		t.Fatalf("status = %d, body read = %v; want 401 without reading", rec.Code, probe.read)
	}
}

func TestHealthNeedsNoCredentialAndSaysOnlyItsStatus(t *testing.T) {
	for name, values := range map[string]map[string]string{"api_key": apiKeyEnv(t), "basic": basicEnv(t)} {
		base, _ := serve(t, values)
		code, body, _ := status(t, http.MethodGet, base+"/health", nil)
		if code != http.StatusOK || body != `{"status":"ok"}` {
			t.Errorf("%s: /health = %d %q", name, code, body)
		}
	}
}

func TestModeNoneServesWithoutCredential(t *testing.T) {
	base, _ := serve(t, map[string]string{"ROBOTELOS_MCPMOCK_AUTH": "none"})
	if got, err := echo(t, base, "/mcp", nil); err != nil || got != "hello" {
		t.Fatalf("echo = %q, %v", got, err)
	}
}

// The log records a refusal, with method and path, but no header, no credential sent and never the secret.
func TestTheLogNeverShowsTheSecretOrTheRequestHeaders(t *testing.T) {
	for name, values := range map[string]map[string]string{"api_key": apiKeyEnv(t), "basic": basicEnv(t)} {
		t.Run(name, func(t *testing.T) {
			base, logs := serve(t, values)
			sent := "fake-sent-guess-0003"
			_, _, _ = status(t, http.MethodPost, base+"/mcp", map[string]string{"X-API-Key": sent, "Authorization": basic(fakeUser, sent)})
			_, _, _ = status(t, http.MethodPost, base+"/mcp", map[string]string{"X-API-Key": fakeKey, "Authorization": basic(fakeUser, fakePassword)})
			out := logs.String()
			if !strings.Contains(out, "request refused") || !strings.Contains(out, "/mcp") {
				t.Fatalf("log = %q; want a refusal line with the path", out)
			}
			for _, leaked := range []string{fakeKey, fakePassword, sent, basic(fakeUser, sent), basic(fakeUser, fakePassword), "Authorization", "X-Api-Key", "X-API-Key"} {
				if strings.Contains(out, leaked) {
					t.Errorf("log contains %q: %s", leaked, out)
				}
			}
		})
	}
}
