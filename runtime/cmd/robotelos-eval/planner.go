// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/clikit"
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

// newPlannerCommand measures the planner stage by stage on a live model.
func newPlannerCommand(getenv func(string) string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "planner",
		Short: "Measure the planner stage by stage",
		Args:  clikit.NoArgs,
	}
	fs := cmd.Flags()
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
		recorded = fs.String("report", "", "print this recorded report, with no model call")
	)
	pace := addPaceFlags(fs)
	cmd.RunE = func(c *cobra.Command, _ []string) error {
		ctx, stdout := c.Context(), c.OutOrStdout()
		if *recorded != "" {
			return printRecordedPlanner(stdout, *recorded)
		}
		cfg, err := modelConfig(getenv, *url, *model)
		if err != nil {
			return fail("%w", err)
		}
		if *set != "" && *set != evalkit.SetDev && *set != evalkit.SetHeld {
			return fail("--set is dev, held or empty, not %q", *set)
		}
		raw, err := os.ReadFile(*data)
		if err != nil {
			return fail("read the dataset: %w", err)
		}
		all, err := evalkit.DecodePlannerCases(raw)
		if err != nil {
			return fail("%w", err)
		}
		cases := evalkit.SelectPlanner(all, *set)
		if len(cases) == 0 {
			return fail("the set %q has no cases", *set)
		}
		mm, err := models.Open(ctx, cfg)
		if err != nil {
			return fail("%w", err)
		}
		graders := evalkit.PlannerGraders()
		report := evalkit.RunPlanner(ctx, pacedProposer{proposer{mm}, pace()}, evalkit.PlannerCatalog(), cases, evalkit.Options{K: *k, Model: *model, Set: *set, Evidence: evals.EvidenceL3}, graders...)
		printPlannerReport(stdout, report, graders)
		if *out != "" {
			b, err := evalkit.EncodePlannerReport(report)
			if err != nil {
				return fail("%w", err)
			}
			if err := os.WriteFile(*out, b, 0o644); err != nil {
				return fail("write the report: %w", err)
			}
		}
		if *baseline == "" {
			return nil
		}
		braw, err := os.ReadFile(*baseline)
		if err != nil {
			return fail("read the baseline: %w", err)
		}
		base, err := evalkit.DecodePlannerReport(braw)
		if err != nil {
			return fail("%w", err)
		}
		tol := evalkit.GraderTolerance{Failed: map[string]int{}, Unusable: *tolBad}
		for _, g := range graders {
			tol.Failed[g.Name()] = *tolFail
		}
		return reportRegressions(stdout, evalkit.ComparePlanner(base, report, tol))
	}
	return cmd
}

// printRecordedPlanner prints a recorded planner report, with no model call.
func printRecordedPlanner(w io.Writer, path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fail("read the report: %w", err)
	}
	r, err := evalkit.DecodePlannerReport(raw)
	if err != nil {
		return fail("%w", err)
	}
	printPlannerReport(w, r, evalkit.PlannerGraders())
	return nil
}

// printFallbackSplit prints the class of every failed run of a case that wants a set of alternatives;
// nothing when the report has no such case.
func printFallbackSplit(w io.Writer, r evalkit.PlannerReport) {
	s := evalkit.ClassifyFallback(r)
	if s.Runs == 0 {
		return
	}
	parts := make([]string, 0, len(evalkit.FallbackClasses))
	for _, cl := range evalkit.FallbackClasses {
		parts = append(parts, fmt.Sprintf("%s %d", cl, s.Counts[cl]))
	}
	_, _ = fmt.Fprintf(w, "fallback: %d runs of cases with a set, %d failed: %s\n", s.Runs, s.Failed, strings.Join(parts, ", "))
	run := func(f evalkit.FallbackFailure) string {
		codes := "none"
		if f.Codes != "" {
			codes = f.Codes
		}
		return fmt.Sprintf("%s (%d calls, codes %s)", f.Case, f.Calls, codes)
	}
	for _, cl := range evalkit.FallbackClasses[:len(evalkit.FallbackClasses)-1] {
		var runs []string
		for _, f := range s.Failures {
			if f.Class == cl {
				runs = append(runs, run(f))
			}
		}
		if len(runs) > 0 {
			_, _ = fmt.Fprintf(w, "  %s: %s\n", cl, strings.Join(runs, ", "))
		}
	}
	for _, g := range s.Other {
		from := "not from the labels"
		if g.ViaSlots {
			from = "from the labels"
		}
		var runs []string
		for _, f := range s.Failures {
			if f.Class == evalkit.FallbackOther && f.ViaSlots == g.ViaSlots && f.Text == g.Text {
				runs = append(runs, run(f))
			}
		}
		_, _ = fmt.Fprintf(w, "  other, %s, %d runs: %s: %s\n", from, g.Runs, g.Text, strings.Join(runs, ", "))
	}
	_, _ = fmt.Fprintln(w, "  wrong order cannot be seen for a set whose branches share one capability")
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
	printFallbackSplit(w, r)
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
