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

	"github.com/robotelos/robotelos/runtime/dataplane/internal/planning/behavior"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// Gap (a) of design-cancel-with-approval.md, 3.7: while the person's question about a superseding step is open, another run of the lineage
// makes the same thing again under the stored key of the pinned resource. The provider answers that key with the pinned resource, so the
// superseding step must not be created at the yes. The check sits where the superseding Operation is created, under the supersede lock.

// pair names a superseded capability, the capability that supersedes it, the field that names the resource and the reference fields. The
// engine logic under test reads only these declarations; the second pair is invented to show that nothing depends on the first's names.
type pair struct {
	made, ender, field string
	reference          []string
	input              string // the input the resource is made with
	other              string // another input: another stored key
}

var (
	tablePair = pair{
		made: "table.book", ender: "table.cancel", field: "reservation_id", reference: []string{"date", "party_size", "time"},
		input: `{"date":"2026-12-11","party_size":2,"time":"19:00"}`, other: `{"date":"2026-12-12","party_size":4,"time":"20:00"}`,
	}
	slotPair = pair{
		made: "slot.hold", ender: "slot.release", field: "hold_ref", reference: []string{"venue", "day"},
		input: `{"day":"monday","venue":"hall"}`, other: `{"day":"tuesday","venue":"yard"}`,
	}
)

// madeKey is the step key of every step that makes the resource: the same step with the same input gets the same stored key.
const madeKey = "c/aaaaaaaa/made"

func (p pair) catalog(approval bool) staleCatalog {
	props := map[string]any{}
	for _, f := range p.reference {
		props[f] = map[string]any{"type": "string"}
	}
	props["party_size"] = map[string]any{"type": "integer"}
	made := taskplanner.CapabilityDef{
		ID: p.made, Version: "1", Kind: taskplanner.KindAction, RetrySafe: true,
		InputSchema: map[string]any{"type": "object", "properties": props}, Outputs: []string{"status", p.field},
	}
	ender := taskplanner.CapabilityDef{
		ID: p.ender, Version: "1", Kind: taskplanner.KindAction, RetrySafe: true, RequiresApproval: approval,
		InputSchema: map[string]any{"type": "object", "properties": props}, Outputs: []string{"status"},
		Supersedes: []taskplanner.Supersede{{Capability: p.made, Field: p.field, Reference: p.reference}},
	}
	return staleCatalog{p.made: made, p.ender: ender}
}

type heldWorld struct {
	*supersedeWorld
	p pair
}

func newHeldWorld(t *testing.T, p pair, approval bool) *heldWorld {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	sch := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	e, err := New(Config{
		DB: pgtest.OpenDB(t, sch.Engine, 4), Owner: "engine-H", Model: staleModel{}, Policy: staleAllow{},
		Catalog: p.catalog(approval), Providers: map[string]Provider{}, Progress: ProgressPolicy{Off: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &heldWorld{supersedeWorld: &supersedeWorld{t: t, ctx: ctx, e: e, admin: pgtest.OpenDB(t, sch.Admin, 2), app: pgtest.OpenDB(t, sch.App, 2)}, p: p}
}

// land is a step that makes the resource with the input, in a new finished run of the account, in the state. A SUCCEEDED step names id.
func (w *heldWorld) land(account, input, state, id string) {
	w.t.Helper()
	st := w.run(account)
	result := fmt.Sprintf(`{"status":"confirmed",%q:%q}`, w.p.field, id)
	if err := w.step(st, madeKey, w.p.made, input, state, result); err != nil {
		w.t.Fatal(err)
	}
	w.finish(st.ID)
}

// asker is the run that asks the person about the superseding step "end": its plan has the one step, marked to wait for a yes.
func (w *heldWorld) asker() *runState {
	w.t.Helper()
	st := w.run("acct_1")
	plan := taskplanner.Plan{
		Format: "test", Digest: "sha256:0123456789abcdef", Goal: taskplanner.PlanGoal{Statement: "end it"},
		Steps: []taskplanner.Step{{Key: "end", Capability: w.p.ender, Input: json.RawMessage(`{}`), Approval: true}},
		Pins:  []taskplanner.CapabilityPin{{Capability: w.p.ender, Version: "1"}},
	}
	plan, err := plan.WithStepInput("end", json.RawMessage(`{}`)) // the digest is computed
	if err != nil {
		w.t.Fatal(err)
	}
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_engine_runs SET plan = $2::json WHERE run_id = $1`, st.ID, string(mustJSON(plan))); err != nil {
		w.t.Fatal(err)
	}
	return w.reload(st.ID)
}

// ask opens the question of the asker's step.
func (w *heldWorld) ask(st *runState) error {
	w.t.Helper()
	return w.e.openApproval(w.ctx, st, behavior.AwaitRequest{NodeKey: "await:end"})
}

// yes approves the open question by hand and reads the run again.
func (w *heldWorld) yes(st *runState) *runState {
	w.t.Helper()
	if _, err := w.admin.ExecContext(w.ctx, `
		UPDATE robotelos_engine_waits SET status = 'RESOLVED', resolution = 'APPROVED' WHERE run_id = $1 AND kind = 'APPROVAL' AND status = 'OPEN'`, st.ID); err != nil {
		w.t.Fatal(err)
	}
	return w.reload(st.ID)
}

// create is the creation of the superseding Operation after the yes.
func (w *heldWorld) create(st *runState) error {
	w.t.Helper()
	def, _ := w.e.cfg.Catalog.Lookup(w.p.ender)
	return w.e.createBoundOp(w.ctx, st, op{Key: opKeyFor(st.Plan, "cap:end"), Kind: "capability", Capability: w.p.ender, Input: json.RawMessage(`{}`)}, def, "end")
}

func (w *heldWorld) enders() int {
	w.t.Helper()
	return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = '` + w.p.ender + `'`)
}

// asked makes the resource R1, asks about ending it and returns the asking run.
func (w *heldWorld) asked() *runState {
	w.t.Helper()
	w.land("acct_1", w.p.input, "SUCCEEDED", "R1")
	st := w.asker()
	if err := w.ask(st); err != nil {
		w.t.Fatalf("the question was not opened: %v", err)
	}
	return w.reload(st.ID)
}

// requireHeld asserts the refusal of the new rule: not an unknown outcome, and no superseding Operation written.
func (w *heldWorld) requireHeld(err error) {
	w.t.Helper()
	if !errors.Is(err, errHeldByOther) {
		w.t.Fatalf("err = %v, want errHeldByOther", err)
	}
	if errors.Is(err, errSupersedeUnknown) {
		w.t.Error("the refusal wraps errSupersedeUnknown: the run would pause as an unknown outcome")
	}
	if n := w.enders(); n != 0 {
		w.t.Errorf("%d superseding operations written, want none", n)
	}
}

func (w *heldWorld) requireCreated(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatalf("the superseding step was refused: %v", err)
	}
	if n := w.enders(); n != 1 {
		w.t.Fatalf("%d superseding operations written, want 1", n)
	}
}

// The core case, for both pairs: a same-key step that is in flight when the yes arrives holds the superseding step back, and the run ends
// CANCELLED with HELD_BY_OTHER, told once.
func TestASameKeyStepInFlightAtTheYesIsRefusedAndTheRunEndsOnce(t *testing.T) {
	for _, p := range []pair{tablePair, slotPair} {
		t.Run(p.ender, func(t *testing.T) {
			w := newHeldWorld(t, p, true)
			st := w.asked()
			w.land("acct_1", p.input, "AUTHORIZED", "")
			st = w.yes(st)
			err := w.create(st)
			w.requireHeld(err)
			key := opKeyFor(st.Plan, "cap:end")
			if handled, _, rerr := w.e.bookingRefusal(w.ctx, st, key, err); !handled || rerr != nil {
				t.Fatalf("the refusal was not handled: %v, %v", handled, rerr)
			}
			report := stopReportKey(st, stopHeldByOther)
			if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key = '` + report + `'`); n != 1 {
				t.Fatalf("%d reports %s, want 1", n, report)
			}
			w.exec(`UPDATE robotelos_engine_operations SET state = 'SUCCEEDED', attempt = 1, result = '{}', result_digest = 'sha256:00' WHERE op_key = $1`, report)
			// The next pass of the run goes on with the reported refusal and does not decide the step again.
			st = w.reload(st.ID)
			if handled, _, rerr := w.e.earlierBookingRefusal(w.ctx, st); !handled || rerr != nil {
				t.Fatalf("the reported refusal did not go on: %v, %v", handled, rerr)
			}
			var status string
			if err := w.admin.QueryRowContext(w.ctx, `SELECT status FROM robotelos_engine_runs WHERE run_id = $1`, st.ID).Scan(&status); err != nil || status != "CANCELLED" {
				t.Errorf("run status = %q, %v; want CANCELLED", status, err)
			}
			if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/stop/%'`); n != 1 {
				t.Errorf("%d stop reports, want exactly 1", n)
			}
			if n := w.enders(); n != 0 {
				t.Errorf("%d superseding operations written, want none", n)
			}
		})
	}
}

// Every state of a same-key step that arrives during the question, and whether it holds the superseding step back.
func TestTheStateOfASameKeyStepDuringTheQuestionDecides(t *testing.T) {
	for _, tc := range []struct {
		state string
		held  bool
	}{
		{"AUTHORIZED", true},
		{"DISPATCHING", true},
		{"UNKNOWN", true},
		{"SUCCEEDED", true}, // outside the pinned set: another run was told that it holds the resource
		{"FAILED", true},    // outside the pinned set: may have taken effect at the provider under the key (fail closed)
		{"CANCELLED", true}, // outside the pinned set, sent and then cancelled: may have taken effect
		{"CANCELLED_UNSENT", false},
	} {
		t.Run(tc.state, func(t *testing.T) {
			w := newHeldWorld(t, tablePair, true)
			st := w.asked()
			w.land("acct_1", tablePair.input, tc.state, "R1")
			err := w.create(w.yes(st))
			if tc.held {
				w.requireHeld(err)
				return
			}
			w.requireCreated(err)
		})
	}
}

// A same-key step that is still open or of unknown outcome when the question would be asked makes the question futile: it is not asked.
// A same-key step that ended before the question (succeeded, failed or cancelled) is in the pinned set instead.
func TestASameKeyStepThatHoldsAtTheOpenRefusesTheQuestion(t *testing.T) {
	for _, state := range []string{"AUTHORIZED", "DISPATCHING", "UNKNOWN"} {
		t.Run(state, func(t *testing.T) {
			w := newHeldWorld(t, tablePair, true)
			w.land("acct_1", tablePair.input, "SUCCEEDED", "R1")
			w.land("acct_1", tablePair.input, state, "R1")
			st := w.asker()
			if err := w.ask(st); !errors.Is(err, errHeldByOther) || errors.Is(err, errSupersedeUnknown) {
				t.Fatalf("ask = %v, want errHeldByOther", err)
			}
			if n := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`); n != 0 {
				t.Errorf("%d questions opened, want none", n)
			}
		})
	}
}

// The steps of the pinned set do not hold the superseding step back: every step under the key that had ended before the question is part
// of it, a replay that succeeded as well as one that failed or was cancelled.
func TestTheRowsOfThePinnedSetDoNotBlock(t *testing.T) {
	w := newHeldWorld(t, tablePair, true)
	w.land("acct_1", tablePair.input, "SUCCEEDED", "R1")
	w.land("acct_1", tablePair.input, "SUCCEEDED", "R1") // replayed under the same key
	w.land("acct_1", tablePair.input, "FAILED", "")
	w.land("acct_1", tablePair.input, "CANCELLED", "")
	w.land("acct_1", tablePair.input, "CANCELLED_UNSENT", "")
	st := w.asker()
	if err := w.ask(st); err != nil {
		t.Fatal(err)
	}
	if rows := w.pinnedSetSize(); rows != 5 {
		t.Fatalf("the pinned set has %d rows, want the five that had ended", rows)
	}
	w.requireCreated(w.create(w.yes(w.reload(st.ID))))
}

// The case the rule was changed for: a step under the key failed, and its retry under the same key succeeded, before the question. The
// question is asked and the yes creates the superseding step; the failed step is not taken for something that came in between.
func TestAFailedAttemptThenASuccessfulRetryDoesNotHoldTheSupersedingStepBack(t *testing.T) {
	for _, p := range []pair{tablePair, slotPair} {
		t.Run(p.ender, func(t *testing.T) {
			w := newHeldWorld(t, p, true)
			w.land("acct_1", p.input, "FAILED", "")
			w.land("acct_1", p.input, "SUCCEEDED", "R1")
			st := w.asker()
			if err := w.ask(st); err != nil {
				t.Fatalf("the question was not opened: %v", err)
			}
			w.requireCreated(w.create(w.yes(w.reload(st.ID))))
		})
	}
}

// A step under the key that fails while the question is open is outside the pinned set and still holds the superseding step back at the
// yes. The next question pins it, as it had ended by then, and its yes creates the superseding step.
func TestAFailedStepDuringTheQuestionRefusesAndTheNextQuestionGoesThrough(t *testing.T) {
	w := newHeldWorld(t, tablePair, true)
	st := w.asked()
	w.land("acct_1", tablePair.input, "FAILED", "")
	w.requireHeld(w.create(w.yes(st)))
	w.finish(st.ID)
	next := w.asker()
	if err := w.ask(next); err != nil {
		t.Fatalf("the next question was not opened: %v", err)
	}
	w.requireCreated(w.create(w.yes(w.reload(next.ID))))
}

// pinnedSetSize is the number of steps in the pinned set of the open question.
func (w *heldWorld) pinnedSetSize() int {
	w.t.Helper()
	var rows int
	if err := w.admin.QueryRowContext(w.ctx, `SELECT json_array_length(payload->'`+pinnedRowsKey+`'->'rows') FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`).Scan(&rows); err != nil {
		w.t.Fatal(err)
	}
	return rows
}

// A step with another input has another stored key: in flight or of unknown outcome, it does not hold the superseding step back.
func TestADifferentKeyStepDoesNotBlock(t *testing.T) {
	for _, state := range []string{"AUTHORIZED", "UNKNOWN"} {
		t.Run(state, func(t *testing.T) {
			w := newHeldWorld(t, tablePair, true)
			st := w.asked()
			w.land("acct_1", tablePair.other, state, "")
			w.requireCreated(w.create(w.yes(st)))
		})
	}
}

// Another account's steps are never read: its same-key step, with the same key text, does not hold this account's step back.
func TestAnotherAccountsSameKeyStepIsNeverRead(t *testing.T) {
	w := newHeldWorld(t, tablePair, true)
	st := w.asked()
	w.land("acct_2", tablePair.input, "AUTHORIZED", "")
	w.land("acct_2", tablePair.input, "SUCCEEDED", "R1")
	w.requireCreated(w.create(w.yes(st)))
}

// A resource whose succeeded steps carry two stored keys is refused at the open: the engine does not pick one.
func TestAResourceWithTwoStoredKeysIsRefusedAtTheOpen(t *testing.T) {
	w := newHeldWorld(t, tablePair, true)
	w.land("acct_1", tablePair.input, "SUCCEEDED", "R1")
	st := w.run("acct_1")
	if err := w.step(st, "c/dddddddd/made", tablePair.made, tablePair.input, "SUCCEEDED", `{"status":"confirmed","reservation_id":"R1"}`); err != nil {
		t.Fatal(err)
	}
	w.finish(st.ID)
	if err := w.ask(w.asker()); !errors.Is(err, errHeldByOther) {
		t.Fatalf("ask = %v, want errHeldByOther", err)
	}
}

// A question opened without the pinned set (an older binary, or a payload that was changed) binds nothing.
func TestAPinWithoutTheSetFailsClosed(t *testing.T) {
	w := newHeldWorld(t, tablePair, true)
	st := w.asked()
	w.exec(`UPDATE robotelos_engine_waits SET payload = (payload::jsonb - '` + pinnedRowsKey + `')::json WHERE kind = 'APPROVAL'`)
	err := w.create(w.yes(st))
	if !errors.Is(err, errBookingChanged) {
		t.Fatalf("err = %v, want errBookingChanged", err)
	}
	if n := w.enders(); n != 0 {
		t.Errorf("%d superseding operations written, want none", n)
	}
}

// Once the superseding Operation exists, a later same-key step is held by the release rule (supersede.go), and a retry of the creation, after
// a crash, is not refused by a step that came after it.
func TestOnceCreatedALaterStepIsHeldAndARetryIsNotRefused(t *testing.T) {
	w := newHeldWorld(t, tablePair, true)
	st := w.yes(w.asked())
	w.requireCreated(w.create(st))
	later := w.run("acct_1")
	err := w.e.createOp(w.ctx, later, op{Key: madeKey, Kind: "capability", Capability: tablePair.made, Input: json.RawMessage(tablePair.input)})
	if !errors.Is(err, errSupersedeUnknown) {
		t.Fatalf("a later same-key step = %v, want errSupersedeUnknown", err)
	}
	w.finish(later.ID)
	// A same-key row written around the rule, as a writer of the table could: the retry of the creation must still not be refused.
	other := w.run("acct_1")
	w.exec(`INSERT INTO robotelos_engine_operations (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state)
		SELECT $1, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, 'AUTHORIZED'
		  FROM robotelos_engine_operations WHERE capability = $2 AND state = 'SUCCEEDED'`, other.ID, tablePair.made)
	w.finish(other.ID)
	if err := w.create(w.reload(st.ID)); err != nil {
		t.Errorf("the retry of the creation was refused: %v", err)
	}
	if n := w.enders(); n != 1 {
		t.Errorf("%d superseding operations, want 1", n)
	}
}

// Without a question (the unpinned path), the rule applies at the bind, in the same transaction: a same-key step that is open or of unknown
// outcome holds it back; a step that ended (succeeded, failed or cancelled, sent or not) is part of what is known and does not.
func TestWithoutAQuestionASameKeyStepInFlightRefuses(t *testing.T) {
	for _, tc := range []struct {
		state string
		held  bool
	}{
		{"AUTHORIZED", true}, {"DISPATCHING", true}, {"UNKNOWN", true},
		{"FAILED", false}, {"CANCELLED", false}, {"SUCCEEDED", false}, {"CANCELLED_UNSENT", false},
	} {
		t.Run(tc.state, func(t *testing.T) {
			w := newHeldWorld(t, tablePair, false)
			w.land("acct_1", tablePair.input, "SUCCEEDED", "R1")
			w.land("acct_1", tablePair.input, tc.state, "R1")
			w.land("acct_2", tablePair.input, "AUTHORIZED", "")
			st := w.run("acct_1")
			def, _ := w.e.cfg.Catalog.Lookup(tablePair.ender)
			err := w.e.createBoundOp(w.ctx, st, op{Key: "c/cccccccc/end", Kind: "capability", Capability: tablePair.ender, Input: json.RawMessage(`{}`)}, def, "end")
			if tc.held {
				w.requireHeld(err)
				return
			}
			w.requireCreated(err)
		})
	}
}

// The pinned set is the engine's: OpenApprovals does not show it, nor the pinned resource.
func TestOpenApprovalsShowNeitherThePinNorTheSet(t *testing.T) {
	w := newHeldWorld(t, tablePair, true)
	w.asked()
	all, err := OpenApprovals(w.ctx, w.app, "acct_1", supersedeConv)
	if err != nil || len(all) != 1 {
		t.Fatalf("open approvals: %v, %v", all, err)
	}
	payload := string(all[0].Payload)
	for _, hidden := range []string{pinnedRowsKey, pinnedBookingKey, "R1", "c/aaaaaaaa"} {
		if strings.Contains(payload, hidden) {
			t.Errorf("the open approval shows %q: %s", hidden, payload)
		}
	}
}

func (w *heldWorld) exec(q string, args ...any) {
	w.t.Helper()
	if _, err := w.admin.ExecContext(w.ctx, q, args...); err != nil {
		w.t.Fatalf("%s: %v", q, err)
	}
}
