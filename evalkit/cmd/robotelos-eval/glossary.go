// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/evalkit"
	"github.com/robotelos/robotelos/internal/clikit"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
)

// agentModel answers like a ReAct step of the product and, for the judge, like a proposer.
type agentModel struct{ meteredProposer }

func (a agentModel) Answer(ctx context.Context, system, user string) (string, error) {
	*a.meter = tokenMeter{}
	resp, err := a.m.RequestTools(ctx, models.ToolModelRequest{System: system, Prompt: user, NoTools: true})
	if err != nil {
		return "", fmt.Errorf("robotelos-eval: the agent: %w", err)
	}
	if strings.TrimSpace(resp.Text) == "" {
		return "", errors.New("robotelos-eval: the agent said nothing")
	}
	return resp.Text, nil
}

// newGlossaryCommand measures whether an agent answers better when it is told the words of its company, and in which form.
func newGlossaryCommand(getenv func(string) string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "glossary",
		Short: "Measure whether an agent answers better with the words of its company",
		Args:  clikit.NoArgs,
	}
	var every []string
	for _, v := range evalkit.GlossaryArms() {
		every = append(every, string(v))
	}
	fs := cmd.Flags()
	var (
		url   = fs.String("url", "", "address of the Ollama server")
		model = fs.String("model", "", "model name")
		judge = fs.String("judge-model", "", "model that reads the answers; empty: the measured one")
		file  = fs.String("data", "evalkit/testdata/glossary.json", "dataset")
		dir   = fs.String("glossaries", "evalkit/testdata/glossaries", "directory with the glossaries of the dataset")
		arms  = fs.StringSlice("arms", every, "how the agent learns the words, one run for each")
		set   = fs.String("set", "", "dev, held or empty for all")
		k     = fs.Int("k", 1, "runs per case and arm")
		out   = fs.String("out", "", "write the report here")
	)
	cmd.RunE = func(c *cobra.Command, _ []string) error {
		ctx, stdout := c.Context(), c.OutOrStdout()
		cfg, err := modelConfig(getenv, *url, *model)
		if err != nil {
			return fail("%w", err)
		}
		var chosen []evalkit.GlossaryArm
		for _, v := range *arms {
			if !slices.Contains(every, v) || slices.Contains(chosen, evalkit.GlossaryArm(v)) {
				return fail("--arms has %q, which is there twice or none of %v", v, every)
			}
			chosen = append(chosen, evalkit.GlossaryArm(v))
		}
		if len(chosen) == 0 {
			return fail("--arms names none of %v", every)
		}
		raw, err := os.ReadFile(*file)
		if err != nil {
			return fail("read the dataset: %w", err)
		}
		all, err := evalkit.DecodeGlossary(raw, os.DirFS(*dir))
		if err != nil {
			return fail("%w", err)
		}
		data := all.Select(*set)
		if len(data.Cases) == 0 {
			return fail("the set %q has no cases", *set)
		}
		cfg.ReAct.Name = *model
		if *judge == "" {
			*judge = *model
		}
		cfg.Planner.Name = *judge // Generate asks the planner's model
		meter := &tokenMeter{}
		cfg.Usage = meter
		mm, err := models.Open(ctx, cfg)
		if err != nil {
			return fail("%w", err)
		}
		report, err := evalkit.RunGlossary(ctx, agentModel{meteredProposer{proposer{mm}, meter}}, *judge, data, chosen, evalkit.Options{K: *k, Model: *model, Set: *set})
		if err != nil {
			return fail("%w", err)
		}
		printGlossary(stdout, report)
		if *out != "" {
			b, err := evalkit.EncodeGlossaryReport(report)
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

func printGlossary(w io.Writer, r evalkit.GlossaryReport) {
	_, _ = fmt.Fprintf(w, "glossary, model %s, prompt %s, judge %s by %s, set %q, k=%d\n", r.Model, r.Prompt, r.Reader, r.ReadBy, r.Set, r.K)
	for _, a := range r.Arms {
		x := a.Company
		_, _ = fmt.Fprintf(w, "%-12s company %d/%d, pass^k %d/%d cases; wrong %d, asked %d, failed %d; two relations %d/%d; plain %d/%d, pass^k %d/%d cases",
			a.Arm, x.Exact, x.Runs, x.PassK, x.Cases, x.Wrong, x.Asked, x.Failed+a.Plain.Failed, a.TwoRelations.Exact, a.TwoRelations.Runs, a.Plain.Exact, a.Plain.Runs, a.Plain.PassK, a.Plain.Cases)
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
					_, _ = fmt.Fprintf(w, "  differs: %-12s want %-7s got %-8s %q: %q %s\n", a.Arm, c.Case.Want, run.Got, c.Case.Say, run.Answer, run.Error)
					break
				}
			}
		}
	}
}
