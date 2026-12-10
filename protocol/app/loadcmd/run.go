// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadcmd

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"github.com/robotelos/robotelos/protocol/loadtest"
)

// Run runs the robotelos-load command line and returns the exit status. The caller has already
// handled --version.
func Run(args []string, stdout, stderr io.Writer) int {
	return run(args, stdout, stderr)
}

func run(args []string, stdout, stderr io.Writer) int {
	return runContext(context.Background(), args, stdout, stderr)
}

// runContext is run under a context; cancelling it is what Ctrl-C does.
func runContext(parent context.Context, args []string, stdout, stderr io.Writer) int {
	return runWith(parent, wallClock(), args, stdout, stderr)
}

// runWith is runContext with the clock a judged run waits by.
func runWith(parent context.Context, clk clock, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("robotelos-load", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		scenario      = fs.String("scenario", "fanout", "scenario to run: fanout, many, idle or reconnect")
		followers     = fs.Int("followers", 10, "connections that follow a conversation (idle: the idle connections)")
		conversations = fs.Int("conversations", 10, "conversations at once (many)")
		hold          = fs.Duration("hold", 5*time.Second, "how long the connections idle before the probe (idle)")
		before        = fs.Int("before", 20, "events every follower has before the storm (reconnect)")
		during        = fs.Int("during", 20, "events sent while all followers are gone (reconnect)")
		events        = fs.Int("events", 200, "events in the measured phase")
		warmup        = fs.Int("warmup", 20, "events before it, sent and checked but not measured")
		interval      = fs.Duration("interval", 10*time.Millisecond, "time between two sends")
		drain         = fs.Duration("drain", 5*time.Second, "how long to wait for the last event at every follower")
		seed          = fs.Uint64("seed", 1, "seed recorded in the result")
		benchFile     = fs.String("bench", "", "append the result as a Go benchmark line to this file, for benchstat")
		transportName = fs.String("transport", "pipe", "binding to measure: pipe (in process), ws, grpc or sse")
		url           = fs.String("url", "", "server to dial (ws or sse URL, gRPC host:port); empty starts a server on loopback. The token is read from "+tokenEnv)
		metricsURL    = fs.String("metrics-url", "", "Prometheus endpoint of the server at -url (it exports it when OTEL_METRICS_EXPORTER=prometheus); the change over the run goes into the result")
		pprofURL      = fs.String("pprof-url", "", "diagnostics listener of the server at -url (see -diag-addr); its profiles are written to -pprof-dir")
		pprofDir      = fs.String("pprof-dir", "", "directory for the profiles of the server at -pprof-url")
		pprofSeconds  = fs.Int("pprof-seconds", 10, "length of the server CPU profile; set it to about the measured phase")
		cpuProfile    = fs.String("cpuprofile", "", "write a CPU profile of the run to this file")
		mutexProfile  = fs.String("mutexprofile", "", "write a mutex contention profile of the run to this file")
		memProfile    = fs.String("memprofile", "", "write a heap profile at the end of the run to this file")
		suiteName     = fs.String("suite", "", "run a fixed suite of cases instead of one scenario: baseline or smoke; it writes its results to -out")
		runs          = fs.Int("runs", 6, "runs of each case of a suite; six is the least benchstat can give an interval for")
		out           = fs.String("out", "", "directory for run records, and for the results of a suite; the exit status is then that of the record (0 pass, 1 fail, 3 incomplete, 4 technical error, 5 cancelled)")
		sloP99        = fs.Duration("slo-p99", 0, "objective: the run fails when p99 latency exceeds this (0 means none)")
		grafanaURL    = fs.String("grafana-url", "", "Grafana to annotate with the start and end of the run (off when empty); a token is read from "+grafanaTokenEnv)
		targetFlag    = fs.String("target", "", "name of a target of the target file; flags override what it says")
		targetsPath   = fs.String("targets", "", "target file (default: "+targetsEnv+", else ~/.robotelos/stress-targets.yaml)")
		environment   = fs.String("environment", "", "environment the target is expected to be, for the record and the baseline")
		judge         = fs.Bool("judge", false, "judge the run (or each case of the suite) by the queries of -stress-dir against its baseline; needs -url, -out, a Grafana and an environment; adds a warm-up and quiet pauses, at least 105 s per case, and two more such runs of a case with a slow timing")
		stressDir     = fs.String("stress-dir", "stress", "directory with queries.json and baselines/<env>/<suite>[/<agent>]/<case>.json, the agent directory only for an agent other than mock (with -judge and -accept-baseline)")
		agent         = fs.String("agent", loadtest.MockAgent, "agent the conversations of a single run are created with; another than mock needs -url, or -targets with -target. A suite takes the agent of its cases; the built-in suites run mock")
		accept        = fs.Bool(acceptFlag, false, "accept the baselines of the stored runs below the directories given after the flags, into -stress-dir; takes no other flag and asks no server")
	)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	set := map[string]bool{} // the flags the user gave, as opposed to their defaults
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	if *accept {
		return runAccept(set, *stressDir, fs.Args(), stderr)
	}
	if *suiteName == "" {
		switch {
		case set["runs"]:
			say(stderr, "-runs belongs to -suite\n")
			return 2
		case set["out"] && *out == "":
			say(stderr, "-out needs a directory\n")
			return 2
		}
	}
	conn, err := resolveConnection(connectionFlags{
		set: set, target: *targetFlag, targets: *targetsPath, environment: *environment, url: *url, grafanaURL: *grafanaURL,
	})
	if err != nil {
		say(stderr, "%v\n", err)
		return 2
	}
	if err := checkAgent(*agent, conn); *suiteName == "" && err != nil {
		say(stderr, "%v\n", err)
		return 2
	}
	if *out != "" {
		// Once, from the working directory: the Writer alone would resolve from the repository root.
		if *out, err = filepath.Abs(*out); err != nil {
			say(stderr, "-out: %v\n", err)
			return 2
		}
		if err := conn.checkSecrets(); err != nil {
			say(stderr, "-out: %v\n", err)
			return 2
		}
	}
	var j *judging
	switch {
	case *judge:
		if j, err = newJudging(conn, *out, *stressDir, clk); err != nil {
			say(stderr, "%v\n", err)
			return 2
		}
	case set["stress-dir"]:
		say(stderr, "-stress-dir belongs to -judge\n")
		return 2
	}
	ctx, stop := signal.NotifyContext(parent, os.Interrupt)
	defer stop()
	if *suiteName != "" {
		return runSuiteCommand(ctx, *suiteName, *runs, *out, set, *transportName, conn, *metricsURL, *drain, *seed, j, stderr)
	}
	sp := params{
		followers: *followers, conversations: *conversations, events: *events, warmup: *warmup,
		before: *before, during: *during, interval: *interval, drain: *drain, hold: *hold, seed: *seed, agent: *agent,
	}
	build, err := newScenario(*scenario, sp)
	if err != nil {
		say(stderr, "%v\n", err)
		return 2
	}

	if code := checkRemoteFlags(conn.url, *metricsURL, *pprofURL, *pprofDir, *pprofSeconds, stderr); code != 0 {
		return code
	}
	tg, code, err := openTarget(*transportName, conn.url, *metricsURL, conn.token)
	if err != nil {
		say(stderr, "%v\n", err)
		return code
	}
	defer tg.close()

	if *out != "" {
		if err := os.MkdirAll(*out, 0o750); err != nil {
			say(stderr, "create %s: %v\n", *out, err)
			return loadtest.ExitTechnicalError
		}
	}
	started := time.Now()
	runID := loadtest.NewRunID(started, loadtest.CurrentEnv().Commit, *scenario)
	if *out != "" {
		runID = recordID(started, *scenario, "")
	}

	var loadStart time.Time // of a judged run, with the time the load took
	var loadTook time.Duration
	// measureOnce returns the result when there is one, also when something after it failed.
	measureOnce := func() (res *loadtest.Result, err error) {
		if j != nil {
			if _, err := j.begin(ctx, tg, *scenario, sp); err != nil {
				return nil, err
			}
		}
		endMark, err := markRun(ctx, conn, runID, *scenario, stderr)
		if err != nil {
			return nil, err
		}
		defer endMark()
		prof, err := startProfiles(*cpuProfile, *mutexProfile, *memProfile)
		if err != nil {
			return nil, err
		}
		var remote *loadtest.RemoteRun
		if *pprofURL != "" {
			remote, err = loadtest.RemoteProfiler{BaseURL: *pprofURL, Dir: *pprofDir, CPUSeconds: *pprofSeconds}.Start(ctx)
			if err != nil {
				return nil, fmt.Errorf("remote profile: %w", err)
			}
		}
		if j != nil {
			loadStart = j.clock.now()
		}
		r, err := measure(ctx, tg, build(tg.dial), runID, stderr)
		if j != nil {
			loadTook = j.clock.now().Sub(loadStart)
		}
		if err == nil {
			res = &r
		}
		if remote != nil {
			if ferr := remote.Finish(ctx); ferr != nil {
				return res, fmt.Errorf("remote profile: %w", ferr)
			}
		}
		if perr := prof.stop(); perr != nil {
			return res, fmt.Errorf("profile: %w", perr)
		}
		if err != nil {
			return nil, fmt.Errorf("run: %w", err)
		}
		return res, nil
	}
	res, runErr := measureOnce()
	duration := time.Since(started)
	if runErr == nil {
		runErr = emit(*res, stdout, *benchFile)
	}
	if runErr != nil {
		say(stderr, "%v\n", runErr)
	}
	if *out == "" {
		if runErr != nil {
			return 1
		}
		return verdict(*res, *sloP99, stderr)
	}

	var results []loadtest.Result
	if res != nil {
		results = []loadtest.Result{*res}
		verdict(*res, *sloP99, stderr) // for what it says; the record decides
	}
	p := pendingRecord{
		record:  newRecord(recordInfo{suite: *scenario, scenario: *scenario, transport: *transportName, seed: *seed, conn: conn, warmup: *warmup, runs: 1, agent: sp.agent}, runID, started),
		results: results, names: []string{"1"},
	}
	p.finishMeasuring(duration, runErr, ctx.Err() != nil)
	if *sloP99 > 0 {
		p.record.Objectives.Applied = []loadtest.Objective{{Metric: metricName, Op: metricOp, Quantile: "p99", MaxNS: int64(*sloP99)}}
	}
	p.record.Generator.Usable = usableRun(results)
	if j != nil {
		p.again = caseRun{scenario: *scenario, p: sp, runs: 1, usable: usableRun}
		j.settle(ctx, &p, loadStart, loadTook)
		judged := []pendingRecord{p}
		j.judge(ctx, judged)
		j.confirm(ctx, tg, conn, judged, nil, stderr)
		j.link(judged)
		p = judged[0]
	}
	tg.close() // before the record: only then is an in-process server's data gone
	return p.write(*out, conn, stderr)
}

// checkAgent refuses an -agent that cannot be run: one that is not a usable name, and one other
// than the mock without a server to dial, as the server the tool starts itself has only the mock.
// With -suite checkSuiteFlags refuses the flag.
func checkAgent(agent string, conn connection) error {
	switch {
	case !loadtest.ValidAgentName(agent):
		return fmt.Errorf("-agent %q is not a usable agent name (1 to 64 of A-Z a-z 0-9 _ -, dots only inside, not ending in .json, not a Windows device name such as con or com1)", agent)
	case agent != loadtest.MockAgent && conn.url == "":
		return fmt.Errorf("agent %s needs a target: use -url, or -targets with -target", agent)
	}
	return nil
}

// usableRun reports whether the generator of a single run kept up with its schedule.
func usableRun(rs []loadtest.Result) bool {
	return len(rs) > 0 && rs[0].Steady.MaxScheduleLag <= loadtest.MaxUsableScheduleLag
}

// emit writes the result of a single run to stdout and, on request, its benchmark line.
func emit(res loadtest.Result, stdout io.Writer, benchFile string) error {
	if err := res.WriteJSON(stdout); err != nil {
		return fmt.Errorf("write result: %w", err)
	}
	if benchFile != "" {
		if err := appendBench(benchFile, res); err != nil {
			return fmt.Errorf("write benchmark file: %w", err)
		}
	}
	return nil
}
