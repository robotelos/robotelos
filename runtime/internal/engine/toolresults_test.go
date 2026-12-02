// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/steps"
)

func toolOp(t *testing.T, key, callID, name, result string, state steps.OpState) op {
	t.Helper()
	in, err := json.Marshal(steps.ToolInput{Tool: steps.ToolPin{Kind: steps.ToolKindMCP, Name: name}, CallID: callID})
	if err != nil {
		t.Fatal(err)
	}
	return op{Key: key, Capability: steps.ToolKindMCP, Input: in, Result: json.RawMessage(result), State: state}
}

func TestToolResultsAreReadFromTheSettledToolCallsOnly(t *testing.T) {
	st := &runState{Ops: map[string]op{
		"m1":    {Key: "m1", Capability: steps.CapModelStep, State: steps.StateSucceeded, Result: json.RawMessage(`{"text":"x"}`)},
		"m1/t0": toolOp(t, "m1/t0", "c1", "echo", `{"text":"pong"}`, steps.StateSucceeded),
		"m1/t1": toolOp(t, "m1/t1", "c2", "add", `{"is_error":true,"text":"bad"}`, steps.StateSucceeded),
		"m1/t2": toolOp(t, "m1/t2", "c3", "late", `{"text":"x"}`, steps.StateFailed),
	}}
	after := []settled{{OpKey: "m1"}, {OpKey: "m1/t0"}, {OpKey: "m1/t1"}, {OpKey: "m1/t2"}, {OpKey: "gone"}}

	got, err := toolResultsOf(st, after)
	if err != nil {
		t.Fatal(err)
	}
	want := []ToolResult{{CallID: "c1", Name: "echo", Text: "pong"}, {CallID: "c2", Name: "add", IsError: true, Text: "bad"}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("tool results %+v, want %+v", got, want)
	}
}

func TestToolResultsRefuseAResultThatIsNotAToolOutput(t *testing.T) {
	st := &runState{Ops: map[string]op{"m1/t0": toolOp(t, "m1/t0", "c1", "echo", `"plain"`, steps.StateSucceeded)}}
	if _, err := toolResultsOf(st, []settled{{OpKey: "m1/t0"}}); err == nil {
		t.Error("a result that is no tool output was accepted")
	}
}
