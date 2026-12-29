// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// The done and progress facts carry the dates and times that finished steps were sent with, and nothing else of their input.
func TestOnlyTheDatesOfFinishedStepsAreSaid(t *testing.T) {
	prop := func(format string) map[string]any { return map[string]any{"type": "string", "format": format} }
	cat, err := taskplanner.NewRegistry(
		taskplanner.CapabilityDef{
			ID: "test.table", Version: "1", Description: "x", Kind: taskplanner.KindAction, Approval: taskplanner.AskUnattended, Outputs: []string{"status"},
			Outcome: &taskplanner.Outcome{Field: "status", Op: "exists"},
			InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{
				"date": prop("date"), "time": prop("local-time"), "name": map[string]any{"type": "string"},
			}},
		},
		taskplanner.CapabilityDef{
			ID: "test.ride", Version: "1", Description: "x", Kind: taskplanner.KindAction, Approval: taskplanner.AskUnattended, Outputs: []string{"status"},
			Outcome: &taskplanner.Outcome{Field: "status", Op: "exists"},
			InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{
				"at": prop("local-date-time"), "pickup": prop("local-time"),
			}},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	e := &Engine{cfg: Config{Catalog: cat}}
	plan := &taskplanner.Plan{Steps: []taskplanner.Step{
		{Key: "table", Capability: "test.table", Input: json.RawMessage(`{"date":"2026-11-27","time":"19:00","name":"Ada"}`)},
		{Key: "ride", Capability: "test.ride", Input: json.RawMessage(`{"at":"2026-11-27T18:30:00","pickup":"18:30"}`)},
		{Key: "later", Capability: "test.ride", Input: json.RawMessage(`{"at":"2026-11-28T10:00:00"}`)},
	}}
	st := &runState{Plan: plan, Ops: map[string]op{}}
	for key, state := range map[string]string{"table": "SUCCEEDED", "ride": "SUCCEEDED", "later": "FAILED"} {
		k := opKeyFor(plan, "cap:"+key)
		var input json.RawMessage
		for _, s := range plan.Steps {
			if s.Key == key {
				input = s.Input
			}
		}
		st.Ops[k] = op{Key: k, State: steps.OpState(state), Input: input}
	}
	got, err := json.Marshal(e.saidDates(st, plan.Steps))
	if err != nil {
		t.Fatal(err)
	}
	// A time without a date beside it says no moment, and is left out.
	if want := `[{"date":"2026-11-27","time":"19:00"},{"at":"2026-11-27T18:30:00"}]`; string(got) != want {
		t.Errorf("said %s, want %s", got, want)
	}
	if got := e.saidDates(st, plan.Steps[2:]); len(got) != 0 {
		t.Errorf("a step that did not finish is said: %v", got)
	}
}
