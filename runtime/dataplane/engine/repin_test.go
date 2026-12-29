// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

func walkAt(t *testing.T, capability, version, input string) taskplanner.Plan {
	t.Helper()
	p, err := taskplanner.Compile(taskplanner.Proposal{Steps: []taskplanner.ProposedStep{
		{Key: "walk", Capability: capability, Input: json.RawMessage(input)},
	}}, map[string]string{capability: version})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// A revision pins anew. What the Operation of a kept step says decides whether the step keeps its name, so that it is not sent again,
// or whether that Operation is cancelled, so that it is never sent with the old details.
func TestWhichStepKeepsItsOperationWhenItIsPinnedAnew(t *testing.T) {
	const to = `{"to":"here"}`
	before := walkAt(t, "route.walk", "1", to)
	old := opKeyFor(&before, "cap:walk")
	for name, tc := range map[string]struct {
		op                *op
		capability, input string
		carried, unsent   bool
	}{
		"succeeded":         {op: &op{State: "SUCCEEDED", Attempt: 1}, carried: true},
		"in flight":         {op: &op{State: "DISPATCHING", Attempt: 1}, carried: true},
		"unknown":           {op: &op{State: "UNKNOWN", Attempt: 1}, carried: true},
		"authorized, tried": {op: &op{State: "AUTHORIZED", Attempt: 1}, carried: true},
		"sent and refused":  {op: &op{State: "FAILED", Attempt: 1}, carried: true},
		"never sent":        {op: &op{State: "AUTHORIZED"}, unsent: true},
		"cancelled":         {op: &op{State: "CANCELLED"}},
		"no operation":      {},
		"changed input":     {op: &op{State: "SUCCEEDED", Attempt: 1}, input: `{"to":"there"}`},
		"other capability":  {op: &op{State: "SUCCEEDED", Attempt: 1}, capability: "route.drive"},
	} {
		t.Run(name, func(t *testing.T) {
			capability, input := "route.walk", to
			if tc.capability != "" {
				capability = tc.capability
			}
			if tc.input != "" {
				input = tc.input
			}
			now := walkAt(t, capability, "2", input)
			st := &runState{Plan: &before, Ops: map[string]op{}}
			if tc.op != nil {
				st.Ops[old] = *tc.op
			}
			got, unsent, err := carryOpKeys(st, now, nil)
			if err != nil {
				t.Fatal(err)
			}
			want := opKeyFor(&now, "cap:walk")
			if tc.carried {
				want = old
			}
			if k := opKeyFor(&got, "cap:walk"); k != want {
				t.Errorf("the step is named %s, want %s", k, want)
			}
			if tc.unsent != slices.Equal(unsent, []string{old}) || !tc.unsent && len(unsent) != 0 {
				t.Errorf("to be cancelled: %v", unsent)
			}
			if err := got.Verify(); err != nil {
				t.Error(err)
			}
		})
	}
}

// A new plan is compiled without the name that was carried, so every revision carries it again.
func TestACarriedNameLastsThroughASecondRevision(t *testing.T) {
	const to = `{"to":"here"}`
	first := walkAt(t, "route.walk", "1", to)
	old := opKeyFor(&first, "cap:walk")
	st := &runState{Plan: &first, Ops: map[string]op{old: {State: "SUCCEEDED", Attempt: 1}}}
	for _, version := range []string{"2", "3"} {
		next, unsent, err := carryOpKeys(st, walkAt(t, "route.walk", version, to), nil)
		if err != nil {
			t.Fatal(err)
		}
		if k := opKeyFor(&next, "cap:walk"); k != old || len(unsent) != 0 {
			t.Fatalf("version %s: named %s, want %s; to be cancelled: %v", version, k, old, unsent)
		}
		st.Plan = &next
	}
}
