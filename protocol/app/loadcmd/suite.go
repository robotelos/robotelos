// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadcmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/internal/clikit"
	"github.com/robotelos/robotelos/protocol/loadtest"
)

// A suite is a fixed matrix of cases run in sequence, each several times, so that a baseline is
// one command on the machine that measures it. Design: docs/architecture/measurement-design.md,
// section 9.

// suiteCase is one scenario with its parameters under a name that is also its file name.
type suiteCase struct {
	name     string
	scenario string
	p        params
}

// suiteCases returns the matrix of a suite. The baseline grows the number of connections to a
// thousand in each scenario; the smoke suite is small and quick, for the tests.
func suiteCases(name string, seed uint64, drain time.Duration) ([]suiteCase, error) {
	base := params{seed: seed, drain: drain}
	with := func(f func(*params)) params { p := base; f(&p); return p }
	var cs []suiteCase
	switch name {
	case "baseline":
		for _, n := range []int{1, 10, 100, 1000} {
			iv := 10 * time.Millisecond
			if n >= 1000 {
				iv = 20 * time.Millisecond // a thousand deliveries per event need room in the schedule
			}
			cs = append(cs, suiteCase{"fanout-followers-" + strconv.Itoa(n), "fanout", with(func(p *params) {
				p.followers, p.events, p.warmup, p.interval = n, 300, 30, iv
			})})
		}
		for _, n := range []int{10, 100} {
			cs = append(cs, suiteCase{"many-conversations-" + strconv.Itoa(n), "many", with(func(p *params) {
				p.conversations, p.followers, p.events, p.warmup, p.interval = n, 2, 100, 10, 20*time.Millisecond
			})})
		}
		for _, n := range []int{100, 1000} {
			cs = append(cs, suiteCase{"idle-connections-" + strconv.Itoa(n), "idle", with(func(p *params) {
				p.followers, p.hold = n, 30*time.Second
			})})
		}
		for _, n := range []int{100, 1000} {
			cs = append(cs, suiteCase{"reconnect-followers-" + strconv.Itoa(n), "reconnect", with(func(p *params) {
				p.followers, p.before, p.during = n, 20, 50
			})})
		}
	case "smoke":
		cs = []suiteCase{
			{"fanout-followers-2", "fanout", with(func(p *params) { p.followers, p.events, p.warmup, p.interval = 2, 8, 2, 100*time.Millisecond })},
			{"many-conversations-2", "many", with(func(p *params) {
				p.conversations, p.followers, p.events, p.warmup, p.interval = 2, 2, 6, 2, 100*time.Millisecond
			})},
			{"idle-connections-3", "idle", with(func(p *params) { p.followers, p.hold = 3, 20*time.Millisecond })},
			{"reconnect-followers-2", "reconnect", with(func(p *params) { p.followers, p.before, p.during = 2, 2, 3 })},
		}
	default:
		return nil, fmt.Errorf("unknown suite %q (known: baseline, smoke)", name)
	}
	return cs, nil
}

// minUsableRuns is how many usable runs a case needs before a number is claimed for it.
const minUsableRuns = 3

// caseSummary is what the runs of one case say. The medians are over the usable runs; the fault
// counts are over all runs, because a lost event matters whether or not the generator kept up.
type caseSummary struct {
	Name              string
	Runs, Usable      int
	P50, P99, Max     time.Duration
	Lost, Duplicates  int64
	Reordered, Errors int64
	Status            string // ok, inconclusive or FAILED
}

func summarize(name string, rs []loadtest.Result) caseSummary {
	s := caseSummary{Name: name, Runs: len(rs)}
	var p50, p99, mx []time.Duration
	for _, r := range rs {
		p := r.Steady
		s.Lost += p.Lost
		s.Duplicates += p.Duplicates
		s.Reordered += p.Reordered
		s.Errors += p.Errors
		if !r.Usable() || p.Latency == nil {
			continue
		}
		s.Usable++
		p50 = append(p50, p.Latency.Quantile(0.5))
		p99 = append(p99, p.Latency.Quantile(0.99))
		mx = append(mx, p.Latency.Max())
	}
	s.P50, s.P99, s.Max = median(p50), median(p99), median(mx)
	switch {
	case s.Lost+s.Duplicates+s.Reordered+s.Errors > 0:
		s.Status = "FAILED"
	case s.Usable < minUsableRuns:
		s.Status = "inconclusive"
	default:
		s.Status = "ok"
	}
	return s
}

// usableCase reports whether enough runs of a case of a suite are usable for a number.
func usableCase(rs []loadtest.Result) bool { return summarize("", rs).Usable >= minUsableRuns }

// median is the middle value, or the mean of the two middle ones; zero for no values.
func median(ds []time.Duration) time.Duration {
	if len(ds) == 0 {
		return 0
	}
	s := slices.Clone(ds)
	slices.Sort(s)
	if n := len(s); n%2 == 0 {
		return (s[n/2-1] + s[n/2]) / 2
	}
	return s[len(s)/2]
}

// suiteMeta says what a suite ran against, for the environment file and the report.
type suiteMeta struct {
	suite, transport string
	conn             connection
	seed             uint64
	runs             int
	started          time.Time
	judge            *judging // nil: the cases are not judged
}

// runSuite runs every case runs times against tg and writes the results to out: all.txt (one
// benchmark line per run), runs/<case>.<n>.json, environment.txt and report.md, and one record
// per case in a directory of its own, named by its run id. A judged suite runs a case with a slow
// timing again; those runs are only in the record of the case. It closes tg before it writes the
// records. It returns the exit status of the worst case. A run that cannot be carried out ends
// the suite, and the report written so far says how far it got.
func runSuite(ctx context.Context, tg *target, cases []suiteCase, meta suiteMeta, out string, stderr io.Writer) int {
	technical := func(err error) int {
		say(stderr, "%v\n", err)
		return loadtest.ExitTechnicalError
	}
	if err := os.MkdirAll(filepath.Join(out, "runs"), 0o755); err != nil {
		return technical(fmt.Errorf("create %s: %w", out, err))
	}
	if err := writeEnvironment(filepath.Join(out, "environment.txt"), meta); err != nil {
		return technical(err)
	}
	bench, err := os.Create(filepath.Join(out, "all.txt"))
	if err != nil {
		return technical(fmt.Errorf("create all.txt: %w", err))
	}
	defer func() { _ = bench.Close() }()

	var summaries []caseSummary
	var pending []pendingRecord
	var failure error
	for _, c := range cases {
		if ctx.Err() != nil || failure != nil {
			break
		}
		started := time.Now()
		runID := recordID(started, meta.suite, c.name)
		var loadStart time.Time
		var loadTook time.Duration
		p := pendingRecord{record: newRecord(recordInfo{suite: meta.suite, caseName: c.name, scenario: c.scenario, transport: meta.transport, seed: meta.seed, conn: meta.conn, warmup: c.p.warmup, runs: meta.runs, agent: c.p.agent}, runID, started)}
		failure = func() error {
			build, err := newScenario(c.scenario, c.p)
			if err != nil {
				return fmt.Errorf("case %s: %w", c.name, err)
			}
			if meta.judge != nil {
				if _, err := meta.judge.begin(ctx, tg, c.scenario, c.p); err != nil {
					return fmt.Errorf("case %s: %w", c.name, err)
				}
			}
			endMark, err := markRun(ctx, meta.conn, runID, meta.suite, stderr)
			if err != nil {
				return fmt.Errorf("case %s: %w", c.name, err)
			}
			defer endMark()
			if meta.judge != nil {
				loadStart = meta.judge.clock.now()
				defer func() { loadTook = meta.judge.clock.now().Sub(loadStart) }()
			}
			for n := 1; n <= meta.runs; n++ {
				res, err := measure(ctx, tg, build(tg.dial), runID, stderr)
				if err != nil {
					return fmt.Errorf("case %s, run %d: %w", c.name, n, err)
				}
				p.results, p.names = append(p.results, res), append(p.names, strconv.Itoa(n))
				if err := saveRun(out, c.name, n, res, bench); err != nil {
					return err
				}
				say(stderr, "%s run %d/%d: usable=%v\n", c.name, n, meta.runs, res.Usable())
			}
			return nil
		}()
		summary := summarize(c.name, p.results)
		summaries = append(summaries, summary)
		p.finishMeasuring(time.Since(started), failure, ctx.Err() != nil)
		p.record.Generator.Usable = usableCase(p.results)
		if meta.judge != nil {
			p.again = caseRun{scenario: c.scenario, p: c.p, runs: meta.runs, usable: usableCase}
			meta.judge.settle(ctx, &p, loadStart, loadTook)
		}
		pending = append(pending, p)
	}
	if meta.judge != nil {
		meta.judge.judge(ctx, pending)
		meta.judge.confirm(ctx, tg, meta.conn, pending, failure, stderr)
		meta.judge.link(pending)
	}
	tg.close() // before the records: only then is an in-process server's data gone
	var codes []int
	for _, p := range pending {
		codes = append(codes, p.write(out, meta.conn, stderr))
	}
	if ctx.Err() != nil {
		codes = append(codes, loadtest.ExitCancelled)
	}
	if failure != nil {
		say(stderr, "suite ended early: %v\n", failure)
	}
	if err := writeReport(filepath.Join(out, "report.md"), meta, summaries, failure); err != nil {
		codes = append(codes, technical(err))
	}
	return worstExit(codes)
}

func saveRun(out, name string, n int, res loadtest.Result, bench io.Writer) (err error) {
	f, err := os.Create(filepath.Join(out, "runs", name+"."+strconv.Itoa(n)+".json"))
	if err != nil {
		return fmt.Errorf("create run file: %w", err)
	}
	defer func() {
		if cerr := f.Close(); err == nil && cerr != nil {
			err = fmt.Errorf("close run file: %w", cerr)
		}
	}()
	if err := res.WriteJSON(f); err != nil {
		return fmt.Errorf("write run file: %w", err)
	}
	return res.WriteBench(bench)
}

func writeEnvironment(path string, m suiteMeta) error {
	e := loadtest.CurrentEnv()
	where := "a server the tool started"
	if m.conn.url != "" {
		where = m.conn.redact(m.conn.url)
	}
	lines := []string{
		"suite: " + m.suite,
		"runs_per_case: " + strconv.Itoa(m.runs),
		"transport: " + m.transport,
		"target: " + where,
		"started: " + m.started.UTC().Format(time.RFC3339),
		"go_version: " + e.GoVersion,
		"os: " + e.OS,
		"cpu: " + e.CPU,
		"gomaxprocs: " + strconv.Itoa(e.GOMAXPROCS),
		"commit: " + e.Commit,
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		return fmt.Errorf("write environment: %w", err)
	}
	return nil
}

func writeReport(path string, m suiteMeta, ss []caseSummary, failure error) error {
	var b strings.Builder
	fmt.Fprintf(&b, "# robotelos-load suite %s\n\n", m.suite)
	fmt.Fprintf(&b, "Started %s. Transport %s, %d runs per case. Medians are over the usable runs of a case; a run is usable when the\n",
		m.started.UTC().Format(time.RFC3339), m.transport, m.runs)
	fmt.Fprintf(&b, "generator kept within %v of its schedule and nothing was lost, repeated, reordered or failed. A case needs ", loadtest.MaxUsableScheduleLag)
	fmt.Fprintf(&b, "%d usable runs before it gets a number.\n\n", minUsableRuns)
	b.WriteString("| Case | Runs | Usable | p50 | p99 | max | Lost | Duplicates | Reordered | Errors | Status |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|---|---|---|\n")
	for _, s := range ss {
		p50, p99, mx := "-", "-", "-"
		if s.Usable > 0 {
			p50, p99, mx = s.P50.String(), s.P99.String(), s.Max.String()
		}
		fmt.Fprintf(&b, "| %s | %d | %d | %s | %s | %s | %d | %d | %d | %d | %s |\n",
			s.Name, s.Runs, s.Usable, p50, p99, mx, s.Lost, s.Duplicates, s.Reordered, s.Errors, s.Status)
	}
	if failure != nil {
		fmt.Fprintf(&b, "\n**The suite ended early:** %s\n", m.conn.redact(failure.Error()))
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		return fmt.Errorf("write report: %w", err)
	}
	return nil
}

// checkSuiteFlags refuses a suite that would silently ignore a flag the user gave: the matrix
// fixes the scenario and its sizes.
func checkSuiteFlags(set map[string]bool, runs int, out string) error {
	var ignored []string
	for _, f := range []string{
		"scenario", "followers", "conversations", "hold", "before", "during", "events", "warmup", "interval",
		"bench", "slo-p99", "cpuprofile", "mutexprofile", "memprofile", "pprof-url", "pprof-dir", "pprof-seconds",
	} {
		if set[f] {
			ignored = append(ignored, "--"+f)
		}
	}
	switch {
	case set["agent"]:
		return errors.New("--agent does not apply to --suite: a suite takes the agent of its cases, and the built-in suites run mock")
	case len(ignored) > 0:
		return fmt.Errorf("a suite fixes its own cases; these flags would be ignored: %s", strings.Join(ignored, " "))
	case out == "":
		return errors.New("--suite needs --out, the directory for the results")
	case runs < 1:
		return errors.New("--runs must be at least 1")
	}
	return nil
}

// runSuiteCommand is the --suite mode of the command: it checks the flags, opens the target and
// runs the suite. A bad argument is a usage mistake; the exit status of the suite is an ExitError.
func runSuiteCommand(ctx context.Context, suite string, runs int, out string, set map[string]bool, transportName string, conn connection, metricsURL string, drain time.Duration, seed uint64, j *judging, stderr io.Writer) error {
	if err := checkSuiteFlags(set, runs, out); err != nil {
		return clikit.Usage(err)
	}
	cases, err := suiteCases(suite, seed, drain)
	if err != nil {
		return clikit.Usage(err)
	}
	if err := checkRemoteFlags(conn.url, metricsURL, "", "", 0); err != nil {
		return err
	}
	tg, code, err := openTarget(transportName, conn.url, metricsURL, conn.token)
	if err != nil {
		return targetError(code, err, stderr)
	}
	defer tg.close()
	meta := suiteMeta{suite: suite, transport: transportName, conn: conn, seed: seed, runs: runs, started: time.Now(), judge: j}
	return exitStatus(runSuite(ctx, tg, cases, meta, out, stderr))
}
