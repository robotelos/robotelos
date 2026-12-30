// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func answerRegistry(t *testing.T) *Registry {
	t.Helper()
	r, err := NewRegistry(reminderDef(), restaurantDef())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

const planAnswer = `{"planFormat":"semantic-v2","status":"PLAN",
 "goal":{"statement":"Remind the user to call Anna tomorrow at 09:00"},
 "steps":[{"key":"remind","capability":"reminder.create","input":{"text":"Call Anna","at":"2026-11-17T09:00:00"}}]}`

func TestAnAnswerIsDecodedByItsStatus(t *testing.T) {
	a, err := DecodeAnswer([]byte(planAnswer))
	if err != nil || a.Status != StatusPlan || a.Plan == nil || len(a.Plan.Steps) != 1 {
		t.Fatalf("a plan: %+v %v", a, err)
	}
	a, err = DecodeAnswer([]byte(`{"planFormat":"semantic-v2","status":"CLARIFY","missing":[{"capability":"reminder.create","field":"at"}],"questions":["At what time?"]}`))
	if err != nil || a.Status != StatusClarify || a.Clarify == nil || a.Clarify.Missing[0].Field != "at" {
		t.Fatalf("a clarification: %+v %v", a, err)
	}
	a, err = DecodeAnswer([]byte(`{"planFormat":"semantic-v2","status":"UNSUPPORTED","reason":"No capability can send email."}`))
	if err != nil || a.Status != StatusUnsupported || a.Unsupported == nil || a.Unsupported.Reason == "" {
		t.Fatalf("an unsupported request: %+v %v", a, err)
	}
}

func TestADecoderRefusesWhatTheModelMustNotWrite(t *testing.T) {
	for name, raw := range map[string]string{
		"a v1 proposal":             `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"x","successCriteria":[]},"steps":[]}`,
		"an unknown status":         `{"planFormat":"semantic-v2","status":"MAYBE"}`,
		"no status":                 `{"planFormat":"semantic-v2"}`,
		"criteria written by model": `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x","successCriteria":[]},"steps":[]}`,
		"produces written by model": `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[{"key":"a","capability":"c","input":{},"produces":{"f":"o"}}]}`,
		"a retry":                   `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[{"key":"a","capability":"c","input":{},"retries":3}]}`,
		"a field of another status": `{"planFormat":"semantic-v2","status":"UNSUPPORTED","reason":"x","steps":[]}`,
		"data after the answer":     planAnswer + ` {}`,
		"not json":                  `{`,
		"a list":                    `[]`,
	} {
		if _, err := DecodeAnswer([]byte(raw)); !errors.Is(err, ErrMalformed) {
			t.Errorf("%s: must be refused as malformed, got %v", name, err)
		}
	}
}

func TestAPlanBecomesAProposalWithDerivedFactsAndCriteria(t *testing.T) {
	cat := answerRegistry(t)
	a, _ := DecodeAnswer([]byte(planAnswer))
	p, err := DerivePlan(*a.Plan, cat)
	if err != nil {
		t.Fatal(err)
	}
	if p.PlanFormat != Format || p.Intent != "GOAL" || p.Goal.Statement != "Remind the user to call Anna tomorrow at 09:00" {
		t.Errorf("the derived proposal: %+v", p)
	}
	s := p.Steps[0]
	if s.Produces["remind.status"] != "status" || s.Produces["remind.reminder_id"] != "reminder_id" || len(s.Produces) != 2 {
		t.Errorf("every output becomes a fact named after the step: %v", s.Produces)
	}
	if len(p.Goal.SuccessCriteria) != 1 {
		t.Fatalf("one criterion per step: %v", p.Goal.SuccessCriteria)
	}
	c := p.Goal.SuccessCriteria[0]
	if c.Key != "remind" || c.Fact != "remind.status" || c.Op != "equals" || string(c.Value) != `"created"` {
		t.Errorf("the criterion comes from the outcome: %+v", c)
	}
	// What was derived is a proposal the existing checks accept, so by construction every
	// criterion reads a fact that a step produces.
	if err := Validate(p, cat); err != nil {
		t.Fatalf("the derived proposal must pass Validate: %v", err)
	}
	plan, err := Admit(context.Background(), "acct", p, cat, allowAllPolicy{})
	if err != nil || len(plan.Goal.Criteria) != 1 || plan.Digest == "" {
		t.Fatalf("admit: %+v %v", plan, err)
	}
}

type allowAllPolicy struct{}

func (allowAllPolicy) Authorize(context.Context, Question) (Ruling, error) { return Ruling{}, nil }

func TestTwoStepsGiveTwoCriteriaAndSeparateFacts(t *testing.T) {
	cat := answerRegistry(t)
	raw := `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"both"},"steps":[
	  {"key":"table","capability":"restaurant.book","input":{"party_size":2}},
	  {"key":"remind","capability":"reminder.create","input":{"text":"x","at":"2026-11-17T09:00:00"}}]}`
	a, err := DecodeAnswer([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	p, err := DerivePlan(*a.Plan, cat)
	if err != nil {
		t.Fatal(err)
	}
	facts := map[string]bool{}
	for _, s := range p.Steps {
		for f := range s.Produces {
			if facts[f] {
				t.Errorf("fact %s is produced twice", f)
			}
			facts[f] = true
		}
	}
	if len(p.Goal.SuccessCriteria) != 2 || p.Goal.SuccessCriteria[0].Op == p.Goal.SuccessCriteria[1].Op {
		t.Errorf("one criterion per step, each from its capability's outcome: %v", p.Goal.SuccessCriteria)
	}
}

func issuesOf(t *testing.T, err error) []Issue {
	t.Helper()
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("want a ValidationError, got %v", err)
	}
	return ve.Issues
}

func TestAPlanThatCannotBeRunIsRefusedWithEveryIssueAtOnce(t *testing.T) {
	cat := answerRegistry(t)
	raw := `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":""},"steps":[
	  {"key":"a","capability":"nothing.here","input":{}},
	  {"key":"a","capability":"reminder.create","input":{"at":"2026-11-17T09:00:00+01:00","extra":1}},
	  {"key":"Bad Key","capability":"restaurant.book","input":{"party_size":99}}]}`
	a, err := DecodeAnswer([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	_, err = DerivePlan(*a.Plan, cat)
	got := map[string]bool{}
	for _, is := range issuesOf(t, err) {
		got[string(is.Code)+" "+is.Path+" "+is.Detail] = true
	}
	for _, want := range []string{
		"STATEMENT goal.statement ",
		"UNKNOWN_CAPABILITY steps[0].capability ",
		"DUPLICATE_STEP steps[1].key ",
		"INPUT steps[1].input/text REQUIRED",
		"INPUT steps[1].input/at FORMAT",
		"INPUT steps[1].input/extra UNKNOWN_FIELD",
		"STEP_KEY steps[2].key ",
		"INPUT steps[2].input/party_size RANGE",
	} {
		if !got[want] {
			t.Errorf("missing issue %q in %v", want, got)
		}
	}
}

func TestThePlanSizeAndTheStatementAreBounded(t *testing.T) {
	cat := answerRegistry(t)
	var steps []string
	for _, k := range []string{"a", "b", "c", "d"} {
		steps = append(steps, `{"key":"`+k+`","capability":"restaurant.book","input":{"party_size":2}}`)
	}
	a, err := DecodeAnswer([]byte(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[` + strings.Join(steps, ",") + `]}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DerivePlan(*a.Plan, cat); !hasIssue(issuesOf(t, err), CodeTooManySteps) {
		t.Errorf("more than %d steps must be refused", MaxPlanSteps)
	}
	a, _ = DecodeAnswer([]byte(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[]}`))
	if _, err := DerivePlan(*a.Plan, cat); !hasIssue(issuesOf(t, err), CodeNoSteps) {
		t.Error("a plan without steps must be refused")
	}
	long := `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"` + strings.Repeat("x", 1025) + `"},"steps":[{"key":"a","capability":"restaurant.book","input":{"party_size":2}}]}`
	a, _ = DecodeAnswer([]byte(long))
	if _, err := DerivePlan(*a.Plan, cat); !hasIssue(issuesOf(t, err), CodeStatement) {
		t.Error("a statement over 1024 characters must be refused")
	}
}

func hasIssue(issues []Issue, code Code) bool {
	for _, is := range issues {
		if is.Code == code {
			return true
		}
	}
	return false
}

func TestAClarificationIsOnlyAcceptedForAFieldThatIsRequired(t *testing.T) {
	cat := answerRegistry(t)
	ok := Clarification{Missing: []Missing{{Capability: "reminder.create", Field: "at"}}, Questions: []string{"At what time?"}}
	if err := CheckClarification(ok, cat); err != nil {
		t.Fatalf("a required field that can be missing: %v", err)
	}
	for name, c := range map[string]Clarification{
		"an optional field":     {Missing: []Missing{{Capability: "restaurant.book", Field: "nothing"}}, Questions: []string{"?"}},
		"an unknown field":      {Missing: []Missing{{Capability: "reminder.create", Field: "colour"}}, Questions: []string{"?"}},
		"an unknown capability": {Missing: []Missing{{Capability: "x.y", Field: "at"}}, Questions: []string{"?"}},
		"nothing missing":       {Questions: []string{"?"}},
		"no question":           {Missing: []Missing{{Capability: "reminder.create", Field: "at"}}},
		"an empty question":     {Missing: []Missing{{Capability: "reminder.create", Field: "at"}}, Questions: []string{" "}},
		"a long question":       {Missing: []Missing{{Capability: "reminder.create", Field: "at"}}, Questions: []string{strings.Repeat("?", 301)}},
	} {
		if err := CheckClarification(c, cat); err == nil {
			t.Errorf("%s: must be refused", name)
		}
	}
	err := CheckClarification(Clarification{Missing: []Missing{{Capability: "restaurant.book", Field: "nothing"}}, Questions: []string{"?"}}, cat)
	if !hasIssue(issuesOf(t, err), CodeUnneededClarification) {
		t.Errorf("a clarification the code can see is not needed must say so: %v", err)
	}
}

func TestAnUnsupportedAnswerNeedsAReasonOfBoundedLength(t *testing.T) {
	if err := CheckUnsupported(Unsupported{Reason: "No capability can send email."}); err != nil {
		t.Fatal(err)
	}
	for _, r := range []string{"", "  ", strings.Repeat("x", 301)} {
		if err := CheckUnsupported(Unsupported{Reason: r}); err == nil {
			t.Errorf("%q must be refused", r)
		}
	}
}

// Issue 495: the order the model wrote independent steps in is the order they run in, so it is part of the plan and its digest. Where a
// dependency fixes the order, the written order changes nothing.
func TestTheWrittenOrderOfIndependentStepsIsPartOfThePlanAndADependencyIsNot(t *testing.T) {
	cat := answerRegistry(t)
	pair := func(dep string, remindFirst bool) string {
		table := `{"key":"table","capability":"restaurant.book","input":{"party_size":2}}`
		remind := `{"key":"remind","capability":"reminder.create","input":{"text":"x","at":"2026-11-17T09:00:00"}` + dep + `}`
		if remindFirst {
			table, remind = remind, table
		}
		return `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"both"},"steps":[` + table + `,` + remind + `]}`
	}
	digest := func(raw string) string {
		a, err := DecodeAnswer([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		p, err := DerivePlan(*a.Plan, cat)
		if err != nil {
			t.Fatal(err)
		}
		plan, err := Admit(context.Background(), "acct", p, cat, allowAllPolicy{})
		if err != nil {
			t.Fatal(err)
		}
		return plan.Digest
	}
	if digest(pair("", false)) == digest(pair("", true)) {
		t.Error("independent steps written in another order are another plan: they run in the written order")
	}
	if digest(pair(`,"dependsOn":["table"]`, false)) != digest(pair(`,"dependsOn":["table"]`, true)) {
		t.Error("where a dependency decides the order, the written order must not change the plan or its digest")
	}
	_ = json.RawMessage(nil)
}

// Two steps that make the same booking with the same input are one request made twice, never what a person asked for: measured with a real
// model (qwen3:8b), a request with a calendar date came back with a step for the table and a second step "for the date", and both
// were sent. It is a fault of the plan, with the second step named, and the model is asked to repair it.
func TestTwoStepsThatMakeTheSameBookingAreAFaultOfThePlan(t *testing.T) {
	cat := answerRegistry(t)
	twice := `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table for two"},"steps":[
	  {"key":"table","capability":"restaurant.book","input":{"party_size":2}},
	  {"key":"date_step","capability":"restaurant.book","input":{"party_size":2},"dependsOn":["table"]}]}`
	a, err := DecodeAnswer([]byte(twice))
	if err != nil {
		t.Fatal(err)
	}
	issues := DuplicateEffects(*a.Plan, cat)
	if len(issues) == 0 {
		t.Fatal("a plan that books twice was accepted")
	}
	found := false
	for _, is := range issues {
		if is.Code == CodeDuplicateEffect && is.Path == "steps[1]" && is.Detail == "SAME AS table" {
			found = true
		}
	}
	if !found {
		t.Errorf("the second step is named as the repeat: %+v", issues)
	}

	// The same input in another order of its fields is the same input.
	two := `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[
	  {"key":"a","capability":"reminder.create","input":{"text":"Call Anna","at":"2026-11-17T09:00:00"}},
	  {"key":"b","capability":"reminder.create","input":{"at":"2026-11-17T09:00:00","text":"Call Anna"}}]}`
	a, _ = DecodeAnswer([]byte(two))
	if len(DuplicateEffects(*a.Plan, cat)) == 0 {
		t.Error("two equal reminders with their fields in another order were accepted")
	}

	// Different input is a different booking; a read of the world is no booking and may be asked twice.
	ok := `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Two tables"},"steps":[
	  {"key":"early","capability":"restaurant.book","input":{"party_size":2}},
	  {"key":"late","capability":"restaurant.book","input":{"party_size":4}}]}`
	a, _ = DecodeAnswer([]byte(ok))
	if got := DuplicateEffects(*a.Plan, cat); len(got) != 0 {
		t.Errorf("two different bookings: %+v", got)
	}
}

// Two identical steps that are the branches of one set of alternatives are not a double booking: the second runs only if the first was refused
// (a taxi from either of two companies). Found by the scenario "a no to the first choice lets the second ask for its own yes", which the guard
// had stopped.
func TestTwoIdenticalStepsThatAreAlternativesAreNoDoubleBooking(t *testing.T) {
	cat := answerRegistry(t)
	raw := `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table for two"},"steps":[
	  {"key":"first","capability":"restaurant.book","input":{"party_size":2}},
	  {"key":"second","capability":"restaurant.book","input":{"party_size":2}}],
	 "alternatives":[{"key":"either","branches":["first","second"]}]}`
	a, err := DecodeAnswer([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if got := DuplicateEffects(*a.Plan, cat); len(got) != 0 {
		t.Fatalf("alternatives were refused as a double booking: %+v", got)
	}
	// Outside a set the same two steps are still a double booking.
	a.Plan.Alternatives = nil
	if got := DuplicateEffects(*a.Plan, cat); len(got) != 1 {
		t.Fatalf("the double booking was not found: %+v", got)
	}
}
