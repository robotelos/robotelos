// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// onGoalSpec is a spec with a user block that has an expected effect and a required state criterion.
func onGoalSpec() evals.Spec {
	s := simulatedSpec("goal", 6, 20, evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1},
		evals.Criterion{Kind: evals.CritStateEquals, Key: "goals", Value: "1"})
	s.ExpectedEffects = []evals.EffectExpectation{{Capability: "restaurant.reserve", Count: 1}}
	return s
}

// A spec without the end field drives as before: its digest, computed before the field existed, is pinned.
func TestTheDrivingDigestOfASpecWithoutEndIsUnchanged(t *testing.T) {
	const before = "d1:ed84b3c59e272ce9bf297343402ffad1feb3e5e76728f09bc34dea7ec53c9b35"
	if got := e2e.DrivingDigest(onGoalSpec()); got != before {
		t.Fatalf("driving digest %s, want %s", got, before)
	}
}

// With end on_goal the goal inputs are part of what drives the conversation: a change of an expected count or
// of a required state check changes the digest. Without the field they stay out of it.
func TestTheDrivingDigestKeepsTheGoalInputsOnlyWithEndOnGoal(t *testing.T) {
	notRequired := false
	changes := map[string]func(*evals.Spec){
		"expected count": func(x *evals.Spec) {
			x.ExpectedEffects = []evals.EffectExpectation{{Capability: "restaurant.reserve", Count: 2}}
		},
		"state value": func(x *evals.Spec) {
			x.Success = []evals.Criterion{x.Success[0], {Kind: evals.CritStateEquals, Key: "goals", Value: "2"}}
		},
	}
	for name, change := range changes {
		plain := onGoalSpec()
		plainChanged := onGoalSpec()
		change(&plainChanged)
		if e2e.DrivingDigest(plain) != e2e.DrivingDigest(plainChanged) {
			t.Errorf("%s changed the digest without end", name)
		}
		goal := onGoalSpec()
		goal.End = evals.EndOnGoal
		goalChanged := onGoalSpec()
		goalChanged.End = evals.EndOnGoal
		change(&goalChanged)
		if e2e.DrivingDigest(goal) == e2e.DrivingDigest(goalChanged) {
			t.Errorf("%s did not change the digest with end on_goal", name)
		}
	}
	// What is not part of the goal stays out: an optional state check and a judged criterion.
	a, b := onGoalSpec(), onGoalSpec()
	a.End, b.End = evals.EndOnGoal, evals.EndOnGoal
	b.Success = append(b.Success, evals.Criterion{Kind: evals.CritStateEquals, Key: "other", Value: "1", Required: &notRequired},
		evals.Criterion{Kind: evals.CritAgentSaid, Value: "thanks"})
	if e2e.DrivingDigest(a) != e2e.DrivingDigest(b) {
		t.Error("a criterion that is not part of the goal changed the digest")
	}
	if e2e.DrivingDigest(onGoalSpec()) == e2e.DrivingDigest(a) {
		t.Error("end on_goal does not change what drives the run")
	}
}
