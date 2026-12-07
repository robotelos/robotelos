// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"

	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/evalkit"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// proposer gives the planner target the model the way the product reaches it: Genkit, with the
// answer limited to the schema of the catalog and unwrapped from its root object.
type proposer struct{ m *models.Models }

func (p proposer) Generate(ctx context.Context, system, user string, schema json.RawMessage) (json.RawMessage, error) {
	return p.m.Propose(ctx, models.ProposeRequest{System: system, User: user, Schema: schema, Unwrap: taskplanner.AnswerKey})
}

// runPlanner measures the planner stage by stage on a live model.
func runPlanner(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("planner", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		url      = fs.String("url", "", "address of the Ollama server")
		model    = fs.String("model", "", "model name")
		data     = fs.String("data", "runtime/internal/evalkit/testdata/planner.json", "dataset")
		set      = fs.String("set", "", "dev, held or empty for all")
		k        = fs.Int("k", 1, "runs per case")
		out      = fs.String("out", "", "write the report here")
		baseline = fs.String("baseline", "", "compare with this report and exit 1 on a regression")
		tolBad   = fs.Int("tol-unusable", 0, "allowed extra unusable answers")
		tolFail  = fs.Int("tol-failed", 0, "allowed extra runs that fail any one grader")
	)
	pace := addPaceFlags(fs)
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	fail := func(format string, a ...any) int {
		_, _ = fmt.Fprintf(stderr, "robotelos-eval: "+format+"\n", a...)
		return 2
	}
	cfg, err := modelConfig(os.Getenv, *url, *model)
	if err != nil {
		return fail("%v", err)
	}
	if *set != "" && *set != evalkit.SetDev && *set != evalkit.SetHeld {
		return fail("--set is dev, held or empty, not %q", *set)
	}
	raw, err := os.ReadFile(*data)
	if err != nil {
		return fail("read the dataset: %v", err)
	}
	all, err := evalkit.DecodePlannerCases(raw)
	if err != nil {
		return fail("%v", err)
	}
	cases := evalkit.SelectPlanner(all, *set)
	if len(cases) == 0 {
		return fail("the set %q has no cases", *set)
	}
	mm, err := models.Open(ctx, cfg)
	if err != nil {
		return fail("%v", err)
	}
	graders := evalkit.PlannerGraders()
	report := evalkit.RunPlanner(ctx, pacedProposer{proposer{mm}, pace()}, evalkit.PlannerCatalog(), cases, evalkit.Options{K: *k, Model: *model, Set: *set, Evidence: evals.EvidenceL3}, graders...)
	printPlannerReport(stdout, report, graders)
	if *out != "" {
		b, err := evalkit.EncodePlannerReport(report)
		if err != nil {
			return fail("%v", err)
		}
		if err := os.WriteFile(*out, b, 0o644); err != nil {
			return fail("write the report: %v", err)
		}
	}
	if *baseline == "" {
		return 0
	}
	braw, err := os.ReadFile(*baseline)
	if err != nil {
		return fail("read the baseline: %v", err)
	}
	base, err := evalkit.DecodePlannerReport(braw)
	if err != nil {
		return fail("%v", err)
	}
	tol := evalkit.GraderTolerance{Failed: map[string]int{}, Unusable: *tolBad}
	for _, g := range graders {
		tol.Failed[g.Name()] = *tolFail
	}
	regs := evalkit.ComparePlanner(base, report, tol)
	if len(regs) == 0 {
		_, _ = fmt.Fprintln(stdout, "no regression against the baseline")
		return 0
	}
	for _, r := range regs {
		_, _ = fmt.Fprintln(stdout, "REGRESSION: "+r)
	}
	return 1
}

func printPlannerReport(w io.Writer, r evalkit.PlannerReport, graders []evalkit.PlannerGrader) {
	m := r.Metrics
	_, _ = fmt.Fprintf(w, "planner, model %s, prompt %s, set %q, evidence %q, k=%d, %d runs, unusable %d (%d technical errors, %d unrunnable)\n", r.Model, r.Prompt, r.Set, string(r.Evidence), r.K, m.Runs, m.Unusable, m.TechnicalErrors, m.Unrunnable)
	names := make([]string, 0, len(graders))
	for _, g := range graders {
		names = append(names, g.Name())
	}
	sort.Strings(names)
	for _, n := range names {
		_, _ = fmt.Fprintf(w, "grader %-22s failed in %d of %d runs\n", n, m.Failed[n], m.Runs)
	}
	_, _ = fmt.Fprintf(w, "latency p50 %d ms, p90 %d ms, max %d ms\n", m.LatencyP50, m.LatencyP90, m.LatencyMax)
	for _, c := range r.Cases {
		for _, run := range c.Runs {
			if run.Error != "" {
				_, _ = fmt.Fprintf(w, "  %s unusable: %s\n", c.Case.ID, run.Error)
				continue
			}
			var bad []string
			for name, v := range run.Verdicts {
				if !v.Pass {
					bad = append(bad, name+" ("+v.Detail+")")
				}
			}
			sort.Strings(bad)
			for _, b := range bad {
				_, _ = fmt.Fprintf(w, "  %s failed %s\n", c.Case.ID, b)
			}
		}
	}
}
