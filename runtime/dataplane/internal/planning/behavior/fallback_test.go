// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package behavior

import (
	"reflect"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// tablePlan books a table at 19:00 or, if that is refused, at 20:00; a taxi comes after the
// table, whichever one it is.
func tablePlan() taskplanner.Plan {
	return taskplanner.Plan{
		Steps: []taskplanner.Step{
			{Key: "first_try", Capability: "restaurant.reserve", Input: []byte(`{"time":"19:00"}`)},
			{Key: "second_try", Capability: "restaurant.reserve", Input: []byte(`{"time":"20:00"}`)},
			{Key: "ride", Capability: "taxi.book", Input: []byte(`{}`), DependsOn: []string{"table"}},
		},
		Alternatives: []taskplanner.Alternative{{Key: "table", Branches: []string{"first_try", "second_try"}}},
	}
}

func TestAnAlternativeSetStartsItsFirstBranchAndNotTheOthers(t *testing.T) {
	d, err := Next(Lower(tablePlan()), nil)
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != Running || len(d.Intents) != 1 || d.Intents[0].StepKey != "first_try" {
		t.Fatalf("the first branch starts alone: %+v", d)
	}
	if in := d.Intents[0]; in.Alternative != "table" || in.Branch != 0 {
		t.Errorf("the intent says it belongs to the set, as its first branch: %+v", in)
	}
	if want := []string{"root", "alt:table", "step:first_try", "cap:first_try"}; !reflect.DeepEqual(d.ActivePath, want) {
		t.Errorf("active path %v, want %v", d.ActivePath, want)
	}
	d, _ = Next(Lower(tablePlan()), map[string]Outcome{"cap:first_try": Started})
	if d.Status != Running || len(d.Intents) != 0 {
		t.Fatalf("while the first branch runs, the second does not start: %+v", d)
	}
}

func TestARefusedBranchHandsOverToTheNextOneAndTheSetIsDoneWhenOneSucceeds(t *testing.T) {
	tree := Lower(tablePlan())
	d, _ := Next(tree, map[string]Outcome{"cap:first_try": Refused})
	if d.Status != Running || len(d.Intents) != 1 || d.Intents[0].StepKey != "second_try" {
		t.Fatalf("the second branch takes over: %+v", d)
	}
	if in := d.Intents[0]; in.Alternative != "table" || in.Branch != 1 {
		t.Errorf("a fallback says which branch it is: %+v", in)
	}

	d, _ = Next(tree, map[string]Outcome{"cap:first_try": Refused, "cap:second_try": Succeeded})
	if len(d.Intents) != 1 || d.Intents[0].StepKey != "ride" {
		t.Fatalf("after the set, the taxi: %+v", d)
	}
	if d.Intents[0].Alternative != "" {
		t.Errorf("a step outside a set is not a fallback: %+v", d.Intents[0])
	}

	d, _ = Next(tree, map[string]Outcome{"cap:first_try": Succeeded})
	if len(d.Intents) != 1 || d.Intents[0].StepKey != "ride" {
		t.Fatalf("a first branch that works leaves the second alone: %+v", d)
	}
	d, _ = Next(tree, map[string]Outcome{"cap:first_try": Succeeded, "cap:ride": Succeeded})
	if d.Status != Success {
		t.Fatalf("done: %+v", d)
	}
}

func TestASetFailsOnlyWhenEveryBranchWasRefused(t *testing.T) {
	d, err := Next(Lower(tablePlan()), map[string]Outcome{"cap:first_try": Refused, "cap:second_try": Refused})
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != Failure || !d.Refused || len(d.Intents) != 0 {
		t.Fatalf("no branch is left: %+v", d)
	}
}

// Issue #46: only a refusal with evidence hands over to the next branch. A branch that failed
// without one may have done something, so the set ends there and nothing after it starts.
func TestAPlainFailureEndsTheSetWithoutTryingTheNextBranch(t *testing.T) {
	d, err := Next(Lower(tablePlan()), map[string]Outcome{"cap:first_try": Failed})
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != Failure || d.Refused || len(d.Intents) != 0 {
		t.Fatalf("a failure that is no refusal does not move on: %+v", d)
	}
	d, _ = Next(Lower(tablePlan()), map[string]Outcome{"cap:first_try": Refused, "cap:second_try": Failed})
	if d.Status != Failure || d.Refused || len(d.Intents) != 0 {
		t.Fatalf("a failed last branch is a failure, not a refusal: %+v", d)
	}
}

func TestAPlanWithoutAlternativesLowersAsBefore(t *testing.T) {
	tree := Lower(twoStepPlan())
	for key, n := range tree.Nodes {
		if n.Kind == Fallback {
			t.Errorf("node %s is a fallback in a plan that has none", key)
		}
	}
	if want := []string{"step:first", "step:second"}; !reflect.DeepEqual(tree.Nodes["root"].Children, want) {
		t.Errorf("root children %v, want %v", tree.Nodes["root"].Children, want)
	}
}
