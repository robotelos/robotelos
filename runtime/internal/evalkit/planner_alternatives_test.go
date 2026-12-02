// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit_test

import (
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit"
)

// nineOrTen is a plan with two choices of the same thing: a table at 19:00 or, if that is full,
// at 20:00. withSet says whether the model wrote them as alternatives.
func nineOrTen(withSet bool) string {
	set := ""
	if withSet {
		set = `,"alternatives":[{"key":"table","branches":["early","late"]}]`
	}
	return `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table"},"steps":[
	 {"key":"early","capability":"restaurant.reserve","input":{"date":"2026-11-20","time":"19:00","party_size":2}},
	 {"key":"late","capability":"restaurant.reserve","input":{"date":"2026-11-20","time":"20:00","party_size":2}}]` + set + `}`
}

func alternativesCase(want evalkit.PlannerWant) evalkit.PlannerCase {
	return planCase("table-or-table", "Book a table for two on Friday at 19:00, or at 20:00 if that is full", want)
}

func TestAnAlternativeTheCaseWantsIsGradedByItsBranches(t *testing.T) {
	want := evalkit.PlannerWant{Status: "PLAN", Capabilities: []string{"restaurant.reserve"}, Alternatives: []string{"restaurant.reserve|restaurant.reserve"}}
	run := runOrder(t, nineOrTen(true), alternativesCase(want))
	if run.Outcome != "PASS" || !run.Verdicts[evalkit.GraderAlternatives].Pass {
		t.Fatalf("a plan with the set the case wants passes: %v %v", run.Outcome, run.Verdicts)
	}
	run = runOrder(t, nineOrTen(false), alternativesCase(want))
	v := run.Verdicts[evalkit.GraderAlternatives]
	if v.Pass || !strings.Contains(v.Detail, "restaurant.reserve|restaurant.reserve") {
		t.Errorf("two tries that are not written as a set fail, and the grader says which set is missing: %+v", v)
	}
}

func TestAnAlternativeNobodyWantedIsMeasuredToo(t *testing.T) {
	want := evalkit.PlannerWant{Status: "PLAN", Capabilities: []string{"restaurant.reserve"}}
	run := runOrder(t, nineOrTen(true), alternativesCase(want))
	v := run.Verdicts[evalkit.GraderAlternatives]
	if v.Pass || !strings.Contains(v.Detail, "not wanted") {
		t.Errorf("a set the case did not ask for is a fault: %+v", v)
	}
	run = runOrder(t, nineOrTen(false), alternativesCase(want))
	if !run.Verdicts[evalkit.GraderAlternatives].Pass {
		t.Errorf("no set where none is wanted passes: %+v", run.Verdicts[evalkit.GraderAlternatives])
	}
}

func TestACaseNamesItsAlternativesAsCapabilitiesInTheOrderTheyAreTried(t *testing.T) {
	ok := `{"version":1,"cases":[{"id":"a","request":"x","now":"2026-11-17T10:00:00Z","zone":"UTC","want":{"status":"PLAN","capabilities":["restaurant.reserve"],"alternatives":["restaurant.reserve|restaurant.reserve"]}}]}`
	if _, err := evalkit.DecodePlannerCases([]byte(ok)); err != nil {
		t.Errorf("a set written as capabilities between bars is a case: %v", err)
	}
	bad := `{"version":1,"cases":[{"id":"a","request":"x","now":"2026-11-17T10:00:00Z","zone":"UTC","want":{"status":"PLAN","capability":"taxi.book","alternatives":["taxi.book"]}}]}`
	if _, err := evalkit.DecodePlannerCases([]byte(bad)); err == nil {
		t.Error("a set of one branch must be refused")
	}
}
