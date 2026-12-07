// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/pflag"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/trials"
)

// resumeFlags are the flags robotelos test resume takes besides the directory: what does not change what
// the job is. The target, the specs, the run count and the profile come from job.json.
var resumeFlags = map[string]bool{
	"parallel": true, "out": true, "baseline": true, "baseline-latest": true, "store": true, "suite": true,
	"budgets": true, "tol-failed": true, "tol-errors": true, "tol-unrunnable": true, "tol-incomplete": true,
	"tol-latency-pct": true, "tol-stage-pct": true,
	// The model user may be named again, but only as the job has it: another is refused.
	flagUserModel: true, flagUserURL: true, flagUserSeed: true, flagUserBudget: true, flagUserPrompt: true, flagUserTemperature: true,
	// A persona may be named again, but only as the job has it.
	flagPersona: true,
	// The judge too.
	flagJudgeModel: true, flagJudgeURL: true,
}

// jobSource says where the specs came from, as absolute paths, so that resume reads the same files.
func jobSource(specs, catFile, catRoot, tier string) trials.Source {
	abs := func(p string) string {
		if p == "" {
			return ""
		}
		if a, err := filepath.Abs(p); err == nil {
			return a
		}
		return p
	}
	if catFile != "" {
		return trials.Source{Catalog: abs(catFile), CatalogRoot: abs(catRoot), Tier: tier}
	}
	return trials.Source{Specs: abs(specs)}
}

// Resume continues the job of a job directory: args are the directory and then any of the flags that
// do not change the job (--parallel, --baseline, --out, the tolerances). The target is asked again and
// must state what it stated when the job started.
func Resume(ctx context.Context, args []string, stdout, stderr io.Writer, c Config) int {
	fail := func(format string, a ...any) int {
		_, _ = fmt.Fprintf(stderr, c.Name+": "+format+"\n", a...)
		return c.Codes.Usage
	}
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return fail("usage: robotelos test resume DIR [--parallel N] [--baseline FILE] [--out FILE]")
	}
	dir, extra := args[0], args[1:]
	for i := 0; i < len(extra); i++ {
		a := extra[i]
		name, _, hasValue := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if !strings.HasPrefix(a, "-") || !resumeFlags[name] {
			return fail("%q cannot be given to resume: the job's own target, specs and run count are in %s", a, filepath.Join(dir, "job.json"))
		}
		if !hasValue && name != "baseline-latest" {
			i++
		}
	}
	job, err := trials.ReadJob(dir)
	if err != nil {
		return fail("%v", err)
	}
	t := job.Target
	gen := []string{
		"--url", t.URL, "--agent", t.Agent, "--token-env", t.TokenEnv, "--environment", job.Statement.Environment,
		"--k", strconv.Itoa(job.K), "--job-dir", dir,
	}
	opt := func(name, value string) {
		if value != "" {
			gen = append(gen, "--"+name, value)
		}
	}
	opt("transport", t.Transport)
	opt("discovery-url", t.DiscoveryURL)
	opt("inspect-url", t.InspectURL)
	opt("effects-url", t.EffectsURL)
	opt("profile", job.Profile)
	opt("evidence", job.Evidence)
	if job.QuietMS > 0 {
		opt("quiet", (time.Duration(job.QuietMS) * time.Millisecond).String())
	}
	if job.FirstWaitMS > 0 {
		opt("first-wait", (time.Duration(job.FirstWaitMS) * time.Millisecond).String())
	}
	if job.Source.Catalog != "" {
		opt("catalog", job.Source.Catalog)
		opt("catalog-root", job.Source.CatalogRoot)
		opt("tier", job.Source.Tier)
	} else {
		opt("specs", job.Source.Specs)
	}
	if u := job.UserModel; u.Model != "" {
		opt(flagUserModel, u.Model)
		opt(flagUserURL, u.URL)
		if u.Seed != nil {
			opt(flagUserSeed, strconv.FormatInt(*u.Seed, 10))
		}
		opt(flagUserBudget, strconv.Itoa(u.Budget))
		if u.Temperature != nil {
			opt(flagUserTemperature, strconv.FormatFloat(*u.Temperature, 'g', -1, 64))
		}
	}
	opt(flagJudgeModel, job.JudgeModel)
	opt(flagJudgeURL, job.JudgeURL)
	c.resume, c.jobPromptFile, c.jobPersonas, c.jobMatrix = true, job.PromptFile, job.Personas, job.Matrix
	return Run(ctx, append(gen, extra...), stdout, stderr, c)
}

// ConfigureResume registers only options that may be repeated when resuming a job.
func ConfigureResume(fs *pflag.FlagSet, c Config) Action {
	all := pflag.NewFlagSet(c.Name, pflag.ContinueOnError)
	ConfigureRun(all, c)
	all.VisitAll(func(f *pflag.Flag) {
		if resumeFlags[f.Name] {
			fs.AddFlag(f)
		}
	})
	return func(ctx context.Context, args []string, stdout, stderr io.Writer) int {
		if len(args) != 1 {
			return Resume(ctx, nil, stdout, stderr, c)
		}
		extra := []string{args[0]}
		fs.Visit(func(f *pflag.Flag) {
			if resumeFlags[f.Name] {
				extra = append(extra, "--"+f.Name+"="+f.Value.String())
			}
		})
		return Resume(ctx, extra, stdout, stderr, c)
	}
}
