// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport/websocket"
)

func startTarget(t *testing.T) string {
	t.Helper()
	srv, err := server.New(server.Config{
		MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1,
		Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	auth := func(r *http.Request) (server.Principal, bool) {
		if strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ") != "secret-token" {
			return server.Principal{}, false
		}
		return server.Principal{ID: "par_e2e", Account: "acct_e2e", Display: "E2E", Via: server.ViaDirect}, true
	}
	// The target states what it is, as robotelos test run requires: local, with sandboxed effects.
	mux := http.NewServeMux()
	mux.Handle("/v1/ws", websocket.Handler(srv, auth))
	mux.HandleFunc("GET "+protocol.DiscoveryPath, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(protocol.Discovery{
			ProtocolVersions: []string{protocol.Version},
			Transports:       []protocol.DiscoveredTransport{{Transport: "ws", URL: "ws://" + r.Host + "/v1/ws"}},
			Environment:      protocol.EnvironmentLocal, EffectsMode: protocol.EffectsSandbox,
		})
	})
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return "ws" + strings.TrimPrefix(ts.URL, "http") + "/v1/ws"
}

// specJSON is a minimal valid spec with the given success criteria and extra top-level fields.
func specJSON(id, criteria, extra string) string {
	return fmt.Sprintf(`{"id":%q,"version":1,"use_case":"u","goal":"g","persona":{"name":"P"},
	  "start":{"say":"hello","intent":"chat"},
	  "success_criteria":[%s],%s
	  "stop_conditions":{"max_turns":1,"max_seconds":10}}`, id, criteria, extra)
}

const (
	passCrit  = `{"kind":"agent_messages_at_least","n":1},{"kind":"agent_never_said","value":"zzz"}`
	failCrit  = `{"kind":"agent_never_said","value":"You said"}`
	stateCrit = `{"kind":"state_equals","key":"goals","value":"1"}`
)

func writeSpec(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// testRun runs the robotelos command line and returns its exit status and what it printed.
func testRun(t *testing.T, args ...string) (int, string) {
	t.Helper()
	var out, errb bytes.Buffer
	err := run(context.Background(), args, &out, &errb, func(string) string { return "" })
	return exitStatus(err, &errb), out.String() + errb.String()
}

func TestRobotelosTestRunUsageErrorsExitWithTwo(t *testing.T) {
	dir := t.TempDir()
	writeSpec(t, dir, "a.json", specJSON("a", passCrit, ""))
	for name, args := range map[string][]string{
		"unknown flag": {"test", "run", "--bogus"},
		"two paths":    {"test", "run", dir, dir, "--url", "ws://x", "--agent", "mock"},
		"prod":         {"test", "run", dir, "--url", "ws://x", "--agent", "mock", "--env", "prod"},
		"prod =":       {"test", "run", dir, "--url", "ws://x", "--agent", "mock", "--env=prod"},
	} {
		t.Run(name, func(t *testing.T) {
			code, out := testRun(t, args...)
			if code != 2 {
				t.Fatalf("exit %d, want 2:\n%s", code, out)
			}
			if name == "two paths" && !strings.Contains(out, "one path") {
				t.Errorf("the message names the rule: %s", out)
			}
		})
	}
}

func TestRobotelosTestRunTakesFlagsAfterThePathAndEnvForEnvironment(t *testing.T) {
	url := startTarget(t)
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	dir := t.TempDir()
	writeSpec(t, dir, "a.json", specJSON("a", passCrit, ""))
	code, out := testRun(t, "test", "run", dir, "--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms", "--env", "local", "--profile", "scripted", "--k", "2")
	if code != 0 || !strings.Contains(out, "k=2") || !strings.Contains(out, `profile "scripted"`) {
		t.Fatalf("flags after the PATH are honoured: exit %d\n%s", code, out)
	}
}

func TestRobotelosTestRunExitsByWhatTheRunFound(t *testing.T) {
	url := startTarget(t)
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	common := []string{"--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms"}
	cases := []struct {
		name, spec string
		args       []string
		want       int
	}{
		{"pass", specJSON("p", passCrit, ""), nil, 0},
		{"fail", specJSON("f", failCrit, ""), nil, 1},
		{"incomplete", specJSON("i", stateCrit, ""), nil, 3},
		{"unrunnable", specJSON("u", passCrit, `"expected_effects":[{"capability":"restaurant.reserve","count":1,"input":{"a":"b"}}],`), nil, 3},
		{"error", specJSON("e", passCrit, ""), []string{"--url", "ws://127.0.0.1:1/v1/ws"}, 4},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeSpec(t, dir, "s.json", tc.spec)
			args := append(append([]string{"test", "run", dir}, common...), tc.args...)
			if code, out := testRun(t, args...); code != tc.want {
				t.Errorf("exit %d, want %d:\n%s", code, tc.want, out)
			}
		})
	}
}

func TestExitStatusMapsTheTypedErrorAndKeepsTheRest(t *testing.T) {
	var buf bytes.Buffer
	if got := exitStatus(nil, &buf); got != 0 || buf.Len() != 0 {
		t.Errorf("nil: %d %q", got, buf.String())
	}
	if got := exitStatus(&exitError{Code: 3}, &buf); got != 3 || buf.Len() != 0 {
		t.Errorf("silent code: %d %q", got, buf.String())
	}
	if got := exitStatus(&exitError{Code: 2, Msg: "bad"}, &buf); got != 2 || buf.String() != "robotelos: bad\n" {
		t.Errorf("message: %d %q", got, buf.String())
	}
	buf.Reset()
	if got := exitStatus(fmt.Errorf("wrapped: %w", &exitError{Code: 4}), &buf); got != 4 {
		t.Errorf("wrapped: %d", got)
	}
	if got := exitStatus(errors.New("boom"), &buf); got != 1 || !strings.Contains(buf.String(), "robotelos: boom") {
		t.Errorf("other error: %d %q", got, buf.String())
	}
}

func TestRobotelosTestLint(t *testing.T) {
	dir := t.TempDir()
	hollow := writeSpec(t, dir, "hollow.json", specJSON("hollow", failCrit, ""))
	clean := writeSpec(t, t.TempDir(), "clean.json", specJSON("clean", `{"kind":"agent_said","value":"hello"}`, ""))
	bad := writeSpec(t, t.TempDir(), "bad.json", `{not json`)

	code, out := testRun(t, "test", "lint", hollow)
	if code != 1 || !strings.Contains(out, "hollow.json: hollow: scripted: ") || !strings.Contains(out, "1 specs, 2 issues") {
		t.Errorf("a spec of only never-said checks: exit %d\n%s", code, out)
	}
	if code, out = testRun(t, "test", "lint", filepath.Dir(clean)); code != 0 || !strings.Contains(out, "1 specs, 0 issues") {
		t.Errorf("a clean directory: exit %d\n%s", code, out)
	}
	if code, out = testRun(t, "test", "lint", dir, clean); code != 1 || !strings.Contains(out, "2 specs, 2 issues") {
		t.Errorf("a directory and a file: exit %d\n%s", code, out)
	}
	if code, out = testRun(t, "test", "lint", bad); code != 2 || !strings.Contains(out, "bad.json") {
		t.Errorf("invalid JSON names the file: exit %d\n%s", code, out)
	}
	if code, _ = testRun(t, "test", "lint"); code != 2 {
		t.Errorf("no path: exit %d, want 2", code)
	}
	if code, _ = testRun(t, "test", "lint", filepath.Join(dir, "missing.json")); code != 2 {
		t.Errorf("a missing path: exit %d, want 2", code)
	}
}

func TestScenarioFlagsAndPositionals(t *testing.T) {
	code, out := testRun(t, "test", "run", "--sweep", "specs", "--env=dev", "--k", "2", "--baseline-latest", "other")
	if code != 2 || !strings.Contains(out, "give at most one path") {
		t.Fatalf("exit %d: %s", code, out)
	}
}
