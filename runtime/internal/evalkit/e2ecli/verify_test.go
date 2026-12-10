// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport/websocket"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/reportstore"
)

// startStating is a target that serves the discovery document with the given statement. It
// returns the ws address of the target and its HTTP base.
func startStating(t *testing.T, environment, effects string) (wsURL, base string) {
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
		return server.Principal{ID: "par_e2e", Account: "acct_e2e", Display: "E2E"}, true
	}
	mux := http.NewServeMux()
	mux.Handle("/v1/ws", websocket.Handler(srv, auth))
	mux.HandleFunc("GET "+protocol.DiscoveryPath, func(w http.ResponseWriter, r *http.Request) {
		ws := "ws://" + r.Host + "/v1/ws"
		_ = json.NewEncoder(w).Encode(protocol.Discovery{
			ProtocolVersions: []string{protocol.Version},
			Transports:       []protocol.DiscoveredTransport{{Transport: "ws", URL: ws}, {Transport: "sse", URL: "http://" + r.Host}},
			Environment:      environment, EffectsMode: effects,
		})
	})
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return "ws" + strings.TrimPrefix(ts.URL, "http") + "/v1/ws", ts.URL
}

func execVerified(t *testing.T, args ...string) (int, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := Run(context.Background(), args, &out, &errb, Config{Name: "robotelos test run", Codes: TestCodes, VerifyTarget: true})
	return code, out.String() + errb.String()
}

func verifiedArgs(t *testing.T, url string, more ...string) []string {
	t.Helper()
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	return append([]string{"--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms", "--specs", specDir(t, "zzz")}, more...)
}

func TestTheDiscoveryBaseIsDerivedFromTheTargetsAddress(t *testing.T) {
	cases := []struct {
		name, url, discoveryURL, want string
		ok                            bool
	}{
		{"ws with /v1/ws", "ws://h:8080/v1/ws", "", "http://h:8080", true},
		{"wss with a prefix", "wss://h/gw/v1/ws", "", "https://h/gw", true},
		{"http base", "http://h:9/p", "", "http://h:9/p", true},
		{"https base, trailing slash", "https://h/", "", "https://h", true},
		{"ws without /v1/ws", "ws://h/other", "", "http://h/other", true},
		{"/v1/ws only stripped at the end", "ws://h/v1/ws/x", "", "http://h/v1/ws/x", true},
		{"grpc without a discovery url", "127.0.0.1:50051", "", "", false},
		{"grpc with a discovery url", "127.0.0.1:50051", "http://h:8080/", "http://h:8080", true},
		{"ws with a discovery url", "ws://h/v1/ws", "https://other/p", "https://other/p", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := discoveryBase(tc.url, tc.discoveryURL)
			if got != tc.want || ok != tc.ok {
				t.Errorf("discoveryBase(%q, %q) = %q, %v; want %q, %v", tc.url, tc.discoveryURL, got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestATargetThatStatesNothingIsProductionAndNothingRuns(t *testing.T) {
	url, _ := startStating(t, "", "")
	code, out := execVerified(t, verifiedArgs(t, url)...)
	if code != 2 || !strings.Contains(out, "does not state its environment") || strings.Contains(out, "1 of 1") {
		t.Fatalf("exit %d, want 2 and no run:\n%s", code, out)
	}
}

func TestATargetThatCannotBeAskedIsAnErrorAndNothingRuns(t *testing.T) {
	code, out := execVerified(t, verifiedArgs(t, "ws://127.0.0.1:1/v1/ws")...)
	if code != 4 || strings.Contains(out, "1 of 1") {
		t.Fatalf("exit %d, want 4:\n%s", code, out)
	}
}

func TestAGrpcTargetWithoutADiscoveryUrlCannotBeVerified(t *testing.T) {
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	code, out := execVerified(t, "--url", "127.0.0.1:1", "--transport", "grpc", "--agent", "mock", "--specs", specDir(t, "zzz"))
	if code != 2 || !strings.Contains(out, "--discovery-url") {
		t.Fatalf("exit %d, want 2 naming --discovery-url:\n%s", code, out)
	}
}

func TestATargetThatStatesLocalSandboxRunsWithoutAnExpectation(t *testing.T) {
	url, _ := startStating(t, protocol.EnvironmentLocal, protocol.EffectsSandbox)
	code, out := execVerified(t, verifiedArgs(t, url, "--k", "2")...)
	if code != 0 || !strings.Contains(out, "target states environment local, effects sandbox") || !strings.Contains(out, "k=2") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
}

func TestTheExpectationMustMatchWhatTheTargetStates(t *testing.T) {
	cases := []struct {
		name, states string
		args         []string
		want         int
		say          string
	}{
		{"dev against an explicit prod", protocol.EnvironmentDev, []string{"--environment", "prod"}, 2, "prod"},
		{"stg against an explicit dev", protocol.EnvironmentStg, []string{"--environment", "dev"}, 2, "stg"},
		{"dev against an explicit dev", protocol.EnvironmentDev, []string{"--environment", "dev"}, 0, "environment dev"},
		{"dev without an expectation", protocol.EnvironmentDev, nil, 0, "environment dev"},
		{"prod is not run", protocol.EnvironmentProd, nil, 2, "prod-safe"},
		{"prod, expected prod", protocol.EnvironmentProd, []string{"--environment", "prod"}, 2, "prod-safe"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			url, _ := startStating(t, tc.states, protocol.EffectsSandbox)
			code, out := execVerified(t, verifiedArgs(t, url, tc.args...)...)
			if code != tc.want || !strings.Contains(out, tc.say) {
				t.Fatalf("exit %d, want %d with %q:\n%s", code, tc.want, tc.say, out)
			}
			if tc.want == 2 && strings.Contains(out, "1 of 1") {
				t.Errorf("a refused run must not start:\n%s", out)
			}
		})
	}
}

func TestRealEffectsAllowOneRunPerSpec(t *testing.T) {
	url, _ := startStating(t, protocol.EnvironmentDev, "")
	if code, out := execVerified(t, verifiedArgs(t, url, "--k", "2")...); code != 2 || !strings.Contains(out, "one run per spec") || !strings.Contains(out, "not stated (treated as real)") {
		t.Fatalf("no effects mode counts as real, k=2: exit %d\n%s", code, out)
	}
	if code, out := execVerified(t, verifiedArgs(t, url, "--k", "1")...); code != 0 || !strings.Contains(out, "not stated (treated as real)") {
		t.Fatalf("no effects mode, k=1 runs: exit %d\n%s", code, out)
	}
	realTarget, _ := startStating(t, protocol.EnvironmentLocal, protocol.EffectsReal)
	if code, out := execVerified(t, verifiedArgs(t, realTarget, "--sweep")...); code != 2 || !strings.Contains(out, "one run per spec") {
		t.Fatalf("real with --sweep: exit %d\n%s", code, out)
	}
	sandbox, _ := startStating(t, protocol.EnvironmentLocal, protocol.EffectsSandbox)
	if code, out := execVerified(t, verifiedArgs(t, sandbox, "--k", "2")...); code != 0 {
		t.Fatalf("sandbox allows k=2: exit %d\n%s", code, out)
	}
}

func TestADiscoveryUrlIsBelievedOnlyIfItDescribesTheTarget(t *testing.T) {
	url, base := startStating(t, protocol.EnvironmentLocal, protocol.EffectsSandbox)
	_, otherBase := startStating(t, protocol.EnvironmentLocal, protocol.EffectsSandbox)
	code, out := execVerified(t, verifiedArgs(t, url, "--discovery-url", otherBase)...)
	if code != 2 || !strings.Contains(out, "does not describe the target") || strings.Contains(out, "1 of 1") {
		t.Fatalf("a document of another server: exit %d\n%s", code, out)
	}
	if code, out = execVerified(t, verifiedArgs(t, url, "--discovery-url", base)...); code != 0 {
		t.Fatalf("the target's own document: exit %d\n%s", code, out)
	}
}

func TestTheBaselineIsFiledUnderTheEnvironmentTheTargetStates(t *testing.T) {
	url, _ := startStating(t, protocol.EnvironmentDev, protocol.EffectsSandbox)
	dir, outFile := t.TempDir(), filepath.Join(t.TempDir(), "r.json")
	code, out := execVerified(t, verifiedArgs(t, url, "--store", dir, "--suite", "s", "--out", outFile)...)
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	st, err := reportstore.NewFile(dir, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	_, raw, err := st.Latest(context.Background(), reportstore.Key{Suite: "s", Profile: "none-dev", Channel: "text"})
	if err != nil {
		t.Fatalf("the report is stored under the stated environment: %v", err)
	}
	rep, err := e2e.DecodeReport(raw)
	if err != nil || rep.Environment != "dev" {
		t.Fatalf("stored environment %q (%v), want dev", rep.Environment, err)
	}
	b, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatal(err)
	}
	if rep, err = e2e.DecodeReport(b); err != nil || rep.Environment != "dev" {
		t.Fatalf("written environment %q (%v), want dev", rep.Environment, err)
	}
}

func TestRobotelosE2eDoesNotAskTheTarget(t *testing.T) {
	url, _ := startStating(t, "", "")
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	code, out := exec(t, "--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms", "--specs", specDir(t, "zzz"), "--k", "2")
	if code != 0 || strings.Contains(out, "target states") {
		t.Fatalf("legacy exit %d:\n%s", code, out)
	}
	if code, out = exec(t, "--url", url, "--discovery-url", "http://x"); code != 2 || !strings.Contains(out, "unknown flag: --discovery-url") {
		t.Errorf("the legacy flag set has no --discovery-url: exit %d\n%s", code, out)
	}
}

func TestTheBudgetOfTheStatedEnvironmentAppliesNotTheTypedOne(t *testing.T) {
	url, _ := startStating(t, protocol.EnvironmentDev, protocol.EffectsSandbox)
	file := filepath.Join(t.TempDir(), "budgets.json")
	// The spec fails, so a pass-rate floor is over for local; dev has only a ceiling the run keeps.
	body := `{"environments":{"local":{"min_pass_rate":1},"dev":{"reply_p95_ms":600000}}}`
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	_, out := execVerified(t, "--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms", "--specs", specDir(t, "You said"), "--budgets", file)
	if !strings.Contains(out, "within the budget of dev") || strings.Contains(out, "BUDGET (local)") || strings.Contains(out, "of local") {
		t.Fatalf("the budget of dev applies:\n%s", out)
	}
}
