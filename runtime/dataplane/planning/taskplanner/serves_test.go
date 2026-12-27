// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

// transportRegistry has two ways to get somewhere that the owner of the catalog says are for the
// same purpose, and a reminder that is for another.
func transportRegistry(t *testing.T) *Registry {
	t.Helper()
	taxi := CapabilityDef{
		ID: "taxi.book", Version: "1", Description: "Books a taxi.", Kind: KindAction, Approval: AskUnattended, RetrySafe: true,
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"time"},
			"properties": map[string]any{"time": map[string]any{"type": "string", "minLength": 5.0, "maxLength": 5.0}},
		},
		Outputs: []string{"status", "booking_id"}, Serves: []string{"transport"},
		Outcome: &Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"confirmed"`)},
	}
	walk := CapabilityDef{
		ID: "route.walk", Version: "1", Description: "Shows the way on foot.", Kind: KindQuery, RetrySafe: true,
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"to"},
			"properties": map[string]any{"to": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 100.0}},
		},
		Outputs: []string{"status", "route"}, Serves: []string{"transport", "walking"},
		Outcome: &Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"found"`)},
	}
	reg, err := NewRegistry(taxi, walk, reminderDef())
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func deriveWith(t *testing.T, reg *Registry, raw string) (Proposal, error) {
	t.Helper()
	a, err := DecodeAnswer([]byte(raw))
	if err != nil {
		t.Fatalf("the answer must decode: %v", err)
	}
	return DerivePlan(*a.Plan, reg)
}

const taxiOrWalk = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Get to Luigi's"},"steps":[
  {"key":"by_taxi","capability":"taxi.book","input":{"time":"18:30"}},
  {"key":"on_foot","capability":"route.walk","input":{"to":"Luigi's"}}],
  "alternatives":[{"key":"ride","branches":["by_taxi","on_foot"]}]}`

func TestMeansThatServeTheSamePurposeStandForEachOtherAndTheGoalReadsOneFact(t *testing.T) {
	reg := transportRegistry(t)
	p, err := deriveWith(t, reg, taxiOrWalk)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Goal.SuccessCriteria) != 1 {
		t.Fatalf("one criterion for the set: %+v", p.Goal.SuccessCriteria)
	}
	if c := p.Goal.SuccessCriteria[0]; c.Key != "ride" || c.Fact != "ride.satisfied" || c.Op != "exists" {
		t.Errorf("the goal reads that the set is satisfied, not what one of its means returned: %+v", c)
	}
	for _, s := range p.Steps {
		if s.Satisfies != "ride" || s.SatisfiedWhen == nil {
			t.Errorf("each branch says which set it satisfies and when: %+v", s)
		}
	}
	if got := p.Steps[1].SatisfiedWhen; got.Field != "status" || string(got.Value) != `"found"` {
		t.Errorf("a branch is satisfied by its own outcome: %+v", got)
	}
	if err := Validate(p, reg); err != nil {
		t.Fatalf("the derived proposal must pass Validate: %v", err)
	}
	plan, err := Admit(context.Background(), "acct", p, reg, allowAllPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	var sat []string
	for _, s := range plan.Steps {
		sat = append(sat, s.Satisfies)
	}
	if !reflect.DeepEqual(sat, []string{"ride", "ride"}) {
		t.Errorf("the plan keeps it: %v", sat)
	}
}

func TestMeansThatDoNotServeTheSamePurposeCannotStandForEachOther(t *testing.T) {
	reg := transportRegistry(t)
	raw := `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[
	  {"key":"by_taxi","capability":"taxi.book","input":{"time":"18:30"}},
	  {"key":"remind","capability":"reminder.create","input":{"text":"x","at":"2026-11-17T09:00:00"}}],
	  "alternatives":[{"key":"ride","branches":["by_taxi","remind"]}]}`
	_, err := deriveWith(t, reg, raw)
	if got := issuesOf(t, err); !hasCode(got, CodeAltOutcome) {
		t.Errorf("a taxi and a reminder are not the same thing to want: %+v", got)
	}
}

// A crafted proposal that reads the fact of a set whose branches do not all write it is refused.
func TestAFactThatOnlySomeBranchesWriteIsNotReachable(t *testing.T) {
	reg := transportRegistry(t)
	p, err := deriveWith(t, reg, taxiOrWalk)
	if err != nil {
		t.Fatal(err)
	}
	p.Steps[1].Satisfies, p.Steps[1].SatisfiedWhen = "", nil
	if got := issuesOf(t, Validate(p, reg)); !hasCode(got, CodeUnreachableFact) {
		t.Errorf("only one branch writes it: %+v", got)
	}
}

func TestTheSamePurposeIsPartOfWhatTheModelIsShown(t *testing.T) {
	reg := transportRegistry(t)
	system, _, err := RenderPlanning(PlanningInput{Catalog: reg.List(), Request: "Get me to Luigi's", Zone: "UTC", Now: time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(system, "serves: transport") {
		t.Errorf("the model sees which capabilities serve the same purpose:\n%s", system)
	}
}
