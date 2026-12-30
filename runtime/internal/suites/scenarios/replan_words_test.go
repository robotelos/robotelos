//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// The words of a goal follow a change that the person made (robotelos/robotelos#1013): who asks how the work goes is told what they last
// asked for, not what they asked for first.

func (w *world) objective() string {
	w.t.Helper()
	views, err := engine.GoalViews(w.ctx, w.appDB(), alice.Account, w.str(`SELECT conversation_id FROM robotelos_engine_runs LIMIT 1`), alice.ID, engine.Owner{})
	if err != nil || len(views) != 1 {
		w.t.Fatalf("one goal is shown: %v, %+v", err, views)
	}
	return views[0].Objective
}

func TestTheWordsOfAGoalFollowAChangeOfThePerson(t *testing.T) {
	w, _, _ := replanWorld(t, JustATaxi, TableLater)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askToGo, "yes or no")
	w.eventually("the approval of the taxi to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	if got := w.objective(); got != "Get to the restaurant" {
		t.Fatalf("the goal before the change: %q", got)
	}
	if err := w.amend(moveTable, "evt_later"); err != nil {
		t.Fatal(err)
	}
	w.changeApplied()
	if got := w.objective(); !strings.Contains(got, "21:00") {
		t.Errorf("the goal is told as %q after the person changed it to a table at 21:00", got)
	}
	if got := w.str(`SELECT objective FROM robotelos_goals`); !strings.Contains(got, "21:00") {
		t.Errorf("the goal is stored as %q", got)
	}
}

// A change that is refused changes no word of the goal.
func TestARefusedChangeLeavesTheWordsOfTheGoal(t *testing.T) {
	w, _, _ := replanWorld(t, JustATaxi, `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table at 21:00"},"steps":[{"key":"later","capability":"no.such","input":{}}]}`)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askToGo, "yes or no")
	w.eventually("the approval of the taxi to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	if err := w.amend(moveTable, "evt_later"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the change to be refused", func() bool {
		return w.str(`SELECT coalesce(max(status), '') FROM robotelos_engine_commands WHERE kind = 'REPLAN'`) == "REJECTED"
	})
	if got := w.objective(); got != "Get to the restaurant" {
		t.Errorf("the goal is told as %q after a change that was refused", got)
	}
}
