// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadcmd

// Judging a run (--judge, docs/architecture/stress-test-plan.md, ST15b). Each case is timed so that
// its window holds its load and nothing else:
//
//	warm-up | quiet 2E | S load ... W | quiet E | T: the next case, or the queries
//
// E is the export interval of stress/queries.json, S the start of the load, W = S + max(measured,
// 60 s) and T = W + E. The queries are asked for the time T over a range of W - S + 2E. A single
// run and each case of a suite are timed alike. All records are judged after the last T. A case with
// a timing above its limit is then run again loadtest.Confirmations times, each run timed the same
// way and asked about its own window, and its slow timings are judged by the median. Only then is
// the target released and every record written once. The target must serve no one else meanwhile.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/robotelos/robotelos/protocol/loadtest"
)

// clock is the time a judged run waits by.
type clock struct {
	now   func() time.Time
	sleep func(ctx context.Context, until time.Time) error // returns early with the error of ctx
}

func wallClock() clock {
	// Without the monotonic reading: the times are compared with those of the backend.
	now := func() time.Time { return time.Now().Round(0).UTC() }
	return clock{now: now, sleep: func(ctx context.Context, until time.Time) error {
		for d := until.Sub(now()); d > 0; d = until.Sub(now()) {
			select {
			case <-time.After(d):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return ctx.Err()
	}}
}

// judging is what a run needs to be judged; nil means it is not.
type judging struct {
	set       loadtest.QuerySet
	grafana   loadtest.Grafana
	stressDir string
	clock     clock
}

// newJudging checks what --judge needs, before anything runs.
func newJudging(conn connection, out, stressDir string, clk clock) (*judging, error) {
	for _, need := range [][2]string{{"--url", conn.url}, {"--out", out}, {"--grafana-url", conn.grafanaURL}, {"--environment", conn.environment}} {
		if need[1] == "" {
			return nil, fmt.Errorf("--judge needs %s (a --target may give the url, the Grafana and the environment)", need[0])
		}
	}
	set, err := readQueries(stressDir)
	if err != nil {
		return nil, fmt.Errorf("--judge: %w", err)
	}
	return &judging{set: set, grafana: loadtest.Grafana{URL: conn.grafanaURL, Token: conn.grafanaToken}, stressDir: stressDir, clock: clk}, nil
}

// warmUpParams is the scenario at a small size: enough that every counter of it exists.
func warmUpParams(p params) params {
	p.followers, p.conversations = min(p.followers, 2), min(p.conversations, 2)
	p.events, p.warmup = min(p.events, 3), 0
	p.before, p.during = min(p.before, 2), min(p.during, 2)
	p.hold = min(p.hold, 100*time.Millisecond)
	return p
}

// begin warms the target up, keeps it quiet and returns the time the load may start.
func (j *judging) begin(ctx context.Context, tg *target, scenario string, p params) (time.Time, error) {
	build, err := newScenario(scenario, warmUpParams(p))
	if err != nil {
		return time.Time{}, fmt.Errorf("warm-up: %w", err)
	}
	if _, err := build(tg.dial).Run(ctx); err != nil {
		return time.Time{}, fmt.Errorf("warm-up: %w", err)
	}
	if err := j.clock.sleep(ctx, j.clock.now().Add(2*j.set.ExportInterval)); err != nil {
		return time.Time{}, fmt.Errorf("quiet before the load: %w", err)
	}
	return j.clock.now(), nil
}

// settle gives the record the window of a load from start that took measured, and keeps the
// target quiet until the time the window is asked about. A cancel marks the record.
func (j *judging) settle(ctx context.Context, p *pendingRecord, start time.Time, measured time.Duration) {
	r := &p.record
	if r.Cancelled || r.Error != "" || start.IsZero() {
		return
	}
	w := loadtest.NewWindow(start, measured, j.set.ExportInterval)
	r.StartedAt, r.Duration, r.Window = start, measured, &w
	if j.clock.sleep(ctx, w.Evaluate) != nil {
		r.Cancelled = true
	}
}

// judge asks the queries about every record that can be judged. After a cancel no record is, and
// each says that it was cancelled, so that none passes without its queries.
func (j *judging) judge(ctx context.Context, pending []pendingRecord) {
	for i := range pending {
		r := &pending[i].record
		if ctx.Err() == nil && r.Error == "" && !r.Cancelled {
			if err := j.judgeRecord(ctx, &pending[i]); err != nil {
				r.Error = err.Error()
			}
		}
	}
	if ctx.Err() != nil {
		for i := range pending {
			pending[i].record.Cancelled = true
		}
	}
}

func (j *judging) judgeRecord(ctx context.Context, p *pendingRecord) error {
	r := &p.record
	if r.Window == nil {
		return errors.New("judge: the run has no window")
	}
	env, ok := loadtest.BaselineKey(r.Target)
	if !ok {
		return errors.New("judge: no environment to take the baseline of")
	}
	// Every record of the tool states its load, with its agent.
	id := loadtest.BaselineID{Environment: env, Suite: r.Suite, Case: r.BaselineCase(), Agent: loadtest.AgentOrMock(r.Load.Agent)}
	base, err := loadtest.ReadBaselineOf(j.stressDir, id)
	if err != nil {
		return fmt.Errorf("judge: %w", err)
	}
	answers, sources := j.ask(ctx, *r, r.Window)
	p.sources = sources
	judged, err := loadtest.Judge(*r, j.set, answers, base, j.clock.now())
	if err != nil {
		return fmt.Errorf("judge: %w", err)
	}
	r.Queries = judged.Queries
	return nil
}

// ask asks the queries that apply to the run about one window of it.
func (j *judging) ask(ctx context.Context, r loadtest.RunRecord, w *loadtest.Window) (map[string]loadtest.Answer, loadtest.Sources) {
	r.Window = w
	return j.grafana.QueryWithSources(ctx, j.set.Expressions(r), w.Evaluate)
}

// link gives the findings of every record their links, once nothing about a verdict is left to
// decide. They are of the window of the first run.
func (j *judging) link(pending []pendingRecord) {
	for i := range pending {
		pending[i].record = loadtest.AddLinks(pending[i].record, j.set, j.grafana.URL, pending[i].sources)
	}
}

// caseRun is what it takes to run a case again: its load and the rule by which its path, the
// single run or the suite, says whether the generator was usable.
type caseRun struct {
	scenario string
	p        params
	runs     int
	usable   func([]loadtest.Result) bool
}

// repeat runs the whole case once more: warm-up, quiet, annotation, the same measurements and
// the quiet after them. It profiles nothing and writes no file; the results go into the record.
func (j *judging) repeat(ctx context.Context, tg *target, conn connection, r loadtest.RunRecord, c caseRun, stderr io.Writer) (loadtest.Repetition, []loadtest.Result) {
	started := time.Now()
	var results []loadtest.Result
	var loadStart time.Time
	var loadTook time.Duration
	err := func() error {
		build, err := newScenario(c.scenario, c.p)
		if err != nil {
			return err
		}
		if _, err := j.begin(ctx, tg, c.scenario, c.p); err != nil {
			return err
		}
		endMark, err := markRun(ctx, conn, r.RunID, r.Suite, stderr)
		if err != nil {
			return err
		}
		defer endMark()
		loadStart = j.clock.now()
		defer func() { loadTook = j.clock.now().Sub(loadStart) }()
		for n := 1; n <= c.runs; n++ {
			res, err := measure(ctx, tg, build(tg.dial), r.RunID, stderr)
			if err != nil {
				return fmt.Errorf("run %d: %w", n, err)
			}
			results = append(results, res)
		}
		return nil
	}()
	p := pendingRecord{results: results}
	p.finishMeasuring(time.Since(started), err, ctx.Err() != nil)
	p.record.Generator.Usable = c.usable(results)
	j.settle(ctx, &p, loadStart, loadTook)
	got := p.record
	return loadtest.Repetition{Window: got.Window, Metrics: got.Metrics, Generator: got.Generator, Cancelled: got.Cancelled, Error: got.Error}, results
}

// confirm runs every case with a slow timing again and judges the timing by the median, while the
// target is still open. The first repetition that fails or is cancelled ends all confirmations, as
// does a suite that ended early (failure): what is left unconfirmed is not judged, so that no
// value measured once is a FAIL. A cancel marks the records it kept from being confirmed.
func (j *judging) confirm(ctx context.Context, tg *target, conn connection, pending []pendingRecord, failure error, stderr io.Writer) {
	stopped := "" // why no further repetition is run
	if failure != nil {
		stopped = "the suite ended early"
	}
	for i := range pending {
		p := &pending[i]
		if !loadtest.HasSlowTiming(p.record, j.set) {
			continue
		}
		var done []loadtest.Repeated
		var reps []loadtest.Repetition
		for len(done) < loadtest.Confirmations && stopped == "" && ctx.Err() == nil {
			say(stderr, "%s: a timing is above its limit, repetition %d/%d\n", p.record.BaselineCase(), len(done)+1, loadtest.Confirmations)
			rep, results := j.repeat(ctx, tg, conn, p.record, p.again, stderr)
			var answers map[string]loadtest.Answer
			if !rep.Cancelled && rep.Error == "" {
				answers, _ = j.ask(ctx, p.record, rep.Window)
				rep.Cancelled = ctx.Err() != nil
			}
			done, reps = append(done, loadtest.Repeated{Repetition: rep, Answers: answers}), append(reps, rep)
			p.repeats = append(p.repeats, results)
			switch {
			case rep.Cancelled:
				stopped = "a repetition was cancelled"
			case rep.Error != "":
				stopped = "a repetition could not be carried out"
			}
		}
		why := stopped
		if ctx.Err() != nil {
			why, p.record.Cancelled = "the run was cancelled", true
		}
		if why == "" {
			confirmed, err := loadtest.Confirm(p.record, j.set, done, j.clock.now())
			if err == nil {
				p.record = confirmed
				continue
			}
			p.record.Error, why = err.Error(), "the repetitions could not be judged"
		}
		p.record = loadtest.Unconfirmed(p.record, j.set, reps, why)
	}
}
