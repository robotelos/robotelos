// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/pflag"

	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport/websocket"
)

const hint = "Run 'robotelos-e2e --help' for usage.\n"

// startTarget serves the mock agent over WebSocket and accepts the token "secret-token".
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
	ts := httptest.NewServer(websocket.Handler(srv, auth))
	t.Cleanup(ts.Close)
	return "ws" + strings.TrimPrefix(ts.URL, "http")
}

// specDir writes one spec that passes unless the agent says never. The mock agent echoes with
// "You said", so never="You said" makes it fail.
func specDir(t *testing.T, never string) string {
	t.Helper()
	dir := t.TempDir()
	body := `{"id":"echo","version":1,"use_case":"echo","goal":"g","persona":{"name":"P"},
	  "start":{"say":"hello","intent":"chat"},
	  "success_criteria":[{"kind":"agent_messages_at_least","n":1},{"kind":"agent_never_said","value":"` + never + `"}],
	  "stop_conditions":{"max_turns":1,"max_seconds":10}}`
	if err := os.WriteFile(filepath.Join(dir, "echo.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func runCLI(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errb bytes.Buffer
	code = run(context.Background(), args, &out, &errb)
	return code, out.String(), errb.String()
}

func TestTheFlagsAreTheLongFlagsOfTheLegacyRunnerWithTheirDefaults(t *testing.T) {
	want := map[string]string{
		"url": "", "transport": "", "token-env": "ROBOTELOS_E2E_TOKEN", "agent": "", "specs": "",
		"catalog": "", "catalog-root": ".", "tier": "", "profile": "", "environment": "local",
		"k": "1", "quiet": "0s", "parallel": "1", "out": "", "baseline": "", "store": "", "suite": "",
		"baseline-latest": "false", "tol-failed": "0", "tol-errors": "0", "tol-unrunnable": "0",
		"tol-incomplete": "0", "tol-latency-pct": "0", "tol-stage-pct": "0", "budgets": "",
		"inspect-url": "", "effects-url": "", "channel": "text", "caller-url": "",
		"caller-token-env": "ROBOTELOS_E2E_CALLER_TOKEN", "voice-robotelos-url": "", "language": "",
		"listen": "0s", "first-wait": "0s", "evidence": "", "sweep": "false", "job-dir": "",
		"sweep-out": "", "user-model": "", "user-model-url": "", "user-seed": "0", "user-budget": "0",
		"user-prompt-file": "", "user-temperature": "0", "persona": "", "account": "",
		"judge-model": "", "judge-model-url": "",
	}
	if len(want) != 48 {
		t.Fatalf("the expected list has %d flags, want 48", len(want))
	}
	got := map[string]string{}
	newCommand().Flags().VisitAll(func(f *pflag.Flag) {
		got[f.Name] = f.DefValue
		if f.Shorthand != "" {
			t.Errorf("--%s has the shorthand -%s; every flag is long only", f.Name, f.Shorthand)
		}
	})
	for _, name := range []string{"config", "discovery-url", "env", "version"} {
		if _, ok := got[name]; ok {
			t.Errorf("--%s is a flag of robotelos test run or of other tools, not of robotelos-e2e", name)
		}
	}
	if !maps.Equal(got, want) {
		t.Errorf("flags differ:\n got %v\nwant %v", slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(want)))
		for name, def := range want {
			if g, ok := got[name]; ok && g != def {
				t.Errorf("--%s defaults to %q, want %q", name, g, def)
			}
		}
	}
}

func TestHelpExitsZeroOnStandardOutput(t *testing.T) {
	for _, arg := range []string{"-h", "--help"} {
		code, out, errOut := runCLI(t, arg)
		if code != 0 || errOut != "" || !strings.Contains(out, "--url") || !strings.Contains(out, "Exit codes") {
			t.Errorf("%s: exit %d, stderr %q, stdout:\n%s", arg, code, errOut, out)
		}
	}
}

func TestUsageMistakesExitTwoWithOneMessageAndTheHint(t *testing.T) {
	url := startTarget(t)
	dir := specDir(t, "zzz")
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	ok := []string{"--url", url, "--transport", "ws", "--agent", "mock", "--specs", dir}
	for _, tc := range []struct {
		name string
		args []string
		says string
	}{
		{"unknown flag", append(slices.Clone(ok), "--bogus"), "unknown flag: --bogus"},
		{"single dash", []string{"-url", url, "--agent", "mock", "--specs", dir}, "unknown shorthand flag"},
		{"bad number", append(slices.Clone(ok), "--k", "many"), `invalid argument "many"`},
		{"trailing positional", append(slices.Clone(ok), "extra"), `unexpected argument "extra"`},
		{"positional mid-line", []string{"--url", url, "stray", "--agent", "mock", "--specs", dir}, `unexpected argument "stray"`},
		{"no url", []string{"--agent", "mock", "--specs", dir}, "--url and --agent are required"},
		{"no agent", []string{"--url", url, "--specs", dir}, "--url and --agent are required"},
	} {
		code, out, errOut := runCLI(t, tc.args...)
		if code != 2 {
			t.Errorf("%s: exit %d, want 2:\n%s%s", tc.name, code, out, errOut)
			continue
		}
		if strings.Count(errOut, "robotelos-e2e: ") != 1 || !strings.Contains(errOut, tc.says) || !strings.HasSuffix(errOut, hint) || strings.Count(errOut, hint) != 1 {
			t.Errorf("%s: want one message with %q and the hint, stderr:\n%s", tc.name, tc.says, errOut)
		}
		if out != "" {
			t.Errorf("%s: nothing belongs on stdout, got:\n%s", tc.name, out)
		}
	}
}

func TestRunsAgainstATargetKeepTheLegacyExitCodes(t *testing.T) {
	url := startTarget(t)
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	t.Setenv("EMPTY_TOKEN", "")
	common := []string{"--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms"}
	pass, fail := specDir(t, "zzz"), specDir(t, "You said")
	base := filepath.Join(t.TempDir(), "base.json")

	code, out, errOut := runCLI(t, append(slices.Clone(common), "--specs", pass, "--out", base)...)
	if code != 0 || errOut != "" || !strings.Contains(out, "1 of 1") {
		t.Fatalf("a passing spec: exit %d, stderr %q:\n%s", code, errOut, out)
	}
	if strings.Contains(out, "secret-token") {
		t.Error("the token must never be printed")
	}

	code, out, errOut = runCLI(t, append(slices.Clone(common), "--specs", fail)...)
	if code != 1 || errOut != "" || !strings.Contains(out, "FAIL") {
		t.Errorf("a failing spec: exit %d, want 1 with nothing on stderr; stderr %q:\n%s", code, errOut, out)
	}

	code, out, _ = runCLI(t, append(slices.Clone(common), "--specs", fail, "--baseline", base)...)
	if code != 1 || !strings.Contains(out, "REGRESSION") {
		t.Errorf("a regression against the baseline: exit %d, want 1:\n%s", code, out)
	}

	code, _, errOut = runCLI(t, append(slices.Clone(common), "--specs", pass, "--token-env", "EMPTY_TOKEN")...)
	if code != 2 || !strings.Contains(errOut, "EMPTY_TOKEN holds no token") || !strings.HasSuffix(errOut, hint) {
		t.Errorf("no token: exit %d, want 2; stderr:\n%s", code, errOut)
	}

	code, out, errOut = runCLI(t, append(slices.Clone(common), "--specs", "nope", "--specs", pass)...)
	if code != 0 {
		t.Errorf("a repeated flag: the last one wins, exit %d, stderr %q:\n%s", code, errOut, out)
	}
}

func TestAnUnreachableTargetExitsOne(t *testing.T) {
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	ts := httptest.NewServer(http.NotFoundHandler())
	url := "ws" + strings.TrimPrefix(ts.URL, "http") + "/v1/ws"
	ts.Close() // nothing listens on the address any more

	code, out, errOut := runCLI(t, "--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms", "--specs", specDir(t, "zzz"))
	if code != 1 {
		t.Errorf("a run that could not be made is 1 under the legacy codes, got %d; stderr %q:\n%s", code, errOut, out)
	}
}

func TestTelephonySubcommandPreservesLegacyStatusCodes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "evidence.json")
	write := func(report string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(report), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"version":1,"profile":"sip-lab","checks":{"before-human-a-to-b":true,"before-human-b-to-a":true,"during-human-a-to-b":true,"during-human-b-to-a":true,"assistant-to-a":true,"assistant-to-b":true,"after-human-a-to-b":true,"after-human-b-to-a":true,"assistant-resource-removed":true}}`)
	if code, out, stderr := runCLI(t, "telephony", path); code != 0 || !strings.Contains(out, `"passed":true`) || stderr != "" {
		t.Fatalf("passing report: exit %d, out %q, stderr %q", code, out, stderr)
	}
	write(`{"version":1,"profile":"sip-lab","checks":{"after-human-a-to-b":false}}`)
	if code, out, stderr := runCLI(t, "telephony", path); code != 1 || !strings.Contains(out, `"failed":["after-human-a-to-b"]`) || stderr != "" {
		t.Fatalf("failing report: exit %d, out %q, stderr %q", code, out, stderr)
	}
}
