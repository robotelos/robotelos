// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// Measurement M0 of issue 48 (https://github.com/robotelos/robotelos/issues/48): plans of four to six steps. Each test PINS what the code does
// today, with no model, so that main stays green; the comment above it says what is measured and which issue turns the pin around.
//
// The base request of the design is: "Book a table for four at Luigi's on Friday at 19:00. Get me a taxi there for 18:30 and a taxi
// back home at 22:00, and remind me at 17:30 to get ready." The catalog is the product's own (capabilities.Registry).

// stepJSON is one step of a semantic-v2 answer. A value in missing is written as the planner's placeholder: source "default",
// confidence 0, which is how a planner says "the person did not give this".
func stepJSON(key, capability, input string, after []string, missing ...string) string {
	prov := []string{}
	for _, f := range missing {
		prov = append(prov, fmt.Sprintf(`%q:{"source":"default","confidence":0,"quote":""}`, f))
	}
	deps := ""
	if len(after) > 0 {
		deps = `,"dependsOn":["` + strings.Join(after, `","`) + `"]`
	}
	return fmt.Sprintf(`{"key":%q,"capability":%q,"input":%s%s,"provenance":{%s}}`, key, capability, input, deps, strings.Join(prov, ","))
}

func answerOf(steps ...string) json.RawMessage {
	return json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"An evening out"},"steps":[` + strings.Join(steps, ",") + `]}`)
}

const (
	tableInput    = `{"date":"2030-06-14","time":"19:00","party_size":4,"restaurant_name":"Luigi's"}`
	taxiThereIn   = `{"date":"2030-06-14","time":"18:30","destination":"Luigi's"}`
	taxiBackIn    = `{"date":"2030-06-14","time":"22:00"}`
	reminderInput = `{"text":"Get ready","at":"2030-06-14T17:30:00"}`
)

func evening(n int) json.RawMessage {
	all := []string{
		stepJSON("table", "restaurant.reserve", tableInput, nil),
		stepJSON("taxi_there", "taxi.book", taxiThereIn, []string{"table"}),
		stepJSON("reminder", "reminder.create", reminderInput, []string{"table"}),
		stepJSON("taxi_back", "taxi.book", taxiBackIn, []string{"table"}),
	}
	return answerOf(all[:n]...)
}

func issueCodes(t *testing.T, err error) []taskplanner.Code {
	t.Helper()
	var ve *taskplanner.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("not a validation error: %v", err)
	}
	var out []taskplanner.Code
	for _, is := range ve.Issues {
		out = append(out, is.Code)
	}
	return out
}

func derive(t *testing.T, raw json.RawMessage) (taskplanner.Proposal, error) {
	t.Helper()
	a, err := taskplanner.DecodeAnswer(raw)
	if err != nil {
		t.Fatal(err)
	}
	return taskplanner.DerivePlan(*a.Plan, capabilities.Registry())
}

// B1. Measures: the four-step base request. Pinned: it is refused with the issue code TOO_MANY_STEPS, because MaxPlanSteps is 3
// (answer.go). The owner decision on the limit (issue 50) flips this: a raised limit makes the four steps derive.
func TestLongPlansPinFourStepAnswerIsRefusedWithTooManySteps(t *testing.T) {
	if taskplanner.MaxPlanSteps != 3 {
		t.Fatalf("MaxPlanSteps is %d, the pin is for 3", taskplanner.MaxPlanSteps)
	}
	_, err := derive(t, evening(4))
	if err == nil || !slices.Contains(issueCodes(t, err), taskplanner.CodeTooManySteps) {
		t.Fatalf("a four-step answer must be refused with %s today: %v", taskplanner.CodeTooManySteps, err)
	}
}

// B1 control. Measures: the same answer with three steps. Pinned: it derives and compiles, so the refusal above is the limit and not
// the shape of the answer.
func TestLongPlansPinThreeStepAnswerOfTheSameShapeDerivesAndCompiles(t *testing.T) {
	p, err := derive(t, evening(3))
	if err != nil {
		t.Fatalf("a three-step answer must derive: %v", err)
	}
	if _, err := taskplanner.Compile(p, nil); err != nil {
		t.Fatalf("and compile: %v", err)
	}
	if d := taskplanner.NextPlanning([]json.RawMessage{evening(3)}, capabilities.Registry()); d.Kind != taskplanner.DecidePlan {
		t.Fatalf("and be taken as a plan: %+v", d)
	}
}

// B1. Measures: what the planning loop does with a four-step answer. Pinned: the first one is sent back with the code, the same fault
// twice stops the run (next.go, decide). The owner decision on the limit (issue 50) flips the first part; the stop on a repeated fault stays.
func TestLongPlansPinFourStepAnswerIsSentBackOnceAndTheSameFaultTwiceStops(t *testing.T) {
	cat := capabilities.Registry()
	d := taskplanner.NextPlanning([]json.RawMessage{evening(4)}, cat)
	if d.Kind != taskplanner.DecideAsk || len(d.Feedback) == 0 || d.Feedback[0].Code != taskplanner.CodeTooManySteps {
		t.Fatalf("the first four-step answer goes back to the planner with the code: %+v", d)
	}
	d = taskplanner.NextPlanning([]json.RawMessage{evening(4), evening(4)}, cat)
	if d.Kind != taskplanner.DecideStop || !strings.Contains(d.Reason, "same fault twice") {
		t.Fatalf("the same fault twice stops: %+v", d)
	}
}

// B1. Measures: what the planner is allowed to write. Pinned: the answer schema allows at most 3 steps, so with constrained decoding a
// model cannot write a fourth (schema.go). The owner decision on the limit (issue 50) flips this number with MaxPlanSteps.
func TestLongPlansPinAnswerSchemaAllowsAtMostThreeSteps(t *testing.T) {
	raw, err := taskplanner.AnswerSchema(capabilities.Registry().List())
	if err != nil {
		t.Fatal(err)
	}
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	var limits []float64
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if props, ok := x["properties"].(map[string]any); ok {
				if steps, ok := props["steps"].(map[string]any); ok {
					if m, ok := steps["maxItems"].(float64); ok {
						limits = append(limits, m)
					}
				}
			}
			for _, c := range x {
				walk(c)
			}
		case []any:
			for _, c := range x {
				walk(c)
			}
		}
	}
	walk(doc)
	if len(limits) != 1 || limits[0] != 3 {
		t.Fatalf("the steps of the answer are bounded by maxItems %v, want exactly one limit of 3", limits)
	}
}

// B2. Measures: a plan of three steps with seven missing values (table: date, time, party_size; taxi: date, time; reminder: text, at).
// Issue 37 (owner decision: rounds of at most five): all seven are asked, none is cut. The engine marks every one of them open, so no
// step with a missing value is sent; it asks them in rounds of at most five values, whole steps in plan order.
func TestLongPlansSevenMissingValuesAreAllAsked(t *testing.T) {
	raw := answerOf(
		stepJSON("table", "restaurant.reserve", `{"date":"2030-06-14","time":"00:00","party_size":1}`, nil, "date", "time", "party_size"),
		stepJSON("taxi", "taxi.book", `{"date":"2030-06-14","time":"00:00"}`, []string{"table"}, "date", "time"),
		stepJSON("reminder", "reminder.create", `{"text":"x","at":"2030-06-14T00:00:00"}`, []string{"table"}, "text", "at"),
	)
	d := taskplanner.NextPlanning([]json.RawMessage{raw}, capabilities.Registry())
	if d.Kind != taskplanner.DecideClarify || !d.FromSlots {
		t.Fatalf("the plan is kept with open slots: %+v", d)
	}
	var asked []string
	for _, a := range d.Asks {
		asked = append(asked, a.Step+"."+a.Field)
	}
	slices.Sort(asked)
	want := []string{"reminder.at", "reminder.text", "table.date", "table.party_size", "table.time", "taxi.date", "taxi.time"}
	if !slices.Equal(asked, want) {
		t.Fatalf("asked %v, want all seven %v", asked, want)
	}
	if len(d.Proposal.Steps) != 3 {
		t.Fatalf("the proposal is kept for adoption: %+v", d.Proposal)
	}
}

// Issue 37: values that violate the contract are asked in rounds over runs, not all at once. Six invalid values are asked five at a
// time; the run is planned again with the answers, and the last two are asked then. No plan is kept in between, so nothing is sent.
func TestLongPlansSixInvalidValuesAreAskedOverTwoRuns(t *testing.T) {
	invalid := func(key, capability, input string, after []string, fields ...string) string {
		var prov []string
		for _, f := range fields {
			prov = append(prov, fmt.Sprintf(`%q:{"source":"user","confidence":1,"quote":"x"}`, f))
		}
		return strings.Replace(stepJSON(key, capability, input, after), `"provenance":{}`, `"provenance":{`+strings.Join(prov, ",")+`}`, 1)
	}
	seven := answerOf(
		invalid("table", "restaurant.reserve", `{"date":"nope","time":"99:99","party_size":0}`, nil, "date", "time", "party_size"),
		invalid("taxi", "taxi.book", `{"date":"nope","time":"99:99"}`, []string{"table"}, "date", "time"),
		invalid("reminder", "reminder.create", `{"text":"","at":"nope"}`, []string{"table"}, "text", "at"),
	)
	cat := capabilities.Registry()
	d := taskplanner.NextPlanning([]json.RawMessage{seven}, cat)
	if d.Kind != taskplanner.DecideClarify || len(d.Asks) != taskplanner.MaxQuestions || len(d.Proposal.Steps) != 0 {
		t.Fatalf("six invalid values are asked five at a time, with no plan kept: kind %v, %d asks %+v, %d steps", d.Kind, len(d.Asks), d.Asks, len(d.Proposal.Steps))
	}
	two := answerOf(
		stepJSON("table", "restaurant.reserve", tableInput, nil),
		stepJSON("taxi", "taxi.book", taxiThereIn, []string{"table"}),
		invalid("reminder", "reminder.create", `{"text":"","at":"nope"}`, []string{"table"}, "text", "at"),
	)
	d = taskplanner.NextPlanning([]json.RawMessage{two}, cat)
	if d.Kind != taskplanner.DecideClarify || len(d.Asks) != 1 {
		t.Fatalf("the last invalid value is asked in the next run: kind %v, asks %+v", d.Kind, d.Asks)
	}
}
