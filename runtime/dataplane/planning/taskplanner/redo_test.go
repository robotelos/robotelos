// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

// findDef looks up a day that madeDef can take.
func findDef() CapabilityDef {
	return CapabilityDef{
		ID: "day.find", Version: "1", Kind: KindQuery, RetrySafe: true, Description: "Finds a day.",
		InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}},
		Outputs:     []string{"date"}, Outcome: &Outcome{Field: "date", Op: "exists"},
		OutputTypes: map[string]PortType{"date": {Type: "found.day"}},
	}
}

func redoCatalog(t *testing.T) *Registry {
	t.Helper()
	ride := madeDef("ride.book", "ride", "ride_id")
	ride.InputTypes = map[string]PortType{"date": {Type: "found.day", FromPerson: true}}
	return registry(t, findDef(), madeDef("table.book", "reservation", "reservation_id"), ride)
}

const redoDay = `{ "date": "2030-06-15" }`

// Only the step is in the plan, with its key and its input to the byte, and the goal reads only what it promises.
func TestRedoTakesTheStepAloneAsItWas(t *testing.T) {
	p := Plan{
		Goal: PlanGoal{Statement: "An evening"},
		Steps: []Step{
			{Key: "table", Capability: "table.book", Input: json.RawMessage(redoDay)},
			{Key: "ride", Capability: "ride.book", Input: json.RawMessage(redoDay), DependsOn: []string{"table"}},
		},
	}
	for _, step := range []string{"table", "ride"} {
		got, err := p.Redo(step, nil, redoCatalog(t))
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Steps) != 1 {
			t.Fatalf("%s: %+v, want a plan of one step", step, got)
		}
		s := got.Steps[0]
		if s.Key != step || string(s.Input) != redoDay || len(s.DependsOn) != 0 {
			t.Errorf("%s is done again as %+v", step, s)
		}
		raw, _ := json.Marshal(got.Goal)
		if other := map[string]string{"table": "ride", "ride": "table"}[step]; strings.Contains(string(raw), `"`+other) || !strings.Contains(string(raw), "An evening") {
			t.Errorf("the goal of %s reads something else: %s", step, raw)
		}
	}
}

// Every branch of the set is open again, in its order. What was only for another step is left out.
func TestRedoTakesTheWholeSetOfAlternatives(t *testing.T) {
	p := Plan{
		Goal: PlanGoal{Statement: "A ride"},
		Steps: []Step{
			{Key: "one", Capability: "ride.book", Input: json.RawMessage(redoDay)},
			{Key: "two", Capability: "ride.book", Input: json.RawMessage(`{"date":"2030-06-16"}`)},
			{Key: "table", Capability: "table.book", Input: json.RawMessage(redoDay)},
		},
		Alternatives: []Alternative{{Key: "ride", Branches: []string{"one", "two"}}},
	}
	got, err := p.Redo("two", nil, redoCatalog(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Steps) != 2 || len(got.Alternatives) != 1 || !slices.Equal(got.Alternatives[0].Branches, []string{"one", "two"}) {
		t.Errorf("the plan: %+v, want both branches and their set", got)
	}
}

// A lookup is done again and stays bound. A value that another booking gave is the value that it gave.
func TestRedoLooksUpAgainAndKeepsWhatAnEffectGave(t *testing.T) {
	bound := func(from string) Plan {
		return Plan{
			Goal: PlanGoal{Statement: "A ride"},
			Steps: []Step{
				{Key: "find", Capability: "day.find", Input: json.RawMessage(`{}`)},
				{Key: "table", Capability: "table.book", Input: json.RawMessage(redoDay)},
				{Key: "ride", Capability: "ride.book", Input: json.RawMessage(`{}`), DependsOn: []string{from}, Bindings: map[string]Binding{"date": {Step: from, Output: map[string]string{"find": "date", "table": "status"}[from]}}},
			},
		}
	}
	made := func(b Binding) (json.RawMessage, error) {
		if b.Step != "table" {
			t.Errorf("the value of %q was asked for, want only that of the table", b.Step)
		}
		return json.RawMessage(`"2030-06-20"`), nil
	}
	got, err := bound("find").Redo("ride", made, redoCatalog(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Steps) != 2 || got.Steps[0].Key != "find" || got.Steps[1].Bindings["date"].Step != "find" {
		t.Errorf("a step after a lookup: %+v, want both, bound as before", got.Steps)
	}
	got, err = bound("table").Redo("ride", made, redoCatalog(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Steps) != 1 || string(got.Steps[0].Input) != `{"date":"2030-06-20"}` || len(got.Steps[0].Bindings) != 0 {
		t.Errorf("a step after a booking: %+v, want it alone with the value", got.Steps)
	}
	gone := errors.New("not recorded")
	if _, err := bound("table").Redo("ride", func(Binding) (json.RawMessage, error) { return nil, gone }, redoCatalog(t)); !errors.Is(err, gone) {
		t.Errorf("a value that is not there: %v, want that error", err)
	}
}

func TestRedoOfWhatCannotBePlannedTodayIsAnError(t *testing.T) {
	p := Plan{Goal: PlanGoal{Statement: "A ride"}, Steps: []Step{{Key: "ride", Capability: "ride.book", Input: json.RawMessage(redoDay)}}}
	stricter := madeDef("ride.book", "ride", "ride_id")
	stricter.InputSchema["required"] = []any{"date", "seats"}
	stricter.InputSchema["properties"].(map[string]any)["seats"] = map[string]any{"type": "integer", "minimum": 1.0}
	for name, c := range map[string]struct {
		step string
		cat  Catalog
	}{
		"no such step": {"table", redoCatalog(t)},
		"gone":         {"ride", registry(t, findDef())},
		"changed":      {"ride", registry(t, findDef(), stricter)},
	} {
		if got, err := p.Redo(c.step, nil, c.cat); err == nil {
			t.Errorf("%s: %+v, want an error", name, got)
		}
	}
}
