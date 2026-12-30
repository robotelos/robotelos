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
	"github.com/robotelos/robotelos/evalkit/evals"
	"github.com/robotelos/robotelos/internal/clikit"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
)

// newTellingCommand measures ways to say how the outputs of a capability are told (robotelos/robotelos#990).
func newTellingCommand(getenv func(string) string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "telling",
		Short: "Measure whether capabilities should say how their outputs are told",
		Args:  clikit.NoArgs,
	}
	var every []string
	for _, a := range evalkit.TellingArms() {
		every = append(every, string(a))
	}
	fs := cmd.Flags()
	var (
		url   = fs.String("url", "", "address of the Ollama server")
		model = fs.String("model", "", "model name")
		file  = fs.String("data", "evalkit/testdata/telling.json", "dataset with the sources")
		known = fs.String("known", "evalkit/testdata/narrator-proactive.json", "narrator cases, of which those about the sources are measured too")
		arms  = fs.StringSlice("arms", every, "how the outputs are told, one run for each")
		set   = fs.String("set", "", "dev, held or empty for all")
		k     = fs.Int("k", 1, "runs per case and arm")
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
		var chosen []evalkit.TellingArm
		for _, a := range *arms {
			if !slices.Contains(every, a) || slices.Contains(chosen, evalkit.TellingArm(a)) {
				return fail("--arms has %q, which is there twice or none of %v", a, every)
			}
			chosen = append(chosen, evalkit.TellingArm(a))
		}
		if len(chosen) == 0 {
			return fail("--arms names none of %v", every)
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
		report, err := evalkit.RunTelling(ctx, pacedNarrator{mm.Narrator(), pace()}, data, chosen, o, evalkit.NarratorGraders()...)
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
	_, _ = fmt.Fprintf(w, "telling, model %s, set %q, k=%d\n", r.Model, r.Set, r.K)
	group := func(name string, m evalkit.TellingMetrics) string {
		return fmt.Sprintf("%s right %d/%d, pass^k %d/%d cases, broken %d, failed calls %d", name, m.Right, m.Runs, m.PassK, m.Cases, m.Broken, m.Failed)
	}
	for _, a := range r.Arms {
		_, _ = fmt.Fprintf(w, "%-6s %s; %s; latency p50 %d ms; prompt %s\n", a.Arm, group("unknown", a.Unknown), group("known", a.Known), a.Report.Metrics.LatencyP50, a.Report.Prompt)
	}
	for _, j := range r.Judge() {
		_, _ = fmt.Fprintf(w, "%s: %s (%+.1f points)\n", j.Question, j.Verdict, 100*j.Gain)
	}
	for _, a := range r.Arms {
		for _, c := range a.Report.Cases {
			for _, run := range c.Runs {
				if run.Error != "" {
					_, _ = fmt.Fprintf(w, "  %-6s %s: %s\n", a.Arm, c.Case.ID, run.Error)
				}
				for name, v := range run.Verdicts {
					if !v.Pass {
						_, _ = fmt.Fprintf(w, "  %-6s %s failed %s: %s %q\n", a.Arm, c.Case.ID, name, v.Detail, run.Text)
					}
				}
			}
		}
	}
}
