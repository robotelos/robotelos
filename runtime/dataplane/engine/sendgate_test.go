// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// Every reason the engine settles has a fixed text for the model, so a settlement never stops the run.
func TestEveryReasonOfASettledCallHasAText(t *testing.T) {
	for _, reason := range []string{steps.ReasonNeedsApproval, steps.ReasonUserToken, steps.ReasonReleaseInactive, steps.ReasonNotSent} {
		if refusalText[reason] == "" {
			t.Errorf("no text for %s", reason)
		}
	}
}

// A call settled after it was marked dispatching (attempt 1) but before its tools/call was sent is given to the
// model like a call settled at attempt 0. Only a refusal is reported as refused: a connection that could not be
// opened is an error the model is told about, not a refusal.
func TestACallSettledAfterItsMarkIsGivenToTheModel(t *testing.T) {
	notSent := sent(toolOp(t, "m1/t0", "c1", "echo", `{}`, `{"is_error":true,"text":"t"}`, steps.StateFailed))
	notSent.Error = steps.ReasonNotSent
	inactive := sent(toolOp(t, "m1/t1", "c2", "echo", `{}`, `{"is_error":true,"text":"t"}`, steps.StateFailed))
	inactive.Error = steps.ReasonReleaseInactive
	st := &runState{Ops: map[string]op{"m1/t0": notSent, "m1/t1": inactive}}
	after := settledBefore(st)
	if len(after) != 2 {
		t.Fatalf("settled before = %+v, want both calls", after)
	}
	got, err := toolResultsOf(st, after)
	if err != nil {
		t.Fatal(err)
	}
	want := []ToolResult{
		{CallID: "c1", Name: "echo", Input: json.RawMessage(`{}`), Step: 1, Index: 0, IsError: true, Text: "t"},
		{CallID: "c2", Name: "echo", Input: json.RawMessage(`{}`), Step: 1, Index: 1, IsError: true, Refused: true, Text: "t"},
	}
	if len(got) != 2 || !sameResult(got[0], want[0]) || !sameResult(got[1], want[1]) {
		t.Errorf("tool results %+v, want %+v", got, want)
	}
}

// The stored flags decide at send time; a row written without needs_approval fails closed.
func TestTheStoredSendFlagsDecide(t *testing.T) {
	f, tr := false, true
	for name, c := range map[string]struct {
		in   steps.ToolInput
		want string
	}{
		"omitted":        {steps.ToolInput{}, steps.ReasonNeedsApproval},
		"needs approval": {steps.ToolInput{NeedsApproval: &tr}, steps.ReasonNeedsApproval},
		"user token":     {steps.ToolInput{NeedsApproval: &f, ForwardsUserToken: true}, steps.ReasonUserToken},
		"may be sent":    {steps.ToolInput{NeedsApproval: &f}, ""},
	} {
		if got := c.in.MaySend(); got != c.want {
			t.Errorf("%s: MaySend = %q, want %q", name, got, c.want)
		}
	}
}
