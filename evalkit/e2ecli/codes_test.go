// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/spf13/pflag"

	"github.com/robotelos/robotelos/evalkit/e2e"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport/websocket"
)

func TestExitCodeDecidesTheStatusOfARunByThePolicy(t *testing.T) {
	type in struct {
		m                           e2e.Metrics
		baseline, regressed, budget bool
		cancelled                   bool
	}
	tests := []struct {
		name         string
		in           in
		legacy, want int
	}{
		{"all pass", in{}, 0, 0},
		{"failed only", in{m: e2e.Metrics{Failed: 1}}, 1, 1},
		{"incomplete only", in{m: e2e.Metrics{Incomplete: 1}}, 1, 3},
		{"unrunnable only", in{m: e2e.Metrics{Unrunnable: 1}}, 1, 3},
		{"error only", in{m: e2e.Metrics{Errors: 1}}, 1, 4},
		{"failed and incomplete", in{m: e2e.Metrics{Failed: 1, Incomplete: 1}}, 1, 1},
		{"failed and error", in{m: e2e.Metrics{Failed: 1, Errors: 1}}, 1, 1},
		{"error and incomplete", in{m: e2e.Metrics{Errors: 1, Incomplete: 1}}, 1, 4},
		{"budget", in{budget: true}, 1, 1},
		{"budget and error", in{m: e2e.Metrics{Errors: 1}, budget: true}, 1, 1},
		{"baseline, no regression, failures inside the tolerance", in{m: e2e.Metrics{Failed: 2, Errors: 1}, baseline: true}, 0, 0},
		{"baseline, regression", in{m: e2e.Metrics{Failed: 2}, baseline: true, regressed: true}, 1, 1},
		{"baseline, no regression, budget", in{baseline: true, budget: true}, 1, 1},
		{"cancelled with no metrics", in{cancelled: true}, 0, 5},
		{"cancelled beats failed", in{m: e2e.Metrics{Failed: 1}, cancelled: true}, 1, 5},
		{"unknown only", in{m: e2e.Metrics{Unknown: 1, Errors: 1}}, 1, 4},
		{"unknown with a baseline and no regression is forced to the error code, never a pass", in{m: e2e.Metrics{Unknown: 1, Errors: 1}, baseline: true}, 1, 4},
		{"unknown, failures inside the tolerance and a baseline", in{m: e2e.Metrics{Unknown: 1, Errors: 1, Failed: 1}, baseline: true}, 1, 4},
		{"unknown with a regression is a failure", in{m: e2e.Metrics{Unknown: 1, Errors: 1}, baseline: true, regressed: true}, 1, 1},
		{"unknown and a failure without a baseline is a failure", in{m: e2e.Metrics{Unknown: 1, Errors: 1, Failed: 1}}, 1, 1},
		{"cancelled beats unknown", in{m: e2e.Metrics{Unknown: 1, Errors: 1}, cancelled: true}, 1, 5},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := exitCode(LegacyCodes, tc.in.m, tc.in.baseline, tc.in.regressed, tc.in.budget, tc.in.cancelled); got != tc.legacy {
				t.Errorf("legacy: got %d, want %d", got, tc.legacy)
			}
			if got := exitCode(TestCodes, tc.in.m, tc.in.baseline, tc.in.regressed, tc.in.budget, tc.in.cancelled); got != tc.want {
				t.Errorf("test codes: got %d, want %d", got, tc.want)
			}
		})
	}
}

func TestARunWhoseContextIsCancelledExitsCancelledUnderTestCodes(t *testing.T) {
	url := startTarget(t)
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	args := []string{"--url", url, "--transport", "ws", "--agent", "mock", "--specs", specDir(t, "zzz")}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out, errb bytes.Buffer
	if code := Run(ctx, args, &out, &errb, Config{Name: "robotelos test run", Codes: TestCodes}); code != 5 {
		t.Errorf("test codes: exit %d, want 5\n%s%s", code, out.String(), errb.String())
	}
	out.Reset()
	errb.Reset()
	if code := Run(ctx, args, &out, &errb, Config{Name: "robotelos-e2e", Codes: LegacyCodes}); code != 0 {
		t.Errorf("legacy: exit %d, want 0 as before\n%s%s", code, out.String(), errb.String())
	}
}

// cancelOnConnect is a target that cancels the run's context when the runner first connects.
func cancelOnConnect(t *testing.T, cancel context.CancelFunc) string {
	t.Helper()
	srv, err := server.New(server.Config{
		MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1,
		Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	auth := func(*http.Request) (server.Principal, bool) {
		cancel()
		return server.Principal{ID: "par_e2e", Account: "acct_e2e", Display: "E2E", Via: server.ViaDirect}, true
	}
	ts := httptest.NewServer(websocket.Handler(srv, auth))
	t.Cleanup(ts.Close)
	return "ws" + strings.TrimPrefix(ts.URL, "http")
}

func TestACancelledRunExitsCancelledEvenWhereKeepingItsReportFails(t *testing.T) {
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	url := cancelOnConnect(t, cancel)
	store := t.TempDir()
	args := []string{"--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms", "--specs", specDir(t, "zzz"), "--store", store, "--suite", "s"}
	var out, errb bytes.Buffer
	if code := Run(ctx, args, &out, &errb, Config{Name: "robotelos test run", Codes: TestCodes}); code != 5 {
		t.Errorf("cancelled during the run, store.Put fails: exit %d, want 5\n%s%s", code, out.String(), errb.String())
	}

	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	url2 := cancelOnConnect(t, cancel2)
	args[1] = url2
	if code := Run(ctx2, args, &out, &errb, Config{Name: "robotelos-e2e", Codes: LegacyCodes}); code != 2 {
		t.Errorf("legacy keeps exit 2 for a failed keep: %d", code)
	}
}

func TestACancelledRunExitsCancelledWhereReadingTheLatestReportFails(t *testing.T) {
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	args := []string{"--url", "ws://127.0.0.1:1/v1/ws", "--agent", "mock", "--specs", specDir(t, "zzz"), "--store", t.TempDir(), "--suite", "s", "--baseline-latest"}
	var out, errb bytes.Buffer
	if code := Run(ctx, args, &out, &errb, Config{Name: "robotelos test run", Codes: TestCodes}); code != 5 {
		t.Errorf("test codes: exit %d, want 5\n%s%s", code, out.String(), errb.String())
	}
	if code := Run(ctx, args, &out, &errb, Config{Name: "robotelos-e2e", Codes: LegacyCodes}); code != 2 {
		t.Errorf("legacy: exit %d, want 2 as before", code)
	}
}

func TestRunFlagsThatTakeNoValue(t *testing.T) {
	flags := pflag.NewFlagSet("test", pflag.ContinueOnError)
	ConfigureRun(flags, Config{})
	for _, name := range []string{"sweep", "baseline-latest"} {
		if f := flags.Lookup(name); f == nil || f.NoOptDefVal != "true" {
			t.Errorf("%q must be a boolean flag", name)
		}
	}
	if flags.Lookup("url").NoOptDefVal != "" {
		t.Error("url takes a value")
	}
}
