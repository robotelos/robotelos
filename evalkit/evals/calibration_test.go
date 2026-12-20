// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import (
	"errors"
	"testing"
)

func labels(pairs ...[2]bool) []Label {
	var out []Label
	for i, p := range pairs {
		out = append(out, Label{ID: string(rune('a' + i)), Human: p[0], Judge: p[1]})
	}
	return out
}

// Agreement of a judge with the people who labelled the same runs: the share that agree, and Cohen's kappa, which takes away the
// agreement that chance gives (a judge that says "pass" to everything agrees with a set that is mostly passes, and means nothing).
func TestAgreementOfAJudgeWithPeople(t *testing.T) {
	a, err := Agree(labels([2]bool{true, true}, [2]bool{true, true}, [2]bool{false, false}, [2]bool{false, false}))
	if err != nil || a.N != 4 || a.Observed != 1 || !near(a.Kappa, 1) {
		t.Errorf("perfect: %+v (%v)", a, err)
	}
	// A judge that says pass to everything over a set of nine passes and one fail: 90 % agreement, kappa 0.
	var all []Label
	for range 9 {
		all = append(all, Label{Human: true, Judge: true})
	}
	all = append(all, Label{Human: false, Judge: true})
	a, err = Agree(all)
	if err != nil || !near(a.Observed, 0.9) || !near(a.Kappa, 0) {
		t.Errorf("always pass: %+v (%v), want 90 %% observed and kappa 0", a, err)
	}
	// Two against two, half right: kappa 0.
	a, _ = Agree(labels([2]bool{true, true}, [2]bool{true, false}, [2]bool{false, true}, [2]bool{false, false}))
	if !near(a.Observed, 0.5) || !near(a.Kappa, 0) {
		t.Errorf("half: %+v", a)
	}
	// Always the opposite: kappa -1.
	a, _ = Agree(labels([2]bool{true, false}, [2]bool{false, true}))
	if !near(a.Kappa, -1) {
		t.Errorf("opposite: %+v", a)
	}
	if a.FalsePass != 1 || a.FalseFail != 1 {
		t.Errorf("counts: %+v", a)
	}
}

// With no labels nothing can be said, and when every label and every verdict is the same, kappa is not defined: it is reported as such and
// does not become a number that gates anything.
func TestAgreementRefusesWhatItCannotSay(t *testing.T) {
	if _, err := Agree(nil); !errors.Is(err, ErrCannotEstimate) {
		t.Errorf("no labels: %v", err)
	}
	a, err := Agree(labels([2]bool{true, true}, [2]bool{true, true}))
	if err != nil || !a.KappaUndefined {
		t.Errorf("one class only: %+v (%v), want kappa undefined", a, err)
	}
}

// A judge is advisory until it has been calibrated: enough labelled runs and a kappa above the threshold. Before that its verdict is
// reported and gates nothing; one calibrated on few runs, or with kappa undefined, stays advisory.
func TestAJudgeGatesOnlyWhenCalibrated(t *testing.T) {
	good := Agreement{N: 40, Kappa: 0.8}
	for _, tc := range []struct {
		name string
		a    *Agreement
		want bool
	}{
		{"never calibrated", nil, false},
		{"calibrated and agreeing", &good, true},
		{"too few labelled runs", &Agreement{N: 10, Kappa: 0.9}, false},
		{"kappa too low", &Agreement{N: 40, Kappa: 0.4}, false},
		{"kappa undefined", &Agreement{N: 40, KappaUndefined: true}, false},
	} {
		if got := Gates(tc.a, 30, 0.7); got != tc.want {
			t.Errorf("%s: gates %v, want %v", tc.name, got, tc.want)
		}
	}
}
