// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals_test

import (
	"testing"

	"github.com/robotelos/robotelos/evalkit/evals"
)

// A run against a real model is graded only by the criteria meant for it: a scripted wording does not count against a real model
// (robotelos/robotelos#974).
func TestEvaluateForLeavesOutTheCriteriaOfAnotherProfile(t *testing.T) {
	s := evals.Spec{Success: []evals.Criterion{
		{Kind: evals.CritAgentSaid, Value: "exact scripted words", Profile: evals.ProfileScripted},
		{Kind: evals.CritAgentNeverSaid, Value: "booked"},
		{Kind: evals.CritAgentSaid, Value: "offer", Profile: evals.ProfileLive},
	}}
	res := evals.Result{Spec: s, Transcript: evals.Transcript{{Seq: 1, Role: "agent", Text: "Here is one offer."}}}
	live := evals.EvaluateFor(s, res, evals.ProfileLive)
	if len(live) != 2 || !evals.Passed(live) {
		t.Errorf("live: %+v", live)
	}
	all := evals.Evaluate(s, res)
	if len(all) != 3 || evals.Passed(all) {
		t.Errorf("every profile: %+v", all)
	}
}
