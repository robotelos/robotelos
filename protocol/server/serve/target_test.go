// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package serve

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol/server"
)

func startTarget(t *testing.T, env, effects string) (*Listener, error) {
	t.Helper()
	srv, err := server.New(server.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	l, err := Start(srv, Config{
		HTTPAddr: "127.0.0.1:0", PublicURL: "https://gw.example.com",
		Environment: env, EffectsMode: effects,
		Tokens: map[string]server.Principal{"t": {ID: "par_o", Account: "acct_o", Display: "O"}},
	})
	if err == nil {
		t.Cleanup(func() { _ = l.Close() })
	}
	return l, err
}

func discoveryBody(t *testing.T, l *Listener) string {
	t.Helper()
	resp, err := http.Get(l.SSEURL + "/.well-known/robotelos") //nolint:noctx // test against a local listener
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return strings.TrimSpace(string(b))
}

// With the settings the document states the target; without them it is the document of before.
func TestDiscoveryStatesTheTargetOnlyWhenSet(t *testing.T) {
	plain, err := startTarget(t, "", "")
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"protocol_versions":["1"],"transports":[{"transport":"ws","url":"wss://gw.example.com/v1/ws"},{"transport":"sse","url":"https://gw.example.com"}]}`
	if got := discoveryBody(t, plain); !strings.HasPrefix(got, `{"protocol_versions":`) || strings.Contains(got, "environment") || strings.Contains(got, "effects_mode") {
		t.Errorf("unset settings changed the document: %s (want like %s)", got, want)
	}
	set, err := startTarget(t, "stg", "sandbox")
	if err != nil {
		t.Fatal(err)
	}
	got := discoveryBody(t, set)
	if !strings.Contains(got, `"environment":"stg"`) || !strings.Contains(got, `"effects_mode":"sandbox"`) {
		t.Errorf("settings missing: %s", got)
	}
}

// An unknown value stops Start, and the error names the setting.
func TestStartRefusesAnUnknownEnvironmentOrEffectsMode(t *testing.T) {
	if _, err := startTarget(t, "production", ""); err == nil || !strings.Contains(err.Error(), "Environment") {
		t.Errorf("environment: got %v, want an error naming Environment", err)
	}
	if _, err := startTarget(t, "", "fake"); err == nil || !strings.Contains(err.Error(), "EffectsMode") {
		t.Errorf("effects mode: got %v, want an error naming EffectsMode", err)
	}
}
