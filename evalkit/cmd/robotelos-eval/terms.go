// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/evalkit"
	"github.com/robotelos/robotelos/internal/clikit"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/dataplane/terms"
)

// newTermsCommand measures whether meanings and relations of terms help a model to understand a question (ADR 0062).
func newTermsCommand(getenv func(string) string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "terms",
		Short: "Measure whether terms and their relations help to understand a question",
		Args:  clikit.NoArgs,
	}
	var every []string
	for _, v := range evalkit.QuestionVariants() {
		every = append(every, string(v))
	}
	fs := cmd.Flags()
	var (
		url      = fs.String("url", "", "address of the Ollama server")
		model    = fs.String("model", "", "model name")
		file     = fs.String("data", "evalkit/testdata/terms.json", "dataset")
		dir      = fs.String("terms", "evalkit/testdata/terms", "directory with the terms of the dataset")
		variants = fs.StringSlice("variants", every, "what the question says about its terms, one run for each")
		set      = fs.String("set", "", "dev, held or empty for all")
		k        = fs.Int("k", 1, "runs per case and variant")
		out      = fs.String("out", "", "write the report here")
	)
	cmd.RunE = func(c *cobra.Command, _ []string) error {
		ctx, stdout := c.Context(), c.OutOrStdout()
		cfg, err := modelConfig(getenv, *url, *model)
		if err != nil {
			return fail("%w", err)
		}
		var chosen []evalkit.TermsVariant
		for _, v := range *variants {
			if !slices.Contains(every, v) || slices.Contains(chosen, evalkit.TermsVariant(v)) {
				return fail("--variants has %q, which is there twice or none of %v", v, every)
			}
			chosen = append(chosen, evalkit.TermsVariant(v))
		}
		if len(chosen) == 0 {
			return fail("--variants names none of %v", every)
		}
		graph, err := terms.Load(os.DirFS(*dir))
		if err != nil {
			return fail("read the terms: %w", err)
		}
		raw, err := os.ReadFile(*file)
		if err != nil {
			return fail("read the dataset: %w", err)
		}
		all, err := evalkit.DecodeTerms(raw, graph)
		if err != nil {
			return fail("%w", err)
		}
		data := all.Select(*set)
		if len(data.Cases) == 0 {
			return fail("the set %q has no cases", *set)
		}
		meter := &tokenMeter{}
		cfg.Usage = meter
		mm, err := models.Open(ctx, cfg)
		if err != nil {
			return fail("%w", err)
		}
		report, err := evalkit.RunTerms(ctx, meteredProposer{proposer{mm}, meter}, data, chosen, evalkit.Options{K: *k, Model: *model, Set: *set})
		if err != nil {
			return fail("%w", err)
		}
		printTerms(stdout, report)
		if *out != "" {
			b, err := evalkit.EncodeTermsReport(report)
			if err != nil {
				return fail("%w", err)
			}
			if err := os.WriteFile(*out, b, 0o644); err != nil {
				return fail("write the report: %w", err)
			}
		}
		return nil
	}
	return cmd
}

func printTerms(w io.Writer, r evalkit.TermsReport) {
	_, _ = fmt.Fprintf(w, "terms, model %s, prompt %s, set %q, k=%d\n", r.Model, r.Prompt, r.Set, r.K)
	for _, a := range r.Arms {
		x := a.Metrics
		_, _ = fmt.Fprintf(w, "%-8s exact %d/%d, pass^k %d/%d cases; wrong %d, asked %d, unusable %d; two relations %d/%d", a.Variant, x.Exact, x.Runs, x.PassK, x.Cases, x.Wrong, x.Asked, x.Unusable, a.TwoRelations.Exact, a.TwoRelations.Runs)
		for _, k := range []string{evalkit.KindInvented, evalkit.KindKnown, evalkit.KindOwn} {
			_, _ = fmt.Fprintf(w, ", %s %d/%d", k, a.Kinds[k].Exact, a.Kinds[k].Runs)
		}
		if x.TokensP50 > 0 {
			_, _ = fmt.Fprintf(w, "; input tokens p50 %d", x.TokensP50)
		}
		_, _ = fmt.Fprintln(w)
	}
	for _, j := range r.Judge() {
		_, _ = fmt.Fprintf(w, "%s: %s (%+.1f points)\n", j.Question, j.Verdict, 100*j.Gain)
	}
	for _, a := range r.Arms {
		for _, c := range a.Cases {
			for _, run := range c.Runs {
				if run.Got != c.Case.Want {
					_, _ = fmt.Fprintf(w, "  differs: %-8s want %-7s got %-8s %q\n", a.Variant, c.Case.Want, run.Got, c.Case.Say)
					break
				}
			}
		}
	}
}
