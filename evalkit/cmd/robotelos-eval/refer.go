// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/evalkit"
	"github.com/robotelos/robotelos/internal/clikit"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
)

// meteredProposer is a proposer that knows what the last call read. The calls of a measurement are made one after another.
type meteredProposer struct {
	proposer
	meter *tokenMeter
}

func (p meteredProposer) Generate(ctx context.Context, system, user string, schema json.RawMessage) (json.RawMessage, error) {
	*p.meter = tokenMeter{}
	return p.proposer.Generate(ctx, system, user, schema)
}

func (p meteredProposer) InputTokens() int { return p.meter.input }

// newReferCommand measures the question which earlier thing a new one is for, or which one is to be cancelled (taskplanner.RenderRefer),
// against the bar of its dataset.
func newReferCommand(getenv func(string) string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "refer",
		Short: "Measure the question which earlier thing a request is about",
		Args:  clikit.NoArgs,
	}
	var variants []string
	for _, v := range evalkit.TermsVariants() {
		variants = append(variants, string(v))
	}
	fs := cmd.Flags()
	var (
		url   = fs.String("url", "", "address of the Ollama server")
		model = fs.String("model", "", "model name")
		file  = fs.String("data", "evalkit/testdata/refer.json", "dataset")
		set   = fs.String("set", "", "dev, held or empty for all")
		k     = fs.Int("k", 1, "runs per case")
		terms = fs.String("terms", string(evalkit.TermsOff), "what the question says about the types of things: "+strings.Join(variants, ", "))
		out   = fs.String("out", "", "write the report here")
		base  = fs.String("baseline", "", "compare with this report of the same cases and exit 1 when this run is worse")
	)
	cmd.RunE = func(c *cobra.Command, _ []string) error {
		ctx, stdout := c.Context(), c.OutOrStdout()
		cfg, err := modelConfig(getenv, *url, *model)
		if err != nil {
			return fail("%w", err)
		}
		raw, err := os.ReadFile(*file)
		if err != nil {
			return fail("read the dataset: %w", err)
		}
		all, err := evalkit.DecodeRefer(raw)
		if err != nil {
			return fail("%w", err)
		}
		data := all.Select(*set)
		if len(data.Cases) == 0 {
			return fail("the set %q has no cases", *set)
		}
		if !slices.Contains(variants, *terms) {
			return fail("--terms is %q, which is none of %s", *terms, strings.Join(variants, ", "))
		}
		data.Terms = evalkit.TermsVariant(*terms)
		if data.Ends && data.Terms != evalkit.TermsOff {
			return fail("the question what to cancel takes no terms yet")
		}
		var before evalkit.ReferReport
		if *base != "" {
			raw, err := os.ReadFile(*base)
			if err != nil {
				return fail("read the baseline: %w", err)
			}
			if before, err = evalkit.DecodeReferReport(raw); err != nil {
				return fail("%w", err)
			}
		}
		meter := &tokenMeter{}
		cfg.Usage = meter
		mm, err := models.Open(ctx, cfg)
		if err != nil {
			return fail("%w", err)
		}
		report := evalkit.RunRefer(ctx, meteredProposer{proposer{mm}, meter}, data, evalkit.Options{K: *k, Model: *model, Set: *set})
		x := report.Metrics
		_, _ = fmt.Fprintf(stdout, "refer, model %s, prompt %s, terms %s, set %q, k=%d, %d runs\n", report.Model, report.Prompt, report.Terms, report.Set, report.K, x.Runs)
		_, _ = fmt.Fprintf(stdout, "exact %d/%d, pass^k %d/%d cases; wrong %d, missed %d, asked %d, unusable %d\n", x.Exact, x.Runs, x.PassK, len(report.Cases), x.Wrong, x.Missed, x.Asked, x.Unusable)
		if x.TokensP50 > 0 {
			_, _ = fmt.Fprintf(stdout, "input tokens p50 %d\n", x.TokensP50)
		}
		verdict := "missed"
		switch {
		case report.Set != evalkit.SetHeld || report.K < 3:
			verdict = "not judged, this is another run"
		case x.Meets(data.Bar()):
			verdict = "met"
		}
		_, _ = fmt.Fprintf(stdout, "bar for %s (held, k=3): %s\n", data.Bar().For, verdict)
		for _, c := range report.Cases {
			for _, run := range c.Runs {
				if run.Got != c.Case.Want {
					_, _ = fmt.Fprintf(stdout, "  differs: want %-7s got %-8s %q\n", c.Case.Want, run.Got, c.Case.Say)
					break
				}
			}
		}
		if *out != "" {
			b, err := evalkit.EncodeReferReport(report)
			if err != nil {
				return fail("%w", err)
			}
			if err := os.WriteFile(*out, b, 0o644); err != nil {
				return fail("write the report: %w", err)
			}
		}
		if *base != "" {
			return reportRegressions(stdout, evalkit.CompareRefer(before, report))
		}
		return nil
	}
	return cmd
}
