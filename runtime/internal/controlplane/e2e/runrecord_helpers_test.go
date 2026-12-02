// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/robotelos/robotelos/protocol/loadtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/oracle"
)

// The run record of the load and soak tests (stress-test-plan.md, 8.2 and 8.3). This file has no
// build tag: the conversion is tested by a plain go test, without a database.

const stressOutEnv = "ROBOTELOS_STRESS_OUT"

// testResult is what a record needs from the test it is of.
type testResult interface {
	Helper()
	Cleanup(func())
	Failed() bool
	Errorf(format string, args ...any)
	Logf(format string, args ...any)
}

// stressRun collects the record of one test and writes it when the test has ended. A nil run, the
// one without ROBOTELOS_STRESS_OUT, takes every call and writes nothing.
type stressRun struct {
	record  loadtest.RunRecord
	secrets []string
}

// startRun begins the record of a load or soak test of the control plane. Call it before the test
// builds its stack: cleanups run last in, first out, so the record is then written after the
// cleanups of the stack and says what they said. The params are stable settings only: benchstat
// compares runs by them.
func startRun(t testResult, suite, category, transport string, params map[string]string) *stressRun { //nolint:unparam // the other values come from the integration-tagged load tests, which the linter does not build
	t.Helper()
	out := os.Getenv(stressOutEnv)
	if out == "" {
		return nil
	}
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "unknown"
	}
	// The generators send the next call when the last one answered: there is no schedule to fall
	// behind, and the numbers are closed-loop numbers.
	all := map[string]string{"generator": "closed-loop"}
	maps.Copy(all, params)
	env := loadtest.CurrentEnv()
	r := &stressRun{record: loadtest.RunRecord{
		Suite: suite, Category: category, Plane: "control", StartedAt: time.Now(),
		Git: gitInfo(context.Background()), Build: buildInfo(),
		Environment: loadtest.RunEnvironment{
			Name: host, OS: env.OS, CPU: env.CPU, GOMAXPROCS: env.GOMAXPROCS,
			Transport: transport, GeneratorSharesProcess: true,
		},
		Target: loadtest.RunTarget{
			Name: "local", Class: "started", StatedEnvironment: "local",
			EffectsMode: "sandbox", Control: "in-process", Build: "unknown",
		},
		Runner: loadtest.Runner{ID: host, Kind: "go-test", Location: "same host"},
		// The test drops its own schema: nothing it created stays.
		Cleanup: loadtest.Cleanup{Done: true}, Params: all, Generator: loadtest.Generator{Usable: true},
	}}
	t.Cleanup(func() { r.write(t, out) })
	return r
}

// write adds the rule "go-test", so that a test that failed for any reason has a record that says
// FAIL, and writes the run directory.
func (r *stressRun) write(t testResult, out string) {
	t.Helper()
	r.record.Duration = time.Since(r.record.StartedAt)
	goTest := loadtest.OracleResult{Rule: "go-test", Status: loadtest.StatusPass}
	if t.Failed() {
		goTest.Status, goTest.Violations = loadtest.StatusFail, 1
	}
	r.record.Oracle = append(r.record.Oracle, goTest)
	w, err := loadtest.NewWriter(out, loadtest.NewRunID(r.record.StartedAt, r.record.Git.Commit, r.record.Suite), r.secrets...)
	if err != nil {
		t.Errorf("run record: %v", err)
		return
	}
	written, err := w.Finish(r.record)
	if err != nil {
		t.Errorf("run record: %v", err)
		return
	}
	t.Logf("run record %s: %s", written.Verdict, w.Dir())
}

// database says which database the run used and which of its values must never reach a file.
func (r *stressRun) database(version string, poolMaxConns int, urls ...string) {
	if r == nil {
		return
	}
	r.record.Environment.Postgres, r.record.Environment.PoolMaxConns = version, poolMaxConns
	r.secrets = append(r.secrets, databaseSecrets(urls...)...)
}

// databaseSecrets are the database URLs and their passwords.
func databaseSecrets(urls ...string) []string {
	var out []string
	for _, u := range urls {
		if u == "" {
			continue
		}
		out = append(out, u)
		if parsed, err := url.Parse(u); err == nil {
			if password, ok := parsed.User.Password(); ok {
				out = append(out, password)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (r *stressRun) addMetrics(m ...loadtest.Metric) {
	if r != nil {
		r.record.Metrics = append(r.record.Metrics, m...)
	}
}

// addOracle adds what the rules of the control oracle said. The count of a failed rule is that of
// the rows it reported, which the oracle caps.
func (r *stressRun) addOracle(results []oracle.Result) {
	if r == nil {
		return
	}
	for _, res := range results {
		o := loadtest.OracleResult{Rule: res.ID, Status: loadtest.StatusPass}
		switch {
		case res.Err != nil:
			o.Status, o.Sample = loadtest.StatusNotJudged, []string{res.Err.Error()}
		case res.Skipped:
			o.Status = loadtest.StatusNotApplicable
		case len(res.Violations) > 0:
			o.Status, o.Violations, o.Sample = loadtest.StatusFail, int64(len(res.Violations)), res.Violations
		}
		r.record.Oracle = append(r.record.Oracle, o)
	}
}

// addFault records an injected fault. One that was never recovered from has no recovery time.
func (r *stressRun) addFault(kind string, f faultSpan) {
	if r == nil {
		return
	}
	fault := loadtest.Fault{At: f.start.Sub(r.record.StartedAt), Kind: kind}
	if !f.recovered.IsZero() {
		fault.RecoveredAfter = f.recovered.Sub(f.start)
	}
	r.record.Faults = append(r.record.Faults, fault)
}

// latencyMetrics is one latency metric per operation of a load that ran for elapsed. The latency is
// that of the answered calls (OK and business outcomes); the failures are counted in the outcomes,
// and only those no fault excuses are failures of the run, as in the assertion of the test.
func latencyMetrics(samples []sample, spans []faultSpan, grace, elapsed time.Duration) []loadtest.Metric {
	byOp := map[string][]sample{}
	for _, s := range samples {
		byOp[s.op] = append(byOp[s.op], s)
	}
	var out []loadtest.Metric
	for _, op := range slices.Sorted(maps.Keys(byOp)) {
		h := loadtest.NewHistogram()
		outcomes := map[string]int64{}
		for _, s := range byOp[op] {
			if !businessOutcome(s.err) {
				continue
			}
			if status.Code(s.err) == codes.OK {
				outcomes["ok"]++
			} else {
				outcomes["business"]++
			}
			h.Record(s.d)
		}
		excused, unexpected := classify(byOp[op], spans, grace)
		if len(excused) > 0 {
			outcomes["excused"] = int64(len(excused))
		}
		if len(unexpected) > 0 {
			outcomes["unexpected"] = int64(len(unexpected))
		}
		m := loadtest.LatencyMetric("latency", op, h, elapsed)
		m.Outcomes, m.Failures = outcomes, int64(len(unexpected))
		out = append(out, m)
	}
	return out
}

// durationsMetric is the metric of measured durations, with the number of those that never came.
func durationsMetric(name, op string, ds []time.Duration, missing int, elapsed time.Duration) loadtest.Metric {
	h := loadtest.NewHistogram()
	for _, d := range ds {
		h.Record(d)
	}
	m := loadtest.LatencyMetric(name, op, h, elapsed)
	m.Outcomes, m.Failures = map[string]int64{"ok": int64(len(ds))}, int64(missing)
	if missing > 0 {
		m.Outcomes["unexpected"] = int64(missing)
	}
	return m
}

// valueMetric is the metric of one measured value that is not a latency.
func valueMetric(name, op, unit string, v float64) loadtest.Metric {
	return loadtest.Metric{Name: name, Op: op, Unit: unit, Count: 1, P50: v, P90: v, P95: v, P99: v, P999: v, Max: v}
}

// gitInfo asks git, because a test binary carries no version control stamp. Outside a checkout the
// commit is empty, and the run id says "unknown".
func gitInfo(ctx context.Context) loadtest.GitInfo {
	head, err := exec.CommandContext(ctx, "git", "rev-parse", "HEAD").Output()
	if err != nil {
		return loadtest.GitInfo{}
	}
	changes, err := exec.CommandContext(ctx, "git", "status", "--porcelain").Output()
	return loadtest.GitInfo{Commit: strings.TrimSpace(string(head)), Dirty: err != nil || len(changes) > 0}
}

// buildInfo reads the race detector and the build tags from the test binary.
func buildInfo() loadtest.BuildInfo {
	b := loadtest.BuildInfo{GoVersion: runtime.Version()}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			switch s.Key {
			case "-race":
				b.Race = s.Value == "true"
			case "-tags":
				b.Tags = strings.Split(s.Value, ",")
			}
		}
	}
	return b
}
