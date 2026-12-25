// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/evalkit"
	"github.com/robotelos/robotelos/evalkit/evals"
	"github.com/robotelos/robotelos/internal/clikit"
	"github.com/robotelos/robotelos/protocol/usage"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/dataplane/prompts"
)

// tokenMeter keeps the tokens of the last call. The calls of a measurement are made one after another.
type tokenMeter struct{ input, output int }

func (t *tokenMeter) RecordUsage(_ context.Context, call models.UsageCall) {
	t.input, t.output = int(call.Input), int(call.Output)
}

// selectorModel gives the selector target the model the way the product reaches it, with the tokens the provider counted.
type selectorModel struct {
	m     pacedProposer
	meter *tokenMeter
}

func (s selectorModel) Answer(ctx context.Context, call evalkit.SelectorCall) (evalkit.SelectorAnswer, error) {
	*s.meter = tokenMeter{}
	// The usage of a call is recorded only for an origin.
	raw, err := s.m.Generate(usage.WithOrigin(ctx, &usage.Origin{TurnID: "selector"}), call.System, call.User, call.Schema)
	if errors.Is(err, models.ErrEndless) {
		err = nil // the model did answer, only not in a form that can be used: that counts against it, unlike a server that is down
	}
	return evalkit.SelectorAnswer{Raw: raw, InputTokens: s.meter.input, OutputTokens: s.meter.output}, err
}

// newSelectorCommand measures the choice of capabilities from catalogs of several sizes (robotelos/robotelos#962).
func newSelectorCommand(getenv func(string) string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "selector",
		Short: "Measure the choice of the capabilities a request needs, on catalogs of several sizes",
		Args:  clikit.NoArgs,
	}
	var names []string
	for _, a := range evalkit.SelectorApproaches() {
		names = append(names, a.Name())
	}
	fs := cmd.Flags()
	var (
		url        = fs.String("url", "", "address of the Ollama server")
		model      = fs.String("model", "", "model name")
		data       = fs.String("data", "evalkit/testdata/selector.json", "dataset")
		catalog    = fs.String("catalog", "evalkit/testdata/selector-catalog.json", "the look-alikes that fill the catalog up")
		sizes      = fs.IntSlice("sizes", []int{0, 100, 200}, "sizes of the catalog; 0 is the catalog of the product alone")
		approaches = fs.StringSlice("approaches", names, "ways to pick that are measured")
		set        = fs.String("set", "", "dev, held or empty for all")
		k          = fs.Int("k", 1, "runs per case")
		out        = fs.String("out", "", "write the report here")
		baseline   = fs.String("baseline", "", "compare with this report and exit 1 on a regression")
		tolerance  = fs.Int("tol-incomplete", 0, "allowed extra runs without the complete set, for each approach and size")
	)
	pace := addPaceFlags(fs)
	cmd.RunE = func(c *cobra.Command, _ []string) error {
		ctx, stdout := c.Context(), c.OutOrStdout()
		cfg, err := modelConfig(getenv, *url, *model)
		if err != nil {
			return fail("%w", err)
		}
		plan := evalkit.SelectorPlan{Sizes: *sizes}
		if plan.Window, err = models.NumCtx(getenv); err != nil {
			return fail("%w", err)
		}
		for _, name := range *approaches {
			i := slices.Index(names, name)
			if i < 0 {
				return fail("--approaches has %q, which is none of %s", name, strings.Join(names, ", "))
			}
			plan.Approaches = append(plan.Approaches, evalkit.SelectorApproaches()[i])
		}
		if plan.Product, err = evalkit.ProductCapabilities(); err != nil {
			return fail("%w", err)
		}
		raw, err := os.ReadFile(*catalog)
		if err != nil {
			return fail("read the look-alikes: %w", err)
		}
		if plan.LookAlikes, err = evalkit.DecodeLookAlikes(raw); err != nil {
			return fail("%w", err)
		}
		if raw, err = os.ReadFile(*data); err != nil {
			return fail("read the dataset: %w", err)
		}
		all, err := evalkit.DecodeSelectorCases(raw, plan.Product, plan.LookAlikes)
		if err != nil {
			return fail("%w", err)
		}
		cases := evalkit.SelectSelections(all, *set)
		if len(cases) == 0 {
			return fail("the set %q has no cases", *set)
		}
		// The baseline is read first: a run takes long, and a wrong path must not show at its end.
		var base evalkit.SelectorReport
		if *baseline != "" {
			if raw, err = os.ReadFile(*baseline); err != nil {
				return fail("read the baseline: %w", err)
			}
			if base, err = evalkit.DecodeSelectorReport(raw); err != nil {
				return fail("%w", err)
			}
		}
		meter := &tokenMeter{}
		cfg.Usage = meter
		mm, err := models.Open(ctx, cfg)
		if err != nil {
			return fail("%w", err)
		}
		m := selectorModel{pacedProposer{proposer{mm}, pace()}, meter}
		// Load the model before the first measured call, so its latency is not in the numbers.
		_, _ = m.Answer(ctx, evalkit.SelectorCall{System: "Answer with an empty object.", User: "Hello", Schema: json.RawMessage(`{"type":"object"}`)})
		prompt := prompts.Selector().Ref() + " " + prompts.Planner().Ref()
		report, err := evalkit.RunSelector(ctx, m, cases, plan, evalkit.Options{K: *k, Model: *model, Prompt: prompt, Set: *set, Evidence: evals.EvidenceL3})
		if err != nil {
			return fail("%w", err)
		}
		printSelectorReport(stdout, report)
		if *out != "" {
			b, err := evalkit.EncodeSelectorReport(report)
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
		return reportRegressions(stdout, evalkit.CompareSelectors(base, report, evalkit.SelectorTolerance{Incomplete: *tolerance}))
	}
	return cmd
}

func printSelectorReport(w io.Writer, r evalkit.SelectorReport) {
	_, _ = fmt.Fprintf(w, "selector, model %s, prompts %s, set %q, evidence %q, k=%d, %d cases, window %d tokens\n", r.Model, r.Prompt, r.Set, string(r.Evidence), r.K, len(r.Cases), r.Window)
	for _, a := range r.Arms {
		m := a.Metrics
		_, _ = fmt.Fprintf(w, "\n%s, %d capabilities, prompt up to %d characters\n", a.Approach, a.Capabilities, a.PromptChars)
		if m.Invalid > 0 {
			_, _ = fmt.Fprintf(w, "  INVALID: the prompt did not fit the window in %d runs\n", m.Invalid)
		}
		if m.TechnicalErrors > 0 {
			_, _ = fmt.Fprintf(w, "  FAILED: %d calls gave no answer\n", m.TechnicalErrors)
		}
		if m.Runs == 0 {
			continue
		}
		low, high := evals.Wilson(m.PassK, m.Cases)
		_, _ = fmt.Fprintf(w, "  right in every run: %d of %d cases (%.1f%%, 95%% interval %.1f to %.1f); right runs %d of %d\n", m.PassK, m.Cases, share(m.PassK, m.Cases), 100*low, 100*high, m.Passed, m.Runs)
		_, _ = fmt.Fprintf(w, "  recall %d of %d (%.1f%%), precision %d of %d (%.1f%%)\n", m.Reached, m.Needed, share(m.Reached, m.Needed), m.Fitting, m.Picked, share(m.Fitting, m.Picked))
		_, _ = fmt.Fprintf(w, "  set not complete %d, forbidden %d, unusable %d; picked for nothing %d\n", m.Incomplete, m.Forbidden, m.Unusable, m.Needless)
		_, _ = fmt.Fprintf(w, "  input tokens p50 %d, max %d; latency p50 %d ms, p90 %d ms\n", m.TokensP50, m.TokensMax, m.LatencyP50, m.LatencyP90)
		for _, lang := range slices.Sorted(maps.Keys(m.ByLanguage)) {
			s := m.ByLanguage[lang]
			_, _ = fmt.Fprintf(w, "  language %s: %d of %d runs (%.1f%%)\n", lang, s.Passed, s.Runs, share(s.Passed, s.Runs))
		}
		for _, third := range slices.Sorted(maps.Keys(m.ByPlace)) {
			s := m.ByPlace[third]
			_, _ = fmt.Fprintf(w, "  needed entry in third %d of the list: %d of %d runs (%.1f%%)\n", third, s.Passed, s.Runs, share(s.Passed, s.Runs))
		}
		for i, res := range a.Results {
			for _, run := range res.Runs {
				if run.Outcome != evals.VerdictFail {
					continue
				}
				_, _ = fmt.Fprintf(w, "  %s failed: missing %v, forbidden %v, picked %v %s %q\n", res.ID, run.Missing, run.Forbidden, run.Picked, run.Error, r.Cases[i].Say)
				break
			}
		}
	}
}

func share(n, of int) float64 {
	if of == 0 {
		return 0
	}
	return 100 * float64(n) / float64(of)
}
