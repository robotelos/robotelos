// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"io"
	"maps"
	"os"
	"slices"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/evalkit"
	"github.com/robotelos/robotelos/evalkit/evals"
	"github.com/robotelos/robotelos/internal/clikit"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
)

// newTellingCommand measures how outputs are told when their capability says how (robotelos/robotelos#990).
func newTellingCommand(getenv func(string) string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "telling",
		Short: "Measure how the outputs of capabilities are told",
		Args:  clikit.NoArgs,
	}
	fs := cmd.Flags()
	var (
		url   = fs.String("url", "", "address of the Ollama server")
		model = fs.String("model", "", "model name")
		file  = fs.String("data", "evalkit/testdata/telling.json", "dataset with the sources the product does not have")
		known = fs.String("known", "evalkit/testdata/narrator-proactive.json", "narrator cases, of which those about outputs are measured too")
		set   = fs.String("set", "", "dev, held or empty for all")
		k     = fs.Int("k", 1, "runs per case")
		out   = fs.String("out", "", "write the report here")
	)
	pace := addPaceFlags(fs)
	cmd.RunE = func(c *cobra.Command, _ []string) error {
		ctx, stdout := c.Context(), c.OutOrStdout()
		cfg, err := modelConfig(getenv, *url, *model)
		if err != nil {
			return fail("%w", err)
		}
		if *set != "" && *set != evalkit.SetDev && *set != evalkit.SetHeld {
			return fail("--set is dev, held or empty, not %q", *set)
		}
		data, err := readTelling(*file, *known)
		if err != nil {
			return fail("%w", err)
		}
		mm, err := models.Open(ctx, cfg)
		if err != nil {
			return fail("%w", err)
		}
		o := evalkit.Options{Contacts: mm.Contacts(), K: *k, Model: *model, Set: *set, Evidence: evals.EvidenceL3}
		report, err := evalkit.RunTelling(ctx, pacedNarrator{mm.Narrator(), pace()}, data, o, evalkit.NarratorGraders()...)
		if err != nil {
			return fail("%w", err)
		}
		printTelling(stdout, report)
		if *out != "" {
			b, err := evalkit.EncodeTellingReport(report)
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

func readTelling(file, known string) (evalkit.TellingData, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return evalkit.TellingData{}, fmt.Errorf("read the dataset: %w", err)
	}
	data, err := evalkit.DecodeTelling(raw)
	if err != nil {
		return evalkit.TellingData{}, err
	}
	if raw, err = os.ReadFile(known); err != nil {
		return evalkit.TellingData{}, fmt.Errorf("read the known cases: %w", err)
	}
	cases, err := evalkit.DecodeNarratorCases(raw)
	if err != nil {
		return evalkit.TellingData{}, err
	}
	return data.With(cases), nil
}

func printTelling(w io.Writer, r evalkit.TellingReport) {
	_, _ = fmt.Fprintf(w, "telling, model %s, set %q, k=%d, prompt %s\n", r.Model, r.Set, r.K, r.Report.Prompt)
	group := func(name string, m evalkit.TellingMetrics) {
		_, _ = fmt.Fprintf(w, "%-7s right %d/%d, pass^k %d/%d cases, broken %d, failed calls %d\n", name, m.Right, m.Runs, m.PassK, m.Cases, m.Broken, m.Failed)
	}
	group("unknown", r.Unknown)
	group("known", r.Known)
	for _, c := range r.Report.Cases {
		for _, run := range c.Runs {
			if run.Error != "" {
				_, _ = fmt.Fprintf(w, "  %s: %s\n", c.Case.ID, run.Error)
			}
			for _, name := range slices.Sorted(maps.Keys(run.Verdicts)) {
				if v := run.Verdicts[name]; !v.Pass {
					_, _ = fmt.Fprintf(w, "  %s failed %s: %s %q\n", c.Case.ID, name, v.Detail, run.Text)
				}
			}
		}
	}
}
