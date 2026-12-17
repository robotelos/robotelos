// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/planning/behavior"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// What becomes of a step that waits on a repeat question (robotelos#56): an open question holds it, a yes lets it be decided again, and
// a no, a lapse or a close by the system fail it, never as a refusal. A row that is no repeat question tells the step nothing.
func TestARepeatQuestionHoldsOrFailsItsStep(t *testing.T) {
	plan := &taskplanner.Plan{Steps: []taskplanner.Step{{Key: "book", Capability: "table.book", Input: json.RawMessage(`{"party_size":"2"}`)}}}
	fingerprint := taskplanner.ApprovalFingerprint(*plan, plan.Steps[0])
	for name, c := range map[string]struct {
		status, resolution string
		repeat             bool
		want               behavior.Outcome
		decided            bool
	}{
		"open":                 {status: waitOpen, repeat: true, want: behavior.Started, decided: true},
		"yes":                  {status: waitResolved, resolution: "APPROVED", repeat: true},
		"no":                   {status: waitResolved, resolution: "REJECTED", repeat: true, want: behavior.Failed, decided: true},
		"lapsed":               {status: waitExpired, repeat: true, want: behavior.Failed, decided: true},
		"cancelled":            {status: waitCancelled, repeat: true, want: behavior.Failed, decided: true},
		"an ordinary question": {status: waitResolved, resolution: "REJECTED"},
	} {
		t.Run(name, func(t *testing.T) {
			st := &runState{Plan: plan, Ops: map[string]op{}, Approvals: map[string]approvalRow{"await:book": {
				ID: "wait_1", NodeKey: "await:book", Status: c.status, Resolution: c.resolution, Fingerprint: fingerprint,
				ExpiresAt: time.Now().Add(time.Hour), Asked: 1, Repeat: c.repeat,
			}}}
			out := map[string]behavior.Outcome{}
			repeatOutcomes(st, behavior.Lower(*plan), out)
			got, decided := out["cap:book"]
			if decided != c.decided || got != c.want {
				t.Errorf("outcome %q (set %v), want %q (set %v)", got, decided, c.want, c.decided)
			}
		})
	}
}
