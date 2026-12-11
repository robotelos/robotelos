// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadcmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/robotelos/robotelos/internal/clikit"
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

// runWith is runContext with the clock a judged run waits by. It builds a new command for every
// call: clikit.Run wraps the RunE of the command it runs.
func runWith(parent context.Context, clk clock, args []string, stdout, stderr io.Writer) int {
	return clikit.Run(parent, newCommand(clk), args, stdout, stderr)
}

// newCommand builds the robotelos-load command; clk is the clock a judged run waits by.
func newCommand(clk clock) *cobra.Command {
	cmd := clikit.New("robotelos-load", "Drive a load scenario against the delivery path and report its latency")
	cmd.Long = commandLong
	cmd.Example = commandExample
	// The directories of --accept-baseline come after the flags: the first argument that is not a
	// flag ends the flags, so a flag after a directory is refused rather than read.
	cmd.Flags().SetInterspersed(false)
	cmd.SetFlagErrorFunc(flagError)
	fs := cmd.Flags()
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
		metricsURL    = fs.String("metrics-url", "", "Prometheus endpoint of the server at --url (it exports it when OTEL_METRICS_EXPORTER=prometheus); the change over the run goes into the result")
		pprofURL      = fs.String("pprof-url", "", "diagnostics listener of the server at --url (the address its ROBOTELOS_*_DIAG_ADDR variable sets); its profiles are written to --pprof-dir")
		pprofDir      = fs.String("pprof-dir", "", "directory for the profiles of the server at --pprof-url")
		pprofSeconds  = fs.Int("pprof-seconds", 10, "length of the server CPU profile; set it to about the measured phase")
		cpuProfile    = fs.String("cpuprofile", "", "write a CPU profile of the run to this file")
		mutexProfile  = fs.String("mutexprofile", "", "write a mutex contention profile of the run to this file")
		memProfile    = fs.String("memprofile", "", "write a heap profile at the end of the run to this file")
		suiteName     = fs.String("suite", "", "run a fixed suite of cases instead of one scenario: baseline or smoke; it writes its results to --out")
		runs          = fs.Int("runs", 6, "runs of each case of a suite; six is the least benchstat can give an interval for")
		out           = fs.String("out", "", "directory for run records, and for the results of a suite; the exit status is then that of the record (0 pass, 1 fail, 3 incomplete, 4 technical error, 5 cancelled)")
		sloP99        = fs.Duration("slo-p99", 0, "objective: the run fails when p99 latency exceeds this (0 means none)")
		grafanaURL    = fs.String("grafana-url", "", "Grafana to annotate with the start and end of the run (off when empty); a token is read from "+grafanaTokenEnv)
		targetFlag    = fs.String("target", "", "name of a target of the target file; flags override what it says")
		targetsPath   = fs.String("targets", "", "target file (default: "+targetsEnv+", else ~/.robotelos/stress-targets.yaml)")
		environment   = fs.String("environment", "", "environment the target is expected to be, for the record and the baseline")
		judge         = fs.Bool("judge", false, "judge the run (or each case of the suite) by the queries of --stress-dir against its baseline; needs --url, --out, a Grafana and an environment; adds a warm-up and quiet pauses, at least 105 s per case, and two more such runs of a case with a slow timing")
		stressDir     = fs.String("stress-dir", "stress", "directory with queries.json and baselines/<env>/<suite>[/<agent>]/<case>.json, the agent directory only for an agent other than mock (with --judge and --accept-baseline)")
		agent         = fs.String("agent", loadtest.MockAgent, "agent the conversations of a single run are created with; another than mock needs --url, or --targets with --target. A suite takes the agent of its cases; the built-in suites run mock")
		accept        = fs.Bool(acceptFlag, false, "accept the baselines of the stored runs below the directories given after the flags, into --stress-dir; takes no other flag and asks no server")
	)
	cmd.Args = func(c *cobra.Command, args []string) error {
		if *accept { // the flags are parsed before the arguments are checked
			return nil
		}
		return clikit.NoArgs(c, args)
	}
	cmd.RunE = func(c *cobra.Command, args []string) error {
		stdout, stderr := c.OutOrStdout(), c.ErrOrStderr()
		set := map[string]bool{} // the flags the user gave, as opposed to their defaults
		c.Flags().Visit(func(f *pflag.Flag) { set[f.Name] = true })
		if *accept {
			return runAccept(set, *stressDir, args, stderr)
		}
		if *suiteName == "" {
			switch {
			case set["runs"]:
				return clikit.Usagef("--runs belongs to --suite")
			case set["out"] && *out == "":
				return clikit.Usagef("--out needs a directory")
			}
		}
		conn, err := resolveConnection(connectionFlags{
			set: set, target: *targetFlag, targets: *targetsPath, environment: *environment, url: *url, grafanaURL: *grafanaURL,
		})
		if err != nil {
			return clikit.Usage(err)
		}
		if err := checkAgent(*agent, conn); *suiteName == "" && err != nil {
			return clikit.Usage(err)
		}
		if *out != "" {
			// Once, from the working directory: the Writer alone would resolve from the repository root.
			if *out, err = filepath.Abs(*out); err != nil {
				return clikit.Usagef("--out: %w", err)
			}
			if err := conn.checkSecrets(); err != nil {
				return clikit.Usagef("--out: %w", err)
			}
		}
		var j *judging
		switch {
		case *judge:
			if j, err = newJudging(conn, *out, *stressDir, clk); err != nil {
				return clikit.Usage(err)
			}
		case set["stress-dir"]:
			return clikit.Usagef("--stress-dir belongs to --judge")
		}
		ctx, stop := signal.NotifyContext(c.Context(), os.Interrupt)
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
			return clikit.Usage(err)
		}

		if err := checkRemoteFlags(conn.url, *metricsURL, *pprofURL, *pprofDir, *pprofSeconds); err != nil {
			return err
		}
		tg, code, err := openTarget(*transportName, conn.url, *metricsURL, conn.token)
		if err != nil {
			return targetError(code, err, stderr)
		}
		defer tg.close()

		if *out != "" {
			if err := os.MkdirAll(*out, 0o750); err != nil {
				say(stderr, "create %s: %v\n", *out, err)
				return exitStatus(loadtest.ExitTechnicalError)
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
				return exitStatus(1)
			}
			return exitStatus(verdict(*res, *sloP99, stderr))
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
		return exitStatus(p.write(*out, conn, stderr))
	}
	return cmd
}

// checkAgent refuses an --agent that cannot be run: one that is not a usable name, and one other
// than the mock without a server to dial, as the server the tool starts itself has only the mock.
// With --suite checkSuiteFlags refuses the flag.
func checkAgent(agent string, conn connection) error {
	switch {
	case !loadtest.ValidAgentName(agent):
		return fmt.Errorf("--agent %q is not a usable agent name (1 to 64 of A-Z a-z 0-9 _ -, dots only inside, not ending in .json, not a Windows device name such as con or com1)", agent)
	case agent != loadtest.MockAgent && conn.url == "":
		return fmt.Errorf("agent %s needs a target: use --url, or --targets with --target", agent)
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

// commandLong is the help text of the command: what it does, its modes and its exit status.
const commandLong = `robotelos-load drives a load scenario against the delivery path and reports the latency from
the intended send time to the arrival at every follower, with a check that no event was lost,
repeated or reordered. Design: docs/architecture/measurement-design.md.

Every flag is a long flag with two dashes, such as --scenario. A run takes no positional
argument; only --accept-baseline takes directories, after all its flags. -h or --help prints this
help and exits 0; --version prints the build stamp.

With --out (and so with --suite) the run is recorded (run.json, report.md, all.txt). With --judge
each recorded run is also judged against its baseline. With --accept-baseline the arguments are
directories of stored runs, whose baselines are written to --stress-dir; no server is asked.

The bearer token of a server at --url is read from ` + tokenEnv + `, never from a flag.

Exit status: 0 the run is clean and meets its objective; 1 an event was lost, repeated or
reordered, a connection failed, an objective was missed, or the run could not be carried out;
2 wrong usage. With --out the exit status is that of the record: 0 pass, 1 fail, 3 incomplete,
4 technical error, 5 cancelled. A usage mistake is printed as "robotelos-load: message" followed
by a hint to run the command with --help.`

// commandExample shows a single run, a recorded suite and the acceptance of baselines.
const commandExample = `  robotelos-load --scenario fanout --followers 10 --events 200
  robotelos-load --suite smoke --out results
  robotelos-load --accept-baseline --stress-dir stress results`

// exitStatus ends a run with the exit status code, already reported: nil for 0, otherwise an
// ExitError without a message.
func exitStatus(code int) error {
	if code == 0 {
		return nil
	}
	return &clikit.ExitError{Code: code}
}

// targetError maps an error of openTarget: its exit status 2 is a usage mistake; any other is
// reported here and ends the run with that status.
func targetError(code int, err error, stderr io.Writer) error {
	if code == clikit.ExitUsage {
		return clikit.Usage(err)
	}
	say(stderr, "%v\n", err)
	return exitStatus(code)
}

// flagError makes a flag error a usage mistake. A long flag given with one dash, such as -hold
// for --hold, reads as a group of one-letter flags; the message names the flag it was meant to be.
// The parser names only the rest of the group after the letters it knew, so -hold is reported as
// "-old" once -h (help) was taken: a known letter is put back in front to find the flag.
func flagError(c *cobra.Command, err error) error {
	_, word, ok := strings.Cut(err.Error(), " in -")
	if !ok || !strings.HasPrefix(err.Error(), "unknown shorthand flag") {
		return clikit.Usage(err)
	}
	rest, _, _ := strings.Cut(word, "=")
	candidates := []string{rest}
	c.Flags().VisitAll(func(f *pflag.Flag) {
		if f.Shorthand != "" {
			candidates = append(candidates, f.Shorthand+rest)
		}
	})
	for _, name := range candidates {
		if c.Flags().Lookup(name) != nil {
			return clikit.Usagef("unknown flag -%s: use --%s (every flag takes two dashes)", name, name)
		}
	}
	return clikit.Usagef("%w (every flag takes two dashes)", err)
}
