// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"reflect"
	"testing"
)

// The table for two was refused with evidence that nothing was booked.
func tableRefused() []RefusedStep {
	return []RefusedStep{NewRefusedStep("restaurant.book", json.RawMessage(`{ "party_size" : 2 }`))}
}

var repeatsRefusal = []Issue{{Code: CodeRepeatsRefusal, Path: "steps", Detail: "REFUSED_BEFORE"}}

// A revision whose new action steps only ask again for what was refused is a fault of the planner, judged by code: the same capability
// with the same input, whatever the key of the step is.
func TestARevisionThatOnlyRepeatsARefusedStepIsRejected(t *testing.T) {
	reg := factRegistry(t)
	old := admitted(t, reg, tableThenTaxiOld)
	cases := []struct {
		name     string
		answer   json.RawMessage
		w        When
		wantKind DecisionKind
	}{
		{"the identical step", revised(`{"key":"table","capability":"restaurant.book","input":{"party_size":2}}`), When{}, DecideAsk},
		{"a renamed step with the same capability and input", revised(tableLater), When{}, DecideAsk},
		{"the same capability with another input", revised(`{"key":"table3","capability":"restaurant.book","input":{"party_size":3}}`), When{Request: "for 3"}, DecidePlan},
		{"only some new steps repeat the refusal", revised(tableLater, taxiLater), When{}, DecidePlan},
		{"no new action step at all", revised(`{"key":"walk_later","capability":"route.walk","input":{"to":"Luigi's"}}`), When{}, DecidePlan},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := NextRevisionRefused([]json.RawMessage{c.answer}, reg, c.w, old, nil, nil, tableRefused())
			if d.Kind != c.wantKind {
				t.Fatalf("decision %v, want %v: %+v", d.Kind, c.wantKind, d)
			}
			if c.wantKind == DecideAsk && !reflect.DeepEqual(d.Feedback, repeatsRefusal) {
				t.Errorf("feedback %+v, want %+v", d.Feedback, repeatsRefusal)
			}
		})
	}
}

// Without refused steps the same answer is a plan, as before.
func TestWithoutARefusalTheSameRevisionIsAPlan(t *testing.T) {
	reg := factRegistry(t)
	old := admitted(t, reg, tableThenTaxiOld)
	if d := NextRevisionRefused([]json.RawMessage{revised(tableLater)}, reg, When{}, old, nil, nil, nil); d.Kind != DecidePlan {
		t.Errorf("nothing was refused: %+v", d)
	}
}

// The check itself: zero added action steps never trigger it, and a step whose input comes from another step never matches, because its
// input is not known before the other step ran.
func TestRepeatsRefusalNeedsAnAddedUnboundActionStep(t *testing.T) {
	reg := factRegistry(t)
	if got := RepeatsRefusal(Revision{}, reg, tableRefused()); len(got) != 0 {
		t.Errorf("no added step repeats nothing: %+v", got)
	}
	bound := Revision{Added: []string{"t"}}
	bound.Proposal.Steps = []ProposedStep{{
		Key: "t", Capability: "restaurant.book", Input: json.RawMessage(`{"party_size":2}`),
		Bindings: map[string]Binding{"party_size": {}},
	}}
	if got := RepeatsRefusal(bound, reg, tableRefused()); len(got) != 0 {
		t.Errorf("a bound step never matches: %+v", got)
	}
	bound.Proposal.Steps[0].Bindings = nil
	if got := RepeatsRefusal(bound, reg, tableRefused()); !reflect.DeepEqual(got, repeatsRefusal) {
		t.Errorf("the same step without a binding repeats the refusal: %+v", got)
	}
	notAdded := Revision{}
	notAdded.Proposal.Steps = bound.Proposal.Steps
	if got := RepeatsRefusal(notAdded, reg, tableRefused()); len(got) != 0 {
		t.Errorf("a kept step is not a new step: %+v", got)
	}
}

// A revision caused by a changed fact that leaves out a promised outcome and repeats a refused step is told the dropped outcome first
// (#292): that stop must not be lost.
func TestADroppedOutcomeWinsOverARepeatedRefusal(t *testing.T) {
	reg := factRegistry(t)
	old := admitted(t, reg, tableThenTaxiOld)
	d := NextFactRevisionRefused([]json.RawMessage{revised(tableLater)}, reg, When{}, old, []string{"table"}, []string{"table"}, tableRefused())
	if d.Kind != DecideAsk || !reflect.DeepEqual(d.Feedback, dropped("by_taxi", "taxi.book")) || !reflect.DeepEqual(d.Dropped, dropped("by_taxi", "taxi.book")) {
		t.Errorf("DROPPED_OUTCOME wins: %+v", d)
	}
}

// The same repeat twice stops the repair: the issue names no step, so renaming the step does not make it a new fault.
func TestARepeatedRefusalTwiceStopsEvenUnderAnotherKey(t *testing.T) {
	reg := factRegistry(t)
	old := admitted(t, reg, tableThenTaxiOld)
	answers := []json.RawMessage{revised(tableLater), revised(`{"key":"another_table","capability":"restaurant.book","input":{"party_size":2}}`)}
	if d := NextRevisionRefused(answers, reg, When{}, old, nil, nil, tableRefused()); d.Kind != DecideStop {
		t.Errorf("the same fault twice stops: %+v", d)
	}
}

// The refused steps are for code only: they are not rendered into the planner's prompt (planner.md does not explain them yet).
func TestRefusedStepsAreNotRendered(t *testing.T) {
	in := input(t, answerRegistry(t).List())
	sys1, user1, err := RenderPlanning(in)
	if err != nil {
		t.Fatal(err)
	}
	in.Refused = tableRefused()
	sys2, user2, err := RenderPlanning(in)
	if err != nil {
		t.Fatal(err)
	}
	if sys1 != sys2 || user1 != user2 {
		t.Error("the refused steps changed the prompt")
	}
}
