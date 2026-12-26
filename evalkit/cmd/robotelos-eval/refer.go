// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/evalkit"
	"github.com/robotelos/robotelos/internal/clikit"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/dataplane/prompts"
)

// newReferCommand measures the question which earlier thing a new one is for (taskplanner.RenderRefer) against the bar for storing its answer.
func newReferCommand(getenv func(string) string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "refer",
		Short: "Measure the question which earlier thing a request is about",
		Args:  clikit.NoArgs,
	}
	fs := cmd.Flags()
	var (
		url   = fs.String("url", "", "address of the Ollama server")
		model = fs.String("model", "", "model name")
		file  = fs.String("data", "evalkit/testdata/refer.json", "dataset")
		set   = fs.String("set", "", "dev, held or empty for all")
		k     = fs.Int("k", 1, "runs per case")
		out   = fs.String("out", "", "write the report here")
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
		mm, err := models.Open(ctx, cfg)
		if err != nil {
			return fail("%w", err)
		}
		report := evalkit.RunRefer(ctx, proposer{mm}, data, evalkit.Options{K: *k, Model: *model, Prompt: prompts.Refer().Ref(), Set: *set})
		x := report.Metrics
		_, _ = fmt.Fprintf(stdout, "refer, model %s, prompt %s, set %q, k=%d, %d runs\n", report.Model, report.Prompt, report.Set, report.K, x.Runs)
		_, _ = fmt.Fprintf(stdout, "exact %d/%d, pass^k %d/%d cases; wrong %d, missed %d, asked %d, unusable %d\n", x.Exact, x.Runs, x.PassK, len(report.Cases), x.Wrong, x.Missed, x.Asked, x.Unusable)
		verdict := "missed"
		switch {
		case report.Set != evalkit.SetHeld || report.K < 3:
			verdict = "not judged, this is another run"
		case x.MeetsBar():
			verdict = "met"
		}
		_, _ = fmt.Fprintf(stdout, "bar for storing a pick without asking (held, k=3): %s\n", verdict)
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
		return nil
	}
	return cmd
}
