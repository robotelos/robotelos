// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit_test

import (
	"os"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit"
)

// A case may say which value the first branch of a set carries (alternativesFirst): the value of the field that tells the branches apart.
// For a set whose branches share one capability that is the only way to see the order.
func TestTheFirstBranchMustCarryTheValueTheCaseWants(t *testing.T) {
	want := evalkit.PlannerWant{Status: "PLAN", Capabilities: []string{"restaurant.reserve"}, Alternatives: []string{"restaurant.reserve|restaurant.reserve"}, AlternativesFirst: "19:00"}
	c := alternativesCase(want)
	run := runOrder(t, nineOrTen(true), c)
	if run.Outcome != "PASS" || !run.Verdicts[evalkit.GraderAlternatives].Pass {
		t.Fatalf("19:00 first, as the case wants: %v %v", run.Outcome, run.Verdicts)
	}
	swapped := strings.Replace(nineOrTen(true), `"branches":["early","late"]`, `"branches":["late","early"]`, 1)
	run = runOrder(t, swapped, c)
	v := run.Verdicts[evalkit.GraderAlternatives]
	if v.Pass || !strings.Contains(v.Detail, "19:00") {
		t.Fatalf("20:00 first fails the sets and says what the first branch should carry: %+v", v)
	}
	r := evalkit.PlannerReport{Cases: []evalkit.PlannerCaseResult{{Case: c, Runs: []evalkit.PlannerRun{run}}}}
	if s := evalkit.ClassifyFallback(r); s.Counts[evalkit.FallbackWrongOrder] != 1 {
		t.Errorf("the swapped branches are a wrong order: %+v", s)
	}
}

func TestTheOneCapabilityAndPreferenceCasesSayWhichBranchIsFirst(t *testing.T) {
	raw, err := os.ReadFile("testdata/planner-fallback.json")
	if err != nil {
		t.Fatal(err)
	}
	cases, err := evalkit.DecodePlannerCases(raw)
	if err != nil {
		t.Fatal(err)
	}
	first := map[string]any{}
	prefer := 0
	for _, c := range cases {
		if c.Want.AlternativesFirst != nil {
			first[c.ID] = c.Want.AlternativesFirst
		}
		if strings.Contains(c.Request, "if need be, but I prefer") {
			prefer++
			if c.Want.AlternativesFirst == nil {
				t.Errorf("%s: a preference case names the preferred value", c.ID)
			}
		}
	}
	for id, v := range map[string]any{"fb-day": "2026-11-20", "fb-restaurant": "Luigi's", "fb-party": 6.0, "fb-taxi-time": "06:00"} {
		if first[id] != v {
			t.Errorf("%s: alternativesFirst %v, want %v", id, first[id], v)
		}
	}
	if prefer != 4 || len(cases) != 18 {
		t.Errorf("four preference cases, eighteen in all: %d, %d", prefer, len(cases))
	}
}
