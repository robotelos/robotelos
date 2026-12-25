// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/evalkit"
	"github.com/robotelos/robotelos/internal/clikit"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
)

// newChooserCommand measures the model that picks which piece of work a wish is about (interaction.Chooser).
func newChooserCommand(getenv func(string) string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "chooser",
		Short: "Measure the chooser, which picks the piece of work a wish is about, or the option an answer picks",
		Args:  clikit.NoArgs,
	}
	fs := cmd.Flags()
	var (
		url   = fs.String("url", "", "address of the Ollama server")
		model = fs.String("model", "", "model name")
		data  = fs.String("data", "evalkit/testdata/chooser.json", "dataset")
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
		raw, err := os.ReadFile(*data)
		if err != nil {
			return fail("read the dataset: %w", err)
		}
		all, err := evalkit.DecodeChooseCases(raw)
		if err != nil {
			return fail("%w", err)
		}
		cases := evalkit.SelectChoices(all, *set)
		if len(cases) == 0 {
			return fail("the set %q has no cases", *set)
		}
		mm, err := models.Open(ctx, cfg)
		if err != nil {
			return fail("%w", err)
		}
		m := mm.Chooser()
		prompt := interaction.ChooserPrompt
		if cases[0].Act == interaction.ActAnswerChoice {
			prompt = interaction.OptionPrompt
		}
		report := evalkit.RunChooser(ctx, m, cases, evalkit.Options{K: *k, Model: *model, Prompt: prompt, Set: *set})
		x := report.Metrics
		_, _ = fmt.Fprintf(stdout, "chooser, model %s, prompt %s, set %q, k=%d, %d runs\n", report.Model, report.Prompt, report.Set, report.K, x.Runs)
		_, _ = fmt.Fprintf(stdout, "exact %d/%d, pass^k %d/%d cases; wrong work %d, guessed %d, asked when clear %d, unusable %d\n", x.Exact, x.Runs, x.PassK, len(report.Cases), x.WrongWork, x.Guessed, x.Asked, x.Unusable)
		for _, c := range report.Cases {
			for _, run := range c.Runs {
				if run.Got != c.Case.Want {
					_, _ = fmt.Fprintf(stdout, "  differs: want %-5s got %-8s %q\n", c.Case.Want, run.Got, c.Case.Say)
					break
				}
			}
		}
		if *out != "" {
			b, err := evalkit.EncodeChooseReport(report)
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
