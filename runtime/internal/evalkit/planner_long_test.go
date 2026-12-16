// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit"
)

// The long-plan dataset of docs/architecture/design-long-plans.md (M1): the base request and the
// variants (a) five steps, (b) six steps and (d) a second restaurant, each in two English wordings,
// one in the dev set and one held out.
func TestTheLongPlanDatasetHasEveryVariantInTwoWordings(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "planner-long.json"))
	if err != nil {
		t.Fatal(err)
	}
	cases, err := evalkit.DecodePlannerCases(raw)
	if err != nil {
		t.Fatalf("the dataset loads with the planner's strict loader: %v", err)
	}
	base := []string{"taxi.book after restaurant.reserve", "reminder.create after restaurant.reserve"}
	want := map[string]evalkit.PlannerWant{
		"long-base":  {Status: "PLAN", Capabilities: []string{"reminder.create", "restaurant.reserve", "taxi.book"}, After: base},
		"long-five":  {Status: "PLAN", Capabilities: []string{"reminder.create", "restaurant.reserve", "taxi.book"}, After: base},
		"long-six":   {Status: "PLAN", Capabilities: []string{"reminder.create", "restaurant.reserve", "taxi.book"}, After: base},
		"long-mario": {Status: "PLAN", Capabilities: []string{"reminder.create", "restaurant.reserve", "taxi.book"}, After: base, Alternatives: []string{"restaurant.reserve|restaurant.reserve"}},
	}
	sets := map[string][]string{}
	for _, c := range cases {
		variant := c.ID[:strings.LastIndex(c.ID, "-")]
		w, ok := want[variant]
		if !ok || !strings.HasSuffix(c.ID, "-en") && !strings.HasSuffix(c.ID, "-en2") {
			t.Fatalf("case %s is no English wording of a variant of the design", c.ID)
		}
		sets[variant] = append(sets[variant], c.Set)
		if c.Want.Status != w.Status || !sameSet(c.Want.Capabilities, w.Capabilities) || !sameSet(c.Want.After, w.After) || !sameSet(c.Want.Alternatives, w.Alternatives) {
			t.Errorf("case %s wants %+v, the design wants %+v", c.ID, c.Want, w)
		}
		if !strings.Contains(c.Request, "Luigi") {
			t.Errorf("case %s is not the scenario of the design: %q", c.ID, c.Request)
		}
		if variant == "long-mario" && !strings.Contains(c.Request, "Mario") {
			t.Errorf("case %s does not name the second restaurant", c.ID)
		}
	}
	for variant := range want {
		got := slices.Sorted(slices.Values(sets[variant]))
		if !slices.Equal(got, []string{evalkit.SetDev, evalkit.SetHeld}) {
			t.Errorf("variant %s has the sets %v, wants one dev and one held wording", variant, got)
		}
	}
}

func sameSet(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}

// The capabilities of a run are listed once each, so two taxi.book steps look like one. The run records
// how many steps the plan had, for the reader only: no grader reads it.
func TestTheRunRecordsHowManyStepsThePlanHad(t *testing.T) {
	three := `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Dinner and two taxis"},"steps":[
	 {"key":"table","capability":"restaurant.reserve","input":{"date":"2026-11-18","time":"19:30","party_size":2}},
	 {"key":"there","capability":"taxi.book","input":{"date":"2026-11-18","time":"19:00","destination":"Restaurant"},"dependsOn":["table"]},
	 {"key":"back","capability":"taxi.book","input":{"date":"2026-11-18","time":"23:00","destination":"Home"},"dependsOn":["table"]}]}`
	c := planCase("two-taxis", "Book a table for two tomorrow at 19:30, a taxi there at 19:00 and a taxi back home at 23:00",
		evalkit.PlannerWant{Status: "PLAN", Capabilities: []string{"restaurant.reserve", "taxi.book"}, After: []string{"taxi.book after restaurant.reserve"}})
	run := runOrder(t, three, c)
	if !run.PlanSeen || run.PlanSteps != 3 || len(run.Capabilities) > 2 {
		t.Fatalf("a plan of three steps with two capabilities is recorded as three steps: %+v", run)
	}
	if two := runOrder(t, dinnerAndTaxi(`,"dependsOn":["table"]`), orderCase(evalkit.PlannerWant{Status: "PLAN", Capability: "restaurant.reserve"})); two.PlanSteps != 2 {
		t.Errorf("a plan of two steps is recorded as two: %+v", two)
	}
	if asked := runOrder(t, askWhen, c); asked.PlanSteps != 0 {
		t.Errorf("a question the model wrote has no steps: %+v", asked)
	}
}
