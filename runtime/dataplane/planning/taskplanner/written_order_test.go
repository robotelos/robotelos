// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"context"
	"reflect"
	"testing"
)

func keysOf(p Plan) []string {
	var out []string
	for _, s := range p.Steps {
		out = append(out, s.Key)
	}
	return out
}

func compiled(t *testing.T, p Proposal) Plan {
	t.Helper()
	plan, err := Compile(p, nil)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

// Issue 495: the model wrote the table first and only the taxi back depends on it. The taxi there sorts before the table by key,
// so key order sent it first; the planner's written order puts the table first.
func TestAmongReadyStepsTheOneWrittenFirstComesFirst(t *testing.T) {
	var p Proposal
	p.Steps = []ProposedStep{
		{Key: "reserve_table", Capability: "restaurant.reserve"},
		{Key: "book_taxi_to", Capability: "taxi.book"},
		{Key: "book_taxi_back", Capability: "taxi.book", DependsOn: []string{"reserve_table"}},
	}
	if got, want := keysOf(compiled(t, p)), []string{"reserve_table", "book_taxi_to", "book_taxi_back"}; !reflect.DeepEqual(got, want) {
		t.Errorf("the written order decides among ready steps: got %v, want %v", got, want)
	}
}

// Written order is only a tie-break: a step written first that depends on a later one still waits for it.
func TestADependencyStillBeatsTheWrittenOrder(t *testing.T) {
	var p Proposal
	p.Steps = []ProposedStep{
		{Key: "taxi", Capability: "taxi.book", DependsOn: []string{"table"}},
		{Key: "remind", Capability: "reminder.create"},
		{Key: "table", Capability: "restaurant.reserve"},
	}
	if got, want := keysOf(compiled(t, p)), []string{"remind", "table", "taxi"}; !reflect.DeepEqual(got, want) {
		t.Errorf("a dependency comes first, then written order: got %v, want %v", got, want)
	}
}

// An alternative set is one unit: its rank is the first written index of any of its branches, and its branches stay together in the
// order they are tried.
func TestAnAlternativeSetRanksByItsFirstWrittenBranch(t *testing.T) {
	var p Proposal
	p.Steps = []ProposedStep{
		{Key: "remind", Capability: "reminder.create"},
		{Key: "on_foot", Capability: "route.walk"},
		{Key: "zz_table", Capability: "restaurant.reserve"},
		{Key: "by_taxi", Capability: "taxi.book"},
	}
	p.Alternatives = []ProposedAlternative{{Key: "a_ride", Branches: []string{"by_taxi", "on_foot"}}}
	if got, want := keysOf(compiled(t, p)), []string{"remind", "by_taxi", "on_foot", "zz_table"}; !reflect.DeepEqual(got, want) {
		t.Errorf("the set takes the place of its first written branch: got %v, want %v", got, want)
	}
}

// The same proposal always gives the same plan and digest: the order is a function of what was written.
func TestTheWrittenOrderIsDeterministic(t *testing.T) {
	var p Proposal
	p.Steps = []ProposedStep{
		{Key: "c", Capability: "taxi.book"},
		{Key: "a", Capability: "restaurant.reserve"},
		{Key: "b", Capability: "reminder.create"},
	}
	first := compiled(t, p)
	for range 20 {
		if again := compiled(t, p); again.Digest != first.Digest || !reflect.DeepEqual(keysOf(again), []string{"c", "a", "b"}) {
			t.Fatalf("the same proposal is one plan: %v %s, then %v %s", keysOf(first), first.Digest, keysOf(again), again.Digest)
		}
	}
}

// revisedKeys revises old with kept and the answer, and returns the keys of the admitted plan in order.
func revisedKeys(t *testing.T, reg *Registry, old Plan, kept []string, answer string) []string {
	t.Helper()
	rev, err := Revise(old, kept, answerOf(t, answer), reg)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := Admit(context.Background(), "acct", rev.Proposal, reg, allowAllPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	return keysOf(plan)
}

// A revision lists the steps that stay first, in the order of the old plan, and the new ones after them in the order of the answer
// (issue 495). A new step that depends on a kept one still waits for it.
func TestARevisionPutsTheKeptStepsBeforeTheNewOnes(t *testing.T) {
	reg := answerRegistry(t)
	old := admitted(t, reg, tableThenReminder)
	got := revisedKeys(t, reg, old, []string{"table"}, `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[
	  {"key":"z_note","capability":"reminder.create","input":{"text":"bring flowers","at":"2026-11-17T08:00:00"}},
	  {"key":"later","capability":"reminder.create","input":{"text":"call Anna","at":"2026-11-17T10:00:00"},"dependsOn":["table"]}]}`)
	if want := []string{"table", "z_note", "later"}; !reflect.DeepEqual(got, want) {
		t.Errorf("the revised plan in order: got %v, want %v", got, want)
	}
}

// A kept step that is still pending is not overtaken by an independent new step, even one whose key sorts first and that the
// answer writes first.
func TestAPendingKeptStepComesBeforeAnIndependentNewStep(t *testing.T) {
	reg := answerRegistry(t)
	old := admitted(t, reg, tableThenReminder)
	got := revisedKeys(t, reg, old, []string{"table"}, `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[
	  {"key":"a_taxi","capability":"reminder.create","input":{"text":"taxi","at":"2026-11-17T08:00:00"}}]}`)
	if want := []string{"table", "a_taxi"}; !reflect.DeepEqual(got, want) {
		t.Errorf("the kept table first: got %v, want %v", got, want)
	}
}

// Kept steps keep the order of the old plan, not the order of their keys.
func TestKeptStepsKeepTheOrderOfTheOldPlan(t *testing.T) {
	reg := answerRegistry(t)
	old := admitted(t, reg, `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[
	  {"key":"zeta","capability":"restaurant.book","input":{"party_size":2}},
	  {"key":"alpha","capability":"reminder.create","input":{"text":"x","at":"2026-11-17T09:00:00"}}]}`)
	got := revisedKeys(t, reg, old, []string{"alpha", "zeta"}, `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[
	  {"key":"a_new","capability":"reminder.create","input":{"text":"y","at":"2026-11-17T10:00:00"}}]}`)
	if want := []string{"zeta", "alpha", "a_new"}; !reflect.DeepEqual(got, want) {
		t.Errorf("the old order, then the new: got %v, want %v", got, want)
	}
}

// A settled set of alternatives stays whole at its old rank, between the kept steps around it.
func TestASettledSetStaysWholeAtItsOldRank(t *testing.T) {
	reg := transportRegistry(t)
	old := admitted(t, reg, `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[
	  {"key":"zz_remind","capability":"reminder.create","input":{"text":"x","at":"2026-11-17T09:00:00"}},
	  {"key":"by_taxi","capability":"taxi.book","input":{"time":"18:30"}},
	  {"key":"on_foot","capability":"route.walk","input":{"to":"Luigi's"}}],
	  "alternatives":[{"key":"ride","branches":["by_taxi","on_foot"]}]}`)
	got := revisedKeys(t, reg, old, []string{"by_taxi", "zz_remind"}, `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[
	  {"key":"a_note","capability":"reminder.create","input":{"text":"z","at":"2026-11-17T10:00:00"}}]}`)
	if want := []string{"zz_remind", "by_taxi", "on_foot", "a_note"}; !reflect.DeepEqual(got, want) {
		t.Errorf("the set at its old place, the new step last: got %v, want %v", got, want)
	}
}

// A step that is replaced ranks as new, even when the answer reuses its key: it is a step of the answer.
func TestAReplacedStepRanksAsNewEvenWithItsOldKey(t *testing.T) {
	reg := answerRegistry(t)
	old := admitted(t, reg, `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[
	  {"key":"remind","capability":"reminder.create","input":{"text":"x","at":"2026-11-17T09:00:00"}},
	  {"key":"table","capability":"restaurant.book","input":{"party_size":2}}]}`)
	got := revisedKeys(t, reg, old, []string{"table"}, `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[
	  {"key":"remind","capability":"reminder.create","input":{"text":"x","at":"2026-11-17T10:00:00"}}]}`)
	if want := []string{"table", "remind"}; !reflect.DeepEqual(got, want) {
		t.Errorf("the replaced reminder after the kept table: got %v, want %v", got, want)
	}
}

// The paths of the issues are those of the answer, whatever the order of the revised plan.
func TestTheIssuesOfARevisionNameThePathsOfTheAnswer(t *testing.T) {
	reg := answerRegistry(t)
	old := admitted(t, reg, tableThenReminder)
	_, err := Revise(old, []string{"table"}, answerOf(t, `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[
	  {"key":"a_note","capability":"reminder.create","input":{"text":"x","at":"2026-11-17T10:00:00"}},
	  {"key":"b_note","capability":"reminder.create","input":{"text":"y","at":"2026-11-17T11:00:00"},"dependsOn":["ghost"]}]}`), reg)
	got := issuesOf(t, err)
	if len(got) != 1 || got[0].Code != CodeUnknownDep || got[0].Path != "steps[1].dependsOn[0]" {
		t.Errorf("the issue names the second step of the answer: %+v", got)
	}
}
