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
// Exit codes: 0 no regression, 1 regression against the baseline, 2 wrong usage or an error.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/internal/evalkit"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "interpreter":
			return runInterpreter(ctx, args, stdout, stderr)
		case "narrator":
			return runNarrator(ctx, args, stdout, stderr)
		case "planner":
			return runPlanner(ctx, args, stdout, stderr)
		case "chooser":
			return runChooser(ctx, args, stdout, stderr)
		}
	}
	_, _ = fmt.Fprintln(stderr, "usage: robotelos-eval interpreter|narrator|planner|chooser --url URL --model NAME [--data FILE] [--set dev|held] [--k N] [--out FILE] [--baseline FILE]")
	return 2
}

func runInterpreter(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("interpreter", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		url        = fs.String("url", "", "address of the Ollama server")
		model      = fs.String("model", "", "model name")
		data       = fs.String("data", "runtime/internal/evalkit/testdata/interpreter.json", "dataset")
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
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	fail := func(format string, a ...any) int {
		_, _ = fmt.Fprintf(stderr, "robotelos-eval: "+format+"\n", a...)
		return 2
	}
	cfg, err := modelConfig(os.Getenv, *url, *model)
	if err != nil {
		return fail("%v", err)
	}
	if *set != "" && *set != evalkit.SetDev && *set != evalkit.SetHeld {
		return fail("--set is dev, held or empty, not %q", *set)
	}
	raw, err := os.ReadFile(*data)
	if err != nil {
		return fail("read the dataset: %v", err)
	}
	all, err := evalkit.DecodeCases(raw)
	if err != nil {
		return fail("%v", err)
	}
	cases := evalkit.Select(all, *set)
	if len(cases) == 0 {
		return fail("the set %q has no cases", *set)
	}
	promptName := interaction.PromptVersion
	if *promptFile != "" {
		b, err := os.ReadFile(*promptFile)
		if err != nil {
			return fail("read the prompt: %v", err)
		}
		interaction.SystemPrompt, promptName = string(b), *promptFile
	}

	mm, err := models.Open(ctx, cfg)
	if err != nil {
		return fail("%v", err)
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
			return fail("%v", err)
		}
		if err := os.WriteFile(*out, b, 0o644); err != nil {
			return fail("write the report: %v", err)
		}
	}
	if *baseline == "" {
		return 0
	}
	braw, err := os.ReadFile(*baseline)
	if err != nil {
		return fail("read the baseline: %v", err)
	}
	base, err := evalkit.DecodeReport(braw)
	if err != nil {
		return fail("%v", err)
	}
	regs := evalkit.Compare(base, report, evalkit.Tolerance{ExactDrop: *tolExact, FalseWork: *tolFalse, MissedWork: *tolMissed, Unusable: *tolBad})
	if len(regs) == 0 {
		_, _ = fmt.Fprintln(stdout, "no regression against the baseline")
		return 0
	}
	for _, r := range regs {
		_, _ = fmt.Fprintln(stdout, "REGRESSION: "+r)
	}
	return 1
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
