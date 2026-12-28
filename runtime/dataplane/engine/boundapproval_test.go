// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// A yes to a step that takes values from an earlier step is for those values: when the earlier step records others, or none yet, the
// approval no longer speaks for the step, and the Operation it lets be sent keeps its name.
func TestAYesIsForTheValuesBoundIntoTheStep(t *testing.T) {
	plan := &taskplanner.Plan{Steps: []taskplanner.Step{
		{Key: "answer", Capability: "y.offer", Input: json.RawMessage(`{"who":"a"}`)},
		{
			Key: "keep", Capability: "y.keep", Input: json.RawMessage(`{}`), DependsOn: []string{"answer"}, Approval: true,
			Bindings: map[string]taskplanner.Binding{"at": {Step: "answer", Output: "at"}},
		},
	}}
	st := &runState{ID: "run_1", Plan: plan, Ops: map[string]op{}}
	keep := plan.Steps[1]
	unbound := approvalFingerprint(st, keep)
	if !strings.HasSuffix(unbound, "+unbound") {
		t.Errorf("before the offer is recorded: %s", unbound)
	}
	record := func(at string) {
		st.Ops[opKeyFor(plan, "cap:answer")] = op{State: steps.StateSucceeded, Result: json.RawMessage(`{"at":"` + at + `"}`)}
	}
	record("2027-01-12T10:00:00")
	ten := approvalFingerprint(st, keep)
	record("2027-01-12T14:00:00")
	two := approvalFingerprint(st, keep)
	if ten == two || ten == unbound || !strings.HasPrefix(ten, taskplanner.ApprovalFingerprint(*plan, keep)+"+bound:") {
		t.Errorf("fingerprints %s, %s, %s: another bound time is another question", unbound, ten, two)
	}
	a := approvalRow{NodeKey: "await:keep", Fingerprint: ten}
	if a.authorizedOpKey() != opKeyFor(plan, "cap:keep") {
		t.Errorf("the yes lets %s be sent, the step is %s", a.authorizedOpKey(), opKeyFor(plan, "cap:keep"))
	}
	if got := approvalFingerprint(st, plan.Steps[0]); got != taskplanner.ApprovalFingerprint(*plan, plan.Steps[0]) {
		t.Errorf("a step without bindings: %s", got)
	}
}
