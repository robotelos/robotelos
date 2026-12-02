// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

// tryTwice books a table for two or, if that is refused, for three (the same capability with
// another input); the reminder comes after the table, whichever try it was.
func tryTwice() string {
	return `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table, then a reminder"},"steps":[
	  {"key":"a_remind","capability":"reminder.create","input":{"text":"x","at":"2026-11-17T09:00:00"},"dependsOn":["table"]},
	  {"key":"try_two","capability":"restaurant.book","input":{"party_size":2}},
	  {"key":"try_three","capability":"restaurant.book","input":{"party_size":3}}],
	  "alternatives":[{"key":"table","branches":["try_two","try_three"]}]}`
}

func TestAnAlternativeSetBecomesOneCriterionAndSharedFacts(t *testing.T) {
	p, err := derive(t, tryTwice())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p.Alternatives, []ProposedAlternative{{Key: "table", Branches: []string{"try_two", "try_three"}}}) {
		t.Fatalf("the set reaches the proposal, the branches in the order of their priority: %+v", p.Alternatives)
	}
	for _, s := range p.Steps {
		if s.Key == "try_two" || s.Key == "try_three" {
			if s.Produces["table.status"] != "status" {
				t.Errorf("a branch writes its facts under the name of the set, so that one of them is enough: %v", s.Produces)
			}
			if _, own := s.Produces[s.Key+".status"]; own {
				t.Errorf("and not under its own name: %v", s.Produces)
			}
		}
	}
	var keys []string
	for _, c := range p.Goal.SuccessCriteria {
		keys = append(keys, c.Key)
	}
	if !reflect.DeepEqual(keys, []string{"a_remind", "table"}) {
		t.Errorf("one criterion for the set and one for the other step: %v", keys)
	}
	if err := Validate(p, answerRegistry(t)); err != nil {
		t.Fatalf("the derived proposal must pass Validate: %v", err)
	}
}

func TestTheSetComesBeforeWhatDependsOnItWhateverTheKeysSay(t *testing.T) {
	p, err := derive(t, tryTwice())
	if err != nil {
		t.Fatal(err)
	}
	plan, err := Admit(context.Background(), "acct", p, answerRegistry(t), allowAllPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, s := range plan.Steps {
		order = append(order, s.Key)
	}
	if !reflect.DeepEqual(order, []string{"try_two", "try_three", "a_remind"}) {
		t.Errorf("the branches are together, in priority order, and before the step that waits for the set: %v", order)
	}
	if !reflect.DeepEqual(plan.Alternatives, []Alternative{{Key: "table", Branches: []string{"try_two", "try_three"}}}) {
		t.Errorf("the plan keeps the set: %+v", plan.Alternatives)
	}
}

func TestThePriorityOfTheBranchesIsPartOfThePlanAndTheListingOrderOfTheStepsIsNot(t *testing.T) {
	swapped := strings.Replace(tryTwice(), `"branches":["try_two","try_three"]`, `"branches":["try_three","try_two"]`, 1)
	a, err := derive(t, tryTwice())
	if err != nil {
		t.Fatal(err)
	}
	b, err := derive(t, swapped)
	if err != nil {
		t.Fatal(err)
	}
	planOf := func(p Proposal) Plan {
		pl, err := Admit(context.Background(), "acct", p, answerRegistry(t), allowAllPolicy{})
		if err != nil {
			t.Fatal(err)
		}
		return pl
	}
	if planOf(a).Digest == planOf(b).Digest {
		t.Error("which branch is tried first is the plan: another priority is another digest")
	}
	// The same plan with its steps listed the other way round is the same plan.
	reordered := `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table, then a reminder"},"steps":[
	  {"key":"try_three","capability":"restaurant.book","input":{"party_size":3}},
	  {"key":"try_two","capability":"restaurant.book","input":{"party_size":2}},
	  {"key":"a_remind","capability":"reminder.create","input":{"text":"x","at":"2026-11-17T09:00:00"},"dependsOn":["table"]}],
	  "alternatives":[{"key":"table","branches":["try_two","try_three"]}]}`
	c, err := derive(t, reordered)
	if err != nil {
		t.Fatal(err)
	}
	if planOf(a).Digest != planOf(c).Digest {
		t.Error("the order in which the model listed the steps does not change the plan")
	}
}

func TestABadAlternativeSetIsRefusedWithACodeAndAPath(t *testing.T) {
	for name, tc := range map[string]struct {
		raw  string
		code Code
		path string
	}{
		"a branch that is no step": {strings.Replace(tryTwice(), `"try_three"]}]`, `"ghost"]}]`, 1), CodeAltStep, "alternatives[0].branches[1]"},
		"one branch only":          {strings.Replace(tryTwice(), `["try_two","try_three"]`, `["try_two"]`, 1), CodeAltBranches, "alternatives[0].branches"},
		"a set named like a step": {
			strings.Replace(strings.Replace(tryTwice(), `"key":"table"`, `"key":"a_remind"`, 1), `"dependsOn":["table"]`, `"dependsOn":[]`, 1),
			CodeAltKey, "alternatives[0].key",
		},
		"a branch that depends on its sibling": {strings.Replace(tryTwice(), `"input":{"party_size":3}}`, `"input":{"party_size":3},"dependsOn":["try_two"]}`, 1), CodeAltDependency, "steps[2].dependsOn[0]"},
		"a step that depends on one branch":    {strings.Replace(tryTwice(), `"dependsOn":["table"]`, `"dependsOn":["try_two"]`, 1), CodeAltDependency, "steps[0].dependsOn[0]"},
	} {
		a, err := DecodeAnswer([]byte(tc.raw))
		if err != nil {
			t.Fatalf("%s: the answer must decode: %v", name, err)
		}
		_, err = DerivePlan(*a.Plan, answerRegistry(t))
		got := issuesOf(t, err)
		found := false
		for _, is := range got {
			if is.Code == tc.code && is.Path == tc.path {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: want %s at %s, got %+v", name, tc.code, tc.path, got)
		}
	}
}

func TestAStepInTwoSetsAndSetsThatPromiseDifferentThingsAreRefused(t *testing.T) {
	twoSets := `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[
	  {"key":"a","capability":"restaurant.book","input":{"party_size":2}},
	  {"key":"b","capability":"restaurant.book","input":{"party_size":3}}],
	  "alternatives":[{"key":"s1","branches":["a","b"]},{"key":"s2","branches":["a","b"]}]}`
	_, err := derive(t, twoSets)
	if got := issuesOf(t, err); !hasCode(got, CodeAltStepRepeated) {
		t.Errorf("a step is a branch of one set only: %+v", got)
	}

	mismatch := `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[
	  {"key":"a","capability":"restaurant.book","input":{"party_size":2}},
	  {"key":"b","capability":"reminder.create","input":{"text":"x","at":"2026-11-17T09:00:00"}}],
	  "alternatives":[{"key":"either","branches":["a","b"]}]}`
	_, err = derive(t, mismatch)
	if got := issuesOf(t, err); !hasCode(got, CodeAltOutcome) {
		t.Errorf("branches that do not promise the same result cannot stand for each other: %+v", got)
	}
}

func TestADependencyThatRunsThroughASetIsACycle(t *testing.T) {
	raw := `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[
	  {"key":"a","capability":"restaurant.book","input":{"party_size":2},"dependsOn":["later"]},
	  {"key":"b","capability":"restaurant.book","input":{"party_size":3}},
	  {"key":"later","capability":"reminder.create","input":{"text":"x","at":"2026-11-17T09:00:00"},"dependsOn":["table"]}],
	  "alternatives":[{"key":"table","branches":["a","b"]}]}`
	_, err := derive(t, raw)
	if got := issuesOf(t, err); !hasCode(got, CodeCycle) {
		t.Errorf("the set waits for the step that waits for the set: %+v", got)
	}
}

func TestAnAlternativesMemberOfTheWrongTypeIsMalformed(t *testing.T) {
	for name, extra := range map[string]string{"a string": `"alternatives":"x"`, "a branch that is a number": `"alternatives":[{"key":"t","branches":[1,2]}]`, "an unknown member": `"alternatives":[{"key":"t","branches":["a","b"],"retries":3}]`} {
		raw := `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[{"key":"a","capability":"restaurant.book","input":{"party_size":2}}],` + extra + `}`
		if _, err := DecodeAnswer([]byte(raw)); err == nil || !strings.Contains(err.Error(), "malformed") {
			t.Errorf("%s must be refused as malformed, got %v", name, err)
		}
	}
}

func TestTheSchemaLetsTheModelWriteASetOfTwoOrThreeBranches(t *testing.T) {
	schema, err := AnswerSchema(answerRegistry(t).List())
	if err != nil {
		t.Fatal(err)
	}
	rs := resolve(t, schema)
	step := func(k string) string {
		return `{"key":"` + k + `","capability":"restaurant.book","input":{"party_size":2},"provenance":{"party_size":{"source":"user","confidence":1,"quote":""}}}`
	}
	plan := func(alts string) string {
		return `{"answer":{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[` + step("a") + `,` + step("b") + `]` + alts + `}}`
	}
	for name, alts := range map[string]string{"none": "", "empty": `,"alternatives":[]`, "a set": `,"alternatives":[{"key":"t","branches":["a","b"]}]`} {
		if err := rs.Validate(instance(t, plan(alts))); err != nil {
			t.Errorf("%s must be accepted: %v", name, err)
		}
	}
	for name, alts := range map[string]string{
		"one branch":         `,"alternatives":[{"key":"t","branches":["a"]}]`,
		"four branches":      `,"alternatives":[{"key":"t","branches":["a","b","c","d"]}]`,
		"a number":           `,"alternatives":[{"key":"t","branches":[1,2]}]`,
		"a field of its own": `,"alternatives":[{"key":"t","branches":["a","b"],"retries":3}]`,
		"no key":             `,"alternatives":[{"branches":["a","b"]}]`,
		"too many sets":      `,"alternatives":[{"key":"s1","branches":["a","b"]},{"key":"s2","branches":["a","b"]},{"key":"s3","branches":["a","b"]}]`,
	} {
		if err := rs.Validate(instance(t, plan(alts))); err == nil {
			t.Errorf("%s must be refused by the schema", name)
		}
	}
}
