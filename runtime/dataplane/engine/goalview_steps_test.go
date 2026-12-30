// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"slices"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// A request that is answered later is still to come while it is read, and done once the last reading has its result, also while a step
// that does not depend on it goes on (robotelos/robotelos#594).
func TestAStepAnsweredLaterIsStillToComeWhileItIsRead(t *testing.T) {
	plan := &taskplanner.Plan{Steps: []taskplanner.Step{{Key: "flight"}, {Key: "hotel"}}}
	op := opKeyFor(plan, "cap:flight")
	for name, c := range map[string]struct {
		reading steps.OpState
		done    bool
	}{
		"under way": {steps.StateAuthorized, false},
		"sent":      {steps.StateDispatching, false},
		"confirmed": {steps.StateSucceeded, true},
	} {
		r := &goalRun{id: "run_1", plan: plan, ops: map[string]steps.OpState{op: steps.StateSucceeded, cycleKey(op+readSuffix, 1): c.reading}}
		var v GoalView
		r.steps(&v)
		if got := slices.Contains(v.Done, "flight"); got != c.done || slices.Contains(v.Left, "flight") == c.done {
			t.Errorf("%s: done %v, left %v", name, v.Done, v.Left)
		}
	}
}
