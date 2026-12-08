// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/robotelos/robotelos/internal/repo"
	"github.com/robotelos/robotelos/protocol/loadtest"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/platformtest/oracle"
)

// fakeTest stands for the test a run is of, so that a failed one can be told from here.
type fakeTest struct {
	failed   bool
	cleanups []func()
	errors   []string
}

func (f *fakeTest) Helper()             {}
func (f *fakeTest) Cleanup(fn func())   { f.cleanups = append(f.cleanups, fn) }
func (f *fakeTest) Failed() bool        { return f.failed }
func (f *fakeTest) Logf(string, ...any) {}
func (f *fakeTest) Errorf(s string, a ...any) {
	f.errors = append(f.errors, fmt.Sprintf(s, a...))
}

func (f *fakeTest) end() {
	for _, fn := range slices.Backward(f.cleanups) {
		fn()
	}
}

// recordOf reads the one run directory below out.
func recordOf(t *testing.T, out string) (loadtest.RunRecord, string) {
	t.Helper()
	dirs, err := os.ReadDir(out)
	if err != nil || len(dirs) != 1 {
		t.Fatalf("want one run directory below %s: %v, %v", out, dirs, err)
	}
	dir := filepath.Join(out, dirs[0].Name())
	data, err := os.ReadFile(filepath.Join(dir, "run.json"))
	if err != nil {
		t.Fatal(err)
	}
	var r loadtest.RunRecord
	if err := json.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	return r, dir
}

var measured = []time.Duration{time.Millisecond, 2 * time.Millisecond}

func TestTheGoTestRuleMakesTheRecordSayWhatGoTestSays(t *testing.T) {
	for _, tc := range []struct {
		failed  bool
		verdict loadtest.Verdict
		status  loadtest.Status
	}{{false, loadtest.VerdictPass, loadtest.StatusPass}, {true, loadtest.VerdictFail, loadtest.StatusFail}} {
		out := t.TempDir()
		t.Setenv(stressOutEnv, out)
		ft := &fakeTest{}
		run := startRun(ft, "cp-load-api", "load", "grpc", map[string]string{"workers": "24"})
		run.addMetrics(durationsMetric("latency", "Deploy", measured, 0, time.Second))
		ft.failed = tc.failed
		ft.end()
		if len(ft.errors) != 0 {
			t.Fatal(ft.errors)
		}
		r, _ := recordOf(t, out)
		if r.Verdict != tc.verdict {
			t.Errorf("failed=%v: verdict %s %v, want %s", tc.failed, r.Verdict, r.Reasons, tc.verdict)
		}
		if len(r.Oracle) != 1 || r.Oracle[0].Rule != "go-test" || r.Oracle[0].Status != tc.status {
			t.Errorf("failed=%v: oracle %+v", tc.failed, r.Oracle)
		}
		if r.Suite != "cp-load-api" || r.Category != "load" || r.Plane != "control" || r.Environment.Transport != "grpc" {
			t.Errorf("identity %s %s %s %s", r.Suite, r.Category, r.Plane, r.Environment.Transport)
		}
		if r.Params["generator"] != "closed-loop" || r.Params["workers"] != "24" || len(r.Params) != 2 {
			t.Errorf("params %v", r.Params)
		}
		if !r.Generator.Usable || r.Generator.MaxScheduleLag != 0 || !r.Environment.GeneratorSharesProcess || !r.Cleanup.Done {
			t.Errorf("generator %+v, shares %v, cleanup %+v", r.Generator, r.Environment.GeneratorSharesProcess, r.Cleanup)
		}
		if r.Build.GoVersion == "" || r.Environment.OS == "" || r.Environment.GOMAXPROCS < 1 || r.Environment.CPU == "" {
			t.Errorf("build %+v environment %+v", r.Build, r.Environment)
		}
		if r.Target.Name != "local" || r.Target.Class != "started" || r.Target.Build != "unknown" || r.Runner.Kind != "go-test" || r.Runner.ID == "" {
			t.Errorf("target %+v runner %+v", r.Target, r.Runner)
		}
		if r.Git != gitInfo(context.Background()) {
			t.Errorf("git %+v", r.Git)
		}
		if r.StartedAt.IsZero() || r.Duration <= 0 {
			t.Errorf("started %v, took %v", r.StartedAt, r.Duration)
		}
	}
}

func TestTheCommitOfARunIsTheOneOfTheWorkingTree(t *testing.T) {
	if _, err := repo.Root(); err != nil {
		t.Skip("not in a checkout")
	}
	if got := gitInfo(context.Background()); len(got.Commit) != 40 {
		t.Errorf("commit %q, want the full hash", got.Commit)
	}
}

func TestWithoutAnOutputDirectoryNothingIsWritten(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	for _, tc := range []struct {
		out     string
		entries int
	}{{"", 1}, {"stress-runs", 2}} { // the second shows that the first would have seen a directory
		t.Setenv(stressOutEnv, tc.out)
		ft := &fakeTest{}
		run := startRun(ft, "s", "load", "grpc", nil)
		run.database("17.6", 8, "postgres://u:a-password@127.0.0.1/db")
		run.addMetrics(durationsMetric("latency", "x", measured, 0, time.Second))
		run.addOracle([]oracle.Result{{ID: "CP-G1"}})
		run.addFault("restart", faultSpan{start: time.Now()})
		ft.end()
		got, err := os.ReadDir(root)
		if err != nil || len(got) != tc.entries || len(ft.errors) != 0 {
			t.Errorf("out %q: %v entries %v, errors %v", tc.out, got, err, ft.errors)
		}
	}
}

func TestSecretsDoNotReachTheRunDirectory(t *testing.T) {
	const password = "hunter2-hunter2"
	const url = "postgres://robotelos:" + password + "@127.0.0.1:5432/db?sslmode=disable"
	out := t.TempDir()
	t.Setenv(stressOutEnv, out)
	ft := &fakeTest{}
	run := startRun(ft, "s", "load", "grpc", nil)
	run.database("17.6", 8, url)
	run.addOracle([]oracle.Result{{ID: "CP-G1", Violations: []string{"row " + url}}, {ID: "CP-G2", Err: errors.New("login with " + password)}})
	ft.end()
	if len(ft.errors) != 0 {
		t.Fatal(ft.errors)
	}
	r, dir := recordOf(t, out)
	if r.Environment.Postgres != "17.6" || r.Environment.PoolMaxConns != 8 {
		t.Errorf("environment %+v", r.Environment)
	}
	files := 0
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		files++
		data, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(data), password) {
			t.Errorf("%s holds the password", path)
		}
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		return nil
	})
	if err != nil || files < 2 {
		t.Fatalf("%d files, %v", files, err)
	}
}

func TestOracleResultsBecomeRulesOfTheRecord(t *testing.T) {
	out := t.TempDir()
	t.Setenv(stressOutEnv, out)
	ft := &fakeTest{}
	run := startRun(ft, "s", "soak", "grpc", nil) // the soak test passes "soak"
	run.addOracle([]oracle.Result{
		{ID: "ok"}, {ID: "broken", Violations: []string{"a", "b"}}, {ID: "error", Err: errors.New("no table")}, {ID: "off", Skipped: true},
	})
	at := time.Now()
	run.addFault("restart", faultSpan{start: at.Add(time.Second), recovered: at.Add(3 * time.Second)})
	run.addFault("never", faultSpan{start: at.Add(time.Second)})
	ft.end()
	r, _ := recordOf(t, out)
	want := map[string]loadtest.Status{
		"ok": loadtest.StatusPass, "broken": loadtest.StatusFail, "error": loadtest.StatusNotJudged,
		"off": loadtest.StatusNotApplicable, "go-test": loadtest.StatusPass,
	}
	for _, o := range r.Oracle {
		if o.Status != want[o.Rule] {
			t.Errorf("%s: %s, want %s", o.Rule, o.Status, want[o.Rule])
		}
		if o.Rule == "broken" && (o.Violations != 2 || len(o.Sample) != 2) {
			t.Errorf("broken: %+v", o)
		}
	}
	if len(r.Oracle) != len(want) {
		t.Errorf("%d rules, want %d", len(r.Oracle), len(want))
	}
	if len(r.Faults) != 2 || r.Faults[0].RecoveredAfter != 2*time.Second || r.Faults[0].At < time.Second || r.Faults[1].RecoveredAfter != 0 {
		t.Errorf("faults %+v", r.Faults)
	}
}

func TestTheSamplesOfALoadBecomeHistogramMetrics(t *testing.T) {
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	of := func(op string, at, d time.Duration, code codes.Code) sample {
		s := sample{op: op, at: start.Add(at), d: d}
		if code != codes.OK {
			s.err = status.Error(code, "answer")
		}
		return s
	}
	samples := []sample{
		of("Deploy", 0, 10*time.Millisecond, codes.OK),
		of("Deploy", 0, 20*time.Millisecond, codes.Aborted),
		of("Deploy", 10*time.Second, time.Second, codes.Unavailable), // in the fault
		of("Deploy", time.Minute, time.Second, codes.Internal),
		of("List", 0, time.Millisecond, codes.OK),
	}
	got := latencyMetrics(samples, []faultSpan{{start: start.Add(10 * time.Second), recovered: start.Add(11 * time.Second)}}, soakGrace, 2*time.Second)
	if len(got) != 2 || got[0].Op != "Deploy" || got[1].Op != "List" {
		t.Fatalf("metrics %+v", got)
	}
	d := got[0]
	// The latency is that of the answered calls only; the two failures are in the outcomes.
	if d.Name != "latency" || d.Unit != "ns" || d.Count != 2 || d.RatePerS != 1 || d.Max < 20e6 || d.Max > 21e6 || d.P50 < 10e6 || d.P50 > 11e6 {
		t.Errorf("latency %+v", d)
	}
	for outcome, n := range map[string]int64{"ok": 1, "business": 1, "excused": 1, "unexpected": 1} {
		if d.Outcomes[outcome] != n {
			t.Errorf("%s = %d, want %d", outcome, d.Outcomes[outcome], n)
		}
	}
	if d.Failures != 1 || got[1].Failures != 0 {
		t.Errorf("failures %d and %d, want 1 and 0", d.Failures, got[1].Failures)
	}
}

func TestPlainDurationsAndSingleValuesBecomeMetrics(t *testing.T) {
	m := durationsMetric("propagation", "notify-100", measured, 3, time.Second)
	if m.Name != "propagation" || m.Op != "notify-100" || m.Count != 2 || m.Failures != 3 || m.Outcomes["ok"] != 2 || m.Outcomes["unexpected"] != 3 || m.Max < 2e6 {
		t.Errorf("durations %+v", m)
	}
	v := valueMetric("idle_db_transactions", "notify-100", "tx/s", 1.4)
	if v.Unit != "tx/s" || v.Count != 1 || v.P50 != 1.4 || v.P999 != 1.4 || v.Max != 1.4 || v.Failures != 0 {
		t.Errorf("value %+v", v)
	}
}
