// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"slices"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// fakeRun is a system that fails every run of a spec that carries a modifier of the kind it cannot take, and passes the others.
func fakeRun(breaksOn string, k int) func([]evals.Spec) e2e.Report {
	return func(specs []evals.Spec) e2e.Report {
		r := e2e.Report{Format: e2e.ReportFormat, K: k}
		for _, s := range specs {
			broken := false
			for _, m := range s.Modifiers {
				broken = broken || m.Kind == breaksOn
			}
			sr := e2e.SpecResult{ID: s.ID}
			for range k {
				run := e2e.RunResult{Verdict: evals.VerdictPass, Pass: true}
				if broken {
					run = e2e.RunResult{Verdict: evals.VerdictFail}
				}
				sr.Runs = append(sr.Runs, run)
			}
			r.Specs = append(r.Specs, sr)
		}
		return r
	}
}

func specsOf(n int) []evals.Spec {
	var out []evals.Spec
	for i := range n {
		out = append(out, evals.Spec{ID: string(rune('a' + i)), Modifiers: []evals.Modifier{{Kind: evals.ModFiller, Text: "um"}}})
	}
	return out
}

// The sweep runs the specs as they are and again with each perturbation added, and says how far the pass rate fell and whether the fall is
// more than the luck of the runs: the intervals of the two rates must not overlap.
func TestASweepNamesWhatTheSystemCannotTake(t *testing.T) {
	perts := []e2e.Perturbation{
		{Name: "drop words", Modifiers: []evals.Modifier{{Kind: evals.ModDrop, Rate: 0.3}}},
		{Name: "letter noise", Modifiers: []evals.Modifier{{Kind: evals.ModChars, Rate: 0.3}}},
	}
	rep, _ := e2e.SweepWith(fakeRun(evals.ModDrop, 5), specsOf(4), perts)
	if rep.Baseline.Metrics.Passed != 20 {
		t.Fatalf("baseline passed %d of 20", rep.Baseline.Metrics.Passed)
	}
	byName := map[string]e2e.SweepEntry{}
	for _, e := range rep.Entries {
		byName[e.Name] = e
	}
	drop, noise := byName["drop words"], byName["letter noise"]
	if drop.Rate != 0 || drop.Drop != 1 || !drop.Significant {
		t.Errorf("drop words: rate %v, drop %v, significant %v; want 0, 1, true", drop.Rate, drop.Drop, drop.Significant)
	}
	if noise.Rate != 1 || noise.Drop != 0 || noise.Significant {
		t.Errorf("letter noise: rate %v, drop %v, significant %v; want 1, 0, false", noise.Rate, noise.Drop, noise.Significant)
	}
	if rep.Worst != "drop words" {
		t.Errorf("worst %q, want drop words", rep.Worst)
	}
	if !(drop.High < rep.BaselineLow) {
		t.Errorf("a fall that is significant has its upper bound %v below the baseline's lower bound %v", drop.High, rep.BaselineLow)
	}
}

// With few runs a fall can be luck: two specs of one run each cannot show that a perturbation matters, whatever the rates are.
func TestAFallOverFewRunsIsNotCalledSignificant(t *testing.T) {
	rep, _ := e2e.SweepWith(fakeRun(evals.ModDrop, 1), specsOf(2), []e2e.Perturbation{
		{Name: "drop words", Modifiers: []evals.Modifier{{Kind: evals.ModDrop, Rate: 1}}},
	})
	e := rep.Entries[0]
	if e.Drop != 1 || e.Significant {
		t.Errorf("drop %v, significant %v: two runs are too few to tell", e.Drop, e.Significant)
	}
}

// The perturbation is added to what the spec already has, and the spec itself is not changed: the next perturbation starts from the original.
func TestASweepAddsToTheModifiersAndKeepsTheSpecs(t *testing.T) {
	specs := specsOf(1)
	var seen [][]string
	run := func(s []evals.Spec) e2e.Report {
		var kinds []string
		for _, m := range s[0].Modifiers {
			kinds = append(kinds, m.Kind)
		}
		seen = append(seen, kinds)
		return fakeRun("", 1)(s)
	}
	_, _ = e2e.SweepWith(run, specs, []e2e.Perturbation{
		{Name: "a", Modifiers: []evals.Modifier{{Kind: evals.ModDrop, Rate: 0.1}}},
		{Name: "b", Modifiers: []evals.Modifier{{Kind: evals.ModLower}}},
	})
	want := [][]string{{"filler"}, {"filler", "drop"}, {"filler", "lower"}}
	if len(seen) != 3 || !slices.EqualFunc(seen, want, slices.Equal[[]string]) {
		t.Errorf("the runs saw the modifiers %v, want %v", seen, want)
	}
	if len(specs[0].Modifiers) != 1 {
		t.Errorf("the caller's spec was changed: %v", specs[0].Modifiers)
	}
}
