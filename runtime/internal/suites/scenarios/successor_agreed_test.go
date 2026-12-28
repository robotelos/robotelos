//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"encoding/json"
	"strings"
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

// successorIsAsked books the taxi after what the person did before their yes, has it cancelled, and returns what the planner of the
// successor is asked.
func successorIsAsked(t *testing.T, w *world, before func(), node string) string {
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
	w.eventually("the successor to plan", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_operations o JOIN robotelos_engine_runs r USING (run_id)
			WHERE r.request->>'follows' IS NOT NULL AND o.kind = 'model' AND o.capability = 'planner' AND o.state = 'SUCCEEDED'`) >= 1
	})
	asked := w.str(`SELECT o.input::jsonb -> 'input' ->> 'request' FROM robotelos_engine_operations o JOIN robotelos_engine_runs r USING (run_id)
		WHERE r.request->>'follows' IS NOT NULL AND o.kind = 'model' AND o.capability = 'planner' ORDER BY o.op_key LIMIT 1`)
	if !strings.HasPrefix(asked, askToGo) {
		t.Fatalf("the planner of the successor is asked with the first request: %q", asked)
	}
	return asked
}

func TestTheSuccessorOfAChangedBookingOffersWhatWasLastAgreed(t *testing.T) {
	w, _, _ := replanWorld(t, JustATaxi, TaxiLater)
	asked := successorIsAsked(t, w, func() {
		if err := w.amend(taxiLater, "evt_later"); err != nil {
			t.Fatal(err)
		}
		w.changeApplied()
	}, "await:later")
	if asked != askToGo+"\n"+taxiLater {
		t.Errorf("the successor plans from %q, want the request and the change after it", asked)
	}
}

func TestTheSuccessorOfABookingWhoseValueWasSetOffersTheValue(t *testing.T) {
	w, _, _ := replanWorld(t, JustATaxi)
	asked := successorIsAsked(t, w, func() {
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
	if asked != askToGo+"\ntime: 20:00" {
		t.Errorf("the successor plans from %q, want the request and the value set later", asked)
	}
}

// A booking that was never changed is offered as before.
func TestTheSuccessorOfAnUnchangedBookingPlansFromTheRequest(t *testing.T) {
	w, _, _ := replanWorld(t, JustATaxi)
	if asked := successorIsAsked(t, w, func() {}, "await:by_taxi"); asked != askToGo {
		t.Errorf("the successor plans from %q, want the request alone", asked)
	}
}
