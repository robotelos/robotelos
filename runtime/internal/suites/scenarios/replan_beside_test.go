//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// A change of mind after a booking took effect (robotelos/robotelos#1010). The booking that was made stays: nothing in the plan ends it. A
// revision that books the same kind of thing again would leave the person with two, so the new booking waits for their yes, and the
// question carries what stays.

const moveTable = "Make the table 21:00 on 2030-06-15 for 2"

// TableLater is what the planner answers when the person moves the table: a new booking, and no taxi any more.
const TableLater = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table at 21:00"},"steps":[` +
	`{"key":"later","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"21:00","party_size":2},` +
	`"provenance":{"date":{"source":"user","confidence":1,"quote":"2030-06-15"},"time":{"source":"user","confidence":1,"quote":"21:00"},"party_size":{"source":"user","confidence":1,"quote":"2"}}}]}`

func (w *world) changeApplied() {
	w.t.Helper()
	w.eventually("the change to be applied", func() bool {
		return w.str(`SELECT coalesce(max(status || '/' || outcome), '') FROM robotelos_engine_commands WHERE kind = 'REPLAN'`) == "APPLIED/REVISED"
	})
}

func TestAChangeAfterABookingTookEffectAsksBeforeItBooksASecondOne(t *testing.T) {
	w, _, _ := replanWorld(t, TableThenTaxi, TableLater)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askToGo, "yes or no")
	w.eventually("the approval of the taxi to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	if n, _ := w.rest.Counts(); n != 1 {
		t.Fatalf("the table was reserved before the change: %d", n)
	}
	if err := w.amend(moveTable, "evt_later"); err != nil {
		t.Fatal(err)
	}
	w.changeApplied()
	w.eventually("the second table to wait for a yes", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN' AND node_key = 'await:later'`) == 1 ||
			w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status <> 'RUNNING'`) == 1
	})
	if n, _ := w.rest.Counts(); n != 1 {
		t.Fatalf("%d tables are booked and nobody was asked: a second booking beside one that took effect needs the person's yes", n)
	}
	// The question carries the booking that stays, so that the person can be told.
	payload := w.str(`SELECT payload::text FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN' AND node_key = 'await:later'`)
	if !strings.Contains(payload, `"stays"`) || !strings.Contains(payload, `19:00`) {
		t.Errorf("the question does not carry the booking that stays: %s", payload)
	}
	// And the question says so, also when no model can write it.
	// The approval is open before the person is told, so the last fact can still be the question about the taxi.
	w.eventually("the person to be told what stays", func() bool { return w.approvalFacts()["stays"] != nil })
	text, _ := narrator.Fallback(narrator.Fact{ID: "f1", Kind: narrator.KindApprovalRequested, Data: w.approvalFacts()})
	if !strings.Contains(text, "19:00") || !strings.Contains(text, "stays") {
		t.Errorf("the question does not say that the first booking stays: %q", text)
	}
	if err := w.decide("APPROVE", "evt_yes_later"); err != nil {
		t.Fatal(err)
	}
	w.achieved()
	if n, _ := w.rest.Counts(); n != 2 {
		t.Errorf("%d tables after the yes, want the first and the new one", n)
	}
}

// A no leaves the booking that was made and books nothing more.
func TestANoToTheSecondBookingBooksNothingMore(t *testing.T) {
	w, _, _ := replanWorld(t, TableThenTaxi, TableLater)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askToGo, "yes or no")
	w.eventually("the approval of the taxi to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	if err := w.amend(moveTable, "evt_later"); err != nil {
		t.Fatal(err)
	}
	w.changeApplied()
	w.eventually("the second table to wait for a yes", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN' AND node_key = 'await:later'`) == 1
	})
	if err := w.decide("REJECT", "evt_no_later"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run to end", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'RUNNING'`) == 0
	})
	if n, _ := w.rest.Counts(); n != 1 {
		t.Errorf("%d tables after the no, want the first one only", n)
	}
}

// Before anything was booked, a change is a change: nothing stays, and nothing extra is asked.
func TestAChangeBeforeAnythingWasBookedAsksNothingExtra(t *testing.T) {
	w, _, _ := replanWorld(t, JustATaxi, TableLater)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askToGo, "yes or no")
	w.eventually("the approval of the taxi to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	if err := w.amend(moveTable, "evt_later"); err != nil {
		t.Fatal(err)
	}
	w.achieved()
	if n := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND node_key = 'await:later'`); n != 0 {
		t.Errorf("the table was asked about %d times: nothing was booked before, so nothing stays", n)
	}
	if n, _ := w.rest.Counts(); n != 1 {
		t.Errorf("%d tables, want one", n)
	}
}
