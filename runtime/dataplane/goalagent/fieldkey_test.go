// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// Two goals of one conversation can ask for the same field of a step with the same name (a table for two parties, each "reserve.party_size").
// The name the interpreter copies must tell them apart, or one answer fills both.
func TestTwoGoalsThatAskTheSameFieldOfTheSameStepAreToldApart(t *testing.T) {
	ask := taskplanner.Ask{Field: "party_size"}
	g1 := engine.Obligation{ID: "w1", Ref: "g1", Task: "reserve", Asks: []taskplanner.Ask{ask}}
	g2 := engine.Obligation{ID: "w2", Ref: "g2", Task: "reserve", Asks: []taskplanner.Ask{ask}}
	key := fieldKey([]engine.Obligation{g1, g2})
	if a, b := key(g1, ask), key(g2, ask); a == b || a != "g1.reserve.party_size" || b != "g2.reserve.party_size" {
		t.Errorf("the same step and field of two goals: %q and %q", a, b)
	}
	// One goal alone keeps the plain name; two steps of one goal keep the old "step.field".
	if got := fieldKey([]engine.Obligation{g1})(g1, ask); got != "party_size" {
		t.Errorf("one question: %q", got)
	}
	g1b := engine.Obligation{ID: "w3", Ref: "g1", Task: "taxi", Asks: []taskplanner.Ask{ask}}
	k := fieldKey([]engine.Obligation{g1, g1b})
	if k(g1, ask) != "reserve.party_size" || k(g1b, ask) != "taxi.party_size" {
		t.Errorf("two steps of one goal: %q %q", k(g1, ask), k(g1b, ask))
	}
}
