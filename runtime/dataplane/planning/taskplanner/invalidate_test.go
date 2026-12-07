// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"errors"
	"reflect"
	"testing"
)

// chain is a plan of four steps: a produces the table, b needs a, c needs b, and d is on its own.
func chain() Plan {
	return Plan{Steps: []Step{
		{Key: "a", Produces: map[string]string{"table.status": "status"}},
		{Key: "b", DependsOn: []string{"a"}, Produces: map[string]string{"taxi.status": "status"}},
		{Key: "c", DependsOn: []string{"b"}},
		{Key: "d", Produces: map[string]string{"menu.ready": "ok"}},
	}}
}

func TestAChangedFactPutsItsProducerAndEverythingThatDependsOnItInQuestion(t *testing.T) {
	for _, c := range []struct {
		name        string
		facts       []string
		invalidated []string
		retained    []string
	}{
		{"the first fact of a chain", []string{"table.status"}, []string{"a", "b", "c"}, []string{"d"}},
		{"a fact in the middle", []string{"taxi.status"}, []string{"b", "c"}, []string{"a", "d"}},
		{"two facts", []string{"menu.ready", "taxi.status"}, []string{"b", "c", "d"}, []string{"a"}},
		{"a fact of a step that nothing depends on", []string{"menu.ready"}, []string{"d"}, []string{"a", "b", "c"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := Invalidate(chain(), c.facts)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.Invalidated, c.invalidated) || !reflect.DeepEqual(got.Retained, c.retained) {
				t.Errorf("invalidated %v retained %v, want %v and %v", got.Invalidated, got.Retained, c.invalidated, c.retained)
			}
		})
	}
}

// A step that waits for a set of alternatives depends on the set, so the set being in question
// puts it in question; the other branch, which did not produce the fact, stays.
func TestWhatDependsOnASetIsInQuestionWhenABranchOfTheSetIs(t *testing.T) {
	p := Plan{
		Steps: []Step{
			{Key: "by_taxi", Produces: map[string]string{"ride.status": "status"}},
			{Key: "on_foot"},
			{Key: "pay", DependsOn: []string{"ride"}},
		},
		Alternatives: []Alternative{{Key: "ride", Branches: []string{"by_taxi", "on_foot"}}},
	}
	got, err := Invalidate(p, []string{"ride.status"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Invalidated, []string{"by_taxi", "pay"}) || !reflect.DeepEqual(got.Retained, []string{"on_foot"}) {
		t.Errorf("%+v", got)
	}
}

func TestAFactThatNoStepProducesOrNoFactAtAllIsNotAChange(t *testing.T) {
	if _, err := Invalidate(chain(), []string{"weather.rain"}); !errors.Is(err, ErrUnknownFact) {
		t.Errorf("a fact the plan does not know: %v", err)
	}
	if _, err := Invalidate(chain(), nil); !errors.Is(err, ErrUnknownFact) {
		t.Errorf("nothing changed: %v", err)
	}
	if _, err := Invalidate(chain(), []string{"table.status", "weather.rain"}); !errors.Is(err, ErrUnknownFact) {
		t.Errorf("one unknown fact refuses the whole change: %v", err)
	}
}

func TestTheSameChangeAlwaysGivesTheSameSetsInTheOrderOfThePlan(t *testing.T) {
	first, _ := Invalidate(chain(), []string{"taxi.status", "table.status"})
	for range 20 {
		again, _ := Invalidate(chain(), []string{"table.status", "taxi.status", "table.status"})
		if !reflect.DeepEqual(first, again) {
			t.Fatalf("%+v != %+v", first, again)
		}
	}
}
