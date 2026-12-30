//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// The release rule of the idempotency key (docs/architecture/design-superseding-capabilities.md): a step that books the same thing again
// after a done step of a declared superseding capability named its resource gets a new key, and nothing else does.

func supersedeCatalog(declare bool) staleCatalog {
	book := taskplanner.CapabilityDef{
		ID: "table.book", Version: "1", Kind: taskplanner.KindAction, Approval: taskplanner.AskUnattended, RetrySafe: true,
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{"party_size": map[string]any{"type": "string"}}},
		Outputs:     []string{"status", "reservation_id"}, Outcome: confirmedOutcome,
		Makes: &taskplanner.Thing{Type: "reservation", ID: "reservation_id", Starts: []string{"date", "time"}, Keeps: []string{"party_size", "restaurant_name"}},
	}
	cancel := taskplanner.CapabilityDef{
		ID: "table.cancel", Version: "1", Kind: taskplanner.KindAction, RetrySafe: true, Approval: taskplanner.AskAlways,
		InputSchema: map[string]any{"type": "object"}, Outputs: []string{"status", "reservation_id"},
	}
	if declare {
		cancel.Ends = &taskplanner.Ending{Type: "reservation", Input: "reservation_id"}
	}
	return staleCatalog{"table.book": book, "table.cancel": cancel}
}

var confirmedOutcome = &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"confirmed"`)}

type supersedeWorld struct {
	t     *testing.T
	ctx   context.Context
	e     *Engine
	admin *sql.DB
	app   *sql.DB
	n     int
}

func newSupersedeWorld(t *testing.T, declare bool) *supersedeWorld {
	t.Helper()
	return worldOf(t, supersedeCatalog(declare), nil)
}

// worldOf is a world with the catalog. Every capability is one of the same source, except those that sources names another one for.
func worldOf(t *testing.T, catalog staleCatalog, sources map[string]string) *supersedeWorld {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	sch := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	providers := map[string]Provider{}
	for id := range catalog {
		providers[id] = sourced(cmp.Or(sources[id], "bistro.example"))
	}
	e, err := New(Config{
		DB: pgtest.OpenDB(t, sch.Engine, 4), Owner: "engine-S", Model: staleModel{}, Policy: staleAllow{},
		Catalog: catalog, Providers: providers, Progress: ProgressPolicy{Off: true}, KeepThings: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return &supersedeWorld{t: t, ctx: ctx, e: e, admin: pgtest.OpenDB(t, sch.Admin, 2), app: pgtest.OpenDB(t, sch.App, 2)}
}

// run submits a new run of the conversation, started by alice, and reads it.
func (w *supersedeWorld) run(account string) *runState {
	w.t.Helper()
	return w.runOf(account, supersedeConv, "alice")
}

func (w *supersedeWorld) runOf(account, conversation, person string) *runState {
	w.t.Helper()
	w.n++
	id, _, err := Submit(w.ctx, w.app, Request{
		AgentID: "agent", AdmissionsPerMinute: 1000, AccountID: account, ConversationID: conversation, TriggerEventID: fmt.Sprintf("evt_%d", w.n), Text: "x", Origin: Origin{Principal: person},
	})
	if err != nil {
		w.t.Fatal(err)
	}
	st, err := w.e.load(w.ctx, id)
	if err != nil {
		w.t.Fatal(err)
	}
	return &st
}

const supersedeConv = "conv_1"

const bookKey = "c/aaaaaaaa/book"

// step creates the Operation, then sets how it ended by hand (the provider is not part of what is tested here). What a step made that
// succeeded is kept as the engine keeps it.
func (w *supersedeWorld) step(st *runState, key, capability, input, state, result string) error {
	w.t.Helper()
	if err := w.e.createOp(w.ctx, st, op{Key: key, Kind: "capability", Capability: capability, Input: json.RawMessage(input)}); err != nil {
		return err
	}
	if state == "AUTHORIZED" {
		return nil
	}
	attempt := 1
	if state == "CANCELLED_UNSENT" { // cancelled before it was ever sent
		state, attempt = "CANCELLED", 0
	}
	var res any
	digest := any(nil)
	if state == "SUCCEEDED" {
		res, digest = result, "sha256:00"
	}
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_engine_operations SET state = $3, attempt = $6, dispatch_epoch = 1, result = $4, result_digest = $5
		WHERE run_id = $1 AND op_key = $2`, st.ID, key, state, res, digest, attempt); err != nil {
		w.t.Fatal(err)
	}
	if state == "SUCCEEDED" {
		w.keep(st, op{Key: key, Kind: "capability", Capability: capability, Input: json.RawMessage(input)}, result)
	}
	return nil
}

func (w *supersedeWorld) keep(st *runState, o op, result string) {
	w.t.Helper()
	planned := *st
	planned.Plan = &taskplanner.Plan{}
	tx, err := w.e.cfg.DB.BeginTx(w.ctx, nil)
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := w.e.keepThing(w.ctx, tx, &planned, o, json.RawMessage(result)); err != nil {
		w.t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		w.t.Fatal(err)
	}
}

func (w *supersedeWorld) book(account, id string) (key string) {
	w.t.Helper()
	st := w.run(account)
	if err := w.step(st, bookKey, "table.book", `{"party_size":"2"}`, "SUCCEEDED", `{"status":"confirmed","reservation_id":"`+id+`"}`); err != nil {
		w.t.Fatal(err)
	}
	return w.keyOf(st.ID, bookKey)
}

func (w *supersedeWorld) cancel(account, id, state string) {
	w.t.Helper()
	st := w.run(account)
	if err := w.step(st, "c/bbbbbbbb/cancel", "table.cancel", `{"reservation_id":"`+id+`"}`, state, `{"status":"cancelled","reservation_id":"`+id+`"}`); err != nil {
		w.t.Fatal(err)
	}
}

func (w *supersedeWorld) keyOf(runID, opKey string) string {
	w.t.Helper()
	var k string
	if err := w.admin.QueryRowContext(w.ctx, `SELECT idempotency_key FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2`, runID, opKey).Scan(&k); err != nil {
		w.t.Fatal(err)
	}
	return k
}

func TestBookCancelBookGetsANewKeyAndARetryKeepsIt(t *testing.T) {
	w := newSupersedeWorld(t, true)
	first := w.book("acct_1", "R1")
	w.cancel("acct_1", "R1", "SUCCEEDED")
	st := w.run("acct_1")
	if err := w.step(st, bookKey, "table.book", `{"party_size":"2"}`, "AUTHORIZED", ""); err != nil {
		t.Fatal(err)
	}
	second := w.keyOf(st.ID, bookKey)
	if second != first+"/1" {
		t.Errorf("the second booking has key %q, want %q (the first key and /1)", second, first+"/1")
	}
	// A retry: the same run decides again, and the next run that asks for the same table, with no further cancel, gets the same new key.
	again, err := w.e.load(w.ctx, st.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.e.createOp(w.ctx, &again, op{Key: bookKey, Kind: "capability", Capability: "table.book", Input: json.RawMessage(`{"party_size":"2"}`)}); err != nil {
		t.Fatal(err)
	}
	if got := w.keyOf(st.ID, bookKey); got != second {
		t.Errorf("a retry changed the key to %q, want %q", got, second)
	}
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_engine_operations SET state = 'SUCCEEDED', attempt = 1, result = '{"status":"confirmed","reservation_id":"R2"}', result_digest = 'sha256:00' WHERE run_id = $1 AND op_key = $2`, st.ID, bookKey); err != nil {
		t.Fatal(err)
	}
	if got := w.book("acct_1", "R2"); got != second {
		t.Errorf("the booking of a later run with no cancel in between has key %q, want the new key %q", got, second)
	}
}

// The operator takes the cancellation out of service: what it cancelled before stays cancelled, for the key and for the list of things.
func TestWhatWasEndedStaysEndedWithoutTheProviderThatEndedIt(t *testing.T) {
	w := newSupersedeWorld(t, true)
	first := w.book("acct_1", "R1")
	w.cancel("acct_1", "R1", "SUCCEEDED")
	offered := supersedeCatalog(true)
	delete(offered, "table.cancel")
	w.e.cfg.Known, w.e.cfg.Catalog = w.e.cfg.Catalog, offered
	delete(w.e.cfg.Providers, "table.cancel")
	left, err := w.e.currentThings(w.ctx, w.e.cfg.DB, ThingReader{Account: "acct_1", Principal: "alice"}, []string{"reservation"}, nil, nil, w.e.now(), 5)
	if err != nil || len(left) != 0 {
		t.Errorf("%d things are left, want none: %v", len(left), err)
	}
	if got := w.book("acct_1", "R2"); got != first+"/1" {
		t.Errorf("the second booking has key %q, want %q", got, first+"/1")
	}
}

func TestBookBookWithoutACancelKeepsOneKey(t *testing.T) {
	w := newSupersedeWorld(t, true)
	first := w.book("acct_1", "R1")
	if got := w.book("acct_1", "R1"); got != first {
		t.Errorf("a second booking with no cancel has key %q, want %q (PR 85)", got, first)
	}
}

func TestACancelOfAnotherReservationDoesNotReleaseTheKey(t *testing.T) {
	w := newSupersedeWorld(t, true)
	first := w.book("acct_1", "R1")
	w.cancel("acct_1", "R9", "SUCCEEDED")
	if got := w.book("acct_1", "R1"); got != first {
		t.Errorf("key %q after a cancel of another reservation, want %q", got, first)
	}
}

func TestARepeatedCancelOfOneReservationReleasesOnce(t *testing.T) {
	w := newSupersedeWorld(t, true)
	first := w.book("acct_1", "R1")
	w.cancel("acct_1", "R1", "SUCCEEDED")
	w.cancel("acct_1", "R1", "SUCCEEDED")
	if got := w.book("acct_1", "R2"); got != first+"/1" {
		t.Errorf("key %q after two cancels of one reservation, want %q", got, first+"/1")
	}
}

func TestEveryReleasedReservationCountsOnce(t *testing.T) {
	w := newSupersedeWorld(t, true)
	first := w.book("acct_1", "R1")
	w.cancel("acct_1", "R1", "SUCCEEDED")
	if got := w.book("acct_1", "R2"); got != first+"/1" {
		t.Fatalf("second key %q", got)
	}
	w.cancel("acct_1", "R2", "SUCCEEDED")
	if got := w.book("acct_1", "R3"); got != first+"/2" {
		t.Errorf("third key %q, want %q", got, first+"/2")
	}
}

// An outcome that is not known does not release the key, and the later step is not sent under the old key either: the provider would answer
// with the old booking as if it were the new one.
func TestAnUnknownCancelDoesNotReleaseAndTheRebookingIsNotSentWithTheOldKey(t *testing.T) {
	for _, state := range []string{"UNKNOWN", "DISPATCHING", "AUTHORIZED", "FAILED", "CANCELLED"} {
		t.Run(state, func(t *testing.T) {
			w := newSupersedeWorld(t, true)
			w.book("acct_1", "R1")
			w.cancel("acct_1", "R1", state)
			st := w.run("acct_1")
			err := w.e.createOp(w.ctx, st, op{Key: bookKey, Kind: "capability", Capability: "table.book", Input: json.RawMessage(`{"party_size":"2"}`)})
			if !errors.Is(err, errSupersedeUnknown) {
				t.Fatalf("createOp = %v, want errSupersedeUnknown", err)
			}
			var n int
			if err := w.admin.QueryRowContext(w.ctx, `SELECT count(*) FROM robotelos_engine_operations WHERE run_id = $1`, st.ID).Scan(&n); err != nil || n != 0 {
				t.Errorf("%d operations written for the rebooking (%v), want none", n, err)
			}
		})
	}
}

// A FAILED row does not tell a refusal from a result that was lost (the engine writes FAILED for both), so a rebooking waits for a person
// and is not sent under the old key. A step that was cancelled before it was ever sent (attempt 0) did nothing: it neither blocks nor
// releases. A cancelled step that was sent may have taken effect, and blocks.
func TestACancelThatWasNeverSentNeitherBlocksNorReleases(t *testing.T) {
	w := newSupersedeWorld(t, true)
	first := w.book("acct_1", "R1")
	w.cancel("acct_1", "R1", "CANCELLED_UNSENT")
	if got := w.book("acct_1", "R1"); got != first {
		t.Errorf("key %q after a cancel that was never sent, want %q", got, first)
	}
}

func TestWithoutADeclarationTheKeyStaysTheOldOne(t *testing.T) {
	w := newSupersedeWorld(t, false)
	first := w.book("acct_1", "R1")
	w.cancel("acct_1", "R1", "SUCCEEDED")
	if got := w.book("acct_1", "R1"); got != first {
		t.Errorf("key %q with no declaration, want %q", got, first)
	}
}

// Another account's conversation with the same id and the same resource id is another world: its cancel releases nothing here.
func TestACancelOfAnotherAccountDoesNotReleaseTheKey(t *testing.T) {
	w := newSupersedeWorld(t, true)
	w.book("acct_2", "R1")
	first := w.book("acct_1", "R1")
	w.cancel("acct_2", "R1", "SUCCEEDED")
	if got := w.book("acct_1", "R1"); got != first {
		t.Errorf("key %q after a cancel in another account, want %q", got, first)
	}
	// and an unknown cancel of the other account blocks nothing
	w.cancel("acct_2", "R1", "UNKNOWN")
	st := w.run("acct_1")
	if err := w.step(st, bookKey, "table.book", `{"party_size":"2"}`, "AUTHORIZED", ""); err != nil {
		t.Errorf("another account's unknown cancel blocked the booking: %v", err)
	}
}

// A rebooking that is decided while a cancel of the conversation is being decided waits for it: it sees the cancel once that committed, and
// is held back. It is never keyed old after the cancel row committed. The test plays the cancel's transaction by hand: it takes the lock of
// the account, and writes the cancel row, while the rebooking is decided from another run.
func TestARebookingDecidedWhileACancelIsBeingDecidedWaitsForIt(t *testing.T) {
	w := newSupersedeWorld(t, true)
	w.book("acct_1", "R1")
	cancelRun := w.run("acct_1")
	rebookRun := w.run("acct_1")

	hold, err := w.admin.BeginTx(w.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback() }()
	if _, err := hold.ExecContext(w.ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "supersede/acct_1"); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- w.e.createOp(w.ctx, rebookRun, op{Key: bookKey, Kind: "capability", Capability: "table.book", Input: json.RawMessage(`{"party_size":"2"}`)})
	}()
	select {
	case err := <-done:
		t.Fatalf("the rebooking was decided while the endings of the account were locked: %v", err)
	case <-time.After(700 * time.Millisecond):
	}
	if _, err := hold.ExecContext(w.ctx, `
		INSERT INTO robotelos_engine_operations (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state)
		VALUES ($1, 'c/bbbbbbbb/cancel', 'acct_1', 'capability', 'table.cancel', '{"reservation_id":"R1"}', 'sha256:00', 'k', 'AUTHORIZED')`, cancelRun.ID); err != nil {
		t.Fatal(err)
	}
	if err := hold.Commit(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, errSupersedeUnknown) {
			t.Errorf("the rebooking decided after the cancel committed returned %v, want errSupersedeUnknown (never the old key)", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the rebooking did not go on after the cancel committed")
	}
	var n int
	if err := w.admin.QueryRowContext(w.ctx, `SELECT count(*) FROM robotelos_engine_operations WHERE run_id = $1`, rebookRun.ID).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d rows for the rebooking (%v), want none", n, err)
	}
}

// refusedCancel makes a FAILED step of the cancel of R1 in a new run of the account, with the outcome code ("" for none, NOT_APPLIED
// for a refusal with the provider's evidence that nothing was done).
func (w *supersedeWorld) refusedCancel(account, code string) {
	w.t.Helper()
	st := w.run(account)
	if err := w.step(st, "c/bbbbbbbb/cancel", "table.cancel", `{"reservation_id":"R1"}`, "FAILED", ""); err != nil {
		w.t.Fatal(err)
	}
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_engine_operations SET outcome_code = $3 WHERE run_id = $1 AND op_key = $2`,
		st.ID, "c/bbbbbbbb/cancel", code); err != nil {
		w.t.Fatal(err)
	}
}

// heldRefused is whether a held step's error says that every step holding it is a refusal with evidence; it fails the test for an error
// that is not errSupersedeUnknown.
func heldRefused(t *testing.T, err error) bool {
	t.Helper()
	if !errors.Is(err, errSupersedeUnknown) {
		t.Fatalf("err = %v, want errSupersedeUnknown", err)
	}
	h, ok := errors.AsType[*supersedeHeld](err)
	if !ok {
		t.Fatalf("err = %v carries no blockers", err)
	}
	return h.refused
}

// A cancel that the provider refused with evidence (NOT_APPLIED) still holds the rebooking back, exactly as a FAILED cancel without it
// (design-cancel-with-approval.md, 3.8, owner decision): nothing is written and the key is not released. The evidence only says what the
// person is told: a refusal when every step that holds the booking back is a refusal with evidence, otherwise an unknown outcome.
func TestARefusedCancelStillHoldsTheRebookingAndOnlyItsEvidenceIsCarried(t *testing.T) {
	for _, tc := range []struct {
		name    string
		cancels func(w *supersedeWorld)
		refused bool
	}{
		{"one refusal with evidence", func(w *supersedeWorld) { w.refusedCancel("acct_1", "NOT_APPLIED") }, true},
		{"two refusals with evidence", func(w *supersedeWorld) {
			w.refusedCancel("acct_1", "NOT_APPLIED")
			w.refusedCancel("acct_1", "NOT_APPLIED")
		}, true},
		{"a failure without evidence", func(w *supersedeWorld) { w.refusedCancel("acct_1", "") }, false},
		{"a refusal with evidence and a failure without", func(w *supersedeWorld) {
			w.refusedCancel("acct_1", "NOT_APPLIED")
			w.refusedCancel("acct_1", "")
		}, false},
		{"a refusal with evidence and an unknown cancel", func(w *supersedeWorld) {
			w.refusedCancel("acct_1", "NOT_APPLIED")
			w.cancel("acct_1", "R1", "UNKNOWN")
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newSupersedeWorld(t, true)
			w.book("acct_1", "R1")
			tc.cancels(w)
			st := w.run("acct_1")
			err := w.e.createOp(w.ctx, st, op{Key: bookKey, Kind: "capability", Capability: "table.book", Input: json.RawMessage(`{"party_size":"2"}`)})
			if got := heldRefused(t, err); got != tc.refused {
				t.Errorf("refused = %v, want %v", got, tc.refused)
			}
			var n int
			if err := w.admin.QueryRowContext(w.ctx, `SELECT count(*) FROM robotelos_engine_operations WHERE run_id = $1`, st.ID).Scan(&n); err != nil || n != 0 {
				t.Errorf("%d operations written for the rebooking (%v), want none", n, err)
			}
		})
	}
}

// Another account's cancel of the same resource id is never read: neither its evidence nor its lack of it.
func TestTheEvidenceOfAnotherAccountsCancelIsNeverRead(t *testing.T) {
	w := newSupersedeWorld(t, true)
	w.book("acct_2", "R1")
	w.book("acct_1", "R1")
	w.refusedCancel("acct_2", "NOT_APPLIED")
	w.refusedCancel("acct_1", "")
	st := w.run("acct_1")
	err := w.e.createOp(w.ctx, st, op{Key: bookKey, Kind: "capability", Capability: "table.book", Input: json.RawMessage(`{"party_size":"2"}`)})
	if heldRefused(t, err) {
		t.Error("another account's refusal with evidence was read as this account's")
	}

	w = newSupersedeWorld(t, true)
	w.book("acct_2", "R1")
	w.book("acct_1", "R1")
	w.refusedCancel("acct_2", "")
	w.refusedCancel("acct_1", "NOT_APPLIED")
	st = w.run("acct_1")
	err = w.e.createOp(w.ctx, st, op{Key: bookKey, Kind: "capability", Capability: "table.book", Input: json.RawMessage(`{"party_size":"2"}`)})
	if !heldRefused(t, err) {
		t.Error("another account's failure without evidence was read as this account's")
	}
}
