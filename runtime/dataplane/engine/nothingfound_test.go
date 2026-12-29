// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/goals"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// foundRun is a run whose searches each found that many things; a step may rest on others.
func foundRun(found map[string]string, dependsOn map[string][]string, order ...string) *runState {
	st := &runState{Plan: &taskplanner.Plan{}, Ops: map[string]op{}}
	for _, key := range order {
		fact := key + ".count"
		st.Plan.Steps = append(st.Plan.Steps, taskplanner.Step{Key: key, Capability: "x.find", Input: json.RawMessage(`{}`), DependsOn: dependsOn[key], Produces: map[string]string{fact: "count"}})
		st.Plan.Goal.Criteria = append(st.Plan.Goal.Criteria, goals.Criterion{Key: key, Fact: fact, Op: goals.OpAtLeast, Value: json.RawMessage(`1`)})
	}
	for key, n := range found {
		name := opKeyFor(st.Plan, "cap:"+key)
		st.Ops[name] = op{Key: name, Kind: "capability", Capability: "x.find", State: steps.StateSucceeded, Result: json.RawMessage(`{"count":` + n + `}`)}
	}
	return st
}

// A change keeps what was found. A search that found nothing goes, unless a step that stays rests on it: then it stays as stale, so that
// the goal can still be reached.
func TestAChangeDoesNotKeepAnEmptySearch(t *testing.T) {
	for _, c := range []struct {
		name        string
		found       map[string]string
		dependsOn   map[string][]string
		kept, stale []string
	}{
		{"one found, one not", map[string]string{"a": "0", "b": "2"}, nil, []string{"b"}, nil},
		{"what stays rests on it", map[string]string{"a": "0", "b": "2"}, map[string][]string{"b": {"a"}}, []string{"a", "b"}, []string{"a"}},
		{"what rests on it goes too", map[string]string{"a": "0", "b": "0"}, map[string][]string{"b": {"a"}}, nil, nil},
		{"through another empty one", map[string]string{"a": "0", "b": "0", "c": "1"}, map[string][]string{"b": {"a"}, "c": {"b"}}, []string{"a", "b", "c"}, []string{"a", "b"}},
	} {
		st := foundRun(c.found, c.dependsOn, "a", "b", "c")
		kept, stale := withoutEmpty(st, keptSteps(st))
		if !slices.Equal(kept, c.kept) || len(stale) != len(c.stale) {
			t.Errorf("%s: kept %v, stale %v", c.name, kept, stale)
		}
		for _, k := range c.stale {
			if !stale[k] {
				t.Errorf("%s: %s is not stale", c.name, k)
			}
		}
	}
}

// Only a search that found too little makes a stop NOTHING_FOUND: a promise of another kind that does not hold, or a fact that never came,
// is not that.
func TestNothingFoundIsOnlyAboutSearches(t *testing.T) {
	search := goals.Criterion{Key: "s", Fact: "s", Op: goals.OpAtLeast, Value: json.RawMessage(`1`)}
	booked := goals.Criterion{Key: "b", Fact: "b", Op: goals.OpEquals, Value: json.RawMessage(`"confirmed"`)}
	for _, c := range []struct {
		facts map[string]string
		want  bool
	}{
		{map[string]string{"s": "0", "b": `"confirmed"`}, true},
		{map[string]string{"s": "0", "b": `"waitlist"`}, false},
		{map[string]string{"s": "3", "b": `"waitlist"`}, false},
		{map[string]string{"s": "3", "b": `"confirmed"`}, false},
		{map[string]string{"b": `"confirmed"`}, false},
	} {
		facts := map[string]json.RawMessage{}
		for k, v := range c.facts {
			facts[k] = json.RawMessage(v)
		}
		criteria := []goals.Criterion{search, booked}
		if got := onlyNothingFound(criteria, goals.Evaluate(criteria, facts)); got != c.want {
			t.Errorf("%v: %v, want %v", c.facts, got, c.want)
		}
	}
}

// A round of a standing goal and a watch end as soon as they have looked; every other search has to find something.
func TestARoundAndAWatchNeedNotFind(t *testing.T) {
	st := foundRun(nil, nil, "a", "b")
	st.Plan.Steps[1].Watch = &taskplanner.Watch{}
	got := criteriaOf(st, *st.Plan)
	if got[0].Op != goals.OpAtLeast || got[1].Op != goals.OpExists || got[1].Value != nil {
		t.Errorf("criteria %+v", got)
	}
	st.Request.Slot = &SlotRef{Standing: "std_1", Slot: 1}
	if got := criteriaOf(st, *st.Plan); got[0].Op != goals.OpExists {
		t.Errorf("a round: %+v", got)
	}
	if st.Plan.Goal.Criteria[0].Op != goals.OpAtLeast {
		t.Error("the plan itself was changed")
	}
}
