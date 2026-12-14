// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadcmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/loadtest"
)

func TestSuiteCases(t *testing.T) {
	for _, name := range []string{"baseline", "smoke"} {
		cases, err := suiteCases(name, 1, time.Second)
		if err != nil || len(cases) == 0 {
			t.Fatalf("%s: %d cases, %v", name, len(cases), err)
		}
		seen := map[string]bool{}
		for _, c := range cases {
			if seen[c.name] || strings.ContainsAny(c.name, `/\ :`) {
				t.Errorf("%s: case name %q is repeated or not usable as a file name", name, c.name)
			}
			seen[c.name] = true
		}
	}
	// the baseline covers every scenario and grows the number of connections to a thousand
	cases, _ := suiteCases("baseline", 1, time.Second)
	kinds := map[string]bool{}
	big := false
	for _, c := range cases {
		kinds[c.scenario] = true
		big = big || c.p.followers >= 1000
	}
	for _, k := range []string{"fanout", "many", "idle", "reconnect"} {
		if !kinds[k] {
			t.Errorf("the baseline has no %s case", k)
		}
	}
	if !big {
		t.Error("the baseline never reaches 1000 connections")
	}
	if _, err := suiteCases("nope", 1, time.Second); err == nil {
		t.Error("an unknown suite was accepted")
	}
}

// The generator sends one command at a time, so a smoke interval below the time of one send
// leaves every run unusable.
func TestSmokeSendIntervalsCanBeHeld(t *testing.T) {
	cases, err := suiteCases("smoke", 1, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	paced := 0
	for _, c := range cases {
		if c.scenario != "fanout" && c.scenario != "many" {
			continue
		}
		paced++
		if c.p.interval < 100*time.Millisecond {
			t.Errorf("%s: send interval %v, want at least 100ms", c.name, c.p.interval)
		}
	}
	if paced != 2 {
		t.Errorf("%d smoke cases send at an interval, want 2", paced)
	}
}

func result(usable bool, p50, p99 time.Duration, mod func(*loadtest.Phase)) loadtest.Result {
	h := loadtest.NewHistogram()
	for range 10 {
		h.Record(p50)
	}
	h.Record(p99) // one slow event: p99 is not the median
	p := loadtest.Phase{Events: 10, Deliveries: 10, Latency: h}
	if !usable {
		p.MaxScheduleLag = time.Second
	}
	if mod != nil {
		mod(&p)
	}
	return loadtest.Result{Scenario: "fanout", Steady: p}
}

// The summary takes the median over the runs that were usable, counts the others, and says
// what it can claim: a number from fewer than three usable runs is inconclusive, and any lost,
// repeated or reordered event fails the case whatever its latency.
func TestSummarize(t *testing.T) {
	ms := time.Millisecond
	three := []loadtest.Result{result(true, 1*ms, 9*ms, nil), result(true, 3*ms, 11*ms, nil), result(true, 2*ms, 10*ms, nil)}
	s := summarize("c", append(three, result(false, 100*ms, 900*ms, nil)))
	if s.Runs != 4 || s.Usable != 3 || s.Status != "ok" {
		t.Fatalf("%+v", s)
	}
	if s.P50 < 19*ms/10 || s.P50 > 21*ms/10 {
		t.Errorf("median p50 %v, want about 2 ms: the unusable run (100 ms) must not count", s.P50)
	}
	if s.P99 < 99*ms/10 || s.P99 > 101*ms/10 {
		t.Errorf("median p99 %v, want about 10 ms", s.P99)
	}

	if got := summarize("c", three[:2]); got.Status != "inconclusive" {
		t.Errorf("two usable runs: %q, want inconclusive", got.Status)
	}
	if got := summarize("c", nil); got.Status != "inconclusive" || got.Runs != 0 {
		t.Errorf("no runs: %+v", got)
	}
	for name, mod := range map[string]func(*loadtest.Phase){
		"lost": func(p *loadtest.Phase) { p.Lost = 1 }, "duplicates": func(p *loadtest.Phase) { p.Duplicates = 1 },
		"reordered": func(p *loadtest.Phase) { p.Reordered = 1 }, "errors": func(p *loadtest.Phase) { p.Errors = 1 },
	} {
		got := summarize("c", append(append([]loadtest.Result{}, three...), result(true, ms, ms, mod)))
		if got.Status != "FAILED" {
			t.Errorf("%s: status %q, want FAILED", name, got.Status)
		}
	}
	// a run with a fault is unusable for a comparison, but its fault is still counted
	got := summarize("c", []loadtest.Result{result(true, ms, ms, func(p *loadtest.Phase) { p.Lost = 4 })})
	if got.Lost != 4 || got.Status != "FAILED" {
		t.Errorf("%+v", got)
	}
}

// The report says which schedule lag a usable run stayed within.
func TestSuiteReportNamesTheScheduleLagLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.md")
	if err := writeReport(path, suiteMeta{suite: "smoke"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	rep, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(rep), "generator kept within 5ms of its schedule") {
		t.Fatalf("the report does not name the 5ms limit: %v\n%s", err, rep)
	}
}

func TestMedian(t *testing.T) {
	ms := time.Millisecond
	for _, c := range []struct {
		in   []time.Duration
		want time.Duration
	}{{nil, 0}, {[]time.Duration{5 * ms}, 5 * ms}, {[]time.Duration{9 * ms, 1 * ms, 5 * ms}, 5 * ms}, {[]time.Duration{4 * ms, 2 * ms}, 3 * ms}} {
		if got := median(c.in); got != c.want {
			t.Errorf("median(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

// A suite run writes what the next person needs: the environment, one benchmark line per run
// in one file for benchstat, the JSON of every run, and a report.
func TestRunSuiteWritesTheFiles(t *testing.T) {
	dir := t.TempDir()
	var out, errb bytes.Buffer
	if code := run([]string{"--suite", "smoke", "--runs", "2", "--out", dir}, &out, &errb); code != 3 { // under three runs cannot say
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	cases, _ := suiteCases("smoke", 1, 5*time.Second)
	bench, err := os.ReadFile(filepath.Join(dir, "all.txt"))
	if err != nil || strings.Count(string(bench), "BenchmarkLoad/") != len(cases)*2 {
		t.Fatalf("all.txt: %v, %d lines for %d cases of 2 runs\n%s", err, strings.Count(string(bench), "BenchmarkLoad/"), len(cases), bench)
	}
	for _, c := range cases {
		for _, n := range []string{"1", "2"} {
			if _, err := os.Stat(filepath.Join(dir, "runs", c.name+"."+n+".json")); err != nil {
				t.Errorf("missing run file: %v", err)
			}
		}
	}
	env, err := os.ReadFile(filepath.Join(dir, "environment.txt"))
	if err != nil || !strings.Contains(string(env), "go_version") || !strings.Contains(string(env), "transport") {
		t.Fatalf("environment.txt: %v\n%s", err, env)
	}
	rep, err := os.ReadFile(filepath.Join(dir, "report.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if !strings.Contains(string(rep), c.name) {
			t.Errorf("the report does not mention %s", c.name)
		}
	}
	if !strings.Contains(string(rep), "usable") {
		t.Errorf("the report does not say how many runs were usable:\n%s", rep)
	}
}

func TestRunSuiteRefusesWhatItWouldIgnore(t *testing.T) {
	dir := t.TempDir()
	for name, c := range map[string]struct {
		args []string
		want string
	}{
		"no out directory":           {[]string{"--suite", "smoke"}, "--suite needs --out"},
		"zero runs":                  {[]string{"--suite", "smoke", "--out", dir, "--runs", "0"}, "--runs must be at least 1"},
		"unknown suite":              {[]string{"--suite", "nope", "--out", dir}, `unknown suite "nope"`},
		"a scenario flag is ignored": {[]string{"--suite", "smoke", "--out", dir, "--followers", "5"}, "would be ignored: --followers"},
		"a scenario name is ignored": {[]string{"--suite", "smoke", "--out", dir, "--scenario", "idle"}, "would be ignored: --scenario"},
		"an objective is ignored":    {[]string{"--suite", "smoke", "--out", dir, "--slo-p99", "1s"}, "would be ignored: --slo-p99"},
		"a profile flag is ignored":  {[]string{"--suite", "smoke", "--out", dir, "--cpuprofile", filepath.Join(dir, "c.pprof")}, "would be ignored: --cpuprofile"},
		"runs without a suite":       {[]string{"--runs", "3"}, "--runs belongs to --suite"},
	} {
		var out, errb bytes.Buffer
		if code := run(c.args, &out, &errb); code != 2 || !strings.Contains(errb.String(), c.want) {
			t.Errorf("%s: exit %d, want 2 and %q: %s", name, code, c.want, errb.String())
		}
	}
}

// A run that cannot be carried out ends the suite with exit 4, and the report says how far it
// got and why, so that the files written so far are not mistaken for a complete result.
func TestRunSuiteEndsEarlyAndSaysSo(t *testing.T) {
	l := startServer(t, "right-token")
	t.Setenv(tokenEnv, "wrong-token")
	dir := t.TempDir()
	var out, errb bytes.Buffer
	args := []string{"--suite", "smoke", "--runs", "2", "--out", dir, "--transport", "ws", "--url", l.WebSocketURL}
	if code := run(args, &out, &errb); code != 4 {
		t.Fatalf("exit %d, want 4: %s", code, errb.String())
	}
	rep, err := os.ReadFile(filepath.Join(dir, "report.md"))
	if err != nil || !strings.Contains(string(rep), "ended early") {
		t.Fatalf("report: %v\n%s", err, rep)
	}
	if !strings.Contains(errb.String(), "ended early") {
		t.Fatalf("stderr does not say it: %q", errb.String())
	}
}

func TestRunSuiteFailsOnAnUnwritableDirectory(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(bad, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if code := run([]string{"--suite", "smoke", "--runs", "1", "--out", filepath.Join(bad, "sub")}, &out, &errb); code != 4 {
		t.Fatalf("exit %d, want 4: %s", code, errb.String())
	}
}

// The suite can read a server's metrics like a single run does.
func TestRunSuiteKeepsTheServerNumbersOfEachRun(t *testing.T) {
	dir := t.TempDir()
	var out, errb bytes.Buffer
	if code := run([]string{"--suite", "smoke", "--runs", "1", "--out", dir}, &out, &errb); code != 3 { // under three runs cannot say
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	b, err := os.ReadFile(filepath.Join(dir, "runs", "fanout-followers-2.1.json"))
	if err != nil || !strings.Contains(string(b), "robotelos.stream.frames") {
		t.Fatalf("the run file lacks the server numbers: %v\n%s", err, b)
	}
}
