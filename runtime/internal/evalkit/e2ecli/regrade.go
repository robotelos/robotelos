// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/pflag"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/trials"
)

const (
	regradeUsage = "robotelos test regrade DIR [--baseline FILE] [--tol-* N]"
	diffUsage    = "robotelos test diff BASE DIR [--regrade N] [--tol-* N] (exit 0 no regression, 1 regression, 2 not comparable or a run is missing, 4 an UNKNOWN trial on either side; 4 wins over 1)"
)

// toleranceFlags defines the --tol-* flags of Run on fs.
func toleranceFlags(fs *pflag.FlagSet) *e2e.Tolerance {
	t := &e2e.Tolerance{}
	fs.IntVar(&t.Failed, "tol-failed", 0, "allowed extra failing runs")
	fs.IntVar(&t.Errors, "tol-errors", 0, "allowed extra runs that could not be made")
	fs.IntVar(&t.Unrunnable, "tol-unrunnable", 0, "allowed extra runs in which nothing could be judged")
	fs.IntVar(&t.Incomplete, "tol-incomplete", 0, "allowed extra runs in which a required criterion could not be judged")
	fs.Float64Var(&t.ReplyP95Pct, "tol-latency-pct", 0, "allowed percent by which the P95 of the time to the first answer may be above the baseline's; 0: not gated")
	fs.Float64Var(&t.StageP95Pct, "tol-stage-pct", 0, "allowed percent by which the P95 of a stage of the call may be above the baseline's; 0: not gated")
	return t
}

func printRegressions(w io.Writer, regs []string) {
	if len(regs) == 0 {
		_, _ = fmt.Fprintln(w, "no regression against the baseline")
	}
	for _, r := range regs {
		_, _ = fmt.Fprintln(w, "REGRESSION: "+r)
	}
}

// Regrade grades the stored conversations of a job directory again with the current specs, read from
// where job.json says they are, and exits as a run does. It contacts no target.
func Regrade(ctx context.Context, args []string, stdout, stderr io.Writer, c Config) int {
	fs := pflag.NewFlagSet(c.Name, pflag.ContinueOnError)
	fs.SetOutput(stderr)
	execute := ConfigureRegrade(fs, c)
	if err := fs.Parse(args); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return c.Codes.Usage
	}
	return execute(ctx, fs.Args(), stdout, stderr)
}

// ConfigureRegrade registers the options for evaluating stored jobs.
func ConfigureRegrade(fs *pflag.FlagSet, c Config) Action {
	baseline := fs.String("baseline", "", "compare with this report and exit 1 on a regression")
	tol := toleranceFlags(fs)
	return func(ctx context.Context, dirs []string, stdout, stderr io.Writer) int {
		fail := func(format string, a ...any) int {
			_, _ = fmt.Fprintf(stderr, c.Name+": "+format+"\n", a...)
			return c.Codes.Usage
		}
		if !c.VerifyTarget {
			return fail("regrade is for robotelos test regrade")
		}

		if len(dirs) != 1 || dirs[0] == "" {
			return fail("usage: %s", regradeUsage)
		}
		dir := dirs[0]
		// The lock comes before anything is read or checked.
		lock, err := trials.LockExisting(dir)
		if errors.Is(err, trials.ErrLocked) {
			_, _ = fmt.Fprintf(stderr, "%s: %v (exit %d)\n", c.Name, err, c.Codes.Locked)
			return c.Codes.Locked
		}
		if err != nil {
			return fail("%v", err)
		}
		defer func() { _ = lock.Release() }()
		job, err := trials.ReadJob(dir)
		if err != nil {
			return fail("%v", err)
		}
		// A regrade leaves out the trials that never ran, so a cancelled job is not to be compared.
		if *baseline != "" {
			if err := trials.RefuseCancelled(dir); err != nil {
				return fail("%v", err)
			}
		}
		var list []evals.Spec
		if src := job.Source; src.Catalog != "" {
			list, err = loadTier(src.Catalog, src.CatalogRoot, src.Tier)
		} else {
			list, err = e2e.LoadSpecs(src.Specs)
		}
		if err != nil {
			return fail("%v", err)
		}
		var base e2e.Report
		if *baseline != "" {
			var err error
			if base, err = readBaseline(*baseline); err != nil {
				return fail("%v", err)
			}
		}
		got, err := trials.Regrade(ctx, trials.RegradeConfig{Dir: dir, Specs: list, Lock: lock})
		if err != nil {
			_, refused := errors.AsType[*trials.Refusal](err)
			switch {
			case refused:
				return fail("%v", err)
			case ctx.Err() != nil && c.Codes.Cancelled >= 0:
				_, _ = fmt.Fprintf(stderr, "%s: %v\n", c.Name, err)
				return c.Codes.Cancelled
			}
			_, _ = fmt.Fprintf(stderr, "%s: %v\n", c.Name, err)
			return c.Codes.Error
		}
		_, _ = fmt.Fprintf(stdout, "regrade written to %s\n", got.Dir)
		for _, n := range got.NotRegraded {
			_, _ = fmt.Fprintf(stdout, "not regraded: %s: %s\n", n.Trial, n.Reason)
		}
		printReport(stdout, got.Report)
		if *baseline == "" {
			return exitCode(c.Codes, got.Report.Metrics, false, false, false, false)
		}
		regs := e2e.Compare(base, got.Report, *tol)
		printRegressions(stdout, regs)
		return exitCode(c.Codes, got.Report.Metrics, true, len(regs) > 0, false, false)
	}
}

// Diff compares two job directories: exit 2 when they cannot be compared or a side lacks a run, 4 when
// a side has an UNKNOWN trial (also with a regression), 1 on a regression of the second against the
// first, else 0. It reads only.
func Diff(ctx context.Context, args []string, stdout, stderr io.Writer, c Config) int {
	fs := pflag.NewFlagSet(c.Name, pflag.ContinueOnError)
	fs.SetOutput(stderr)
	execute := ConfigureDiff(fs, c)
	if err := fs.Parse(args); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return c.Codes.Usage
	}
	return execute(ctx, fs.Args(), stdout, stderr)
}

// ConfigureDiff registers the options for evaluating stored jobs.
func ConfigureDiff(fs *pflag.FlagSet, c Config) Action {
	regrade := fs.Int("regrade", 0, "compare regrades/N on each side that has it; default: the latest regrade of a side, else its result.json")
	tol := toleranceFlags(fs)
	return func(_ context.Context, dirs []string, stdout, stderr io.Writer) int {
		fail := func(format string, a ...any) int {
			_, _ = fmt.Fprintf(stderr, c.Name+": "+format+"\n", a...)
			return c.Codes.Usage
		}
		if !c.VerifyTarget {
			return fail("diff is for robotelos test diff")
		}

		if len(dirs) != 2 || dirs[0] == "" || dirs[1] == "" || (fs.Changed("regrade") && *regrade < 1) {
			return fail("usage: %s", diffUsage)
		}
		got, err := trials.Diff(trials.DiffConfig{Base: dirs[0], Dir: dirs[1], Regrade: *regrade, Tolerance: *tol})
		if err != nil {
			return fail("%v", err)
		}
		_, _ = fmt.Fprintf(stdout, "baseline %s (%s), compared %s (%s)\n", dirs[0], got.BaseSource, dirs[1], got.Source)
		for _, p := range got.Personas {
			_, _ = fmt.Fprintln(stdout, p)
		}
		for _, u := range got.Unknown {
			_, _ = fmt.Fprintln(stdout, "UNKNOWN: "+u)
		}
		// "no regression" is not said of a comparison that cannot say it.
		if len(got.Unknown) == 0 || len(got.Regressions) > 0 {
			printRegressions(stdout, got.Regressions)
		}
		switch {
		case len(got.Unknown) > 0:
			return c.Codes.Error
		case len(got.Regressions) > 0:
			return c.Codes.Failed
		}
		return c.Codes.Pass
	}
}
