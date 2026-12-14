// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadcmd

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/loadtest"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/serve"
)

// agentServer is the server of the tool with "concierge" beside the mock, on loopback.
func agentServer(t *testing.T, token string) *serve.Listener {
	t.Helper()
	srv, _, err := newServer(nil, server.AgentSpec{ID: "concierge", Version: "1", Display: "Concierge", Agent: mockagent.Agent{}})
	if err != nil {
		t.Fatal(err)
	}
	l, err := serve.Start(srv, serve.Config{
		HTTPAddr: "127.0.0.1:0", GRPCAddr: "127.0.0.1:0",
		Tokens: map[string]server.Principal{token: {ID: "par_x", Account: "acct_x", Display: "X"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close(); srv.Close() })
	return l
}

// A run without --agent is of the mock, and its run.json says so (Acceptance 4, 5).
func TestARunWithoutTheAgentFlagNamesTheMock(t *testing.T) {
	for _, args := range [][]string{with(), with("--agent", "mock")} {
		dir := t.TempDir()
		code, text := runTool(append(args, "--out", dir)...)
		r := oneRecord(t, dir)
		if !passOrIncomplete(code) || r.Load == nil || r.Load.Agent != "mock" {
			t.Fatalf("%v: exit %d, load %+v: %s", args, code, r.Load, text)
		}
		files, _ := filepath.Glob(filepath.Join(dir, "*", "run.json"))
		data, err := os.ReadFile(files[0])
		if err != nil || !strings.Contains(string(data), `"agent": "mock"`) {
			t.Errorf("run.json does not name the agent: %v\n%s", err, data)
		}
	}
}

// --agent chooses the agent the conversations are created with (Acceptance 5).
func TestTheAgentFlagChoosesTheAgentOfARun(t *testing.T) {
	l := agentServer(t, "agent-token-1")
	t.Setenv(tokenEnv, "agent-token-1")
	dir := t.TempDir()
	code, text := runTool(with("--transport", "ws", "--url", l.WebSocketURL, "--agent", "concierge", "--out", dir)...)
	r := oneRecord(t, dir)
	if !passOrIncomplete(code) || r.Error != "" || r.Load == nil || r.Load.Agent != "concierge" {
		t.Fatalf("exit %d, error %q, load %+v: %s", code, r.Error, r.Load, text)
	}
	if len(r.Metrics) != 1 || r.Metrics[0].Count != 60 || r.Metrics[0].Failures != 0 {
		t.Errorf("the run was not measured: %+v", r.Metrics)
	}
}

func TestTheAgentFlagIsCheckedAtStartup(t *testing.T) {
	for name, c := range map[string]struct {
		args []string
		want string
	}{
		"not a path segment":   {with("--agent", "x.json"), `robotelos-load: --agent "x.json" is not a usable agent name`},
		"empty":                {with("--agent", ""), `robotelos-load: --agent "" is not a usable agent name`},
		"no target":            {with("--agent", "concierge"), "agent concierge needs a target: use --url, or --targets with --target"},
		"no target with --out": {with("--agent", "concierge", "--out", t.TempDir()), "agent concierge needs a target: use --url, or --targets with --target"},
		"with a suite":         {[]string{"--suite", "smoke", "--out", t.TempDir(), "--agent", "concierge"}, "a suite takes the agent of its cases"},
		"mock with a suite":    {[]string{"--suite", "smoke", "--out", t.TempDir(), "--agent", "mock"}, "a suite takes the agent of its cases"},
	} {
		if code, text := runTool(c.args...); code != 2 || !strings.Contains(text, c.want) {
			t.Errorf("%s: exit %d, want 2 and %q: %s", name, code, c.want, text)
		}
	}
}

// The built-in suites name no agent, so every case is of the mock (Acceptance 1).
func TestTheBuiltInSuitesAreOfTheMock(t *testing.T) {
	for _, suite := range []string{"baseline", "smoke"} {
		cases, err := suiteCases(suite, 1, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cases {
			if c.p.agent != "" {
				t.Errorf("%s/%s: agent %q", suite, c.name, c.p.agent)
			}
		}
	}
}

// A case of a suite carries its agent into the scenario and the record.
func TestASuiteCaseCarriesItsAgent(t *testing.T) {
	l := agentServer(t, "agent-token-2")
	tg, _, err := openTarget("ws", l.WebSocketURL, "", "agent-token-2")
	if err != nil {
		t.Fatal(err)
	}
	cases := []suiteCase{
		{"fanout-concierge", "fanout", params{agent: "concierge", followers: 2, events: 4, warmup: 1, interval: 5 * time.Millisecond, drain: 2 * time.Second, seed: 1}},
		{"fanout-mock", "fanout", params{followers: 2, events: 4, warmup: 1, interval: 5 * time.Millisecond, drain: 2 * time.Second, seed: 1}},
	}
	out := t.TempDir()
	var stderr bytes.Buffer
	meta := suiteMeta{suite: "custom", transport: "ws", conn: connection{url: l.WebSocketURL, token: "agent-token-2"}, seed: 1, runs: 1, started: time.Now()}
	runSuite(context.Background(), tg, cases, meta, out, &stderr)
	got := map[string]string{}
	for _, r := range records(t, out) {
		if r.Error != "" || r.Load == nil {
			t.Fatalf("%s: %q %+v: %s", r.Case, r.Error, r.Load, stderr.String())
		}
		got[r.Case] = r.Load.Agent
	}
	if got["fanout-concierge"] != "concierge" || got["fanout-mock"] != "mock" {
		t.Errorf("agents %v: %s", got, stderr.String())
	}
}

func TestTheWarmUpIsOfTheAgentOfTheCase(t *testing.T) {
	if p := warmUpParams(params{agent: "concierge", followers: 100}); p.agent != "concierge" || p.followers != 2 {
		t.Errorf("%+v", p)
	}
}

// agentBaseline writes the baseline of a case of the agent where accepting would put it.
func (s *judgeStack) agentBaseline(t *testing.T, suite, caseName string, load loadtest.Load, most float64) {
	t.Helper()
	b := loadtest.Baseline{Environment: "lab", Load: &load, Queries: map[string]loadtest.QueryBaseline{"events": {
		Hash: s.set.Queries[0].Hash(), Series: map[string]loadtest.BaselineStats{"": {Median: most, Min: most, Max: most, N: 6}},
	}}}
	id := loadtest.BaselineID{Environment: "lab", Suite: suite, Case: caseName, Agent: load.Agent}
	if _, err := loadtest.WriteBaselines(s.stress, map[loadtest.BaselineID]loadtest.Baseline{id: b}); err != nil {
		t.Fatal(err)
	}
}

// A judged run is compared only with the baseline of its own agent (Acceptance 6).
func TestAJudgedRunIsComparedOnlyWithTheBaselineOfItsAgent(t *testing.T) {
	s := newJudgeStack(t)
	l := agentServer(t, "judge-test-token")
	targetsFile(t, "targets:\n  lab:\n    environment: lab\n    url: "+l.WebSocketURL+"\n    disposable: true\n    grafana:\n      url: "+s.url+"\n")
	s.baseline(t, "fanout", "fanout", smallLoad, 5) // of the mock
	concierge := smallLoad
	concierge.Agent = "concierge"

	reasons := func(args ...string) (loadtest.RunRecord, string) {
		out := t.TempDir()
		code, text := s.run(context.Background(), &fakeClock{t: epoch}, out, args...)
		r := oneRecord(t, out)
		if r.Error != "" {
			t.Fatalf("exit %d, %q: %s", code, r.Error, text)
		}
		return r, strings.Join(r.Reasons, "\n")
	}
	r, why := reasons(with("--agent", "concierge")...)
	if r.Load.Agent != "concierge" || r.Verdict != loadtest.VerdictIncomplete || !strings.Contains(why, "no baseline for agent concierge in environment lab") {
		t.Errorf("against the mock's baseline: %s %v", r.Verdict, r.Reasons)
	}

	s.agentBaseline(t, "fanout", "fanout", concierge, 5)
	if r, _ := reasons(with("--agent", "concierge")...); len(r.Queries) != 1 || r.Queries[0].Baseline == nil {
		t.Errorf("not compared with its own baseline: %+v", r.Queries)
	}

	s.baseline(t, "fanout", "fanout", concierge, 5) // the mock's file states another agent
	if r, why := reasons(smallRun...); r.Verdict != loadtest.VerdictIncomplete || !strings.Contains(why, "not compared: the baseline is of agent concierge, the run of mock") {
		t.Errorf("a file of another agent: %s %v", r.Verdict, r.Reasons)
	}
}

// The record of a run states its load with the agent, as accepting needs it.
func TestTheRecordedLoadNamesTheAgent(t *testing.T) {
	r := newRecord(recordInfo{suite: "s", scenario: "fanout", transport: "pipe", agent: ""}, "id", time.Now())
	data, err := json.Marshal(r.Load)
	if err != nil || r.Load.Agent != "mock" || !strings.Contains(string(data), `"agent":"mock"`) {
		t.Errorf("%s %v", data, err)
	}
	if r := newRecord(recordInfo{suite: "s", scenario: "fanout", agent: "concierge"}, "id", time.Now()); r.Load.Agent != "concierge" {
		t.Errorf("%+v", r.Load)
	}
}

// A run of an agent the server does not have fails with a record that names the agent, and it
// does not fall back to the mock (Acceptance 3).
func TestARunOfAnAgentTheServerDoesNotHaveFails(t *testing.T) {
	l := startServer(t, "agent-token-3") // the mock only
	t.Setenv(tokenEnv, "agent-token-3")
	dir := t.TempDir()
	code, text := runTool(with("--transport", "ws", "--url", l.WebSocketURL, "--agent", "concierge", "--out", dir)...)
	r := oneRecord(t, dir)
	if code != loadtest.ExitTechnicalError || !strings.Contains(r.Error, `agent "concierge"`) || !strings.Contains(r.Error, "did not fall back to mock") || r.Load.Agent != "concierge" {
		t.Errorf("exit %d, error %q, load %+v: %s", code, r.Error, r.Load, text)
	}
}
