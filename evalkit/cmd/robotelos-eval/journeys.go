// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/evalkit"
	"github.com/robotelos/robotelos/internal/clikit"
)

// newJourneysCommand reports the runs of the journey specs against a real model that the live lane of the scenarios recorded
// (robotelos/robotelos#974). It reads a record and never calls a model, so it has no baseline and no regression.
func newJourneysCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "journeys",
		Short: "Report the recorded runs of the journey specs: by model and prompt versions, or their success measures",
		Args:  clikit.NoArgs,
		Example: "  ROBOTELOS_EVAL_MODE=live ROBOTELOS_EVAL_OLLAMA_URL=http://127.0.0.1:11434 ROBOTELOS_EVAL_REPORT=live.jsonl \\\n" +
			"    go test -tags=integration ./runtime/internal/suites/scenarios -run 'TestProactiveSpecs|TestResearchSpecs' -parallel 1 -timeout 6h\n" +
			"  robotelos-eval journeys --in live.jsonl --out live.md\n" +
			"  ROBOTELOS_EVAL_REPORT=scripted.jsonl go test -tags=integration ./runtime/internal/suites/scenarios -run 'TestSpecs|TestProactiveSpecs|TestResearchSpecs'\n" +
			"  robotelos-eval journeys --in scripted.jsonl --baselines",
	}
	fs := cmd.Flags()
	var (
		in        = fs.String("in", "", "the record the live lane wrote (ROBOTELOS_EVAL_REPORT)")
		out       = fs.String("out", "", "write the Markdown report here instead of standard output")
		baselines = fs.Bool("baselines", false, "write the success measures per lane instead of the table per spec (robotelos/robotelos#975)")
	)
	cmd.RunE = func(c *cobra.Command, _ []string) error {
		if *in == "" {
			return fail("--in names the record of the live lane")
		}
		f, err := os.Open(*in)
		if err != nil {
			return fail("%w", err)
		}
		defer func() { _ = f.Close() }()
		runs, err := evalkit.ReadJourneyRuns(f)
		if err != nil {
			return fail("read %s: %w", *in, err)
		}
		summarize := evalkit.SummarizeJourneys
		if *baselines {
			summarize = evalkit.SummarizeBaselines
		}
		if *out == "" {
			return summarize(c.OutOrStdout(), runs)
		}
		w, err := os.Create(*out)
		if err != nil {
			return fail("%w", err)
		}
		if err := summarize(w, runs); err != nil {
			_ = w.Close()
			return fail("%w", err)
		}
		return w.Close()
	}
	return cmd
}
