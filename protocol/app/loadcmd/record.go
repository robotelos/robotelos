// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadcmd

// The run record of robotelos-load (docs/architecture/stress-test-plan.md, 8.2): one for a single
// run, one for each case of a suite.

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/robotelos/robotelos/protocol/loadtest"
)

// The one metric of a load run, which --slo-p99 limits.
const metricName, metricOp = "latency", "delivery"

// recordID names a record. The random end keeps two runs of one second apart.
func recordID(started time.Time, suite, caseName string) string {
	if caseName != "" {
		suite += "-" + caseName
	}
	var b [4]byte
	_, _ = rand.Read(b[:]) // never fails
	return loadtest.NewRunID(started, loadtest.CurrentEnv().Commit, suite) + "-" + hex.EncodeToString(b[:])
}

type recordInfo struct {
	suite, caseName, transport string
	scenario                   string
	seed                       uint64
	conn                       connection
	warmup, runs               int    // as asked for
	agent                      string // "" is the mock
}

// newRecord is the envelope of a record. The generator is not usable and the cleanup not done
// until something says so.
func newRecord(i recordInfo, runID string, started time.Time) loadtest.RunRecord {
	env := loadtest.CurrentEnv()
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "unknown"
	}
	commit, dirty := strings.CutSuffix(env.Commit, "-dirty")
	build := loadtest.BuildInfo{GoVersion: env.GoVersion}
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			switch s.Key {
			case "-race":
				build.Race = s.Value == "true"
			case "-tags":
				build.Tags = strings.Split(s.Value, ",")
			}
		}
	}
	// ExpectedEnvironment is what the user says. StatedEnvironment stays empty: only a server
	// states it, and robotelos-load asks none yet.
	target := loadtest.RunTarget{Name: i.conn.name, ExpectedEnvironment: i.conn.environment, Build: "unknown"}
	runner := loadtest.Runner{ID: host, Kind: "robotelos-load"}
	address := "in-process"
	if i.conn.url == "" {
		target.Class, runner.Location = loadtest.TargetClassStarted, "same host"
	} else {
		address = targetName(i.conn.url)
	}
	target.Conversation = address
	if target.Name == "" {
		target.Name = address
	}
	// Only these scenarios send a warm-up; for the others the flag changes nothing.
	warmup := 0
	if i.scenario == "fanout" || i.scenario == "many" {
		warmup = i.warmup
	}
	return loadtest.RunRecord{
		Load:  &loadtest.Load{Scenario: i.scenario, Warmup: warmup, Runs: i.runs, Transport: i.transport, Agent: loadtest.AgentOrMock(i.agent)},
		RunID: runID, Suite: i.suite, Case: i.caseName, Scenario: i.scenario, Category: "load", Plane: "data", StartedAt: started,
		Git: loadtest.GitInfo{Commit: commit, Dirty: dirty}, Build: build,
		Environment: loadtest.RunEnvironment{
			Name: host, OS: env.OS, CPU: env.CPU, GOMAXPROCS: env.GOMAXPROCS,
			Transport: i.transport, GeneratorSharesProcess: i.conn.url == "",
		},
		Target: target, Runner: runner, Seed: i.seed,
	}
}

// resultMetric is the latency of the runs of a case: the medians over the usable runs, as the
// report of the suite has them; the one run of a single scenario whether usable or not. The
// faults are counted over all runs.
func resultMetric(rs []loadtest.Result) loadtest.Metric {
	var lost, duplicates, reordered, failed int64
	var each []loadtest.Metric
	for _, r := range rs {
		p := r.Steady
		lost += p.Lost
		duplicates += p.Duplicates
		reordered += p.Reordered
		failed += p.Errors
		if p.Latency != nil && (len(rs) == 1 || r.Usable()) {
			each = append(each, loadtest.LatencyMetric(metricName, metricOp, p.Latency, p.Duration))
		}
	}
	m := loadtest.Metric{Name: metricName, Op: metricOp, Unit: "ns"}
	mid := func(of func(loadtest.Metric) float64) float64 {
		if len(each) == 0 {
			return 0
		}
		v := make([]float64, 0, len(each))
		for _, e := range each {
			v = append(v, of(e))
		}
		slices.Sort(v)
		return (v[(len(v)-1)/2] + v[len(v)/2]) / 2
	}
	for _, e := range each {
		m.Count += e.Count
	}
	m.P50 = mid(func(e loadtest.Metric) float64 { return e.P50 })
	m.P90 = mid(func(e loadtest.Metric) float64 { return e.P90 })
	m.P95 = mid(func(e loadtest.Metric) float64 { return e.P95 })
	m.P99 = mid(func(e loadtest.Metric) float64 { return e.P99 })
	m.P999 = mid(func(e loadtest.Metric) float64 { return e.P999 })
	m.Max = mid(func(e loadtest.Metric) float64 { return e.Max })
	m.RatePerS = mid(func(e loadtest.Metric) float64 { return e.RatePerS })
	m.Outcomes = map[string]int64{"lost": lost, "duplicates": duplicates, "reordered": reordered, "errors": failed}
	m.Failures = lost + duplicates + reordered + failed
	return m
}

// pendingRecord is a record that waits to be written: only once the target is closed is it
// known what stays of the run.
type pendingRecord struct {
	record  loadtest.RunRecord
	results []loadtest.Result
	names   []string // of the files of the results
	again   caseRun  // how to run the case again to confirm a slow timing
	repeats [][]loadtest.Result
	sources loadtest.Sources // of the Grafana a judged run was asked at, for the links
}

// finishMeasuring adds what the runs gave and how they ended. The caller sets whether the
// generator was usable.
func (p *pendingRecord) finishMeasuring(d time.Duration, err error, cancelled bool) {
	r := &p.record
	r.Duration, r.Cancelled = d, cancelled
	if err != nil && !cancelled {
		r.Error = err.Error()
	}
	if len(p.results) == 0 {
		return
	}
	r.Params = p.results[0].Params
	if r.Load != nil {
		r.Load.Params = r.Params
	}
	r.Metrics = []loadtest.Metric{resultMetric(p.results)}
	for _, res := range p.results {
		r.Generator.MaxScheduleLag = max(r.Generator.MaxScheduleLag, res.Steady.MaxScheduleLag)
	}
}

// write writes the record into its directory below out and returns the exit status. The target
// must be closed. A server the tool started took its data with it; on a disposable one the data
// may stay; of any other nothing is known.
func (p pendingRecord) write(out string, conn connection, stderr io.Writer) int {
	r := p.record
	switch {
	case conn.url == "":
		r.Cleanup.Done = true
	case conn.disposable:
		r.Cleanup.Done, r.Cleanup.DataLeftOnDisposable = true, true
	}
	written, dir, err := p.save(out, r, conn.secrets())
	if err != nil {
		say(stderr, "run record: %v\n", err)
		return loadtest.ExitTechnicalError
	}
	say(stderr, "run record %s: %s %s\n", written.Verdict, dir, strings.Join(written.Reasons, "; "))
	sayLinks(stderr, written)
	return written.ExitCode()
}

// sayLinks writes the warnings of a record and each finding that has links, with them.
func sayLinks(stderr io.Writer, r loadtest.RunRecord) {
	for _, w := range r.Warnings {
		say(stderr, "WARNING: %s\n", w)
	}
	for _, q := range r.Queries {
		if q.Links == nil {
			continue
		}
		say(stderr, "finding %s\n", q.Finding())
		if q.Links.Explore != "" {
			say(stderr, "  explore: %s\n", q.Links.Explore)
		}
		if q.Links.RunTraces != "" {
			say(stderr, "  traces of this run (by run id): %s\n", q.Links.RunTraces)
		}
		if q.Links.Traces != "" {
			say(stderr, "  traces in the time window: %s\n", q.Links.Traces)
		}
	}
}

func (p pendingRecord) save(out string, r loadtest.RunRecord, secrets []string) (loadtest.RunRecord, string, error) {
	w, err := loadtest.NewWriter(out, r.RunID, secrets...)
	if err != nil {
		return loadtest.RunRecord{}, "", fmt.Errorf("new: %w", err)
	}
	for i, res := range p.results {
		if err := w.AddResult(p.names[i], res); err != nil {
			return loadtest.RunRecord{}, "", fmt.Errorf("add result: %w", err)
		}
	}
	// As files only: a benchmark line of a repetition would give a slow case more samples.
	for k, results := range p.repeats {
		for n, res := range results {
			var js bytes.Buffer
			if err := res.WriteJSON(&js); err != nil {
				return loadtest.RunRecord{}, "", fmt.Errorf("repetition result: %w", err)
			}
			if err := w.AddFile("result", fmt.Sprintf("runs/repeat%d.%d.json", k+1, n+1), js.Bytes()); err != nil {
				return loadtest.RunRecord{}, "", fmt.Errorf("add repetition result: %w", err)
			}
		}
	}
	written, err := w.Finish(r)
	if err != nil {
		return loadtest.RunRecord{}, "", fmt.Errorf("finish: %w", err)
	}
	return written, w.Dir(), nil
}

// worstExit is the status of a suite: that of its worst case. Cancelled is the worst, then a
// failure, a technical error, a run that cannot say, and a pass.
func worstExit(codes []int) int {
	for _, worst := range []int{loadtest.ExitCancelled, loadtest.ExitFail, loadtest.ExitTechnicalError, loadtest.ExitIncomplete} {
		if slices.Contains(codes, worst) {
			return worst
		}
	}
	return loadtest.ExitPass
}
