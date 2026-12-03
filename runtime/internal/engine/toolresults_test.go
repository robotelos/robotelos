// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/steps"
)

func toolOp(t *testing.T, key, callID, name, args, result string, state steps.OpState) op {
	t.Helper()
	in, err := json.Marshal(steps.ToolInput{Tool: steps.ToolPin{Kind: steps.ToolKindMCP, Name: name}, CallID: callID, Arguments: json.RawMessage(args)})
	if err != nil {
		t.Fatal(err)
	}
	return op{Key: key, Capability: steps.ToolKindMCP, Input: in, Result: json.RawMessage(result), State: state}
}

func sameResult(a, b ToolResult) bool {
	return a.CallID == b.CallID && a.Name == b.Name && string(a.Input) == string(b.Input) && a.Step == b.Step && a.Index == b.Index && a.IsError == b.IsError && a.Text == b.Text
}

func TestToolResultsAreReadFromTheSettledToolCallsOnly(t *testing.T) {
	st := &runState{Ops: map[string]op{
		"m1":    {Key: "m1", Capability: steps.CapModelStep, State: steps.StateSucceeded, Result: json.RawMessage(`{"text":"x"}`)},
		"m1/t0": toolOp(t, "m1/t0", "c1", "echo", `{"a":1}`, `{"text":"pong"}`, steps.StateSucceeded),
		"m1/t1": toolOp(t, "m1/t1", "c2", "add", `{"b":2}`, `{"is_error":true,"text":"bad"}`, steps.StateSucceeded),
		"m1/t2": toolOp(t, "m1/t2", "c3", "late", `{}`, `{"text":"x"}`, steps.StateFailed),
	}}
	after := []settled{{OpKey: "m1"}, {OpKey: "m1/t0"}, {OpKey: "m1/t1"}, {OpKey: "m1/t2"}, {OpKey: "gone"}}

	got, err := toolResultsOf(st, after)
	if err != nil {
		t.Fatal(err)
	}
	want := []ToolResult{
		{CallID: "c1", Name: "echo", Input: json.RawMessage(`{"a":1}`), Step: 1, Index: 0, Text: "pong"},
		{CallID: "c2", Name: "add", Input: json.RawMessage(`{"b":2}`), Step: 1, Index: 1, IsError: true, Text: "bad"},
	}
	if len(got) != len(want) || !sameResult(got[0], want[0]) || !sameResult(got[1], want[1]) {
		t.Errorf("tool results %+v, want %+v", got, want)
	}
}

// The keys are ordered by their numbers: as strings, m10 sorts before m2.
func TestToolResultsAreOrderedByTheNumbersOfTheirKeys(t *testing.T) {
	st := &runState{Ops: map[string]op{}}
	var after []settled
	for k := 12; k >= 1; k-- { // the order of the list must not matter
		for i := 11; i >= 0; i-- {
			if i > 2 && k != 1 {
				continue
			}
			key := steps.ToolKey(k, i)
			st.Ops[key] = toolOp(t, key, fmt.Sprintf("c%d-%d", k, i), "echo", fmt.Sprintf(`{"k":%d,"i":%d}`, k, i), `{"text":"r"}`, steps.StateSucceeded)
			after = append(after, settled{OpKey: key})
		}
	}
	got, err := toolResultsOf(st, after)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(st.Ops) {
		t.Fatalf("%d results, want %d", len(got), len(st.Ops))
	}
	for n := 1; n < len(got); n++ {
		a, b := got[n-1], got[n]
		if a.Step > b.Step || (a.Step == b.Step && a.Index >= b.Index) {
			t.Fatalf("result %d (m%d/t%d) is before result %d (m%d/t%d)", n-1, a.Step, a.Index, n, b.Step, b.Index)
		}
	}
	if last := got[len(got)-1]; last.Step != 12 || last.CallID != "c12-2" || string(last.Input) != `{"k":12,"i":2}` {
		t.Errorf("last result %+v", last)
	}
}

func TestToolResultsRefuseAResultThatIsNotAToolOutput(t *testing.T) {
	st := &runState{Ops: map[string]op{"m1/t0": toolOp(t, "m1/t0", "c1", "echo", `{}`, `"plain"`, steps.StateSucceeded)}}
	if _, err := toolResultsOf(st, []settled{{OpKey: "m1/t0"}}); err == nil {
		t.Error("a result that is no tool output was accepted")
	}
}

func TestToolResultsRefuseAToolCallWithAKeyThatIsNoToolKey(t *testing.T) {
	st := &runState{Ops: map[string]op{"x/t0": toolOp(t, "x/t0", "c1", "echo", `{}`, `{"text":"r"}`, steps.StateSucceeded)}}
	if _, err := toolResultsOf(st, []settled{{OpKey: "x/t0"}}); err == nil {
		t.Error("a tool call with an unreadable key was accepted")
	}
}
