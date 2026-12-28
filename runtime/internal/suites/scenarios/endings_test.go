//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// "Cancel the dinner" (ADR 0059 slice 2, robotelos/robotelos#981, plan 3.60). What can be done with a thing follows from its type. The model
// says which thing is meant, code puts the identifier in, only for the source the thing is from, and the person says yes to what they are shown.

const (
	askNoDinner   = "Call the dinner on Saturday off"
	askMoveTable  = "Move my table on Saturday to 20:30"
	askMachine    = "Reserve the press for Tuesday from 6 to 8"
	askNoMachine  = "I do not need the press after all"
	planNoDinner  = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Cancel the dinner"},"steps":[{"key":"cancel","capability":"restaurant.cancel","input":{}}]}`
	cannotMove    = `{"planFormat":"semantic-v2","status":"UNSUPPORTED","reason":"A table cannot be moved."}`
	cancelAndBook = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table at 20:30 instead"},
	  "steps":[{"key":"cancel","capability":"restaurant.cancel","input":{}},
	           {"key":"reserve","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"20:30","party_size":2}}]}`
	planMachine = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"The press on Tuesday"},"steps":[{"key":"slot","capability":"machine.reserve","input":{"from":"2030-06-18T06:00:00","to":"2030-06-18T08:00:00","machine":"press-2"},
	  "provenance":{"from":{"source":"derived","confidence":1,"quote":"Tuesday from 6"},"to":{"source":"derived","confidence":1,"quote":"Tuesday from 6 to 8"}}}]}`
	planNoMachine = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Give the press back"},"steps":[{"key":"release","capability":"machine.release","input":{}}]}`
)

// ender is a provider that ends what it is told to, and keeps what it was sent.
type ender struct {
	source, result string
	mu             sync.Mutex
	sent           []string
}

func (e *ender) Source() string { return e.source }

func (e *ender) Invoke(_ context.Context, c engine.Call) (json.RawMessage, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.sent = append(e.sent, string(c.Input))
	return json.RawMessage(e.result), nil
}

func (e *ender) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

func (e *ender) wantSent(t *testing.T, want ...string) {
	t.Helper()
	e.mu.Lock()
	defer e.mu.Unlock()
	if !slices.Equal(e.sent, want) {
		t.Errorf("the provider was sent %q, want %q", e.sent, want)
	}
}

// endingWorld is referWorld with a restaurant that cancels, at the source.
func endingWorld(t *testing.T, tables int, source string, plans ...string) (*world, *ender) {
	t.Helper()
	w := referWorld(t, tables, plans...)
	cancel := &ender{source: source, result: `{"status":"cancelled","reservation_id":"R-1"}`}
	w.providers[capabilities.RestaurantCancel] = cancel
	w.catalog = RestaurantCatalog()
	w.interp.On(askNoDinner, InterpretWork).On(askMoveTable, InterpretWork)
	w.bookTables(tables)
	return w, cancel
}

// decideOpen answers the approval that was opened last, in whichever conversation it is.
func (w *world) decideOpen(decision, message string) {
	w.t.Helper()
	w.eventually("an approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	db := w.appDB()
	var account, conversation, by string
	if err := w.admin.QueryRow(`SELECT r.account_id, r.conversation_id, (r.request::jsonb)->'origin'->>'Subject'
		FROM robotelos_engine_waits x JOIN robotelos_engine_runs r USING (run_id) WHERE x.kind = 'APPROVAL' AND x.status = 'OPEN' ORDER BY x.created_at DESC LIMIT 1`).Scan(&account, &conversation, &by); err != nil {
		w.t.Fatal(err)
	}
	open, err := engine.OpenApproval(w.ctx, db, account, conversation)
	if err != nil || open == nil {
		w.t.Fatalf("no open approval: %v", err)
	}
	if _, err := engine.RequestApproval(w.ctx, db, engine.ApprovalDecision{
		AccountID: account, ConversationID: conversation, TriggerEventID: message, Decision: decision, WaitID: open.ID, By: by,
	}); err != nil {
		w.t.Fatal(err)
	}
}

// askedToEnd is when the thing takes place that the person was asked about last. The question names no identifier.
func (w *world) askedToEnd() string {
	w.t.Helper()
	facts := w.approvalFacts()
	raw, _ := json.Marshal(facts)
	if strings.Contains(string(raw), "thing_") || strings.Contains(string(raw), "R-") {
		w.t.Errorf("the question names an identifier: %s", raw)
	}
	details, _ := facts["details"].(map[string]any)
	starts, _ := details["starts"].(string)
	return starts
}

// currentTables are the tables that the person still has, by what the restaurant calls them.
func (w *world) currentTables() int {
	w.t.Helper()
	return w.count(`SELECT count(*) FROM robotelos_things WHERE type = 'reservation'`) -
		w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'restaurant.cancel' AND state = 'SUCCEEDED'`)
}

// The dinner was booked in another conversation, and the person names it in other words. The restaurant is told its own number for it, after
// the yes and not before.
func TestTE1_TheDinnerIsCancelledByItsNumberAfterTheYes(t *testing.T) {
	w, cancel := endingWorld(t, 2, "bistro.example", planNoDinner)
	w.model.Refer("1")
	c := w.converse()
	c.say(askNoDinner, "yes or no")
	if got := w.askedToEnd(); got != "2030-06-15T19:00" {
		t.Errorf("the person was asked about %s, want the table on Saturday", got)
	}
	cancel.wantSent(t)
	in, user := w.referAsked(0)
	if len(in.Things) != 2 || strings.Contains(user, "thing_") || strings.Contains(user, "R-") {
		t.Errorf("the model is shown:\n%s", user)
	}
	w.decideOpen("APPROVE", "evt_yes")
	c.hear("Done:")
	cancel.wantSent(t, `{"reservation_id":"R-1"}`)
	if n := w.currentTables(); n != 1 {
		t.Errorf("%d tables are left, want the one on Sunday", n)
	}
}

func TestTE2_ANoCancelsNothing(t *testing.T) {
	w, cancel := endingWorld(t, 1, "bistro.example", planNoDinner)
	w.model.Refer("1")
	c := w.converse()
	c.say(askNoDinner, "yes or no")
	w.decideOpen("REJECT", "evt_no")
	w.eventually("the run to end", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	cancel.wantSent(t)
}

// The number of one restaurant means nothing to another, or something else. It is not sent there, and the model is not even asked.
func TestTE3_TheNumberOfOneSourceIsNeverSentToAnother(t *testing.T) {
	w, cancel := endingWorld(t, 1, "trattoria.example", planNoDinner)
	w.model.Refer("1")
	w.converse().say(askNoDinner, "I had to stop")
	if got := w.stopReason(); got != "BOOKING_UNKNOWN" {
		t.Errorf("the stop reason is %q, want BOOKING_UNKNOWN", got)
	}
	if n := w.approvalWaits() + len(w.model.ReferRequests()); n != 0 {
		t.Errorf("%d questions, want none", n)
	}
	cancel.wantSent(t)
}

// What the model leaves open, invents or fails to say cancels nothing when more than one thing is there: the person is told what there is.
func TestTE4_AnAnswerThatNamesNoThingOfTheListCancelsNothing(t *testing.T) {
	for _, c := range []struct{ name, answer, reason string }{
		{"a number off the list", "7", "BOOKING_AMBIGUOUS"},
		{"unclear", taskplanner.ReferUnclear, "BOOKING_AMBIGUOUS"},
		{"the model fails", ReferFails, "BOOKING_AMBIGUOUS"},
		{"none of them", taskplanner.ReferNone, "BOOKING_UNKNOWN"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, cancel := endingWorld(t, 2, "bistro.example", planNoDinner)
			w.model.Refer(c.answer)
			w.converse().say(askNoDinner, "I had to stop")
			if got := w.stopReason(); got != c.reason {
				t.Errorf("the stop reason is %q, want %s", got, c.reason)
			}
			if n := w.approvalWaits(); n != 0 {
				t.Errorf("%d approvals, want none", n)
			}
			cancel.wantSent(t)
		})
	}
}

// Nothing can move a table: the person is told so, and nothing is cancelled or booked in its place.
func TestTE5_AMoveThatNothingCanDoIsTold(t *testing.T) {
	w, cancel := endingWorld(t, 1, "bistro.example", cannotMove)
	said := w.converse().say(askMoveTable, "I cannot do that")
	if last := said[len(said)-1]; !strings.Contains(last, "A table cannot be moved.") {
		t.Errorf("the person was told %q", last)
	}
	cancel.wantSent(t)
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`); n != 1 {
		t.Errorf("%d steps were sent, want only the first booking", n)
	}
	if n := w.currentTables(); n != 1 {
		t.Errorf("%d tables, want the one that was there", n)
	}
}

// A model that plans a move as a cancel and a new booking, against its instructions, gets neither past the person: both wait for a yes, in
// either order, and a yes given in advance for bookings does not count. The table that is to go is never the one that takes its place.
func TestTE6_ACancelWithANewBookingWaitsForAYesToEach(t *testing.T) {
	bookFirst := strings.Replace(cancelAndBook, `"restaurant.cancel","input":{}`, `"restaurant.cancel","dependsOn":["reserve"],"input":{}`, 1)
	for _, c := range []struct{ name, plan string }{{"in any order", cancelAndBook}, {"the booking first", bookFirst}} {
		t.Run(c.name, func(t *testing.T) {
			w, cancel := endingWorld(t, 1, "bistro.example", c.plan)
			w.model.Refer(taskplanner.ReferUnclear)
			db := pgtest.OpenDB(t, w.sch.Engine, 2)
			if ok, err := engine.Allow(w.ctx, db, allowFor(capabilities.RestaurantReserve, `[{"field":"party_size","op":"lte","value":4}]`)("")); err != nil || !ok {
				t.Fatalf("the allowance was not given: %v", err)
			}
			talk := w.converse()
			talk.say(askMoveTable, "yes or no")
			w.decideOpen("APPROVE", "evt_yes_1")
			w.eventually("the second question", func() bool { return w.approvalWaits() == 2 && w.approvalStatus() == "OPEN/" })
			made := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve' AND state = 'SUCCEEDED'`)
			if ended := len(cancel.sent); made+ended != 2 {
				t.Errorf("after one yes there are %d bookings and %d cancellations, want the first booking and one of the two steps", made, ended)
			}
			w.decideOpen("APPROVE", "evt_yes_2")
			talk.hear("Done:")
			cancel.wantSent(t, `{"reservation_id":"R-1"}`)
			if n := w.count(`SELECT count(*) FROM robotelos_allowance_uses`); n != 0 {
				t.Errorf("the yes in advance was used %d times", n)
			}
		})
	}
}

// With no table there is nothing to cancel, also when the plan books one first: the new table is not offered in its place.
func TestTE6_TheNewBookingIsNotOfferedForTheOneThatIsGone(t *testing.T) {
	w, cancel := endingWorld(t, 1, "bistro.example", strings.Replace(cancelAndBook, `"restaurant.cancel","input":{}`, `"restaurant.cancel","dependsOn":["reserve"],"input":{}`, 1))
	w.model.Refer(taskplanner.ReferUnclear)
	w.exec(`UPDATE robotelos_things SET starts_at = '2020-01-01', ends_at = NULL`)
	talk := w.converse()
	talk.say(askMoveTable, "yes or no")
	w.decideOpen("APPROVE", "evt_yes")
	talk.hear("I had to stop")
	if got := w.stopReason(); got != "BOOKING_UNKNOWN" {
		t.Errorf("the stop reason is %q, want BOOKING_UNKNOWN", got)
	}
	cancel.wantSent(t)
}

// The person corrects themselves while they are asked: the question for the first table is closed, and the yes is asked for the other.
func TestTE7_AnotherWordAsksForTheYesAgain(t *testing.T) {
	w, cancel := endingWorld(t, 2, "bistro.example", planNoDinner, planNoDinner)
	w.model.Refer("1", "2")
	c := w.converse()
	c.say(askNoDinner, "yes or no")
	conversation := w.str(`SELECT conversation_id FROM robotelos_engine_runs ORDER BY created_at DESC LIMIT 1`)
	account, _ := w.ids()
	if _, err := engine.RequestReplan(w.ctx, w.appDB(), engine.ReplanRequest{
		AccountID: account, ConversationID: conversation, TriggerEventID: "evt_other", Words: "No, the one on Sunday", By: w.starter(),
	}); err != nil {
		t.Fatal(err)
	}
	w.eventually("a second question", func() bool { return w.approvalWaits() == 2 && w.approvalStatus() == "OPEN/" })
	w.eventually("the question for Sunday to be told", func() bool { return w.askedToEnd() == "2030-06-16T12:30" })
	if _, user := w.referAsked(1); !strings.Contains(user, "No, the one on Sunday") {
		t.Errorf("the model did not read the correction:\n%s", user)
	}
	cancel.wantSent(t)
	w.decideOpen("APPROVE", "evt_yes")
	c.hear("Done:")
	cancel.wantSent(t, `{"reservation_id":"R-2"}`)
}

// Another source with another type, another output and another input: nothing of it is about tables.
func TestTE8_AMachineIsGivenBackTheSameWay(t *testing.T) {
	w := newWorld(t, planMachine, planNoMachine)
	str := map[string]any{"type": "string", "minLength": 1.0, "maxLength": 50.0}
	at := map[string]any{"type": "string", "format": "local-date-time"}
	is := func(state string) *taskplanner.Outcome {
		return &taskplanner.Outcome{Field: "state", Op: "equals", Value: json.RawMessage(`"` + state + `"`)}
	}
	w.catalog = Catalog{
		"machine.reserve": {
			ID: "machine.reserve", Version: "1", Kind: taskplanner.KindAction, Approval: taskplanner.AskUnattended, RetrySafe: true, Description: "Reserves a machine of the plant.",
			InputSchema: map[string]any{"type": "object", "additionalProperties": false, "required": []any{"from", "to", "machine"}, "properties": map[string]any{"from": at, "to": at, "machine": str}},
			Outputs:     []string{"state", "slot"}, Internal: []string{"slot"}, Outcome: is("held"),
			Makes: &taskplanner.Thing{Type: "machine_slot", ID: "slot", Starts: []string{"from"}, Ends: []string{"to"}, Keeps: []string{"machine"}},
		},
		"machine.release": {
			ID: "machine.release", Version: "1", Kind: taskplanner.KindAction, Approval: taskplanner.AskAlways, Description: "Gives a machine back.",
			InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}},
			Outputs:     []string{"state"}, Outcome: is("released"), Ends: &taskplanner.Ending{Type: "machine_slot", Input: "slot_code"},
		},
	}
	release := &ender{source: "plant.example", result: `{"state":"released"}`}
	w.providers = map[string]engine.Provider{"machine.reserve": making("plant.example", `{"state":"held","slot":"M/77"}`), "machine.release": release}
	w.interp.On(askMachine, InterpretWork).On(askNoMachine, InterpretWork)
	w.model.Refer("1")
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askMachine, "Done:")
	w.eventually("the slot to be kept", func() bool { return w.keptThings() == 1 })
	c := w.converse()
	c.say(askNoMachine, "yes or no")
	if got := w.askedToEnd(); got != "2030-06-18T06:00" {
		t.Errorf("the person was asked about %s", got)
	}
	release.wantSent(t)
	w.decideOpen("APPROVE", "evt_yes")
	c.hear("Done:")
	release.wantSent(t, `{"slot_code":"M/77"}`)
}

// The taxi to the table waits for its yes while the table is cancelled in another conversation: it is for nothing any more.
func TestTE9_ATaxiIsNotForATableThatWasCancelledMeanwhile(t *testing.T) {
	w := referWorld(t, 1, taxiPlan, planNoDinner)
	w.trustReferences = true
	catalog := RestaurantCatalog()
	taxi := catalog[capabilities.TaxiBook]
	taxi.Approval = taskplanner.AskAlways
	catalog[capabilities.TaxiBook] = taxi
	w.catalog = catalog
	cancel := &ender{source: "bistro.example", result: `{"status":"cancelled","reservation_id":"R-1"}`}
	w.providers[capabilities.RestaurantCancel] = cancel
	w.interp.On(askNoDinner, InterpretWork).On("go ahead", InterpretApprove)
	w.model.Refer("1")
	w.bookTables(1)
	ride := w.converse()
	ride.say(askTaxiTable, "yes or no")
	c := w.converse()
	c.say(askNoDinner, "yes or no")
	w.decideOpen("APPROVE", "evt_yes")
	c.hear("Done:")
	cancel.wantSent(t, `{"reservation_id":"R-1"}`)
	ride.say("go ahead", "Done:")
	w.wantRelations()
}
