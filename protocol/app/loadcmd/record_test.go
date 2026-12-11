// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadcmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/loadtest"
)

// records reads every run.json below dir.
func records(t *testing.T, dir string) []loadtest.RunRecord {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*", "run.json"))
	if err != nil {
		t.Fatal(err)
	}
	var out []loadtest.RunRecord
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var r loadtest.RunRecord
		if err := json.Unmarshal(b, &r); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"report.md", "all.txt"} {
			if _, err := os.Stat(filepath.Join(filepath.Dir(f), name)); err != nil {
				t.Errorf("record lacks %s: %v", name, err)
			}
		}
		out = append(out, r)
	}
	return out
}

func oneRecord(t *testing.T, dir string) loadtest.RunRecord {
	t.Helper()
	rs := records(t, dir)
	if len(rs) != 1 {
		t.Fatalf("%d records, want 1", len(rs))
	}
	return rs[0]
}

// targetsFile writes a target file and points the tool at it.
func targetsFile(t *testing.T, body string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "targets.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ROBOTELOS_STRESS_TARGETS", path)
}

func runTool(args ...string) (int, string) {
	var out, errb bytes.Buffer
	code := run(args, &out, &errb)
	return code, out.String() + errb.String()
}

// A run whose generator fell behind is INCOMPLETE (3), which a loaded test machine may be.
func passOrIncomplete(code int) bool { return code == 0 || code == 3 }

func with(args ...string) []string { return append(slices.Clone(smallRun), args...) }

// The record of a single run calls its generator usable up to a schedule lag of 5 ms.
func TestUsableRunAllowsAScheduleLagOfUpTo5ms(t *testing.T) {
	for lag, want := range map[time.Duration]bool{5 * time.Millisecond: true, 5*time.Millisecond + time.Nanosecond: false} {
		if got := usableRun([]loadtest.Result{{Steady: loadtest.Phase{MaxScheduleLag: lag}}}); got != want {
			t.Errorf("lag %v: usable = %v, want %v", lag, got, want)
		}
	}
}

func TestASingleRunWritesARecord(t *testing.T) {
	dir := t.TempDir()
	code, text := runTool(with("--out", dir, "--slo-p99", "1m")...)
	r := oneRecord(t, dir)
	if !passOrIncomplete(code) || code != r.ExitCode() {
		t.Fatalf("exit %d, record %s %v: %s", code, r.Verdict, r.Reasons, text)
	}
	if r.Suite != "fanout" || r.Case != "" || r.Category != "load" || r.Plane != "data" || !strings.Contains(r.RunID, "-fanout-") {
		t.Errorf("names: %q %q %q %q %q", r.Suite, r.Case, r.Category, r.Plane, r.RunID)
	}
	if r.StartedAt.IsZero() || r.Duration <= 0 || r.Build.GoVersion == "" || r.Environment.OS == "" || r.Runner.ID == "" || !r.Environment.GeneratorSharesProcess {
		t.Errorf("envelope: %+v", r)
	}
	if r.Target.Class != "started" || r.Target.StatedEnvironment != "" || !r.Cleanup.Done || r.Cleanup.DataLeftOnDisposable {
		t.Errorf("target %+v cleanup %+v", r.Target, r.Cleanup)
	}
	want := loadtest.Objective{Metric: "latency", Op: "delivery", Quantile: "p99", MaxNS: int64(time.Minute)}
	if len(r.Objectives.Applied) != 1 || r.Objectives.Applied[0] != want {
		t.Errorf("objectives %+v", r.Objectives)
	}
	if len(r.Metrics) != 1 || r.Metrics[0].Count != 60 || r.Metrics[0].Unit != "ns" || r.Metrics[0].Failures != 0 {
		t.Errorf("metrics %+v", r.Metrics)
	}

	dir = t.TempDir()
	if code, text := runTool(with("--out", dir, "--slo-p99", "1ns")...); code != 1 || oneRecord(t, dir).Verdict != loadtest.VerdictFail {
		t.Fatalf("a missed objective: exit %d: %s", code, text)
	}
}

func TestOutIsRelativeToTheWorkingDirectory(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if code, text := runTool(with("--out", "results")...); !passOrIncomplete(code) {
		t.Fatalf("exit %d: %s", code, text)
	}
	oneRecord(t, filepath.Join(dir, "results"))
}

func TestASuiteWritesARecordPerCaseBesideItsFiles(t *testing.T) {
	dir := t.TempDir()
	a := newAnnotations(t, http.StatusOK)
	code, text := runTool("--suite", "smoke", "--runs", "3", "--out", dir, "--grafana-url", a.srv.URL)
	if !passOrIncomplete(code) {
		t.Fatalf("exit %d: %s", code, text)
	}
	rs := records(t, dir)
	cases, _ := suiteCases("smoke", 1, time.Second)
	if len(rs) != len(cases) || len(a.got) != 2*len(cases) {
		t.Fatalf("%d records, %d annotations for %d cases", len(rs), len(a.got), len(cases))
	}
	tags := map[string]int{}
	for _, g := range a.got {
		for _, tag := range g {
			tags[tag]++
		}
	}
	worst := 0
	names := map[string]bool{}
	for _, r := range rs {
		names[r.Case] = true
		if r.Suite != "smoke" || tags["run:"+r.RunID] != 2 || !strings.Contains(r.RunID, "smoke-"+r.Case) || !r.Cleanup.Done {
			t.Errorf("record %+v, tags %v", r.RunID, tags)
		}
		worst = max(worst, r.ExitCode())
	}
	if len(names) != len(cases) || code != worst {
		t.Errorf("cases %v, exit %d, worst %d", names, code, worst)
	}
	for _, f := range []string{"all.txt", "environment.txt", "report.md", filepath.Join("runs", "idle-connections-3.3.json")} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("suite file: %v", err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "run.json")); err == nil {
		t.Error("a record landed in the suite directory itself")
	}
}

// Fewer than three usable runs of a case cannot say.
func TestASuiteCaseWithTooFewRunsIsINCOMPLETE(t *testing.T) {
	if code, text := runTool("--suite", "smoke", "--runs", "2", "--out", t.TempDir()); code != 3 {
		t.Fatalf("exit %d, want 3: %s", code, text)
	}
}

// Without a statement that the server is disposable the tool does not know what it left behind.
func TestAnExternalServerNeedsADisposableTargetToPass(t *testing.T) {
	l := startServer(t, "target-token-1")
	t.Setenv(tokenEnv, "target-token-1")
	dir := t.TempDir()
	code, text := runTool(with("--transport", "ws", "--out", dir, "--environment", "perf-7", "--url", l.WebSocketURL)...)
	r := oneRecord(t, dir)
	if code != 3 || r.Cleanup.Done || r.Target.Class != "" || r.Target.ExpectedEnvironment != "perf-7" || r.Target.StatedEnvironment != "" {
		t.Fatalf("exit %d %+v %+v: %s", code, r.Target, r.Cleanup, text)
	}

	t.Setenv(tokenEnv, "")
	t.Setenv("MY_TARGET_TOKEN", "target-token-1")
	t.Setenv("MY_GRAFANA_TOKEN", "grafana-token-1")
	a := newAnnotations(t, http.StatusOK)
	targetsFile(t, "targets:\n  k:\n    environment: kind\n    url: "+l.WebSocketURL+"\n    token-env: MY_TARGET_TOKEN\n    disposable: true\n"+
		"    grafana:\n      url: "+a.srv.URL+"\n      token-env: MY_GRAFANA_TOKEN\n")
	dir = t.TempDir()
	code, text = runTool(with("--transport", "ws", "--out", dir, "--target", "k")...)
	r = oneRecord(t, dir)
	if !passOrIncomplete(code) || !r.Cleanup.Done || !r.Cleanup.DataLeftOnDisposable || r.Target.Name != "k" || r.Target.ExpectedEnvironment != "kind" {
		t.Fatalf("exit %d %+v %+v: %s", code, r.Target, r.Cleanup, text)
	}
	if len(a.auth) != 2 || a.auth[0] != "Bearer grafana-token-1" {
		t.Errorf("grafana of the target: %v", a.auth)
	}
	// --environment overrides the file, and dev, stg and prod are never disposable
	for _, env := range []string{"dev", "STG", "Prod"} {
		if code, text := runTool("--target", "k", "--transport", "ws", "--environment", env); code != 2 || !strings.Contains(text, "cannot be disposable") {
			t.Errorf("%s: exit %d: %s", env, code, text)
		}
	}
	// the token and the statement of the file are of the file's server only
	if code, text := runTool("--target", "k", "--transport", "ws", "--url", "ws://127.0.0.1:1/v1/ws"); code != 2 || !strings.Contains(text, tokenEnv) {
		t.Errorf("another url: exit %d: %s", code, text)
	}
}

func TestBadTargetAndEnvironmentArguments(t *testing.T) {
	targetsFile(t, "targets:\n  k: {environment: kind}\n  f: {url: 'ws://127.0.0.1:1/v1/ws', token-file: /no/such/file}\n")
	for name, c := range map[string]struct {
		args []string
		want string
	}{
		"unknown target":         {[]string{"--target", "nope"}, `unknown target "nope"`},
		"a target without a url": {[]string{"--target", "k"}, `target "k" has no url`},
		"a missing token file":   {[]string{"--target", "f", "--transport", "ws"}, "token file"},
		"a missing target file":  {[]string{"--target", "k", "--targets", filepath.Join(t.TempDir(), "none.yaml")}, "none.yaml"},
		"targets without target": {[]string{"--targets", "x.yaml"}, "robotelos-load: --targets needs --target"},
		"an unsafe environment":  {[]string{"--environment", "../x"}, "robotelos-load: --environment is not a name usable as one path segment"},
		"an empty out":           {[]string{"--out", ""}, "robotelos-load: --out needs a directory"},
		"an empty out with =":    {[]string{"--out="}, "robotelos-load: --out needs a directory"},
	} {
		if code, text := runTool(with(c.args...)...); code != 2 || !strings.Contains(text, c.want) {
			t.Errorf("%s: exit %d, want 2 and %q: %s", name, code, c.want, text)
		}
	}
	// a device name is refused before the out directory is made
	out := filepath.Join(t.TempDir(), "out")
	if code, text := runTool(with("--environment", "com1", "--out", out)...); code != 2 || !strings.Contains(text, "robotelos-load: --environment is not a name usable as one path segment") {
		t.Errorf("a device environment: exit %d: %s", code, text)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("a device environment: the out directory exists or cannot be read: %v", err)
	}
}

func TestATokenIsNotSentInPlainToAnotherHost(t *testing.T) {
	t.Setenv(tokenEnv, "target-token-1")
	for tr, address := range map[string]string{"ws": "ws://example.invalid/v1/ws", "sse": "http://example.invalid", "grpc": "example.invalid:443"} {
		code, text := runTool(with("--transport", tr, "--url", address)...)
		if code != 2 || !strings.Contains(text, "loopback") || strings.Contains(text, "target-token-1") {
			t.Errorf("%s: exit %d: %s", tr, code, text)
		}
	}
}

func noSecretBelow(t *testing.T, dir string, secrets ...string) {
	t.Helper()
	n := 0
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		n++
		b, err := os.ReadFile(path)
		for _, s := range secrets {
			if strings.Contains(string(b), s) || strings.Contains(path, s) {
				t.Errorf("%s holds a token", path)
			}
		}
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		return nil
	})
	if err != nil || n == 0 {
		t.Fatalf("%d files, %v", n, err)
	}
}

func TestNoTokenAppearsInAnyWrittenFile(t *testing.T) {
	const serverToken, grafanaToken = "server-token-zzz", "grafana-token-zzz"
	l := startServer(t, serverToken)
	a := newAnnotations(t, http.StatusOK)
	t.Setenv(tokenEnv, serverToken)
	t.Setenv(grafanaTokenEnv, grafanaToken)
	// a url that repeats the tokens, so that they have a way into the files
	url := l.WebSocketURL + "?a=" + serverToken + "&b=" + grafanaToken
	for _, mode := range [][]string{smallRun, {"--suite", "smoke", "--runs", "1"}} {
		dir := t.TempDir()
		args := append(slices.Clone(mode), "--transport", "ws", "--url", url, "--grafana-url", a.srv.URL, "--out", dir)
		if code, text := runTool(args...); code != 3 {
			t.Errorf("exit %d: %s", code, text)
		}
		noSecretBelow(t, dir, serverToken, grafanaToken)
	}
}

// A token too short to be redacted is refused before anything is run or written.
func TestAShortTokenIsRefusedWithOut(t *testing.T) {
	l := startServer(t, "short")
	t.Setenv(tokenEnv, "short")
	dir := t.TempDir()
	args := with("--transport", "ws", "--url", l.WebSocketURL)
	code, text := runTool(append(slices.Clone(args), "--out", dir)...)
	entries, _ := os.ReadDir(dir)
	if code != 2 || !strings.Contains(text, "too short") || len(entries) != 0 {
		t.Fatalf("exit %d, %d entries: %s", code, len(entries), text)
	}
	if code, text := runTool(args...); code != 0 {
		t.Fatalf("without --out nothing changes: exit %d: %s", code, text)
	}
}

func TestARunThatCannotBeCarriedOutHasARecord(t *testing.T) {
	l := startServer(t, "right-token")
	t.Setenv(tokenEnv, "wrong-token")
	dir := t.TempDir()
	code, text := runTool(with("--transport", "ws", "--url", l.WebSocketURL, "--out", dir)...)
	if r := oneRecord(t, dir); code != 4 || r.Verdict != loadtest.VerdictTechnicalError || r.Error == "" {
		t.Fatalf("exit %d %s %q: %s", code, r.Verdict, r.Error, text)
	}
	a := newAnnotations(t, http.StatusForbidden)
	dir = t.TempDir()
	if code, text := runTool(with("--grafana-url", a.srv.URL, "--out", dir)...); code != 4 || oneRecord(t, dir).Error == "" {
		t.Fatalf("a refused annotation: exit %d: %s", code, text)
	}
}

func TestALossyResultIsFAIL(t *testing.T) {
	for name, mod := range map[string]func(*loadtest.Phase){
		"lost": func(p *loadtest.Phase) { p.Lost = 1 }, "duplicates": func(p *loadtest.Phase) { p.Duplicates = 1 },
		"reordered": func(p *loadtest.Phase) { p.Reordered = 1 }, "errors": func(p *loadtest.Phase) { p.Errors = 1 },
	} {
		m := resultMetric([]loadtest.Result{resultWith(mod)})
		r := loadtest.RunRecord{Metrics: []loadtest.Metric{m}, Generator: loadtest.Generator{Usable: true}, Cleanup: loadtest.Cleanup{Done: true}}.Judged()
		if m.Failures != 1 || r.Verdict != loadtest.VerdictFail {
			t.Errorf("%s: failures %d, %s", name, m.Failures, r.Verdict)
		}
	}
}

func TestTheWorstCaseOfASuite(t *testing.T) {
	for _, c := range []struct {
		in   []int
		want int
	}{{[]int{0, 0}, 0}, {[]int{0, 3}, 3}, {[]int{3, 4}, 4}, {[]int{4, 1, 3}, 1}, {[]int{1, 5, 4}, 5}} {
		if got := worstExit(c.in); got != c.want {
			t.Errorf("%v: %d, want %d", c.in, got, c.want)
		}
	}
}
