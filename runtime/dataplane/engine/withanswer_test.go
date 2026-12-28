// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// withAnswer decides what an answer and the changes that come with it do to the plan, or that none of it is taken. It is pure: a plan,
// the operations that exist, the capability's contract.

func answerCatalog(t *testing.T) *taskplanner.Registry {
	t.Helper()
	reg, err := taskplanner.NewRegistry(
		taskplanner.CapabilityDef{
			ID: "restaurant.reserve", Version: "1", Description: "Reserves a table.",
			InputSchema: map[string]any{
				"type": "object", "additionalProperties": false, "required": []any{"time", "party_size"},
				"properties": map[string]any{
					"time":       map[string]any{"type": "string", "minLength": 5.0, "maxLength": 5.0},
					"party_size": map[string]any{"type": "integer", "minimum": 1.0, "maximum": 12.0},
				},
			},
			Outputs: []string{"status"}, Kind: taskplanner.KindAction, Approval: taskplanner.AskUnattended,
			Outcome: &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"confirmed"`)},
		},
		taskplanner.CapabilityDef{
			ID: "taxi.book", Version: "1", Description: "Books a taxi.",
			InputSchema: map[string]any{
				"type": "object", "additionalProperties": false, "required": []any{"time"},
				"properties": map[string]any{"time": map[string]any{"type": "string", "minLength": 5.0, "maxLength": 5.0}},
			},
			Outputs: []string{"status"}, Kind: taskplanner.KindAction, Approval: taskplanner.AskUnattended,
			Outcome: &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"confirmed"`)},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// answerState is a run whose table waits for the number of people and whose taxi, later in the plan, is as it was planned.
func answerState(t *testing.T, ops ...string) (*Engine, *runState) {
	t.Helper()
	plan := taskplanner.Plan{Steps: []taskplanner.Step{
		{Key: "table", Capability: "restaurant.reserve", Input: json.RawMessage(`{"party_size":1,"time":"19:00"}`), Open: []string{"party_size"}},
		{Key: "taxi", Capability: "taxi.book", Input: json.RawMessage(`{"time":"19:00"}`)},
	}}
	st := &runState{Plan: &plan, Ops: map[string]op{}}
	for _, k := range ops {
		st.Ops[k] = op{Key: k}
	}
	return &Engine{cfg: Config{Catalog: answerCatalog(t)}}, st
}

func TestAnAnswerWithAChangeFillsTheStepAndChangesTheOther(t *testing.T) {
	e, st := answerState(t)
	got, err := e.withAnswer(st, "table", json.RawMessage(`{"party_size":4,"time":"19:00"}`), map[string]json.RawMessage{"taxi.time": json.RawMessage(`"18:30"`)})
	if err != nil {
		t.Fatalf("withAnswer: %v", err)
	}
	if string(got.Steps[0].Input) != `{"party_size":4,"time":"19:00"}` || len(got.Steps[0].Open) != 0 {
		t.Errorf("the table is %s, open %v", got.Steps[0].Input, got.Steps[0].Open)
	}
	if string(got.Steps[1].Input) != `{"time":"18:30"}` {
		t.Errorf("the taxi is %s", got.Steps[1].Input)
	}
	if err := got.Verify(); err != nil {
		t.Errorf("the new plan does not verify: %v", err)
	}
	if string(st.Plan.Steps[1].Input) != `{"time":"19:00"}` {
		t.Error("the plan that was adopted was changed in place")
	}
}

// The answered step may be changed in a field that was not open, in the same breath.
func TestAnAnswerCanChangeAnotherFieldOfTheAnsweredStep(t *testing.T) {
	e, st := answerState(t)
	got, err := e.withAnswer(st, "table", json.RawMessage(`{"party_size":4,"time":"19:00"}`), map[string]json.RawMessage{"table.time": json.RawMessage(`"20:15"`)})
	if err != nil || string(got.Steps[0].Input) != `{"party_size":4,"time":"20:15"}` {
		t.Fatalf("%v, %s", err, got.Steps[0].Input)
	}
}

func TestAChangeToAStepThatHasStartedIsRefused(t *testing.T) {
	// A step that was sent keeps what was sent: an operation named after the plan and the step exists.
	e, st := answerState(t, "c/ab12cd34/taxi")
	_, err := e.withAnswer(st, "table", json.RawMessage(`{"party_size":4,"time":"19:00"}`), map[string]json.RawMessage{"taxi.time": json.RawMessage(`"18:30"`)})
	if !errors.Is(err, ErrChangeRefused) {
		t.Fatalf("withAnswer = %v, want ErrChangeRefused: the taxi took effect", err)
	}
}

func TestOnlyTheStepsOwnOperationMakesItStarted(t *testing.T) {
	e, st := answerState(t, "c/ab12cd34/table", "m1", "r/ask/open")
	if _, err := e.withAnswer(st, "table", json.RawMessage(`{"party_size":4,"time":"19:00"}`), map[string]json.RawMessage{"taxi.time": json.RawMessage(`"18:30"`)}); err != nil {
		t.Fatalf("a planning call, a report and the table do not make the taxi started: %v", err)
	}
}

func TestAChangeThatCannotBeMadeRefusesTheWholeAnswer(t *testing.T) {
	for name, tc := range map[string]struct {
		changes map[string]string
		want    error
	}{
		"a step that does not exist":             {map[string]string{"ghost.time": `"18:30"`}, ErrChangeRefused},
		"a field the step does not have":         {map[string]string{"taxi.colour": `"red"`}, ErrChangeRefused},
		"a name without a step":                  {map[string]string{"time": `"18:30"`}, ErrChangeRefused},
		"a name with nothing after the step":     {map[string]string{"taxi.": `"18:30"`}, ErrChangeRefused},
		"a value outside the contract":           {map[string]string{"taxi.time": `"soon"`}, ErrAnswerInvalid},
		"a value of the wrong type":              {map[string]string{"table.time": `5`}, ErrAnswerInvalid},
		"a value that is too long":               {map[string]string{"table.time": `"20:1500"`}, ErrAnswerInvalid},
		"an open value is answered, not changed": {map[string]string{"table.party_size": `"5"`}, ErrChangeRefused},
	} {
		t.Run(name, func(t *testing.T) {
			e, st := answerState(t)
			changes := map[string]json.RawMessage{}
			for k, v := range tc.changes {
				changes[k] = json.RawMessage(v)
			}
			if _, err := e.withAnswer(st, "table", json.RawMessage(`{"party_size":4,"time":"19:00"}`), changes); !errors.Is(err, tc.want) {
				t.Fatalf("withAnswer = %v, want %v", err, tc.want)
			}
		})
	}
}

// Another step that still waits for its own values is answered by its own question, not by a change that comes with this one.
func TestAChangeToAnotherWaitingStepIsRefused(t *testing.T) {
	e, st := answerState(t)
	st.Plan.Steps[1].Open = []string{"time"}
	_, err := e.withAnswer(st, "table", json.RawMessage(`{"party_size":4,"time":"19:00"}`), map[string]json.RawMessage{"taxi.time": json.RawMessage(`"18:30"`)})
	if !errors.Is(err, ErrChangeRefused) {
		t.Fatalf("withAnswer = %v, want ErrChangeRefused", err)
	}
}

// The person may change a value that is not open in a step that still waits for others, also when the answer is for another step: the step
// goes on waiting for what it waited for. A value that is open is answered by its question and not changed.
func TestAChangeToAWaitingStepKeepsItWaitingForItsOwnValues(t *testing.T) {
	e, st := answerState(t)
	st.Plan.Steps[1].Open = []string{"time"}
	// The taxi waits for its time; its other fields (none here) may change. Use the table: it is the answered step, so give another waiting step a
	// field that is not open.
	st.Plan.Steps[1].Input = json.RawMessage(`{"time":"19:00"}`)
	got, err := e.withAnswer(st, "table", json.RawMessage(`{"party_size":4,"time":"19:00"}`), nil)
	if err != nil || len(got.Steps[1].Open) != 1 {
		t.Fatalf("an answer for another step must not clear what this one waits for: %v, %v", err, got.Steps[1].Open)
	}
}

func TestAChangeToAnOpenValueOfAWaitingStepIsRefused(t *testing.T) {
	e, st := answerState(t)
	st.Plan.Steps[1].Open = []string{"time"}
	_, err := e.withAnswer(st, "table", json.RawMessage(`{"party_size":4,"time":"19:00"}`), map[string]json.RawMessage{"taxi.time": json.RawMessage(`"18:30"`)})
	if !errors.Is(err, ErrChangeRefused) {
		t.Fatalf("withAnswer = %v, want ErrChangeRefused: the open value is answered by its own question", err)
	}
}

func TestAnAnswerWithoutChangesIsTheAnswerAlone(t *testing.T) {
	e, st := answerState(t)
	got, err := e.withAnswer(st, "table", json.RawMessage(`{"party_size":4,"time":"19:00"}`), nil)
	if err != nil || string(got.Steps[1].Input) != `{"time":"19:00"}` || len(got.Steps[0].Open) != 0 {
		t.Fatalf("%v, %s", err, got.Steps[1].Input)
	}
}
