//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

const goneWords = "cancelled what I had arranged"

func (w *world) toldOnceThatItIsGone() {
	w.t.Helper()
	w.eventually("the person to be told", func() bool { return w.saidTimes(nil, goneWords) == 1 })
}

// A booking that its provider cancels after it was made and before the goal is achieved is not lost (robotelos/robotelos#1006): the table is
// booked, the taxi still waits for the person's yes, and the restaurant reports the table cancelled. The report is kept, and the goal is
// not told as achieved on a table that is gone.
func TestACancelBetweenTheBookingAndTheEndOfTheGoalIsNotLost(t *testing.T) {
	w, _, _ := replanWorld(t, TableThenTaxi)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askToGo, "yes or no")
	w.eventually("the approval of the taxi to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	if n, _ := w.rest.Counts(); n != 1 {
		t.Fatalf("the table was reserved: %d", n)
	}
	if got := w.observe(cancelled("booking/R-1", 1)); !got.Applied || got.Followed != 0 {
		t.Fatalf("the cancellation of a table that is booked: %+v, want it kept and no successor", got)
	}
	w.toldOnceThatItIsGone()
	// The same delivery again tells nothing more, and no table or taxi is booked because of it.
	w.observe(cancelled("booking/R-1", 1))
	time.Sleep(500 * time.Millisecond)
	if n := w.saidTimes(nil, goneWords); n != 1 {
		t.Errorf("the person was told %d times, want once", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED' OR follows_goal_id IS NOT NULL`); n != 0 {
		t.Errorf("%d goals are achieved or follow on a table that is gone", n)
	}
	if n, _ := w.rest.Counts(); n != 1 {
		t.Errorf("%d tables booked, want the first only", n)
	}
	if n, _ := w.taxi.Counts(); n != 0 {
		t.Errorf("the taxi to a table that is gone was booked %d times", n)
	}
	data := w.stopData()
	if effects, _ := data["effects"].([]any); data["reason"] != narrator.StopUndone || len(effects) != 0 {
		t.Errorf("the report of the stop: %v, want the reason and no table listed as done", data)
	}
	views, err := engine.GoalViews(w.ctx, w.appDB(), alice.Account, w.str(`SELECT conversation_id FROM robotelos_engine_runs LIMIT 1`), alice.ID, engine.Owner{})
	if err != nil || len(views) != 1 || views[0].State != engine.GoalEnded || views[0].Reason != narrator.StopUndone {
		t.Errorf("a person who asks is told why it ended, not that they stopped it: %+v %v", views, err)
	}
}

// A table that stayed after the person stopped the work is still watched: they are told when the restaurant cancels it, once, and nothing is
// booked.
func TestACancelOfABookingThatStayedAfterAStopIsTold(t *testing.T) {
	w, _, _ := replanWorld(t, TableThenTaxi)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askToGo, "yes or no")
	w.eventually("the approval of the taxi to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	account, conversation := w.ids()
	if _, err := engine.RequestAbandon(w.ctx, w.appDB(), engine.AbandonRequest{AccountID: account, ConversationID: conversation, TriggerEventID: "evt_stop", Reason: "forget it", By: w.starter()}); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run to be stopped", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	if got := w.observe(cancelled("booking/R-1", 1)); !got.Applied || got.Followed != 0 {
		t.Fatalf("the cancellation of the table that stayed: %+v", got)
	}
	w.toldOnceThatItIsGone()
	w.observe(cancelled("booking/R-1", 2))
	time.Sleep(500 * time.Millisecond)
	if n := w.saidTimes(nil, goneWords); n != 1 {
		t.Errorf("the person was told %d times, want once", n)
	}
	if n, _ := w.rest.Counts(); n != 1 {
		t.Errorf("%d tables booked, want the first only", n)
	}
}

// A report about a booking that the account never had is kept nowhere.
func TestACancelOfABookingNobodyHasIsNotKept(t *testing.T) {
	w, _, _ := replanWorld(t, TableThenTaxi)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askToGo, "yes or no")
	w.eventually("the approval of the taxi to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	if got := w.observe(cancelled("booking/R-999", 1)); got.Applied || got.Followed != 0 {
		t.Errorf("a report about a booking nobody has: %+v", got)
	}
}
