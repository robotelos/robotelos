// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"

	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/internal/evalkit"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// runNarrator measures what the model writes for the narrator, with the checks that guard the
// narrator at run time counted as graders.
func runNarrator(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("narrator", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		url      = fs.String("url", "", "address of the Ollama server")
		model    = fs.String("model", "", "model name")
		data     = fs.String("data", "runtime/internal/evalkit/testdata/narrator.json", "dataset")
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
	all, err := evalkit.DecodeNarratorCases(raw)
	if err != nil {
		return fail("%v", err)
	}
	cases := evalkit.SelectNarrator(all, *set)
	if len(cases) == 0 {
		return fail("the set %q has no cases", *set)
	}
	mm, err := models.Open(ctx, cfg)
	if err != nil {
		return fail("%v", err)
	}
	graders := evalkit.NarratorGraders()
	report := evalkit.RunNarrator(ctx, pacedNarrator{mm.Narrator(), pace()}, cases, evalkit.Options{K: *k, Model: *model, Set: *set, Evidence: evals.EvidenceL3}, graders...)
	printGraderReport(stdout, report)
	if *out != "" {
		b, err := evalkit.EncodeGraderReport(report)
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
	base, err := evalkit.DecodeGraderReport(braw)
	if err != nil {
		return fail("%v", err)
	}
	tol := evalkit.GraderTolerance{Failed: map[string]int{}, Unusable: *tolBad}
	for _, g := range graders {
		tol.Failed[g.Name()] = *tolFail
	}
	regs := evalkit.CompareGraders(base, report, tol)
	if len(regs) == 0 {
		_, _ = fmt.Fprintln(stdout, "no regression against the baseline")
		return 0
	}
	for _, r := range regs {
		_, _ = fmt.Fprintln(stdout, "REGRESSION: "+r)
	}
	return 1
}

func printGraderReport(w io.Writer, r evalkit.GraderReport) {
	m := r.Metrics
	_, _ = fmt.Fprintf(w, "narrator, model %s, prompt %s, set %q, evidence %q, k=%d, %d runs, unusable %d (%d technical errors, %d unrunnable)\n", r.Model, r.Prompt, r.Set, string(r.Evidence), r.K, m.Runs, m.Unusable, m.TechnicalErrors, m.Unrunnable)
	var names []string
	for _, g := range evalkit.NarratorGraders() {
		names = append(names, g.Name())
	}
	sort.Strings(names)
	for _, n := range names {
		_, _ = fmt.Fprintf(w, "grader %-16s failed in %d of %d runs\n", n, m.Failed[n], m.Runs)
	}
	_, _ = fmt.Fprintf(w, "latency p50 %d ms, p90 %d ms, max %d ms\n", m.LatencyP50, m.LatencyP90, m.LatencyMax)
	for _, c := range r.Cases {
		for _, run := range c.Runs {
			for name, v := range run.Verdicts {
				if !v.Pass {
					_, _ = fmt.Fprintf(w, "  %s failed %s: %s %q\n", c.Case.ID, name, v.Detail, run.Text)
				}
			}
		}
	}
}
