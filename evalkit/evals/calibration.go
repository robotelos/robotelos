// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import "fmt"

// Calibration of a judge (voice-quality-test-plan.md, Q9). A judge that is a model gives a verdict on a run that no rule can give; its
// verdict is worth what its agreement with people is. The people label a set of runs, the judge judges the same runs, and the agreement is
// measured: the share that agree and Cohen's kappa. Until the agreement is enough on enough runs the judge is advisory: its verdict is
// reported and gates nothing.

// Label is one run, judged by a person and by the judge; true is a pass.
type Label struct {
	ID           string
	Human, Judge bool
}

// Agreement is how far a judge agrees with the people.
type Agreement struct {
	N        int     `json:"n"`
	Observed float64 `json:"observed"` // the share of runs where both gave the same verdict
	Kappa    float64 `json:"kappa"`
	// KappaUndefined is set when chance explains everything that could be said: every person and the judge gave one and the same verdict.
	KappaUndefined bool `json:"kappa_undefined,omitempty"`
	// What the judge got wrong, from the side of a customer who relies on it.
	FalsePass int `json:"false_pass"` // the judge passed a run the people failed
	FalseFail int `json:"false_fail"` // the judge failed a run the people passed
}

// Agree measures the agreement of the judge with the people over the labelled runs.
func Agree(labels []Label) (Agreement, error) {
	if len(labels) == 0 {
		return Agreement{}, fmt.Errorf("%w: no labelled runs", ErrCannotEstimate)
	}
	var a Agreement
	var humanPass, judgePass, both int
	for _, l := range labels {
		a.N++
		if l.Human {
			humanPass++
		}
		if l.Judge {
			judgePass++
		}
		switch {
		case l.Human == l.Judge:
			both++
		case l.Judge:
			a.FalsePass++
		default:
			a.FalseFail++
		}
	}
	n := float64(a.N)
	a.Observed = float64(both) / n
	// The agreement that chance alone gives: both say pass, or both say fail, as often as their own rates say.
	pHuman, pJudge := float64(humanPass)/n, float64(judgePass)/n
	chance := pHuman*pJudge + (1-pHuman)*(1-pJudge)
	if chance == 1 {
		a.KappaUndefined = true
		return a, nil
	}
	a.Kappa = (a.Observed - chance) / (1 - chance)
	return a, nil
}

// Gates says whether the verdicts of a judge may fail a run: it was calibrated on at least minN runs and its kappa reaches minKappa.
func Gates(a *Agreement, minN int, minKappa float64) bool {
	return a != nil && !a.KappaUndefined && a.N >= minN && a.Kappa >= minKappa
}
