// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

func walkPlan() *taskplanner.Plan {
	found := &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"found"`)}
	return &taskplanner.Plan{Digest: "sha256:0123456789abcdef", Steps: []taskplanner.Step{{
		Key: "on_foot", Capability: "route.walk",
		Produces:  map[string]string{"ride.status": "status", "ride.route": "route"},
		Satisfies: "ride", SatisfiedWhen: found,
	}}}
}

// A branch of a set whose branches promise different things says that the set is satisfied only
// when its own capability's promise holds.
func TestABranchSatisfiesItsSetOnlyWhenItsOwnPromiseHolds(t *testing.T) {
	p := walkPlan()
	o := op{Key: opKeyFor(p, "cap:on_foot"), Capability: "route.walk"}

	facts, err := factsFor(p, o, json.RawMessage(`{"status":"found","route":"left, then right"}`))
	if err != nil {
		t.Fatal(err)
	}
	if string(facts["ride.satisfied"]) != "true" || string(facts["ride.route"]) != `"left, then right"` {
		t.Errorf("a found route satisfies the set and keeps its outputs: %v", facts)
	}

	facts, err = factsFor(p, o, json.RawMessage(`{"status":"none","route":""}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, satisfied := facts["ride.satisfied"]; satisfied {
		t.Errorf("a result that does not show what the capability promises satisfies nothing: %v", facts)
	}
}

// An output that the capability declares as optional may be missing: the result is read, and what an earlier reading said is forgotten. Any
// other missing output makes the result unreadable.
func TestAnOptionalOutputMayBeMissing(t *testing.T) {
	p := walkPlan()
	o := op{Key: opKeyFor(p, "cap:on_foot"), Capability: "route.walk"}
	if _, err := factsFor(p, o, json.RawMessage(`{"status":"found"}`)); err == nil {
		t.Error("a result without a promised output is read")
	}
	p.Steps[0].OptionalOutputs = []string{"route"}
	facts, err := factsFor(p, o, json.RawMessage(`{"status":"found"}`))
	if err != nil {
		t.Fatal(err)
	}
	if v, named := facts["ride.route"]; !named || v != nil || string(facts["ride.status"]) != `"found"` {
		t.Errorf("the facts are %v, want the route without a value", facts)
	}
}

func TestAStepThatIsNoBranchWritesNoSatisfiedFact(t *testing.T) {
	p := walkPlan()
	p.Steps[0].Satisfies, p.Steps[0].SatisfiedWhen = "", nil
	o := op{Key: opKeyFor(p, "cap:on_foot"), Capability: "route.walk"}
	facts, err := factsFor(p, o, json.RawMessage(`{"status":"found","route":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	for k := range facts {
		if k == "ride.satisfied" {
			t.Errorf("only a branch of a set writes it: %v", facts)
		}
	}
}

// A report of "no plan" is a capability Operation of a run without a plan: it produces no facts.
func TestARunWithoutAPlanHasNoFactsToRecord(t *testing.T) {
	o := op{Key: reportNeedsInput, Kind: "capability", Capability: ReportCapability}
	facts, err := factsFor(nil, o, json.RawMessage(`{}`))
	if err != nil || len(facts) != 0 {
		t.Errorf("no plan promises no facts: %v, %v", facts, err)
	}
}
