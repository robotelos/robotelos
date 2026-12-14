// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package behavior

import (
	"reflect"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

func twoStepPlan() taskplanner.Plan {
	return taskplanner.Plan{Steps: []taskplanner.Step{
		{Key: "first", Capability: "calendar.add", Input: []byte(`{"a":1}`)},
		{Key: "second", Capability: "restaurant.reserve", Input: []byte(`{}`), DependsOn: []string{"first"}},
	}}
}

func TestSequenceStartsOneLeafAtATime(t *testing.T) {
	tree := Lower(twoStepPlan())

	d, err := Next(tree, nil)
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != Running || len(d.Intents) != 1 || d.Intents[0].StepKey != "first" {
		t.Fatalf("start: %+v", d)
	}
	if want := []string{"root", "step:first", "cap:first"}; !reflect.DeepEqual(d.ActivePath, want) {
		t.Errorf("active path %v, want %v", d.ActivePath, want)
	}

	d, _ = Next(tree, map[string]Outcome{"cap:first": Started})
	if d.Status != Running || len(d.Intents) != 0 {
		t.Fatalf("while the first runs, nothing new starts: %+v", d)
	}

	d, _ = Next(tree, map[string]Outcome{"cap:first": Succeeded})
	if d.Status != Running || len(d.Intents) != 1 || d.Intents[0].StepKey != "second" {
		t.Fatalf("after the first, the second starts: %+v", d)
	}

	d, _ = Next(tree, map[string]Outcome{"cap:first": Succeeded, "cap:second": Succeeded})
	if d.Status != Success || len(d.Intents) != 0 || len(d.ActivePath) != 0 {
		t.Fatalf("done: %+v", d)
	}
}

func TestAFailedLeafFailsTheSequenceAndStartsNothingElse(t *testing.T) {
	d, err := Next(Lower(twoStepPlan()), map[string]Outcome{"cap:first": Failed})
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != Failure || len(d.Intents) != 0 {
		t.Fatalf("%+v", d)
	}
}

func TestEvaluationIsPure(t *testing.T) {
	tree := Lower(twoStepPlan())
	o := map[string]Outcome{"cap:first": Succeeded}
	a, _ := Next(tree, o)
	b, _ := Next(tree, o)
	if !reflect.DeepEqual(a, b) {
		t.Errorf("the same input gave %+v and %+v", a, b)
	}
}

func TestARefusedLeafFailsTheSequenceAndSaysItWasRefused(t *testing.T) {
	d, err := Next(Lower(twoStepPlan()), map[string]Outcome{"cap:first": Refused})
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != Failure || !d.Refused || len(d.Intents) != 0 {
		t.Fatalf("a refusal passes through the sequence as a refusal: %+v", d)
	}
	if d, _ = Next(Lower(twoStepPlan()), map[string]Outcome{"cap:first": Failed}); d.Refused {
		t.Fatalf("a plain failure is no refusal: %+v", d)
	}
}
