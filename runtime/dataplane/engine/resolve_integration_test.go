//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// A cancel names a booking by reference and the engine binds the id from the ledger (design-cancel-with-approval.md, 3.3): only a booking
// of the run's account and lineage, SUCCEEDED and not cancelled, can be bound, and only when exactly one matches.

func referenceCatalog() staleCatalog {
	props := map[string]any{
		"party_size": map[string]any{"type": "integer"}, "time": map[string]any{"type": "string"},
		"date": map[string]any{"type": "string"}, "restaurant_name": map[string]any{"type": "string"},
	}
	book := taskplanner.CapabilityDef{
		ID: "table.book", Version: "1", Kind: taskplanner.KindAction, RetrySafe: true,
		InputSchema: map[string]any{"type": "object", "properties": props}, Outputs: []string{"status", "reservation_id"},
	}
	cancel := taskplanner.CapabilityDef{
		ID: "table.cancel", Version: "1", Kind: taskplanner.KindAction, RetrySafe: true,
		InputSchema: map[string]any{"type": "object", "properties": props}, Outputs: []string{"status"},
		Supersedes: []taskplanner.Supersede{{Capability: "table.book", Field: "reservation_id", Reference: []string{"date", "party_size", "restaurant_name", "time"}}},
	}
	return staleCatalog{"table.book": book, "table.cancel": cancel}
}

func newReferenceWorld(t *testing.T) *supersedeWorld {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	sch := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	e, err := New(Config{
		DB: pgtest.OpenDB(t, sch.Engine, 4), Owner: "engine-R", Model: staleModel{}, Policy: staleAllow{},
		Catalog: referenceCatalog(), Providers: map[string]Provider{}, Progress: ProgressPolicy{Off: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &supersedeWorld{t: t, ctx: ctx, e: e, admin: pgtest.OpenDB(t, sch.Admin, 2), app: pgtest.OpenDB(t, sch.App, 2)}
}

const luigiFriday = `{"date":"2026-12-11","party_size":2,"restaurant_name":"Luigi's","time":"19:00"}`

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

func (w *supersedeWorld) resolve(reference string) (string, error) {
	w.t.Helper()
	st := w.run("acct_1")
	defer w.finish(st.ID)
	def, _ := w.e.cfg.Catalog.Lookup("table.cancel")
	return w.e.resolveBooking(w.ctx, w.e.cfg.DB, st, def, json.RawMessage(reference))
}

func TestOneMatchingBookingIsBoundAndTheCancelSendsOnlyItsID(t *testing.T) {
	w := newReferenceWorld(t)
	w.booked("acct_1", luigiFriday, "R1")
	w.booked("acct_1", `{"date":"2026-12-12","party_size":4,"restaurant_name":"Roma","time":"20:00"}`, "R2")
	st := w.run("acct_1")
	def, _ := w.e.cfg.Catalog.Lookup("table.cancel")
	if err := w.e.createBoundOp(w.ctx, st, op{Key: "c/cccccccc/cancel", Kind: "capability", Capability: "table.cancel", Input: json.RawMessage(`{"restaurant_name":" luigi's "}`)}, def, "cancel"); err != nil {
		t.Fatal(err)
	}
	var input string
	if err := w.admin.QueryRowContext(w.ctx, `SELECT input::text FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = 'c/cccccccc/cancel'`, st.ID).Scan(&input); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(input), &got); err != nil || len(got) != 1 || got["reservation_id"] != "R1" {
		t.Errorf("the sent input is %s, want exactly {\"reservation_id\":\"R1\"}", input)
	}
}

// A run without a plan binds as before the pin: the booking is resolved by reference, and no step or approval of a plan is looked for.
func TestABoundCancelOfARunWithoutAPlanResolvesByReference(t *testing.T) {
	w := newReferenceWorld(t)
	w.booked("acct_1", luigiFriday, "R1")
	st := w.run("acct_1")
	if st.Plan != nil {
		t.Fatal("the run has a plan; this test needs a run without one")
	}
	st.Approvals = map[string]approvalRow{"await:cancel": {ID: "wait_x", NodeKey: "await:cancel", Status: waitOpen}}
	def, _ := w.e.cfg.Catalog.Lookup("table.cancel")
	if err := w.e.createBoundOp(w.ctx, st, op{Key: "c/cccccccc/cancel", Kind: "capability", Capability: "table.cancel", Input: json.RawMessage(`{"time":"19:00"}`)}, def, "cancel"); err != nil {
		t.Fatal(err)
	}
	var input string
	if err := w.admin.QueryRowContext(w.ctx, `SELECT input::text FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = 'c/cccccccc/cancel'`, st.ID).Scan(&input); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(input, `"R1"`) {
		t.Errorf("the sent input is %s, want the booking R1", input)
	}
}

func TestNoMatchingBookingIsRefusedAndNothingIsWritten(t *testing.T) {
	w := newReferenceWorld(t)
	w.booked("acct_1", luigiFriday, "R1")
	st := w.run("acct_1")
	def, _ := w.e.cfg.Catalog.Lookup("table.cancel")
	err := w.e.createBoundOp(w.ctx, st, op{Key: "c/cccccccc/cancel", Kind: "capability", Capability: "table.cancel", Input: json.RawMessage(`{"restaurant_name":"Roma"}`)}, def, "cancel")
	if !errors.Is(err, errBookingUnknown) {
		t.Fatalf("err = %v, want errBookingUnknown", err)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'table.cancel'`); n != 0 {
		t.Errorf("%d cancel operations, want none", n)
	}
}

func TestSeveralMatchingBookingsAreRefusedWithTheirFactsAndNoID(t *testing.T) {
	w := newReferenceWorld(t)
	w.booked("acct_1", luigiFriday, "R1")
	w.booked("acct_1", `{"date":"2026-12-12","party_size":4,"restaurant_name":"Luigi's","time":"20:00"}`, "R2")
	_, err := w.resolve(`{"restaurant_name":"Luigi's"}`)
	amb, ok := errors.AsType[*bookingsAmbiguous](err)
	if !ok {
		t.Fatalf("err = %v, want several bookings", err)
	}
	if len(amb.Bookings) != 2 {
		t.Fatalf("bookings = %v, want 2", amb.Bookings)
	}
	b, _ := json.Marshal(amb.Bookings)
	if strings.Contains(string(b), "R1") || strings.Contains(string(b), "R2") || !strings.Contains(string(b), "2026-12-12") {
		t.Errorf("the facts are %s: want the bookings' facts and no id", b)
	}
	// An empty reference matches every booking: still several.
	if _, err := w.resolve(`{}`); err == nil {
		t.Error("an empty reference bound one of two bookings")
	}
	if id, err := w.resolve(`{"party_size":4}`); err != nil || id != "R2" {
		t.Errorf("party size 4: %q, %v; want R2", id, err)
	}
}

func TestABookingOfAnotherAccountIsNeverBound(t *testing.T) {
	w := newReferenceWorld(t)
	w.booked("acct_2", luigiFriday, "R9")
	if id, err := w.resolve(`{}`); !errors.Is(err, errBookingUnknown) {
		t.Errorf("acct_1 resolved %q, %v; want errBookingUnknown", id, err)
	}
}

func TestACancelledBookingIsNotBoundAgain(t *testing.T) {
	w := newReferenceWorld(t)
	w.booked("acct_1", luigiFriday, "R1")
	w.cancelled("acct_1", "R1", "SUCCEEDED")
	if id, err := w.resolve(`{}`); !errors.Is(err, errBookingUnknown) {
		t.Errorf("resolved %q, %v; want errBookingUnknown", id, err)
	}
	// A cancel that was never sent did nothing: the booking stands.
	w.booked("acct_1", luigiFriday, "R2")
	w.cancelled("acct_1", "R2", "CANCELLED_UNSENT")
	if id, err := w.resolve(`{}`); err != nil || id != "R2" {
		t.Errorf("resolved %q, %v; want R2", id, err)
	}
}

func TestAReplayedBookingIsOneBooking(t *testing.T) {
	w := newReferenceWorld(t)
	w.booked("acct_1", luigiFriday, "R1")
	w.booked("acct_1", luigiFriday, "R1") // the provider answered the same key with the same booking
	if id, err := w.resolve(`{}`); err != nil || id != "R1" {
		t.Errorf("resolved %q, %v; want R1", id, err)
	}
}

func TestAnOpenCancelOfTheBookingRefuses(t *testing.T) {
	for _, state := range []string{"AUTHORIZED", "UNKNOWN", "FAILED", "CANCELLED"} {
		t.Run(state, func(t *testing.T) {
			w := newReferenceWorld(t)
			w.booked("acct_1", luigiFriday, "R1")
			w.cancelled("acct_1", "R1", state)
			if id, err := w.resolve(`{}`); !errors.Is(err, errSupersedeUnknown) {
				t.Errorf("resolved %q, %v; want errSupersedeUnknown", id, err)
			}
		})
	}
}

func TestABookingOfAnEarlierSegmentResolves(t *testing.T) {
	w := newReferenceWorld(t)
	w.booked("acct_1", luigiFriday, "R1") // in conv_1
	w.n++
	id, _, err := Submit(w.ctx, w.app, Request{AccountID: "acct_1", ConversationID: "conv_2", TriggerEventID: fmt.Sprintf("evt_%d", w.n), Text: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_engine_runs SET lineage_root = $2 WHERE run_id = $1`, id, supersedeConv); err != nil {
		t.Fatal(err)
	}
	st, err := w.e.load(w.ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	def, _ := w.e.cfg.Catalog.Lookup("table.cancel")
	if got, err := w.e.resolveBooking(w.ctx, w.e.cfg.DB, &st, def, json.RawMessage(`{}`)); err != nil || got != "R1" {
		t.Errorf("resolved %q, %v; want R1 from the predecessor segment", got, err)
	}
}

func (w *supersedeWorld) count(query string) int {
	w.t.Helper()
	var n int
	if err := w.admin.QueryRowContext(w.ctx, query).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

// finish ends the run by hand, so that the open work of the conversation stays under MaxOpenGoals.
func (w *supersedeWorld) finish(runID string) {
	w.t.Helper()
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_engine_runs SET status = 'CANCELLED' WHERE run_id = $1`, runID); err != nil {
		w.t.Fatal(err)
	}
}

// Once a refused reference was reported, the run is not resolved again: a booking made since is not cancelled, and the run ends CANCELLED.
// A report of another reason (a run that paused and resumed) does not stop it.
func TestAReportedRefusalIsNotResolvedAgain(t *testing.T) {
	w := newReferenceWorld(t)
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
			w := newReferenceWorld(t)
			w.booked("acct_1", luigiFriday, "R1")
			for _, code := range tc.codes {
				w.refusedCancel("acct_1", code)
			}
			_, err := w.resolve(`{"time":"19:00"}`)
			if got := heldRefused(t, err); got != tc.refused {
				t.Errorf("refused = %v, want %v", got, tc.refused)
			}
		})
	}
}
