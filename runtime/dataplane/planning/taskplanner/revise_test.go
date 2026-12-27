// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"context"
	"reflect"
	"slices"
	"testing"
)

// admitted builds a plan from an answer the way the engine does.
func admitted(t *testing.T, reg *Registry, raw string) Plan {
	t.Helper()
	p, err := deriveWith(t, reg, raw)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := Admit(context.Background(), "acct", p, reg, allowAllPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func answerOf(t *testing.T, raw string) PlanAnswer {
	t.Helper()
	a, err := DecodeAnswer([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return *a.Plan
}

// First a table, then a reminder after it.
const tableThenReminder = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table, then a reminder"},"steps":[
  {"key":"table","capability":"restaurant.book","input":{"party_size":2}},
  {"key":"remind","capability":"reminder.create","input":{"text":"call Anna","at":"2026-11-17T09:00:00"},"dependsOn":["table"]}]}`

func TestAStepKeepsItsIdentityWhateverElseInThePlanChanges(t *testing.T) {
	reg := answerRegistry(t)
	old := admitted(t, reg, tableThenReminder)
	changed := admitted(t, reg, `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table, then a later reminder"},"steps":[
	  {"key":"table","capability":"restaurant.book","input":{"party_size":2}},
	  {"key":"remind","capability":"reminder.create","input":{"text":"call Anna","at":"2026-11-17T10:00:00"},"dependsOn":["table"]}]}`)
	if old.Digest == changed.Digest {
		t.Fatal("the plans differ")
	}
	id := func(p Plan, key string) string {
		for _, s := range p.Steps {
			if s.Key == key {
				return StepIdentity(p, s)
			}
		}
		t.Fatalf("no step %s", key)
		return ""
	}
	if id(old, "table") != id(changed, "table") || id(old, "table") == "" {
		t.Error("what a step does is its identity: the same table in another plan is the same table")
	}
	if id(old, "remind") == id(changed, "remind") {
		t.Error("another time is another reminder")
	}
}

func TestAnApprovalIsForTheStepAndSurvivesARevisionOfThePlan(t *testing.T) {
	reg := transportRegistry(t)
	a := admitted(t, reg, taxiOrWalk)
	b := admitted(t, reg, `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Get to Luigi's, and a reminder"},"steps":[
	  {"key":"by_taxi","capability":"taxi.book","input":{"time":"18:30"}},
	  {"key":"on_foot","capability":"route.walk","input":{"to":"Luigi's"}},
	  {"key":"remind","capability":"reminder.create","input":{"text":"x","at":"2026-11-17T09:00:00"}}],
	  "alternatives":[{"key":"ride","branches":["by_taxi","on_foot"]}]}`)
	if a.Digest == b.Digest {
		t.Fatal("the plans differ")
	}
	taxi := func(p Plan) Step {
		for _, s := range p.Steps {
			if s.Key == "by_taxi" {
				return s
			}
		}
		t.Fatal("no taxi step")
		return Step{}
	}
	if ApprovalFingerprint(a, taxi(a)) != ApprovalFingerprint(b, taxi(b)) {
		t.Error("a yes for a step stays a yes when the plan around it was revised")
	}
}

func TestARevisionKeepsWhatHasTakenEffectAndReplacesTheRest(t *testing.T) {
	reg := answerRegistry(t)
	old := admitted(t, reg, tableThenReminder)
	// The table was booked. The person now wants the reminder later, and another one as well.
	rev, err := Revise(old, []string{"table"}, answerOf(t, `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[
	  {"key":"later","capability":"reminder.create","input":{"text":"call Anna","at":"2026-11-17T10:00:00"},"dependsOn":["table"]}]}`), reg)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rev.Kept, []string{"table"}) || !reflect.DeepEqual(rev.Cancelled, []string{"remind"}) || !reflect.DeepEqual(rev.Added, []string{"later"}) {
		t.Errorf("kept %v cancelled %v added %v", rev.Kept, rev.Cancelled, rev.Added)
	}
	plan, err := Admit(context.Background(), "acct", rev.Proposal, reg, allowAllPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, s := range plan.Steps {
		keys = append(keys, s.Key)
	}
	if rev.Statement != "x" || plan.Goal.Statement != old.Goal.Statement {
		t.Errorf("the revision carries the new words %q, and the plan keeps the old ones %q", rev.Statement, plan.Goal.Statement)
	}
	if !reflect.DeepEqual(keys, []string{"table", "later"}) {
		t.Errorf("the revised plan has the kept step and the new one, in order: %v", keys)
	}
	if plan.Digest == old.Digest {
		t.Error("a revision is another plan")
	}
	var oldTable, newTable Step
	for _, s := range old.Steps {
		if s.Key == "table" {
			oldTable = s
		}
	}
	for _, s := range plan.Steps {
		if s.Key == "table" {
			newTable = s
		}
	}
	if StepIdentity(old, oldTable) != StepIdentity(plan, newTable) {
		t.Error("the kept step is the same step: its effect is not sent again")
	}
	criteria := []string{}
	for _, c := range plan.Goal.Criteria {
		criteria = append(criteria, c.Key)
	}
	slices.Sort(criteria)
	if !reflect.DeepEqual(criteria, []string{"later", "table"}) {
		t.Errorf("the Goal reads what the revised plan promises: %v", criteria)
	}
}

func TestARevisionMayNotTouchWhatHasTakenEffect(t *testing.T) {
	reg := answerRegistry(t)
	old := admitted(t, reg, tableThenReminder)
	_, err := Revise(old, []string{"table"}, answerOf(t, `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[
	  {"key":"table","capability":"restaurant.book","input":{"party_size":4}}]}`), reg)
	if got := issuesOf(t, err); len(got) != 1 || got[0].Code != CodeKeptStep || got[0].Path != "steps[0].key" {
		t.Errorf("a new step cannot take the key of one that was done: %+v", got)
	}
	_, err = Revise(old, []string{"table"}, answerOf(t, `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[
	  {"key":"later","capability":"reminder.create","input":{"text":"x","at":"2026-11-17T10:00:00"},"dependsOn":["ghost"]}]}`), reg)
	if got := issuesOf(t, err); !hasCode(got, CodeUnknownDep) {
		t.Errorf("a dependency on nothing is still refused: %+v", got)
	}
	if _, err := Revise(old, []string{"ghost"}, answerOf(t, tableThenReminder), reg); err == nil {
		t.Error("what was kept must be a step of the plan")
	}
}

// A set of alternatives of which one branch took effect is settled: it stays whole.
func TestASetOfWhichOneBranchTookEffectStaysWhole(t *testing.T) {
	reg := transportRegistry(t)
	old := admitted(t, reg, taxiOrWalk)
	rev, err := Revise(old, []string{"by_taxi"}, answerOf(t, `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[
	  {"key":"remind","capability":"reminder.create","input":{"text":"x","at":"2026-11-17T09:00:00"},"dependsOn":["ride"]}]}`), reg)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rev.Proposal.Alternatives, []ProposedAlternative{{Key: "ride", Branches: []string{"by_taxi", "on_foot"}}}) {
		t.Errorf("the set stays: %+v", rev.Proposal.Alternatives)
	}
	if len(rev.Cancelled) != 0 {
		t.Errorf("the other branch is settled by the set, not cancelled: %v", rev.Cancelled)
	}
}

func TestARevisionHasALimitOfItsOwn(t *testing.T) {
	reg := answerRegistry(t)
	old := admitted(t, reg, tableThenReminder)
	step := func(k string) string {
		return `{"key":"` + k + `","capability":"reminder.create","input":{"text":"x","at":"2026-11-17T10:00:00"}}`
	}
	_, err := Revise(old, []string{"table"}, answerOf(t, `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[`+
		step("a")+","+step("b")+","+step("c")+","+step("d")+","+step("e")+","+step("f")+`]}`), reg)
	if got := issuesOf(t, err); !hasCode(got, CodeTooManySteps) {
		t.Errorf("a plan of seven steps is too much: %+v", got)
	}
}

// A step that took effect on a fact that has changed stays in the plan as what was done, but the goal
// no longer reads what it promised: that would never come true again, and the run could not finish.
func TestAStaleStepStaysInThePlanButTheGoalDoesNotReadWhatItPromised(t *testing.T) {
	reg := answerRegistry(t)
	old := admitted(t, reg, tableThenReminder)
	later := answerOf(t, `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[
	  {"key":"table_later","capability":"restaurant.book","input":{"party_size":2}}]}`)
	plain, err := Revise(old, []string{"table"}, later, reg)
	if err != nil {
		t.Fatal(err)
	}
	stale, err := ReviseStale(old, []string{"table"}, []string{"table"}, later, reg)
	if err != nil {
		t.Fatal(err)
	}
	reads := func(rev Revision, key string) bool {
		for _, c := range rev.Proposal.Goal.SuccessCriteria {
			if c.Key == key {
				return true
			}
		}
		return false
	}
	if !reads(plain, "table") || !reads(plain, "table_later") {
		t.Fatalf("without a stale step the goal reads both: %+v", plain.Proposal.Goal.SuccessCriteria)
	}
	if reads(stale, "table") || !reads(stale, "table_later") {
		t.Errorf("the goal reads the new step and not the stale one: %+v", stale.Proposal.Goal.SuccessCriteria)
	}
	if !reflect.DeepEqual(stale.Kept, []string{"table"}) {
		t.Errorf("the stale step is still kept, because it happened: %v", stale.Kept)
	}
	if _, err := ReviseStale(old, []string{"table"}, []string{"remind"}, later, reg); err == nil {
		t.Error("only a step that is kept can be stale")
	}
}
