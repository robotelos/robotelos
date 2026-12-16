// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/planning/behavior"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// Only a question the system closed, for other details or by a change of the work, lets the step be asked again. A no and a lapse stay.
func TestWhichApprovalNoLongerSpeaksForItsStep(t *testing.T) {
	for _, tc := range []struct {
		status, resolution, fingerprint string
		absent                          bool
	}{
		{"CANCELLED", resolutionPlanChanged, "now", true},
		{"CANCELLED", "", "before", true},
		{"CANCELLED", "", "now", false},
		{"SUPERSEDED", "APPROVED", "before", true},
		{"SUPERSEDED", "another approval was asked", "now", false},
		{"RESOLVED", "REJECTED", "now", false},
		{"RESOLVED", "REJECTED", "before", false},
		{"EXPIRED", "", "now", false},
		{"EXPIRED", "", "before", false},
		{"OPEN", "", "before", false},
		{"RESOLVED", "APPROVED", "before", false}, // settleApprovals closes it first
	} {
		a := approvalRow{Status: tc.status, Resolution: tc.resolution, Fingerprint: tc.fingerprint}
		if got := a.absent("now"); got != tc.absent {
			t.Errorf("%s/%q for %s: absent = %t", tc.status, tc.resolution, tc.fingerprint, got)
		}
	}
}

func TestEachQuestionOfAStepHasItsOwnNames(t *testing.T) {
	if approvalWaitID("run", "await:remind", 0) == approvalWaitID("run", "await:remind", 1) {
		t.Error("the second question reuses the id of the first")
	}
	if approvalReportKey("remind", 0) != "r/approval/remind" || approvalReportKey("remind", 1) != "r/approval/remind/1" {
		t.Errorf("%s, %s", approvalReportKey("remind", 0), approvalReportKey("remind", 1))
	}
}

// The open approval names the event id of the question that opened it: the id the report Operation of that question posts with, so
// that what the person heard of it can be looked up (robotelos/robotelos#522). A wait id that is not the one of that question, or a node
// that is no step, names none: such a question cannot be shown heard.
func TestTheOpenApprovalNamesTheEventOfItsQuestion(t *testing.T) {
	e := &Engine{}
	st := &runState{ID: "run_1", Conversation: "conv_1", Request: Request{AgentID: "agent_1"}}
	posted := func(n int) string {
		t.Helper()
		in, err := e.reportInput(st, approvalReportKey("ride", n), "words", "approval.requested", map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		var data struct {
			EventID string `json:"event_id"`
		}
		if err := json.Unmarshal(in, &data); err != nil || data.EventID == "" {
			t.Fatalf("the report input names no event id: %s (%v)", in, err)
		}
		return data.EventID
	}
	first := questionEventID("run_1", approvalWaitID("run_1", "await:ride", 0), "await:ride", 0)
	again := questionEventID("run_1", approvalWaitID("run_1", "await:ride", 1), "await:ride", 1)
	if first == "" || first != posted(0) {
		t.Errorf("the first question is %q, the report posts %q", first, posted(0))
	}
	if again == "" || again != posted(1) || again == first {
		t.Errorf("the question asked again is %q (first %q), the report posts %q", again, first, posted(1))
	}
	for name, got := range map[string]string{
		"another wait id":       questionEventID("run_1", approvalWaitID("run_1", "await:ride", 1), "await:ride", 0),
		"another run":           questionEventID("run_2", approvalWaitID("run_1", "await:ride", 0), "await:ride", 0),
		"no await prefix":       questionEventID("run_1", approvalWaitID("run_1", "ride", 0), "ride", 0),
		"an empty step":         questionEventID("run_1", approvalWaitID("run_1", "await:", 0), "await:", 0),
		"a negative ask number": questionEventID("run_1", approvalWaitID("run_1", "await:ride", 0), "await:ride", -1),
	} {
		if got != "" {
			t.Errorf("%s: names %q, want none", name, got)
		}
	}
}

// rideAt is a plan of one step that needs a yes, pinned to a version of its capability.
func rideAt(t *testing.T, version string) *taskplanner.Plan {
	t.Helper()
	p, err := taskplanner.Compile(taskplanner.Proposal{Steps: []taskplanner.ProposedStep{
		{Key: "ride", Capability: "taxi.book", Input: json.RawMessage(`{"time":"18:30"}`)},
	}}, map[string]string{"taxi.book": version})
	if err != nil {
		t.Fatal(err)
	}
	p.Steps[0].Approval = true
	return &p
}

// A revision may pin another version of the capability of a step that was approved, so the step has another fingerprint. The one
// operation the old yes authorized says whether the step may be asked again: only if it is missing or did nothing.
func TestAnApprovedStepThatWasSentIsNotAskedAgainAfterANewPin(t *testing.T) {
	before, now := rideAt(t, "1"), rideAt(t, "2")
	own, other := opKeyFor(before, "cap:ride"), opKeyFor(now, "cap:ride")
	for name, tc := range map[string]struct {
		ops    map[string]op
		absent bool
	}{
		"succeeded":                     {map[string]op{own: {State: "SUCCEEDED", Attempt: 1}}, false},
		"in flight":                     {map[string]op{own: {State: "DISPATCHING", Attempt: 1}}, false},
		"unknown":                       {map[string]op{own: {State: "UNKNOWN", Attempt: 1}}, false},
		"authorized, tried":             {map[string]op{own: {State: "AUTHORIZED", Attempt: 1}}, false},
		"sent and refused":              {map[string]op{own: {State: "FAILED", Attempt: 1}}, true},
		"never sent":                    {map[string]op{own: {State: "AUTHORIZED"}}, true},
		"cancelled":                     {map[string]op{own: {State: "CANCELLED"}}, true},
		"no operation":                  {nil, true},
		"the operation of another step": {map[string]op{other: {State: "SUCCEEDED", Attempt: 1}}, true},
	} {
		t.Run(name, func(t *testing.T) {
			st := &runState{Plan: now, Ops: tc.ops, Approvals: map[string]approvalRow{"await:ride": {
				NodeKey: "await:ride", Status: "SUPERSEDED", Resolution: "APPROVED", Fingerprint: taskplanner.ApprovalFingerprint(*before, before.Steps[0]),
			}}}
			out := map[string]behavior.Outcome{}
			approvalOutcomes(st, behavior.Lower(*now), out)
			got, seen := out["await:ride"]
			if tc.absent && seen {
				t.Errorf("the step is to be asked again, the tree is told %v", got)
			}
			if !tc.absent && (!seen || got != behavior.Failed) {
				t.Errorf("the run is to stop, the tree is told %v (told: %t)", got, seen)
			}
		})
	}
}
