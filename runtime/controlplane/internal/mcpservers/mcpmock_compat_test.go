// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpservers

import (
	"errors"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	mockapp "github.com/robotelos/robotelos/mcpmock/app"
	"github.com/robotelos/robotelos/runtime/internal/mcpclient"
)

// Obviously fake credentials.
const (
	compatKey      = "fake-api-key-for-compat-0001"
	compatPassword = "fake-password-for-compat-0002"
	compatUser     = "tester"
)

const compatFixtures = `{"tools":[{"name":"cancel_booking"}],
 "fixtures":[{"tool":"cancel_booking","input":{"booking":"b-1"},"behavior":"lost_answer","text":"cancelled b-1"}]}`

// compatMock serves the released mock with the settings and a credential file holding the secret.
func compatMock(t *testing.T, values map[string]string, secret string) string {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	values["ROBOTELOS_MCPMOCK_CREDENTIAL_FILE"] = write("secret", secret+"\n")
	values["ROBOTELOS_MCPMOCK_FIXTURES_FILE"] = write("fixtures.json", compatFixtures)
	handler, err := mockapp.NewHandler(func(k string) string { return values[k] }, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server.URL
}

func compatClient(t *testing.T) *mcpclient.Client {
	t.Helper()
	policy, err := mcpclient.ParsePolicy(true, "localhost")
	if err != nil {
		t.Fatal(err)
	}
	return mcpclient.New(policy, mcpclient.Limits{Connect: 2 * time.Second, Operation: 5 * time.Second, Call: 5 * time.Second, MaxBytes: 1 << 20, MaxTools: 100})
}

// A binding of each auth type that points at the released mock calls echo with the headers the platform builds; a
// wrong credential is FAILED (unauthorized), and a lost answer behind the authentication is UNKNOWN.
func TestTheReleasedMockAcceptsTheBindingsOfThePlatform(t *testing.T) {
	cases := []struct {
		name     string
		values   map[string]string
		authType string
		cfg      map[string]string
		secret   string
	}{
		{"api_key default header", map[string]string{}, "api_key", map[string]string{}, compatKey},
		{"api_key named header", map[string]string{"ROBOTELOS_MCPMOCK_API_KEY_HEADER": "Api-Key-2"}, "api_key", map[string]string{"header": "Api-Key-2"}, compatKey},
		{"basic_auth", map[string]string{"ROBOTELOS_MCPMOCK_AUTH": "basic", "ROBOTELOS_MCPMOCK_BASIC_USERNAME": compatUser}, "basic_auth", map[string]string{"username": compatUser}, compatPassword},
	}
	client := compatClient(t)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			base := compatMock(t, c.values, c.secret)
			for _, transport := range []struct{ name, path string }{{mcpclient.TransportStreamableHTTP, "/mcp"}, {mcpclient.TransportSSE, "/sse"}} {
				target := mcpclient.Target{URL: base + transport.path, Transport: transport.name, Headers: authHeaders(c.authType, c.cfg, c.secret)}
				res, err := client.CallTool(t.Context(), target, "echo", map[string]any{"message": "hello"})
				att := Attempt{Status: "PENDING"}
				att.applyOutcome(res, err)
				if att.Status != "SUCCEEDED" || res.Text != "hello" {
					t.Fatalf("%s: attempt = %+v, err = %v; want SUCCEEDED with hello", transport.path, att, err)
				}

				wrong := mcpclient.Target{URL: target.URL, Transport: target.Transport, Headers: authHeaders(c.authType, c.cfg, "fake-wrong-secret")}
				res, err = client.CallTool(t.Context(), wrong, "echo", map[string]any{"message": "hello"})
				att = Attempt{Status: "PENDING"}
				att.applyOutcome(res, err)
				if !errors.Is(err, mcpclient.ErrUnauthorized) || att.Status != "FAILED" {
					t.Fatalf("%s wrong credential: err = %v, attempt = %+v; want ErrUnauthorized and FAILED", transport.path, err, att)
				}
			}

			target := mcpclient.Target{URL: base + "/mcp", Transport: mcpclient.TransportStreamableHTTP, Headers: authHeaders(c.authType, c.cfg, c.secret)}
			res, err := client.CallToolKeyed(t.Context(), target, "cancel_booking", map[string]any{"booking": "b-1"}, "fake-idempotency-1")
			att := Attempt{Status: "PENDING"}
			att.applyOutcome(res, err)
			if !errors.Is(err, mcpclient.ErrOutcomeUnknown) || att.Status != "UNKNOWN" {
				t.Fatalf("lost answer: err = %v, attempt = %+v; want ErrOutcomeUnknown and UNKNOWN", err, att)
			}
		})
	}
}

// A lost answer loaded from a file and served behind the API key is an unknown outcome for the platform's client,
// and the repeat under the same key returns the first answer. It moved here from the tests of mcpmock/app, which
// cannot import the client under runtime/internal.
func TestALostAnswerFromTheFileBehindAuthIsAnUnknownOutcome(t *testing.T) {
	base := compatMock(t, map[string]string{}, compatKey)
	client := compatClient(t)
	target := mcpclient.Target{URL: base + "/mcp", Transport: mcpclient.TransportStreamableHTTP, Headers: map[string]string{"X-API-Key": compatKey}}
	got, err := client.CallToolKeyed(t.Context(), target, "cancel_booking", map[string]any{"booking": "b-1"}, "fake-key-1")
	if !errors.Is(err, mcpclient.ErrOutcomeUnknown) || errors.Is(err, mcpclient.ErrRefused) || got != (mcpclient.CallResult{}) {
		t.Fatalf("first call = %+v, %v; want ErrOutcomeUnknown without a result", got, err)
	}
	got, err = client.CallToolKeyed(t.Context(), target, "cancel_booking", map[string]any{"booking": "b-1"}, "fake-key-1")
	if err != nil || got.Text != "cancelled b-1" {
		t.Fatalf("repeat = %+v, %v; want the first answer", got, err)
	}
}
