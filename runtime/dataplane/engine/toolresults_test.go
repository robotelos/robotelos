// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/steps"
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
	return a.CallID == b.CallID && a.Name == b.Name && string(a.Input) == string(b.Input) && a.Step == b.Step && a.Index == b.Index && a.IsError == b.IsError && a.Refused == b.Refused && a.Text == b.Text
}

func TestToolResultsAreReadFromTheSettledToolCallsOnly(t *testing.T) {
	st := &runState{Ops: map[string]op{
		"m1":    {Key: "m1", Capability: steps.CapModelStep, State: steps.StateSucceeded, Result: json.RawMessage(`{"text":"x"}`)},
		"m1/t0": toolOp(t, "m1/t0", "c1", "echo", `{"a":1}`, `{"text":"pong"}`, steps.StateSucceeded),
		"m1/t1": toolOp(t, "m1/t1", "c2", "add", `{"b":2}`, `{"is_error":true,"text":"bad"}`, steps.StateSucceeded),
		"m1/t2": sent(toolOp(t, "m1/t2", "c3", "late", `{}`, `{"text":"x"}`, steps.StateFailed)),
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

// sent marks an Operation as one that was sent at least once.
func sent(o op) op {
	o.Attempt = 1
	return o
}

// refusedOp is a call that was never sent: FAILED at attempt 0, with the stored output of the refusal.
func refusedOp(t *testing.T, key, callID, name, args string) op {
	t.Helper()
	o := toolOp(t, key, callID, name, args, `{"is_error":true,"text":"this tool is not available"}`, steps.StateFailed)
	o.Error = steps.ReasonNotLinked
	return o
}

func TestAToolCallThatWasNeverSentIsGivenToTheModelAsARefusedError(t *testing.T) {
	st := &runState{Ops: map[string]op{
		"m1/t0": refusedOp(t, "m1/t0", "c1", "drop", `{"x":1}`),
		"m1/t1": sent(toolOp(t, "m1/t1", "c2", "add", `{}`, `{"text":"5"}`, steps.StateSucceeded)),
		// Failed after it was sent: the model is not told, as before.
		"m1/t2": sent(toolOp(t, "m1/t2", "c3", "late", `{}`, `{"text":"x"}`, steps.StateFailed)),
		// Failed and never sent, but without a stored result: nothing was recorded to tell.
		"m1/t3": toolOp(t, "m1/t3", "c4", "none", `{}`, ``, steps.StateFailed),
	}}
	after := []settled{{OpKey: "m1/t0"}, {OpKey: "m1/t1"}, {OpKey: "m1/t2"}, {OpKey: "m1/t3"}}
	got, err := toolResultsOf(st, after)
	if err != nil {
		t.Fatal(err)
	}
	want := []ToolResult{
		{CallID: "c1", Name: "drop", Input: json.RawMessage(`{"x":1}`), Step: 1, Index: 0, IsError: true, Refused: true, Text: "this tool is not available"},
		{CallID: "c2", Name: "add", Input: json.RawMessage(`{}`), Step: 1, Index: 1, Text: "5"},
	}
	if len(got) != len(want) || !sameResult(got[0], want[0]) || !sameResult(got[1], want[1]) {
		t.Errorf("tool results %+v, want %+v", got, want)
	}
}

func TestRefusedAndSucceededToolResultsShareOneNumericOrder(t *testing.T) {
	st := &runState{Ops: map[string]op{}}
	var after []settled
	for k := 12; k >= 1; k-- {
		for i := 1; i >= 0; i-- {
			key := steps.ToolKey(k, i)
			if (k+i)%2 == 0 {
				st.Ops[key] = refusedOp(t, key, fmt.Sprintf("c%d-%d", k, i), "drop", `{}`)
			} else {
				st.Ops[key] = sent(toolOp(t, key, fmt.Sprintf("c%d-%d", k, i), "echo", `{}`, `{"text":"r"}`, steps.StateSucceeded))
			}
			after = append(after, settled{OpKey: key})
		}
	}
	got, err := toolResultsOf(st, after)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 24 {
		t.Fatalf("%d results, want 24", len(got))
	}
	for n, r := range got {
		if wantK, wantI := n/2+1, n%2; r.Step != wantK || r.Index != wantI {
			t.Fatalf("result %d is m%d/t%d, want m%d/t%d", n, r.Step, r.Index, wantK, wantI)
		}
		if r.Refused != ((r.Step+r.Index)%2 == 0) || (r.Refused && !r.IsError) {
			t.Fatalf("m%d/t%d: refused %v is error %v", r.Step, r.Index, r.Refused, r.IsError)
		}
	}
}

func TestTheDigestChainOfAModelStepIncludesTheCallsThatWereNeverSent(t *testing.T) {
	refused := refusedOp(t, "m1/t0", "c1", "drop", `{}`)
	refused.ResultDigest = "sha256:refused"
	late := sent(toolOp(t, "m1/t1", "c2", "late", `{}`, `{"text":"x"}`, steps.StateFailed))
	late.ResultDigest = "sha256:late"
	unsettled := toolOp(t, "m1/t2", "c3", "none", `{}`, ``, steps.StateFailed)
	ok := sent(toolOp(t, "m1/t3", "c4", "add", `{}`, `{"text":"5"}`, steps.StateSucceeded))
	ok.ResultDigest = "sha256:ok"
	st := &runState{Ops: map[string]op{"m1/t0": refused, "m1/t1": late, "m1/t2": unsettled, "m1/t3": ok}}
	got := settledBefore(st)
	want := []settled{{OpKey: "m1/t0", ResultDigest: "sha256:refused"}, {OpKey: "m1/t3", ResultDigest: "sha256:ok"}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("settledBefore = %+v, want %+v", got, want)
	}
}
