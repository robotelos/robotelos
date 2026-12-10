// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"slices"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
)

// A run that stopped revisable is a candidate for a change of the plan as the engine's filter is, so that one active run and one
// revisable run make a choice, not a silent pick; every other paused run is a candidate for a stop only (robotelos/robotelos#293).
func TestARevisableRunIsACandidateForAChangeAndAStop(t *testing.T) {
	active := engine.WorkItem{Status: "ACTIVE", Planned: true}
	revisable := engine.WorkItem{Status: "PAUSED", Planned: true, Revisable: true}
	operator := engine.WorkItem{Status: "PAUSED", Planned: true}
	for _, c := range []struct {
		name string
		act  string
		item engine.WorkItem
		want bool
	}{
		{"amend active", interaction.ActAmendWork, active, true},
		{"amend revisable", interaction.ActAmendWork, revisable, true},
		{"amend operator-paused", interaction.ActAmendWork, operator, false},
		{"cancel revisable", interaction.ActCancelWork, revisable, true},
		{"cancel operator-paused", interaction.ActCancelWork, operator, true},
		{"suspend revisable", interaction.ActSuspendWork, revisable, false},
		{"resume revisable", interaction.ActResumeWork, revisable, false},
	} {
		if got := candidateFor(c.act, c.item); got != c.want {
			t.Errorf("%s: candidateFor = %v, want %v", c.name, got, c.want)
		}
	}
}

// Revisable work is shown to the interpreter as open work, not as stopped work: the person's change of it is an amendment.
func TestRevisableWorkIsNotStoppedWork(t *testing.T) {
	items := []engine.WorkItem{
		{Objective: "A table", Status: "PAUSED", Planned: true, Revisable: true},
		{Objective: "A taxi", Status: "PAUSED", Planned: true},
		{Objective: "A walk", Status: "ACTIVE", Planned: true},
	}
	if got := stoppedOf(items); !slices.Equal(got, []string{"A taxi"}) {
		t.Errorf("stopped = %v, want [A taxi]", got)
	}
}
