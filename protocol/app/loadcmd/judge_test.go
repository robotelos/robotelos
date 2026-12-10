// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadcmd

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/loadtest"
	"github.com/robotelos/robotelos/protocol/server/serve"
)

const e = 15 * time.Second

var epoch = time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)

// fakeClock moves only when something sleeps.
type fakeClock struct {
	t      time.Time
	sleeps []time.Time
	onWait func(n int) // called before the n-th sleep, from 1
	onNow  func()
}

func (c *fakeClock) clock() clock {
	return clock{
		now: func() time.Time {
			if c.onNow != nil {
				c.onNow()
			}
			return c.t
		},
		sleep: func(ctx context.Context, until time.Time) error {
			c.sleeps = append(c.sleeps, until)
			if c.onWait != nil {
				c.onWait(len(c.sleeps))
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			c.t = until
			return nil
		},
	}
}

// judgeStack is a Grafana whose Prometheus answers every query with one series of value 5, unless
// values says otherwise, and a stress directory with one count query.
type judgeStack struct {
	url, stress string
	set         loadtest.QuerySet
	listStatus  int
	mu          sync.Mutex
	asked       []string // time and expression
	// values are the answers in turn, by the start of an expression: a number, "" for no series,
	// "error" or "unreachable".
	values  map[string][]string
	sources string // the list of datasources
	server  *serve.Listener
}

// answer writes the next answer to an expression.
func (s *judgeStack) answer(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query().Get("query")
	name, _, _ := strings.Cut(query, "[")
	value := "5"
	s.mu.Lock()
	s.asked = append(s.asked, r.URL.Query().Get("time")+" "+query)
	if next := s.values[name]; len(next) > 0 {
		value, s.values[name] = next[0], next[1:]
	}
	s.mu.Unlock()
	switch value {
	case "unreachable":
		w.WriteHeader(http.StatusBadGateway)
	case "error":
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"status":"error","errorType":"bad_data","error":"boom"}`)
	case "":
		_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"vector","result":[]}}`)
	default:
		_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"vector","result":[{"metric":{},"value":[1,"`+value+`"]}]}}`)
	}
}

func newJudgeStack(t *testing.T) *judgeStack {
	t.Helper()
	s := &judgeStack{stress: t.TempDir(), listStatus: http.StatusOK, sources: `[{"uid":"p","type":"prometheus"}]`}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/annotations":
		case "/api/datasources":
			w.WriteHeader(s.listStatus)
			_, _ = io.WriteString(w, s.sources)
		default:
			s.answer(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	s.url = srv.URL
	queries := `{"export_interval_ns":15000000000,"queries":[{"name":"events","expr":"c[$__range]","kind":"count","suites":["fanout","smoke"]}]}`
	if err := os.WriteFile(filepath.Join(s.stress, "queries.json"), []byte(queries), 0o600); err != nil {
		t.Fatal(err)
	}
	var err error
	if s.set, err = loadtest.LoadQueries([]byte(queries)); err != nil {
		t.Fatal(err)
	}
	l := startServer(t, "judge-test-token")
	s.server = l
	t.Setenv(tokenEnv, "judge-test-token")
	targetsFile(t, "targets:\n  lab:\n    environment: lab\n    url: "+l.WebSocketURL+"\n    disposable: true\n    grafana:\n      url: "+s.url+"\n")
	return s
}

// The loads of the runs the tests make.
var (
	smallLoad       = fanoutLoad("3", "20", "2ms", 3, 1)
	smokeFanoutLoad = fanoutLoad("2", "8", "100ms", 2, 3)
	smokeIdleLoad   = loadtest.Load{Scenario: "idle", Params: map[string]string{"connections": "3", "hold": "20ms"}, Runs: 3, Transport: "ws", Agent: "mock"}
)

func fanoutLoad(followers, events, interval string, warmup, runs int) loadtest.Load {
	return loadtest.Load{Scenario: "fanout", Params: map[string]string{"followers": followers, "events": events, "interval": interval}, Warmup: warmup, Runs: runs, Transport: "ws", Agent: "mock"}
}

func (s *judgeStack) baseline(t *testing.T, suite, caseName string, load loadtest.Load, most float64) {
	t.Helper()
	b := loadtest.Baseline{Environment: "lab", Load: &load, Queries: map[string]loadtest.QueryBaseline{"events": {
		Hash: s.set.Queries[0].Hash(), Series: map[string]loadtest.BaselineStats{"": {Median: most, Min: most, Max: most, N: 6}},
	}}}
	data, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(s.stress, "baselines", "lab", suite)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, caseName+".json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (s *judgeStack) run(ctx context.Context, c *fakeClock, out string, args ...string) (int, string) {
	var stdout, stderr bytes.Buffer
	args = append(args, "--judge", "--target", "lab", "--transport", "ws", "--out", out, "--stress-dir", s.stress)
	code := runWith(ctx, c.clock(), args, &stdout, &stderr)
	return code, stderr.String()
}

func TestJudgeSaysWhatItNeeds(t *testing.T) {
	s := newJudgeStack(t)
	l := startServer(t, "judge-test-token")
	all := []string{"--judge", "--transport", "ws", "--url", l.WebSocketURL, "--out", t.TempDir(), "--grafana-url", s.url, "--environment", "lab", "--stress-dir", s.stress}
	without := func(flag string) []string {
		var out []string
		for i := 0; i < len(all); i++ {
			if all[i] == flag {
				i++
				continue
			}
			out = append(out, all[i])
		}
		return out
	}
	for _, flag := range []string{"--url", "--out", "--grafana-url", "--environment"} {
		if code, text := runTool(append(without(flag), smallRun...)...); code != 2 || !strings.Contains(text, "--judge needs "+flag) {
			t.Errorf("without %s: exit %d: %s", flag, code, text)
		}
	}
	if code, text := runTool(append(without("--stress-dir"), smallRun...)...); code != 2 || !strings.Contains(text, "queries.json") {
		t.Errorf("no queries: exit %d: %s", code, text)
	}
	if code, text := runTool(with("--stress-dir", s.stress)...); code != 2 || !strings.Contains(text, "robotelos-load: --stress-dir belongs to --judge") {
		t.Errorf("--stress-dir alone: exit %d: %s", code, text)
	}
}

func TestAJudgedRunWithoutABaselineIsINCOMPLETEAndRecordsItsWindow(t *testing.T) {
	s := newJudgeStack(t)
	c := &fakeClock{t: epoch}
	out := t.TempDir()
	code, text := s.run(context.Background(), c, out, smallRun...)
	r := oneRecord(t, out)
	if code != 3 || r.Verdict != loadtest.VerdictIncomplete || !strings.Contains(strings.Join(r.Reasons, "\n"), "no baseline for environment lab") {
		t.Fatalf("exit %d, %s %v: %s", code, r.Verdict, r.Reasons, text)
	}
	start := epoch.Add(2 * e) // the quiet pause after the warm-up
	want := loadtest.Window{Start: start, End: start.Add(time.Minute), Evaluate: start.Add(time.Minute + e), Range: 90 * time.Second}
	if r.Window == nil || *r.Window != want || !r.StartedAt.Equal(start) || r.Scenario != "fanout" {
		t.Fatalf("window %+v, started %s, scenario %q", r.Window, r.StartedAt, r.Scenario)
	}
	if len(c.sleeps) != 2 || !c.sleeps[1].Equal(want.Evaluate) {
		t.Errorf("sleeps %v", c.sleeps)
	}
	if len(s.asked) != 1 || !strings.HasSuffix(s.asked[0], ".000 c[90s]") {
		t.Errorf("asked %v", s.asked)
	}
	if len(r.Queries) != 1 || r.Queries[0].Value == nil || *r.Queries[0].Value != 5 || r.Queries[0].Hash != s.set.Queries[0].Hash() {
		t.Errorf("queries %+v", r.Queries)
	}
	if r.Load == nil || !reflect.DeepEqual(*r.Load, smallLoad) {
		t.Errorf("load %+v, want %+v", r.Load, smallLoad)
	}
	if _, ok := r.Params["warmup"]; ok {
		t.Errorf("the warm-up is in the params, which name the benchmark: %v", r.Params)
	}
}

func TestAJudgedSuiteComparesEachCaseWithItsBaselineAndKeepsThemApart(t *testing.T) {
	s := newJudgeStack(t)
	s.baseline(t, "smoke", "fanout-followers-2", smokeFanoutLoad, 4) // the run says 5
	s.baseline(t, "smoke", "idle-connections-3", smokeIdleLoad, 5)
	c := &fakeClock{t: epoch}
	out := t.TempDir()
	code, text := s.run(context.Background(), c, out, "--suite", "smoke", "--runs", "3")
	verdicts := map[string]loadtest.Verdict{}
	var windows []loadtest.Window
	for _, r := range records(t, out) {
		verdicts[r.Case] = r.Verdict
		windows = append(windows, *r.Window)
		want := map[string]loadtest.Load{"fanout-followers-2": smokeFanoutLoad, "idle-connections-3": smokeIdleLoad}
		if w, ok := want[r.Case]; ok && (r.Load == nil || !reflect.DeepEqual(*r.Load, w)) {
			t.Errorf("%s: load %+v, want %+v", r.Case, r.Load, w)
		}
	}
	if code != 1 || verdicts["fanout-followers-2"] != loadtest.VerdictFail || verdicts["many-conversations-2"] != loadtest.VerdictIncomplete {
		t.Fatalf("exit %d, %v: %s", code, verdicts, text)
	}
	if v := verdicts["idle-connections-3"]; v != loadtest.VerdictPass && v != loadtest.VerdictIncomplete {
		t.Errorf("idle: %s", v)
	}
	if len(windows) != 4 || len(c.sleeps) != 8 {
		t.Fatalf("%d windows, %d sleeps", len(windows), len(c.sleeps))
	}
	for _, a := range windows {
		for _, b := range windows {
			if b.Start.After(a.Start) && b.Start.Before(a.Evaluate.Add(2*e)) {
				t.Errorf("a case started too soon: %v after %v", b, a)
			}
		}
	}
}

func TestAJudgedRunWithoutAReachableBackendIsATechnicalError(t *testing.T) {
	s := newJudgeStack(t)
	s.listStatus = http.StatusInternalServerError
	out := t.TempDir()
	code, text := s.run(context.Background(), &fakeClock{t: epoch}, out, smallRun...)
	if r := oneRecord(t, out); code != 4 || r.Verdict != loadtest.VerdictTechnicalError || !r.Queries[0].Unreachable {
		t.Fatalf("exit %d, %s %v: %s", code, r.Verdict, r.Reasons, text)
	}
}

func TestACancelWhileWaitingLeavesNoCaseJudged(t *testing.T) {
	s := newJudgeStack(t)
	s.baseline(t, "smoke", "fanout-followers-2", smokeFanoutLoad, 5)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := &fakeClock{t: epoch, onWait: func(n int) {
		if n == 4 { // the quiet after the second case
			cancel()
		}
	}}
	out := t.TempDir()
	code, text := s.run(ctx, c, out, "--suite", "smoke", "--runs", "3")
	rs := records(t, out)
	if code != 5 || len(rs) != 2 {
		t.Fatalf("exit %d, %d records: %s", code, len(rs), text)
	}
	for _, r := range rs {
		if !r.Cancelled || r.Verdict == loadtest.VerdictPass {
			t.Errorf("%s: cancelled %v, %s", r.Case, r.Cancelled, r.Verdict)
		}
	}
	if len(s.asked) != 0 {
		t.Errorf("asked after the cancel: %v", s.asked)
	}
}

func TestEveryScenarioIsWarmedUpBeforeThePause(t *testing.T) {
	s := newJudgeStack(t)
	l := startServer(t, "judge-test-token")
	for _, scenario := range loadtest.Scenarios {
		c := &fakeClock{t: epoch}
		var beforePause int
		dials := 0
		var mu sync.Mutex
		dial := loadtest.DialWebSocket(l.WebSocketURL, "judge-test-token")
		tg := &target{close: func() {}, dial: func(ctx context.Context) (*client.Client, error) {
			mu.Lock()
			dials++
			mu.Unlock()
			return dial(ctx)
		}}
		c.onWait = func(int) { beforePause = dials }
		j := &judging{set: s.set, clock: c.clock()}
		big := params{followers: 500, conversations: 50, events: 1000, warmup: 100, before: 100, during: 100, interval: time.Millisecond, drain: time.Second, hold: time.Hour}
		start, err := j.begin(context.Background(), tg, scenario, big)
		if err != nil {
			t.Fatalf("%s: %v", scenario, err)
		}
		if beforePause == 0 || beforePause > 10 || dials != beforePause || !start.Equal(epoch.Add(2*e)) {
			t.Errorf("%s: %d dials before the pause, %d in all, start %s", scenario, beforePause, dials, start)
		}
	}
}
