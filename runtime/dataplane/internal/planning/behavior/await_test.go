// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package behavior

import (
	"reflect"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// taxiPlan books a table, then a taxi that needs the person's approval.
func taxiPlan() taskplanner.Plan {
	return taskplanner.Plan{Steps: []taskplanner.Step{
		{Key: "table", Capability: "restaurant.reserve", Input: []byte(`{}`)},
		{Key: "ride", Capability: "taxi.book", Input: []byte(`{}`), DependsOn: []string{"table"}, Approval: true},
	}}
}

func TestAStepThatNeedsApprovalAsksFirstAndSendsNothingUntilItIsGiven(t *testing.T) {
	tree := Lower(taxiPlan())
	if tree.Nodes["await:ride"].Kind != Await {
		t.Fatalf("a step that needs approval has an Await before its capability: %+v", tree.Nodes)
	}
	if tree.Nodes["await:table"].Kind == Await {
		t.Error("a step that does not need approval has none")
	}
	if want := []string{"await:ride", "cap:ride"}; !reflect.DeepEqual(tree.Nodes["step:ride"].Children, want) {
		t.Errorf("the region asks, then acts: %v", tree.Nodes["step:ride"].Children)
	}

	done := map[string]Outcome{"cap:table": Succeeded}
	d, err := Next(tree, done)
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != Running || len(d.Intents) != 0 || len(d.Awaits) != 1 || d.Awaits[0].StepKey != "ride" || d.Awaits[0].NodeKey != "await:ride" {
		t.Fatalf("the approval is asked for, and no capability starts: %+v", d)
	}
	if want := []string{"root", "step:ride", "await:ride"}; !reflect.DeepEqual(d.ActivePath, want) {
		t.Errorf("active path %v, want %v", d.ActivePath, want)
	}

	done["await:ride"] = Started
	if d, _ = Next(tree, done); d.Status != Running || len(d.Intents) != 0 || len(d.Awaits) != 0 {
		t.Fatalf("while the person has not answered, nothing is asked again and nothing is sent: %+v", d)
	}

	done["await:ride"] = Succeeded
	if d, _ = Next(tree, done); len(d.Intents) != 1 || d.Intents[0].StepKey != "ride" {
		t.Fatalf("once approved, the capability starts: %+v", d)
	}
	done["cap:ride"] = Succeeded
	if d, _ = Next(tree, done); d.Status != Success {
		t.Fatalf("done: %+v", d)
	}
}

func TestADeclinedApprovalFailsTheStepAndLetsAnAlternativeTakeOver(t *testing.T) {
	d, _ := Next(Lower(taxiPlan()), map[string]Outcome{"cap:table": Succeeded, "await:ride": Failed})
	if d.Status != Failure || len(d.Intents) != 0 {
		t.Fatalf("a declined approval ends the sequence: %+v", d)
	}

	plan := taskplanner.Plan{
		Steps: []taskplanner.Step{
			{Key: "first_ride", Capability: "taxi.book", Input: []byte(`{}`), Approval: true},
			{Key: "second_ride", Capability: "taxi.book", Input: []byte(`{}`), Approval: true},
		},
		Alternatives: []taskplanner.Alternative{{Key: "ride", Branches: []string{"first_ride", "second_ride"}}},
	}
	tree := Lower(plan)
	d, _ = Next(tree, map[string]Outcome{"await:first_ride": Failed})
	if d.Status != Failure || d.Refused || len(d.Awaits) != 0 || len(d.Intents) != 0 {
		t.Fatalf("an approval that lapsed is no refusal: the set ends and the second choice is not asked: %+v", d)
	}
	d, _ = Next(tree, map[string]Outcome{"await:first_ride": Refused})
	if d.Status != Running || len(d.Awaits) != 1 || d.Awaits[0].StepKey != "second_ride" {
		t.Fatalf("the second choice asks for its own approval: %+v", d)
	}
	if a := d.Awaits[0]; a.Alternative != "ride" || a.Branch != 1 {
		t.Errorf("and says it is a fallback: %+v", a)
	}
}
