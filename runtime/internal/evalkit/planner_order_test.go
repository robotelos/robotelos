// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit_test

import (
	"context"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit"
)

// dinnerAndTaxi is a plan of two steps; dep is what the model wrote after the taxi step.
func dinnerAndTaxi(dep string) string {
	return `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Dinner and a taxi"},"steps":[
	 {"key":"table","capability":"restaurant.reserve","input":{"date":"2026-11-18","time":"19:30","party_size":2}},
	 {"key":"ride","capability":"taxi.book","input":{"date":"2026-11-18","time":"19:00","destination":"Restaurant"}` + dep + `}]}`
}

func orderCase(want evalkit.PlannerWant) evalkit.PlannerCase {
	// The request names the taxi time "at 19:00": the check asks back a time nobody said.
	return planCase("dinner-taxi", "Book a table for two tomorrow at 19:30 and a taxi there at 19:00", want)
}

func runOrder(t *testing.T, answer string, c evalkit.PlannerCase) evalkit.PlannerRun {
	t.Helper()
	p := &planner{by: map[string][]string{c.Request: {answer}}}
	r := evalkit.RunPlanner(context.Background(), p, evalkit.PlannerCatalog(), []evalkit.PlannerCase{c}, evalkit.Options{K: 1}, evalkit.PlannerGraders()...)
	return r.Cases[0].Runs[0]
}

func TestAPlanOfSeveralStepsIsGradedByItsCapabilitiesAndItsOrder(t *testing.T) {
	want := evalkit.PlannerWant{Status: "PLAN", Capabilities: []string{"restaurant.reserve", "taxi.book"}, After: []string{"taxi.book after restaurant.reserve"}}
	run := runOrder(t, dinnerAndTaxi(`,"dependsOn":["table"]`), orderCase(want))
	if run.Outcome != "PASS" {
		t.Fatalf("a right plan passes: %+v %v", run.Outcome, run.Verdicts)
	}
	for _, name := range []string{evalkit.GraderCapability, evalkit.GraderOrder} {
		if !run.Verdicts[name].Pass {
			t.Errorf("%s must pass: %+v", name, run.Verdicts[name])
		}
	}
}

func TestAForgottenDependencyIsMeasured(t *testing.T) {
	want := evalkit.PlannerWant{Status: "PLAN", Capabilities: []string{"restaurant.reserve", "taxi.book"}, After: []string{"taxi.book after restaurant.reserve"}}
	run := runOrder(t, dinnerAndTaxi(""), orderCase(want))
	v := run.Verdicts[evalkit.GraderOrder]
	if v.Pass || !strings.Contains(v.Detail, "taxi.book after restaurant.reserve") {
		t.Errorf("a missing dependency fails the order grader and says which: %+v", v)
	}
}

func TestAnInventedDependencyIsMeasuredToo(t *testing.T) {
	// Two things that do not depend on each other: the case wants no order.
	want := evalkit.PlannerWant{Status: "PLAN", Capabilities: []string{"restaurant.reserve", "taxi.book"}}
	run := runOrder(t, dinnerAndTaxi(`,"dependsOn":["table"]`), orderCase(want))
	v := run.Verdicts[evalkit.GraderOrder]
	if v.Pass || !strings.Contains(v.Detail, "taxi.book after restaurant.reserve") {
		t.Errorf("a dependency nobody wanted fails the order grader: %+v", v)
	}
	run = runOrder(t, dinnerAndTaxi(""), orderCase(want))
	if !run.Verdicts[evalkit.GraderOrder].Pass {
		t.Errorf("independent steps without a dependency pass: %+v", run.Verdicts[evalkit.GraderOrder])
	}
}

func TestACaseNeedsOneCapabilityOrAListOfThem(t *testing.T) {
	for name, want := range map[string]evalkit.PlannerWant{
		"neither": {Status: "PLAN"},
	} {
		raw := `{"version":1,"cases":[{"id":"a","request":"x","now":"2026-11-17T10:00:00Z","zone":"UTC","want":{"status":"` + want.Status + `"}}]}`
		if _, err := evalkit.DecodePlannerCases([]byte(raw)); err == nil {
			t.Errorf("%s: a plan that names no capability must be refused", name)
		}
	}
	ok := `{"version":1,"cases":[{"id":"a","request":"x","now":"2026-11-17T10:00:00Z","zone":"UTC","want":{"status":"PLAN","capabilities":["taxi.book","restaurant.reserve"],"after":["taxi.book after restaurant.reserve"]}}]}`
	if _, err := evalkit.DecodePlannerCases([]byte(ok)); err != nil {
		t.Errorf("a list of capabilities with an order is a case: %v", err)
	}
	bad := `{"version":1,"cases":[{"id":"a","request":"x","now":"2026-11-17T10:00:00Z","zone":"UTC","want":{"status":"PLAN","capability":"taxi.book","after":["nonsense"]}}]}`
	if _, err := evalkit.DecodePlannerCases([]byte(bad)); err == nil {
		t.Errorf("an order that is not written as \"a after b\" must be refused")
	}
}
