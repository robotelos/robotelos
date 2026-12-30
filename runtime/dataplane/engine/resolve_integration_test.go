//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// A step that ends a thing (robotelos/robotelos#981, design-cancel-with-approval.md, 3.3): the model picks from the person's current things of
// the type and the source, and only one of them, that nothing ended yet, can be ended.

const (
	luigiFriday  = `{"date":"2099-12-11","party_size":2,"restaurant_name":"Luigi's","time":"19:00"}`
	romaSaturday = `{"date":"2099-12-12","party_size":4,"restaurant_name":"Roma","time":"20:00"}`
)

// ending is a run of alice in the conversation with a plan of one step that ends a table.
func (w *supersedeWorld) ending(account, conversation, person string) *runState {
	w.t.Helper()
	st := w.runOf(account, conversation, person)
	st.Plan = &taskplanner.Plan{Digest: "sha256:0123456789abcdef", Steps: []taskplanner.Step{{Key: "cancel", Capability: "table.cancel", Input: json.RawMessage(`{}`), Approval: true}}}
	return st
}

// means is the identifier of the table that the step of the run ends when the model gives the answer; an empty answer is a question that
// failed. listed is what the model was shown.
func (w *supersedeWorld) means(st *runState, answer string) (id string, listed []taskplanner.ListedThing, err error) {
	w.t.Helper()
	defer w.finish(st.ID)
	def, _ := w.e.cfg.Catalog.Lookup("table.cancel")
	thing, waiting, err := w.e.meant(w.ctx, st, st.Plan.Steps[0], def)
	if waiting && err == nil {
		key := endingKey(st.Plan, "cancel")
		asked := w.reload(st.ID).Ops[key]
		var call referCall
		if err := json.Unmarshal(asked.Input, &call); err != nil {
			w.t.Fatal(err)
		}
		listed = call.Input.Things
		if shown := string(mustJSON(call.Input)); strings.Contains(shown, "thing_") || strings.Contains(shown, `"R1"`) || !call.Input.Ends {
			w.t.Errorf("the model is asked with %s", shown)
		}
		asked.State = steps.StateFailed
		if answer != "" {
			asked.State, asked.Result = steps.StateSucceeded, json.RawMessage(`{"english":"it","thing":"`+answer+`"}`)
		}
		st.Ops = map[string]op{key: asked}
		thing, waiting, err = w.e.meant(w.ctx, st, st.Plan.Steps[0], def)
		if waiting {
			w.t.Fatal("the question was asked twice")
		}
	}
	if err != nil {
		return "", listed, err
	}
	t, err := w.e.standing(w.ctx, w.e.cfg.DB, st, def, thing, errBookingUnknown)
	return t.ExternalID, listed, err
}

func (w *supersedeWorld) resolve(answer string) (string, error) {
	w.t.Helper()
	id, _, err := w.means(w.ending("acct_1", supersedeConv, "alice"), answer)
	return id, err
}

func TestTheModelPicksFromTheThingsAndCodeKnowsTheIdentifier(t *testing.T) {
	w := newSupersedeWorld(t, true)
	w.booked("acct_1", romaSaturday, "R2")
	w.booked("acct_1", luigiFriday, "R1")
	id, listed, err := w.means(w.ending("acct_1", supersedeConv, "alice"), "1")
	if err != nil || id != "R1" { // as they take place, not as they were made
		t.Errorf("the first is %q, %v, want R1", id, err)
	}
	if len(listed) != 2 || listed[0].Starts != "2099-12-11T19:00" || string(listed[1].Values["restaurant_name"]) != `"Roma"` {
		t.Errorf("the model was shown %+v", listed)
	}
	if id, err := w.resolve("2"); err != nil || id != "R2" {
		t.Errorf("the second is %q, %v, want R2", id, err)
	}
	if id, err := w.resolve("none"); !errors.Is(err, errBookingUnknown) {
		t.Errorf("none is %q, %v, want errBookingUnknown", id, err)
	}
}

// What the model does not settle is never guessed among several things. The only one there is is shown to the person, who can say no.
func TestAnAnswerThatSettlesNothingIsAmbiguousAmongSeveral(t *testing.T) {
	for _, answer := range []string{"unclear", "7", "0", "R1", ""} {
		t.Run("answer "+answer, func(t *testing.T) {
			w := newSupersedeWorld(t, true)
			w.booked("acct_1", luigiFriday, "R1")
			if id, err := w.resolve(answer); err != nil || id != "R1" {
				t.Errorf("the only table is %q, %v, want R1", id, err)
			}
			w.booked("acct_1", romaSaturday, "R2")
			_, err := w.resolve(answer)
			amb, ok := errors.AsType[*bookingsAmbiguous](err)
			if !ok || len(amb.Bookings) != 2 {
				t.Fatalf("err = %v, want two tables", err)
			}
			if b := string(mustJSON(amb.Bookings)); strings.Contains(b, `"R1"`) || strings.Contains(b, `"R2"`) || !strings.Contains(b, "2099-12-12") {
				t.Errorf("the facts are %s: want the tables' facts and no id", b)
			}
		})
	}
}

// The model sees the newest things only. When it finds none of them meant, an older one may be: the person is told that there are more, and
// not that there is none.
func TestNoneOfTheNewestThingsIsNotNone(t *testing.T) {
	w := newSupersedeWorld(t, true)
	for i := range taskplanner.MaxListedThings + 1 {
		w.booked("acct_1", fmt.Sprintf(`{"date":"2099-11-%02d","time":"19:00","party_size":"2"}`, i+1), fmt.Sprintf("N%d", i+1))
	}
	_, err := w.resolve("none")
	amb, ok := errors.AsType[*bookingsAmbiguous](err)
	if !ok || !amb.More || len(amb.Bookings) != taskplanner.MaxListedThings {
		t.Errorf("err = %v, want the newest things and that there are more", err)
	}
}

// Only the person's own things count, whichever conversation made them. Without one, the model is not asked.
func TestOnlyThePersonsOwnThingsCanBeEnded(t *testing.T) {
	w := newSupersedeWorld(t, true)
	w.booked("acct_2", luigiFriday, "R9")
	for name, st := range map[string]*runState{
		"another account": w.ending("acct_1", supersedeConv, "alice"),
		"another person":  w.ending("acct_2", supersedeConv, "bob"),
		"nobody":          unasked(w.ending("acct_2", supersedeConv, "alice")),
	} {
		if id, listed, err := w.means(st, "1"); !errors.Is(err, errBookingUnknown) || listed != nil {
			t.Errorf("%s: %q, %v, want errBookingUnknown without a question", name, id, err)
		}
	}
	if id, _, err := w.means(w.ending("acct_2", "conv_2", "alice"), "1"); err != nil || id != "R9" {
		t.Errorf("from another conversation of the person: %q, %v, want R9", id, err)
	}
}

// An identifier is only of use to the source that gave it: a capability of another one is offered none of its things, and a cancel there
// does not end the thing here. A table of any capability of the same source can be ended.
func TestAnIdentifierGoesOnlyToItsOwnSource(t *testing.T) {
	catalog := supersedeCatalog(true)
	seat := catalog["table.book"]
	seat.ID = "bistro.seat"
	catalog["bistro.seat"] = seat
	w := worldOf(t, catalog, map[string]string{"table.book": "other.example"})
	w.booked("acct_1", luigiFriday, "R1") // of other.example
	if id, err := w.resolve("1"); !errors.Is(err, errBookingUnknown) {
		t.Errorf("a table of another source: %q, %v, want errBookingUnknown", id, err)
	}
	st := w.run("acct_1")
	if err := w.step(st, "c/aaaaaaaa/seat", "bistro.seat", romaSaturday, "SUCCEEDED", `{"status":"confirmed","reservation_id":"R1"}`); err != nil {
		t.Fatal(err)
	}
	w.finish(st.ID)
	id, listed, err := w.means(w.ending("acct_1", supersedeConv, "alice"), "1")
	if err != nil || id != "R1" || len(listed) != 1 || listed[0].Starts != "2099-12-12T20:00" {
		t.Errorf("a table of the same source by another capability: %q of %+v, %v", id, listed, err)
	}
	// The same identifier at both sources: the cancel ends the one it was sent to.
	w.cancelled("acct_1", "R1", "SUCCEEDED")
	by := ThingReader{Account: "acct_1", Principal: "alice", Agent: "agent"}
	left, err := w.e.currentThings(w.ctx, w.e.cfg.DB, by, []string{"reservation"}, nil, nil, w.e.now(), 10)
	if err != nil || len(left) != 1 || left[0].Source != "other.example" {
		t.Errorf("after the cancel there are %+v, %v", left, err)
	}
}

func TestACancelledBookingIsNotBoundAgain(t *testing.T) {
	w := newSupersedeWorld(t, true)
	w.booked("acct_1", luigiFriday, "R1")
	w.cancelled("acct_1", "R1", "SUCCEEDED")
	if id, err := w.resolve("1"); !errors.Is(err, errBookingUnknown) {
		t.Errorf("resolved %q, %v; want errBookingUnknown", id, err)
	}
	// A cancel that was never sent did nothing: the booking stands.
	w.booked("acct_1", romaSaturday, "R2")
	w.cancelled("acct_1", "R2", "CANCELLED_UNSENT")
	if id, err := w.resolve("1"); err != nil || id != "R2" {
		t.Errorf("resolved %q, %v; want R2", id, err)
	}
}

func TestATableThatIsOverIsNotOffered(t *testing.T) {
	w := newSupersedeWorld(t, true)
	w.booked("acct_1", `{"date":"2020-12-11","party_size":2,"time":"19:00"}`, "R1")
	if id, err := w.resolve("1"); !errors.Is(err, errBookingUnknown) {
		t.Errorf("resolved %q, %v; want errBookingUnknown", id, err)
	}
}

func TestAReplayedBookingIsOneBooking(t *testing.T) {
	w := newSupersedeWorld(t, true)
	w.booked("acct_1", luigiFriday, "R1")
	w.booked("acct_1", luigiFriday, "R1") // the provider answered the same key with the same booking
	if id, listed, err := w.means(w.ending("acct_1", supersedeConv, "alice"), "1"); err != nil || id != "R1" || len(listed) != 1 {
		t.Errorf("resolved %q of %d, %v; want R1", id, len(listed), err)
	}
}

func TestAnOpenCancelOfTheBookingRefuses(t *testing.T) {
	for _, state := range []string{"AUTHORIZED", "UNKNOWN", "FAILED", "CANCELLED"} {
		t.Run(state, func(t *testing.T) {
			w := newSupersedeWorld(t, true)
			w.booked("acct_1", luigiFriday, "R1")
			w.cancelled("acct_1", "R1", state)
			if id, err := w.resolve("1"); !errors.Is(err, errSupersedeUnknown) {
				t.Errorf("resolved %q, %v; want errSupersedeUnknown", id, err)
			}
		})
	}
}

// A step that nobody said yes to binds nothing, with a plan and without one, whatever the plan or the catalog say of the approval.
func TestAStepWithoutAYesEndsNothing(t *testing.T) {
	w := newSupersedeWorld(t, true)
	w.booked("acct_1", luigiFriday, "R1")
	def, _ := w.e.cfg.Catalog.Lookup("table.cancel")
	def.Approval = taskplanner.AskUnattended
	st := w.ending("acct_1", supersedeConv, "alice")
	st.Plan.Steps[0].Approval = false
	bare := w.run("acct_1")
	bare.Approvals = map[string]approvalRow{"await:cancel": {ID: "wait_x", NodeKey: "await:cancel", Status: waitOpen}}
	for name, st := range map[string]*runState{"a plan": st, "no plan": bare} {
		err := w.e.createBoundOp(w.ctx, st, op{Key: "c/cccccccc/cancel", Kind: "capability", Capability: "table.cancel", Input: json.RawMessage(`{"reservation_id":"R1"}`)}, def, "cancel")
		if !errors.Is(err, errBookingChanged) {
			t.Errorf("%s: %v, want errBookingChanged", name, err)
		}
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'table.cancel'`); n != 0 {
		t.Errorf("%d cancel operations, want none", n)
	}
}

// booked makes a SUCCEEDED booking with the id in a new run of the account.
func (w *supersedeWorld) booked(account, input, id string) {
	w.t.Helper()
	w.n++
	st := w.run(account)
	if err := w.step(st, fmt.Sprintf("c/aaaaaaaa/book%d", w.n), "table.book", input, "SUCCEEDED", `{"status":"confirmed","reservation_id":"`+id+`"}`); err != nil {
		w.t.Fatal(err)
	}
	w.finish(st.ID)
}

// cancelled makes a step of the cancel for the id, in the state, in a new run.
func (w *supersedeWorld) cancelled(account, id, state string) {
	w.t.Helper()
	st := w.run(account)
	if err := w.step(st, "c/bbbbbbbb/cancel", "table.cancel", `{"reservation_id":"`+id+`"}`, state, `{"status":"cancelled"}`); err != nil {
		w.t.Fatal(err)
	}
	w.finish(st.ID)
}

func (w *supersedeWorld) count(query string) int {
	w.t.Helper()
	var n int
	if err := w.admin.QueryRowContext(w.ctx, query).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

// finish ends the run by hand.
func (w *supersedeWorld) finish(runID string) {
	w.t.Helper()
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_engine_runs SET status = 'CANCELLED' WHERE run_id = $1`, runID); err != nil {
		w.t.Fatal(err)
	}
}

func (w *supersedeWorld) reload(runID string) *runState {
	w.t.Helper()
	st, err := w.e.load(w.ctx, runID)
	if err != nil {
		w.t.Fatal(err)
	}
	return &st
}

// A second cancel of a booking whose earlier cancel the provider refused with evidence is still refused as held (the booking is not
// released, design-cancel-with-approval.md, 3.8); the error carries whether every step that holds it is a refusal with evidence.
func TestASecondCancelOfABookingWithARefusedCancelIsHeldAndCarriesTheEvidence(t *testing.T) {
	for _, tc := range []struct {
		name    string
		codes   []string
		refused bool
	}{
		{"a refusal with evidence", []string{"NOT_APPLIED"}, true},
		{"a failure without evidence", []string{""}, false},
		{"one of each", []string{"NOT_APPLIED", ""}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newSupersedeWorld(t, true)
			w.booked("acct_1", luigiFriday, "R1")
			for _, code := range tc.codes {
				w.refusedCancel("acct_1", code)
			}
			_, err := w.resolve("1")
			if got := heldRefused(t, err); got != tc.refused {
				t.Errorf("refused = %v, want %v", got, tc.refused)
			}
		})
	}
}

// Once a refused reference was reported, the run is not resolved again: a booking made since is not cancelled, and the run ends CANCELLED.
// A report of another reason (a run that paused and resumed) does not stop it.
func TestAReportedRefusalIsNotResolvedAgain(t *testing.T) {
	w := newSupersedeWorld(t, true)
	st := w.run("acct_1")
	if err := w.step(st, "r/stop/uncertain", ReportCapability, `{}`, "SUCCEEDED", `{}`); err != nil {
		t.Fatal(err)
	}
	st = w.reload(st.ID)
	if handled, _, err := w.e.earlierBookingRefusal(w.ctx, st); handled || err != nil {
		t.Fatalf("an old report of another reason stopped the run: %v, %v", handled, err)
	}
	if err := w.step(st, "r/stop/booking_unknown", ReportCapability, `{}`, "SUCCEEDED", `{}`); err != nil {
		t.Fatal(err)
	}
	w.booked("acct_1", luigiFriday, "R1") // lands after the person was told
	st = w.reload(st.ID)
	handled, _, err := w.e.earlierBookingRefusal(w.ctx, st)
	if !handled || err != nil {
		t.Fatalf("handled = %v, err = %v; want the reported refusal to go on", handled, err)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'table.cancel'`); n != 0 {
		t.Errorf("%d cancel operations, want none", n)
	}
	var status string
	if err := w.admin.QueryRowContext(w.ctx, `SELECT status FROM robotelos_engine_runs WHERE run_id = $1`, st.ID).Scan(&status); err != nil || status != "CANCELLED" {
		t.Errorf("run status = %q, %v; want CANCELLED", status, err)
	}
}

// unasked is a run of work from before owners were recorded: nobody is named as the one who asked (ADR 0065 decision 10).
func unasked(st *runState) *runState {
	st.Request.Origin.Principal = ""
	return st
}
