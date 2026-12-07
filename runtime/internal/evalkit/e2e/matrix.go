// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import "github.com/robotelos/robotelos/runtime/internal/evalkit/evals"

// AsWritten names, in a persona matrix, the runs of a spec with its own persona: its persona_ref, else the inline one.
const AsWritten = "as-written"

// PersonaSummary is what the runs of one persona of a matrix found, over every spec. Graded runs are those with a verdict on the system
// (pass, fail or incomplete): a technical error, an unknown or an unrunnable run says nothing about how it takes the persona. Rate is
// Passed of Graded, with the 95 % Wilson interval a sweep uses. Difference is Rate less the rate of as-written; it is nil for
// as-written, without as-written and when either has no graded run. It informs: nothing is gated on it.
type PersonaSummary struct {
	Persona    string   `json:"persona"`
	Passed     int      `json:"passed"`
	Graded     int      `json:"graded"`
	Runs       int      `json:"runs"`
	Rate       float64  `json:"rate"`
	Low        float64  `json:"low"`
	High       float64  `json:"high"`
	Difference *float64 `json:"difference,omitempty"`
}

// summarizePersonas is one row per persona in the order the results name them; nil for a report without a matrix.
func summarizePersonas(specs []SpecResult) []PersonaSummary {
	var out []PersonaSummary
	at := map[string]int{}
	for _, s := range specs {
		if s.Persona == "" {
			continue
		}
		i, ok := at[s.Persona]
		if !ok {
			i = len(out)
			at[s.Persona], out = i, append(out, PersonaSummary{Persona: s.Persona})
		}
		for _, r := range s.Runs {
			out[i].Runs++
			switch r.Verdict {
			case evals.VerdictPass:
				out[i].Passed++
				out[i].Graded++
			case evals.VerdictFail, evals.VerdictIncomplete:
				out[i].Graded++
			}
		}
	}
	for i := range out {
		if out[i].Graded > 0 {
			out[i].Rate = float64(out[i].Passed) / float64(out[i].Graded)
		}
		out[i].Low, out[i].High = evals.Wilson(out[i].Passed, out[i].Graded)
	}
	if base, ok := at[AsWritten]; ok && out[base].Graded > 0 {
		for i := range out {
			if i != base && out[i].Graded > 0 {
				d := out[i].Rate - out[base].Rate
				out[i].Difference = &d
			}
		}
	}
	return out
}

// label names a spec result in a comparison: its spec and, in a matrix, its persona.
func (s SpecResult) label() string {
	if s.Persona == "" {
		return s.ID
	}
	return s.ID + " (persona " + s.Persona + ")"
}
