//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"encoding/json"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// The work that follows a booking which its provider cancelled starts from what was last agreed, not from what was first said
// (robotelos/robotelos#1009): the person changed the time before they said yes, so the offer to book again names the changed time.

const taxiLater = "Make the taxi 20:00 on 2030-06-15"

// TaxiLater is what the planner answers when the person moves the taxi.
const TaxiLater = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A taxi at 20:00"},"steps":[` +
	`{"key":"later","capability":"taxi.book","input":{"date":"2030-06-15","time":"20:00"},` +
	`"provenance":{"date":{"source":"user","confidence":1,"quote":"2030-06-15"},"time":{"source":"user","confidence":1,"quote":"20:00"}}}]}`

// successorIsAsked books the taxi after what the person did before their yes, has it cancelled, and returns the time that the question
// about booking it again names.
func timeAskedAgain(t *testing.T, w *world, before func(), node string) string {
	t.Helper()
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askToGo, "yes or no")
	w.eventually("the approval of the taxi to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	before()
	w.eventually("the taxi to wait for a yes", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN' AND node_key = $1`, node) == 1
	})
	if err := w.decide("APPROVE", "evt_yes"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the goal to be achieved", func() bool { return w.keptAndAchieved("taxi/R-1") })
	if got := w.observe(cancelled("taxi/R-1", 1)); !got.Applied || got.Followed != 1 {
		t.Fatalf("the cancel: %+v, want kept and one successor", got)
	}
	w.eventually("the successor to ask", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits x JOIN robotelos_engine_runs r USING (run_id)
			WHERE r.request->>'follows' IS NOT NULL AND x.kind = 'APPROVAL' AND x.status = 'OPEN'`) == 1
	})
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations o JOIN robotelos_engine_runs r USING (run_id)
		WHERE r.request->>'follows' IS NOT NULL AND o.kind = 'model' AND o.capability = 'planner'`); n != 0 {
		t.Errorf("a planner was asked %d times about what was already agreed, want never", n)
	}
	return w.str(`SELECT x.payload->'details'->>'time' FROM robotelos_engine_waits x JOIN robotelos_engine_runs r USING (run_id)
		WHERE r.request->>'follows' IS NOT NULL AND x.kind = 'APPROVAL'`)
}

func TestTheSuccessorOfAChangedBookingOffersWhatWasLastAgreed(t *testing.T) {
	w, _, _ := replanWorld(t, JustATaxi, TaxiLater)
	at := timeAskedAgain(t, w, func() {
		if err := w.amend(taxiLater, "evt_later"); err != nil {
			t.Fatal(err)
		}
		w.changeApplied()
	}, "await:later")
	if at != "20:00" {
		t.Errorf("the question is about a taxi at %q, want the changed time", at)
	}
}

func TestTheSuccessorOfABookingWhoseValueWasSetOffersTheValue(t *testing.T) {
	w, _, _ := replanWorld(t, JustATaxi)
	at := timeAskedAgain(t, w, func() {
		account, conversation := w.ids()
		if _, err := engine.ChangeValues(w.ctx, w.appDB(), engine.ChangeRequest{AccountID: account, ConversationID: conversation, TriggerEventID: "evt_value",
			Changes: map[string]json.RawMessage{"by_taxi.time": json.RawMessage(`"20:00"`)}, By: w.starter()}); err != nil {
			t.Fatal(err)
		}
		w.eventually("the value to be taken", func() bool {
			return w.count(`SELECT count(*) FROM robotelos_engine_commands WHERE kind = 'CHANGE' AND status = 'APPLIED'`) == 1
		})
		// The yes that was asked before the value changed is no yes to the new one: it is answered, refused, and asked again.
		if err := w.decide("APPROVE", "evt_old_yes"); err != nil {
			t.Fatal(err)
		}
		w.eventually("the taxi to be asked about again", func() bool {
			return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'SUPERSEDED'`) == 1 &&
				w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1
		})
	}, "await:by_taxi")
	if at != "20:00" {
		t.Errorf("the question is about a taxi at %q, want the value set later", at)
	}
}

// A booking that was never changed is offered as before.
func TestTheSuccessorOfAnUnchangedBookingOffersTheSame(t *testing.T) {
	w, _, _ := replanWorld(t, JustATaxi)
	if at := timeAskedAgain(t, w, func() {}, "await:by_taxi"); at != "18:30" {
		t.Errorf("the question is about a taxi at %q, want the time of the request", at)
	}
}
