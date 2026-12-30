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

// twoSteps is a plan whose second step needs the first: the table is booked, then the reminder
// is made. The dependency is written by the model; nothing else about the order is.
func twoSteps(dep string) string {
	return `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"both"},"steps":[
	  {"key":"table","capability":"restaurant.book","input":{"party_size":2}},
	  {"key":"remind","capability":"reminder.create","input":{"text":"x","at":"2026-11-17T09:00:00"}` + dep + `}]}`
}

func derive(t *testing.T, raw string) (Proposal, error) {
	t.Helper()
	a, err := DecodeAnswer([]byte(raw))
	if err != nil {
		t.Fatalf("the answer must decode: %v", err)
	}
	return DerivePlan(*a.Plan, answerRegistry(t))
}

func TestADependencyOfTheModelReachesTheProposalAndTheOrderOfThePlan(t *testing.T) {
	// The reminder is written first: only the dependency can put the table before it.
	p, err := derive(t, `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"both"},"steps":[
	  {"key":"remind","capability":"reminder.create","input":{"text":"x","at":"2026-11-17T09:00:00"},"dependsOn":["table"]},
	  {"key":"table","capability":"restaurant.book","input":{"party_size":2}}]}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range p.Steps {
		switch s.Key {
		case "remind":
			if !reflect.DeepEqual(s.DependsOn, []string{"table"}) {
				t.Errorf("the dependency of the reminder: %v", s.DependsOn)
			}
		case "table":
			if len(s.DependsOn) != 0 {
				t.Errorf("a step without a dependency has none: %v", s.DependsOn)
			}
		}
	}
	if err := Validate(p, answerRegistry(t)); err != nil {
		t.Fatalf("a derived proposal with dependencies must pass Validate: %v", err)
	}
	plan, err := Admit(context.Background(), "acct", p, answerRegistry(t), allowAllPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, s := range plan.Steps {
		order = append(order, s.Key)
	}
	// "remind" is written first and sorts first by key, so only the dependency can put the table first.
	if !reflect.DeepEqual(order, []string{"table", "remind"}) {
		t.Errorf("the dependency decides the order, not the written order or the key: %v", order)
	}
}

func TestAnAnswerWithoutDependenciesIsTheSameAsWithAnEmptyList(t *testing.T) {
	a, err := derive(t, twoSteps(""))
	if err != nil {
		t.Fatal(err)
	}
	b, err := derive(t, twoSteps(`,"dependsOn":[]`))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Errorf("no dependsOn and an empty one are the same plan:\n%+v\n%+v", a, b)
	}
}

func TestTheOrderOfTheKeysInADependencyDoesNotChangeThePlan(t *testing.T) {
	three := func(deps string) string {
		return `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"all"},"steps":[
		  {"key":"a","capability":"restaurant.book","input":{"party_size":2}},
		  {"key":"b","capability":"restaurant.book","input":{"party_size":3}},
		  {"key":"c","capability":"reminder.create","input":{"text":"x","at":"2026-11-17T09:00:00"},"dependsOn":` + deps + `}]}`
	}
	x, err := derive(t, three(`["a","b"]`))
	if err != nil {
		t.Fatal(err)
	}
	y, err := derive(t, three(`["b","a"]`))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(x, y) {
		t.Errorf("the same dependencies in another order are one plan:\n%+v\n%+v", x, y)
	}
}

func TestABadDependencyIsRefusedWithACodeAndAPath(t *testing.T) {
	for name, tc := range map[string]struct {
		dep  string
		code Code
		path string
	}{
		"an unknown step":    {`,"dependsOn":["ghost"]`, CodeUnknownDep, "steps[1].dependsOn[0]"},
		"itself":             {`,"dependsOn":["remind"]`, CodeSelfDep, "steps[1].dependsOn[0]"},
		"the same one twice": {`,"dependsOn":["table","table"]`, CodeDuplicateDep, "steps[1].dependsOn[1]"},
	} {
		_, err := derive(t, twoSteps(tc.dep))
		got := issuesOf(t, err)
		if len(got) != 1 || got[0].Code != tc.code || got[0].Path != tc.path {
			t.Errorf("%s: want %s at %s, got %+v", name, tc.code, tc.path, got)
		}
	}
}

func TestACycleIsRefusedAndNamedOnce(t *testing.T) {
	raw := `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"both"},"steps":[
	  {"key":"table","capability":"restaurant.book","input":{"party_size":2},"dependsOn":["remind"]},
	  {"key":"remind","capability":"reminder.create","input":{"text":"x","at":"2026-11-17T09:00:00"},"dependsOn":["table"]}]}`
	_, err := derive(t, raw)
	got := issuesOf(t, err)
	if len(got) != 1 || got[0].Code != CodeCycle {
		t.Errorf("a cycle is one issue: %+v", got)
	}
}

func TestADependencyIsNotAnInstructionForTheDecoderToIgnore(t *testing.T) {
	for name, raw := range map[string]string{
		"a number":      twoSteps(`,"dependsOn":[1]`),
		"a string":      twoSteps(`,"dependsOn":"table"`),
		"an object":     twoSteps(`,"dependsOn":{"table":true}`),
		"a data source": twoSteps(`,"dependsOn":["table"],"inputFrom":{"text":"table.id"}`),
	} {
		if _, err := DecodeAnswer([]byte(raw)); err == nil || !strings.Contains(err.Error(), "malformed") {
			t.Errorf("%s must be refused as malformed, got %v", name, err)
		}
	}
}

func TestTheSchemaLetsTheModelWriteDependenciesAndNothingElseThere(t *testing.T) {
	schema, err := AnswerSchema(answerRegistry(t).List())
	if err != nil {
		t.Fatal(err)
	}
	rs := resolve(t, schema)
	step := func(dep string) string {
		return `{"answer":{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[
		 {"key":"a","capability":"restaurant.book","input":{"party_size":2},"provenance":{"party_size":{"source":"user","confidence":1,"quote":""}}},
		 {"key":"b","capability":"restaurant.book","input":{"party_size":2},"provenance":{"party_size":{"source":"user","confidence":1,"quote":""}}` + dep + `}]}}`
	}
	for name, dep := range map[string]string{"none": "", "empty": `,"dependsOn":[]`, "one": `,"dependsOn":["a"]`} {
		if err := rs.Validate(instance(t, step(dep))); err != nil {
			t.Errorf("%s must be accepted: %v", name, err)
		}
	}
	for name, dep := range map[string]string{
		"a number":   `,"dependsOn":[1]`,
		"too many":   `,"dependsOn":["a","a","a"]`,
		"too long":   `,"dependsOn":["` + strings.Repeat("a", 65) + `"]`,
		"not a list": `,"dependsOn":"a"`,
	} {
		if err := rs.Validate(instance(t, step(dep))); err == nil {
			t.Errorf("%s must be refused by the schema", name)
		}
	}
}

// The only step of a plan cannot wait for anything: a wait for itself means nothing. One for a step that is not there may mean one that is
// missing, and goes back to the model, as does a wait for itself among several steps.
func TestTheOnlyStepDoesNotWaitForItself(t *testing.T) {
	cat := answerRegistry(t)
	decide := func(steps string) Decision {
		return NextPlanningFor([]json.RawMessage{json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"a table for two and a reminder"},"steps":[` + steps + `]}`)},
			cat, When{Request: "a table for two and a reminder", Now: time.Date(2026, 11, 16, 9, 0, 0, 0, time.UTC), Zone: "UTC"})
	}
	table := func(deps string) string {
		return `{"key":"table","capability":"restaurant.book","input":{"party_size":2},"dependsOn":` + deps + `,"provenance":{"party_size":{"source":"user","confidence":1,"quote":"for two"}}}`
	}
	if d := decide(table(`["table"]`)); d.Kind != DecidePlan || len(d.Proposal.Steps) != 1 || len(d.Proposal.Steps[0].DependsOn) != 0 {
		t.Errorf("%+v, want the step without a dependency", d)
	}
	if d := decide(table(`["table","list"]`)); d.Kind != DecideAsk || len(d.Feedback) != 1 || d.Feedback[0].Code != CodeUnknownDep {
		t.Errorf("%+v, want the missing step refused", d)
	}
	second := `,{"key":"other","capability":"restaurant.book","input":{"party_size":3}}`
	if d := decide(table(`["table"]`) + second); d.Kind != DecideAsk {
		t.Errorf("%+v, want a wait for itself among two steps refused", d)
	}
}
