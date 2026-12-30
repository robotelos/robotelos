// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command robotelos-eval measures the interpreter against labelled cases on a live model and
// compares the result with a baseline. It is the loop for tuning a prompt or choosing a
// model: change one thing, run, read the numbers.
//
//	robotelos-eval interpreter --url http://127.0.0.1:11434 --model qwen3:8b --set held
//	robotelos-eval interpreter ... --out baseline.json          # write a report, to keep as a baseline
//	robotelos-eval interpreter ... --baseline baseline.json     # exit 1 if the run is worse than it
//	robotelos-eval interpreter ... --prompt-file my-prompt.md   # try another prompt without rebuilding
//
// The model is reached the way the product reaches it (Genkit, with the answer limited to
// its schema), so what is measured is what runs.
//
// Tune on the dev set; judge on the held set, which the prompt must never be tuned on.
//
// The targets interpreter, narrator, planner, chooser, rhythm, refer, selector and journeys are subcommands. Every flag is a long
// flag with two dashes (--url, not -url), and a target takes no positional arguments.
// -h or --help prints the help of the command or of a target and exits 0.
//
// Exit codes: 0 no regression, 1 regression against the baseline, 2 wrong usage or an error.
// A usage mistake or an error is printed as "robotelos-eval: message" on standard error,
// followed by a hint to run the command with --help.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/evalkit"
	"github.com/robotelos/robotelos/evalkit/evals"
	"github.com/robotelos/robotelos/internal/clikit"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
)

// usageLine names the targets and the main flags; a run without a target prints it.
const usageLine = "robotelos-eval interpreter|narrator|planner|chooser|rhythm|refer|terms|glossary|selector --url URL --model NAME [--data FILE] [--set dev|held] [--k N] [--out FILE] [--baseline FILE]"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

// run is main with its arguments and streams injected; it returns the exit status.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return clikit.Run(ctx, newCommand(os.Getenv), args, stdout, stderr)
}

// newCommand builds the command tree. getenv is what the model configuration reads the
// environment with. Build a new tree for every run: clikit.Run wraps its RunE functions.
func newCommand(getenv func(string) string) *cobra.Command {
	cmd := clikit.New("robotelos-eval", "Measure a language-model step against labelled cases and a baseline")
	cmd.Long = `Measure one language-model step of the engine (interpreter, narrator, planner, chooser, rhythm, refer, terms,
glossary or selector)
against labelled cases on a live model, and compare the result with a baseline.

The model is a flag (--model). The provider, its address and its key come from the same
ROBOTELOS_MODELS_* variables as the runtime; --url wins over ROBOTELOS_MODELS_OLLAMA_URL.
Tune on the dev set; judge on the held set.

Exit codes: 0 no regression, 1 regression against the baseline, 2 wrong usage or an error.`
	cmd.Example = "  robotelos-eval interpreter --url http://127.0.0.1:11434 --model qwen3:8b --set dev --out baseline.json\n" +
		"  robotelos-eval interpreter --url http://127.0.0.1:11434 --model qwen3:8b --set dev --baseline baseline.json"
	cmd.RunE = func(*cobra.Command, []string) error {
		return clikit.Usagef("name a target: %s", usageLine)
	}
	cmd.AddCommand(
		newInterpreterCommand(getenv),
		newNarratorCommand(getenv),
		newPlannerCommand(getenv),
		newChooserCommand(getenv),
		newRhythmCommand(getenv),
		newSelectorCommand(getenv),
		newReferCommand(getenv),
		newTermsCommand(getenv),
		newGlossaryCommand(getenv),
		newTellingCommand(getenv),
		newJourneysCommand(),
	)
	return cmd
}

// fail is how a target reports an error. This tool exits 2 for wrong usage and for any error
// alike (not with clikit's 1), so that 1 means a regression against the baseline and nothing else.
func fail(format string, a ...any) error {
	return &clikit.ExitError{Code: clikit.ExitUsage, Err: fmt.Errorf(format, a...)}
}

// errRegression ends a run that is worse than its baseline with exit 1. Its Err is nil, so
// nothing more is printed: the regressions are already on standard output.
var errRegression = &clikit.ExitError{Code: clikit.ExitFailure}

// reportRegressions prints the result of the comparison with the baseline and returns
// errRegression when there is any regression.
func reportRegressions(w io.Writer, regs []string) error {
	if len(regs) == 0 {
		_, _ = fmt.Fprintln(w, "no regression against the baseline")
		return nil
	}
	for _, r := range regs {
		_, _ = fmt.Fprintln(w, "REGRESSION: "+r)
	}
	return errRegression
}

func newInterpreterCommand(getenv func(string) string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "interpreter",
		Short: "Measure the interpreter",
		Args:  clikit.NoArgs,
	}
	fs := cmd.Flags()
	var (
		url        = fs.String("url", "", "address of the Ollama server")
		model      = fs.String("model", "", "model name")
		data       = fs.String("data", "evalkit/testdata/interpreter.json", "dataset")
		set        = fs.String("set", "", "dev, held or empty for all")
		k          = fs.Int("k", 1, "runs per case")
		attempts   = fs.Int("attempts", 1, "calls per run; above 1 retries an unavailable model, bad output or a context violation, as the product does with 2")
		promptFile = fs.String("prompt-file", "", "an interpreter prompt to try instead of the built-in one")
		out        = fs.String("out", "", "write the report here")
		baseline   = fs.String("baseline", "", "compare with this report and exit 1 on a regression")
		tolExact   = fs.Float64("tol-exact", 0, "allowed drop of the exact rate (0.02 is two points)")
		tolFalse   = fs.Int("tol-false-work", 0, "allowed extra runs that create work wrongly")
		tolMissed  = fs.Int("tol-missed-work", 0, "allowed extra runs that miss work")
		tolBad     = fs.Int("tol-unusable", 0, "allowed extra unusable answers")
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
		raw, err := os.ReadFile(*data)
		if err != nil {
			return fail("read the dataset: %w", err)
		}
		all, err := evalkit.DecodeCases(raw)
		if err != nil {
			return fail("%w", err)
		}
		cases := evalkit.Select(all, *set)
		if len(cases) == 0 {
			return fail("the set %q has no cases", *set)
		}
		promptName := interaction.PromptVersion
		if *promptFile != "" {
			b, err := os.ReadFile(*promptFile)
			if err != nil {
				return fail("read the prompt: %w", err)
			}
			interaction.SystemPrompt, promptName = string(b), *promptFile
		}

		mm, err := models.Open(ctx, cfg)
		if err != nil {
			return fail("%w", err)
		}
		m := interaction.Model(pacedInterpreter{mm.Interpreter(), pace()})
		// Load the model before the first measured call, so its latency is not in the numbers.
		_, _ = interaction.Interpreter{Model: m, Attempts: 1}.Interpret(ctx, "Hello", nil, nil)
		report := evalkit.RunInterpreter(ctx, m, cases, evalkit.Options{
			K: *k, Attempts: *attempts, Model: *model, Prompt: promptName, Set: *set, Evidence: evals.EvidenceL3, Capabilities: []string{"reminder.create", "restaurant.book"},
		})
		printReport(stdout, report)
		if *out != "" {
			b, err := evalkit.EncodeReport(report)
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
		braw, err := os.ReadFile(*baseline)
		if err != nil {
			return fail("read the baseline: %w", err)
		}
		base, err := evalkit.DecodeReport(braw)
		if err != nil {
			return fail("%w", err)
		}
		return reportRegressions(stdout, evalkit.Compare(base, report, evalkit.Tolerance{ExactDrop: *tolExact, FalseWork: *tolFalse, MissedWork: *tolMissed, Unusable: *tolBad}))
	}
	return cmd
}

func printReport(w io.Writer, r evalkit.Report) {
	m := r.Metrics
	_, _ = fmt.Fprintf(w, "interpreter, model %s, prompt %s, set %q, k=%d, %d runs\n", r.Model, r.Prompt, r.Set, r.K, m.Runs)
	_, _ = fmt.Fprintf(w, "exact %d/%d (%.1f%%), pass^k %d/%d cases, unusable %d (%d technical errors), evidence %q\n", m.Exact, m.Runs, 100*m.ExactRate(), m.PassK, len(r.Cases), m.Unusable, m.TechnicalErrors, string(r.Evidence))
	_, _ = fmt.Fprintf(w, "work decision: true %d, false work %d, missed work %d, no work %d\n", m.Work.TP, m.Work.FP, m.Work.FN, m.Work.TN)
	_, _ = fmt.Fprintf(w, "latency p50 %d ms, p90 %d ms, max %d ms\n", m.LatencyP50, m.LatencyP90, m.LatencyMax)
	for _, c := range r.Cases {
		for _, run := range c.Runs {
			if run.Got != c.Case.Want {
				_, _ = fmt.Fprintf(w, "  differs: want %-15s got %-15s %q\n", c.Case.Want, run.Got, c.Case.Say)
				break
			}
		}
	}
}
