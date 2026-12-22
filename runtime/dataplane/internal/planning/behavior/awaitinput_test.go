// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package behavior

import (
	"reflect"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// A plan with values that the person has not all given waits as a whole (docs/architecture/robotelos-agent/DESIGN-TASK-CONTRACT.md). The
// cases follow the AWAIT and DECISION tests of the predecessor (packages/behavior-tree: evaluate-await, evaluate-decision): an unresolved
// need keeps the tree RUNNING and starts nothing behind it, whether in a sequence or a fallback; the request is stable and the same on
// every evaluation; and a record that says the step ran while it still waits is refused, not believed.
//
// Why the whole plan and not only the step: a real model (gemma4:12b) planned a table whose number of people was open and a taxi that
// was not, and the order of the plan put the taxi first. The taxi was booked before the person had said how many come; when they then
// changed the time of the taxi in the same sentence as the number, it was too late. Nothing with an effect starts while the person still
// owes a value, so that the person can change their mind until the plan is complete.

func tablePlusTaxi(open ...string) taskplanner.Plan {
	return taskplanner.Plan{Steps: []taskplanner.Step{
		{Key: "table", Capability: "restaurant.reserve", Input: []byte(`{"time":"19:00","party_size":1}`), Open: open},
		{Key: "taxi", Capability: "taxi.book", Input: []byte(`{"time":"18:30"}`), DependsOn: []string{"table"}},
	}}
}

func TestAStepWithOpenValuesIsHeldByAGateBeforeEveryStep(t *testing.T) {
	tree := Lower(tablePlusTaxi("party_size"))
	if tree.Nodes["input:table"].Kind != AwaitInput {
		t.Fatalf("a step with open values has an AwaitInput: %+v", tree.Nodes)
	}
	if tree.Nodes["input:taxi"].Kind == AwaitInput {
		t.Error("a step with nothing open has none")
	}
	if want := []string{"input:table", "step:table", "step:taxi"}; !reflect.DeepEqual(tree.Nodes["root"].Children, want) {
		t.Errorf("the gate is before every step: %v", tree.Nodes["root"].Children)
	}
	if want := []string{"cap:table"}; !reflect.DeepEqual(tree.Nodes["step:table"].Children, want) {
		t.Errorf("the step itself holds only its capability: %v", tree.Nodes["step:table"].Children)
	}
}

func TestEveryWaitingStepHasItsPlaceInTheGateInOrder(t *testing.T) {
	plan := tablePlusTaxi("party_size")
	plan.Steps[1].Open = []string{"time"}
	if want := []string{"input:table", "input:taxi", "step:table", "step:taxi"}; !reflect.DeepEqual(Lower(plan).Nodes["root"].Children, want) {
		t.Errorf("%v", Lower(plan).Nodes["root"].Children)
	}
}

func TestTheGateComesBeforeTheApprovalOfAStep(t *testing.T) {
	plan := tablePlusTaxi("party_size")
	plan.Steps[0].Approval = true
	tree := Lower(plan)
	if want := []string{"input:table", "step:table", "step:taxi"}; !reflect.DeepEqual(tree.Nodes["root"].Children, want) {
		t.Errorf("the person owes the values before anything is asked of them again: %v", tree.Nodes["root"].Children)
	}
	if want := []string{"await:table", "cap:table"}; !reflect.DeepEqual(tree.Nodes["step:table"].Children, want) {
		t.Errorf("the yes for the step stays in the step: %v", tree.Nodes["step:table"].Children)
	}
}

func TestAPlanThatWaitsForValuesStartsNothingAndAsksForThem(t *testing.T) {
	d, err := Next(Lower(tablePlusTaxi("party_size")), nil)
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != Running || len(d.Intents) != 0 || len(d.Awaits) != 0 || len(d.Inputs) != 1 {
		t.Fatalf("nothing starts, and the open values are named: %+v", d)
	}
	in := d.Inputs[0]
	if in.NodeKey != "input:table" || in.StepKey != "table" || !reflect.DeepEqual(in.Fields, []string{"party_size"}) {
		t.Errorf("the request names the node, the step and the fields: %+v", in)
	}
	if want := []string{"root", "input:table"}; !reflect.DeepEqual(d.ActivePath, want) {
		t.Errorf("active path %v, want %v", d.ActivePath, want)
	}
}

// The same evaluation gives the same request, with the same identity, so that a restart or a repeat names one need and not two.
func TestTheRequestForInputIsStable(t *testing.T) {
	tree := Lower(tablePlusTaxi("party_size"))
	a, _ := Next(tree, nil)
	b, _ := Next(tree, nil)
	if !reflect.DeepEqual(a, b) || a.Inputs[0].ID == "" || !strings.HasPrefix(a.Inputs[0].ID, "in_") {
		t.Fatalf("an evaluation is not repeatable: %+v %+v", a.Inputs, b.Inputs)
	}
	other, _ := Next(Lower(tablePlusTaxi("time")), nil)
	if other.Inputs[0].ID == a.Inputs[0].ID {
		t.Error("a request for other values has the identity of this one")
	}
}

// The step that waits is not the only one held back: a step before it, or one that waits for nothing, does not start either.
func TestNoStepStartsWhileAnyValueIsOwed(t *testing.T) {
	plan := taskplanner.Plan{Steps: []taskplanner.Step{
		{Key: "first", Capability: "a.do", Input: []byte(`{}`)},
		{Key: "second", Capability: "b.do", Input: []byte(`{"n":1}`), Open: []string{"n"}},
		{Key: "third", Capability: "c.do", Input: []byte(`{}`)},
	}}
	d, _ := Next(Lower(plan), nil)
	if d.Status != Running || len(d.Intents) != 0 || len(d.Inputs) != 1 || d.Inputs[0].StepKey != "second" {
		t.Fatalf("not even the step before the waiting one starts: %+v", d)
	}
}

// Once the values are in the plan has nothing open, and it goes on in the order it has.
func TestAPlanWithItsValuesInGoesOn(t *testing.T) {
	d, _ := Next(Lower(tablePlusTaxi()), nil)
	if len(d.Inputs) != 0 || len(d.Intents) != 1 || d.Intents[0].StepKey != "table" {
		t.Fatalf("%+v", d)
	}
}

// A waiting branch in a set of alternatives does not hand over to the next one: the person has refused nothing, and nothing starts.
func TestAWaitingBranchIsNotARefusal(t *testing.T) {
	plan := taskplanner.Plan{
		Steps: []taskplanner.Step{
			{Key: "early", Capability: "r.do", Input: []byte(`{}`), Open: []string{"n"}},
			{Key: "late", Capability: "r.do", Input: []byte(`{}`)},
		},
		Alternatives: []taskplanner.Alternative{{Key: "slot", Branches: []string{"early", "late"}}},
	}
	d, _ := Next(Lower(plan), nil)
	if d.Status != Running || len(d.Intents) != 0 || len(d.Inputs) != 1 || d.Inputs[0].StepKey != "early" {
		t.Fatalf("the second branch must not start while the first waits: %+v", d)
	}
}

// Fail closed: a record that the step ran, or started, while values are still open means it ran with the planner's placeholder. The
// evaluator does not believe it.
func TestAnOutcomeForAStepThatStillWaitsIsRefused(t *testing.T) {
	tree := Lower(tablePlusTaxi("party_size"))
	for _, o := range []Outcome{Started, Succeeded, Failed} {
		if _, err := Next(tree, map[string]Outcome{"cap:table": o}); err == nil || !strings.Contains(err.Error(), "open values") {
			t.Errorf("an outcome %s for a step with open values was accepted: %v", o, err)
		}
	}
}

// What the person comes back with after doing something themselves (taskplanner.Handoff) is waited for in its place: the steps before it
// run first. An ordinary open value of the same plan still holds every step.
func TestAHandoffIsWaitedForAfterTheStepsBeforeIt(t *testing.T) {
	for _, steps := range [][2]string{{"draft", "close"}, {"form", "permit"}} {
		first, last := steps[0], steps[1]
		plan := taskplanner.Plan{Steps: []taskplanner.Step{
			{Key: first, Capability: "x.prepare", Input: []byte(`{}`)},
			{Key: last, Capability: "x.record", Input: []byte(`{}`), DependsOn: []string{first}, Open: []string{"evidence"}, Handoff: &taskplanner.Handoff{WithinSeconds: 1}, Approval: true},
		}}
		tree := Lower(plan)
		if want := []string{"step:" + first, "step:" + last}; !reflect.DeepEqual(tree.Nodes["root"].Children, want) {
			t.Errorf("the gate holds the steps before it: %v", tree.Nodes["root"].Children)
		}
		if want := []string{"input:" + last, "await:" + last, "cap:" + last}; !reflect.DeepEqual(tree.Nodes["step:"+last].Children, want) {
			t.Errorf("the values come before the yes and the step: %v", tree.Nodes["step:"+last].Children)
		}
		plan.Steps[0].Open = []string{"n"}
		if got := Lower(plan).Nodes["root"].Children[0]; got != "input:"+first {
			t.Errorf("an ordinary open value holds the whole plan, the first node is %s", got)
		}
	}
}
