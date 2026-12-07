// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

func TestARunWithoutAVerdictOnTheSystemIsNotGradedInAPersonaRow(t *testing.T) {
	runs := func(verdicts ...evals.Verdict) []e2e.RunResult {
		var out []e2e.RunResult
		for _, v := range verdicts {
			out = append(out, e2e.RunResult{Verdict: v})
		}
		return out
	}
	r := e2e.BuildReport(e2e.Target{}, e2e.Options{K: 5}, []e2e.SpecResult{
		{ID: "a", Persona: "other", Runs: runs(evals.VerdictPass, evals.VerdictIncomplete, evals.VerdictTechnicalError, evals.VerdictUnrunnable, evals.VerdictUnknown)},
		{ID: "a", Persona: "broken", Runs: runs(evals.VerdictTechnicalError)},
	})
	if len(r.Personas) != 2 {
		t.Fatalf("%+v", r.Personas)
	}
	got := r.Personas[0]
	if got.Passed != 1 || got.Graded != 2 || got.Runs != 5 || got.Rate != 0.5 || got.Difference != nil {
		t.Errorf("without as-written there is no difference: %+v", got)
	}
	if none := r.Personas[1]; none.Graded != 0 || none.Rate != 0 || none.Low != 0 || none.High != 1 {
		t.Errorf("with no graded run nothing is known: %+v", none)
	}
	if plain := e2e.BuildReport(e2e.Target{}, e2e.Options{}, []e2e.SpecResult{{ID: "a"}}); plain.Personas != nil {
		t.Errorf("%+v", plain.Personas)
	}
}
