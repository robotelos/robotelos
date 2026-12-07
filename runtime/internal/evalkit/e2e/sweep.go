// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// SweepFormat names the report of a sweep.
const SweepFormat = "robotelos-e2e-sweep-v1"

// Perturbation is a way of making the customer harder to understand, added to every spec of a run (evals.Modifier; the robustness work
// of LAUG). The value-carrying words of each utterance are not touched, so a fall in the pass rate is the system's.
type Perturbation struct {
	Name      string           `json:"name"`
	Modifiers []evals.Modifier `json:"modifiers"`
}

// SweepEntry is the result for one perturbation: the pass rate over all runs with its interval, the fall against the unperturbed run, and
// whether the fall is more than luck (the interval of the perturbed rate lies wholly below the interval of the baseline's).
type SweepEntry struct {
	Name        string  `json:"name"`
	Report      Report  `json:"report"`
	Rate        float64 `json:"rate"`
	Low         float64 `json:"low"`
	High        float64 `json:"high"`
	Drop        float64 `json:"drop"`
	Significant bool    `json:"significant"`
}

// SweepReport is what a sweep found. Worst is the perturbation with the largest significant fall; empty when no fall is significant.
type SweepReport struct {
	Format       string       `json:"format"`
	Baseline     Report       `json:"baseline"`
	BaselineRate float64      `json:"baseline_rate"`
	BaselineLow  float64      `json:"baseline_low"`
	BaselineHigh float64      `json:"baseline_high"`
	Entries      []SweepEntry `json:"entries"`
	Worst        string       `json:"worst,omitempty"`
}

// Sweep drives the specs against the target as they are and once more for each perturbation.
func Sweep(ctx context.Context, t Target, specs []evals.Spec, o Options, perts []Perturbation) (SweepReport, error) {
	return SweepWith(func(s []evals.Spec) Report { return Run(ctx, t, s, o) }, specs, perts)
}

// SweepWith is Sweep over any way of running specs; the caller's specs are not changed.
func SweepWith(run func([]evals.Spec) Report, specs []evals.Spec, perts []Perturbation) (SweepReport, error) {
	// A perturbation changes the words of the spec; a simulated user says its own, so no fall would show.
	for _, s := range specs {
		if s.User != nil {
			return SweepReport{}, fmt.Errorf("e2e: spec %q has a user block: a sweep cannot perturb what a simulated user says", s.ID)
		}
	}
	measured := func(r Report) (Report, float64, float64, float64) {
		r.Metrics = measure(r.Specs)
		low, high := evals.Wilson(r.Metrics.Passed, r.Metrics.Runs)
		rate := 0.0
		if r.Metrics.Runs > 0 {
			rate = float64(r.Metrics.Passed) / float64(r.Metrics.Runs)
		}
		return r, rate, low, high
	}
	out := SweepReport{Format: SweepFormat}
	out.Baseline, out.BaselineRate, out.BaselineLow, out.BaselineHigh = measured(run(slices.Clone(specs)))
	worstDrop := 0.0
	for _, p := range perts {
		perturbed := make([]evals.Spec, len(specs))
		for i, s := range specs {
			s.Modifiers = append(slices.Clone(s.Modifiers), p.Modifiers...)
			perturbed[i] = s
		}
		e := SweepEntry{Name: p.Name}
		e.Report, e.Rate, e.Low, e.High = measured(run(perturbed))
		e.Drop = out.BaselineRate - e.Rate
		e.Significant = e.Drop > 0 && e.High < out.BaselineLow
		if e.Significant && e.Drop > worstDrop {
			worstDrop, out.Worst = e.Drop, p.Name
		}
		out.Entries = append(out.Entries, e)
	}
	return out, nil
}

// EncodeSweep writes a sweep report.
func EncodeSweep(r SweepReport) ([]byte, error) {
	raw, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("e2e: encode the sweep: %w", err)
	}
	return append(raw, '\n'), nil
}

// DefaultPerturbations is the set a sweep runs when none is given: the kinds of noise that written and transcribed speech have, each at a
// rate that leaves a person able to read the sentence.
func DefaultPerturbations() []Perturbation {
	return []Perturbation{
		{Name: "typos", Modifiers: []evals.Modifier{{Kind: evals.ModTypos, Rate: 0.25, Seed: 1}}},
		{Name: "letter noise", Modifiers: []evals.Modifier{{Kind: evals.ModChars, Rate: 0.25, Seed: 1}}},
		{Name: "drop words", Modifiers: []evals.Modifier{{Kind: evals.ModDrop, Rate: 0.15, Seed: 1}}},
		{Name: "stutter", Modifiers: []evals.Modifier{{Kind: evals.ModRepeat, Rate: 0.2, Seed: 1}}},
		{Name: "no punctuation", Modifiers: []evals.Modifier{{Kind: evals.ModNoPunct}}},
		{Name: "no capitals", Modifiers: []evals.Modifier{{Kind: evals.ModLower}}},
		{Name: "filler", Modifiers: []evals.Modifier{{Kind: evals.ModFiller, Text: "um, well,"}}},
	}
}
