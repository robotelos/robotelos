//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// The tellings of things (tellings.go, robotelos/robotelos#943), at the level of the engine's own steps: what the result of a step
// records and takes back. That a person is told once is shown on the whole composition (scenarios, tellings_test.go).

func tellingCatalog() staleCatalog {
	return staleCatalog{
		"slot.take": taskplanner.CapabilityDef{
			ID: "slot.take", Version: "1", Kind: taskplanner.KindAction, Approval: taskplanner.AskNever, RetrySafe: true,
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"what": map[string]any{"type": "string"}}},
			Outputs:     []string{"status", "slot_id", "opens_at"}, Outcome: confirmedOutcome,
			Makes: &taskplanner.Thing{Type: "slot", ID: "slot_id", Starts: []string{"opens_at"}, Keeps: []string{"what"}, Tells: true},
		},
		"slot.drop": taskplanner.CapabilityDef{
			ID: "slot.drop", Version: "1", Kind: taskplanner.KindAction, RetrySafe: true, Approval: taskplanner.AskAlways,
			InputSchema: map[string]any{"type": "object"}, Outputs: []string{"status", "slot_id"}, Outcome: &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"dropped"`)},
			Ends: &taskplanner.Ending{Type: "slot", Input: "slot_id"},
		},
	}
}

// record runs one of the engine's steps for the result of an Operation, in a transaction of its own, as recording the result does.
func (w *supersedeWorld) record(st *runState, o op, result string, step func(*Engine, *sql.Tx, *runState, op, json.RawMessage) error) {
	w.t.Helper()
	planned := *st
	planned.Plan = &taskplanner.Plan{}
	tx, err := w.e.cfg.DB.BeginTx(w.ctx, nil)
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := step(w.e, tx, &planned, o, json.RawMessage(result)); err != nil {
		w.t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		w.t.Fatal(err)
	}
}

func (w *supersedeWorld) take(st *runState, id string, opens time.Time) {
	w.t.Helper()
	o := op{Key: "c/aaaaaaaa/take", Kind: "capability", Capability: "slot.take", Input: json.RawMessage(`{"what":"the pool"}`)}
	w.record(st, o, `{"status":"confirmed","slot_id":"`+id+`","opens_at":"`+opens.UTC().Format(time.RFC3339)+`"}`,
		func(e *Engine, tx *sql.Tx, st *runState, o op, r json.RawMessage) error {
			return e.keepTelling(w.ctx, tx, st, o, r)
		})
}

func (w *supersedeWorld) drop(st *runState, id, status string) {
	w.t.Helper()
	o := op{Key: "c/bbbbbbbb/drop", Kind: "capability", Capability: "slot.drop", Input: json.RawMessage(`{"slot_id":"` + id + `"}`)}
	w.record(st, o, `{"status":"`+status+`","slot_id":"`+id+`"}`,
		func(e *Engine, tx *sql.Tx, st *runState, o op, r json.RawMessage) error {
			return e.endTelling(w.ctx, tx, st, o, r)
		})
}

func (w *supersedeWorld) decisions() string {
	w.t.Helper()
	var s string
	if err := w.admin.QueryRowContext(w.ctx, `SELECT COALESCE(string_agg(COALESCE(decision, 'OPEN'), ',' ORDER BY created_at, telling_id), '') FROM robotelos_tellings`).Scan(&s); err != nil {
		w.t.Fatal(err)
	}
	return s
}

func (w *supersedeWorld) tellDue() bool {
	w.t.Helper()
	told, err := w.e.TellDue(w.ctx)
	if err != nil {
		w.t.Fatal(err)
	}
	return told
}

// The same thing recorded twice has one telling, and nothing is decided before its time.
func TestAThingRecordedTwiceHasOneTellingAndNothingIsDecidedEarly(t *testing.T) {
	w := worldOf(t, tellingCatalog(), nil)
	st := w.run("acct_1")
	w.take(st, "S-1", time.Now().Add(time.Hour))
	w.take(w.run("acct_1"), "S-1", time.Now().Add(2*time.Hour))
	if got := w.decisions(); got != "OPEN" {
		t.Fatalf("tellings %q, want one open", got)
	}
	if w.tellDue() {
		t.Error("a telling was decided before its time")
	}
}

// Another person's thing with the same identifier, and the same identifier in another account, are things of their own.
func TestTheTellingsOfTwoPeopleAndTwoAccountsAreApart(t *testing.T) {
	w := worldOf(t, tellingCatalog(), nil)
	w.take(w.runOf("acct_1", supersedeConv, "alice"), "S-1", time.Now().Add(time.Hour))
	w.take(w.runOf("acct_1", "conv_2", "bob"), "S-1", time.Now().Add(time.Hour))
	w.take(w.runOf("acct_2", "conv_3", "alice"), "S-1", time.Now().Add(time.Hour))
	if got := w.decisions(); got != "OPEN,OPEN,OPEN" {
		t.Fatalf("tellings %q, want three open", got)
	}
	// Bob drops his: only his telling is taken back.
	w.drop(w.runOf("acct_1", "conv_2", "bob"), "S-1", "dropped")
	var owner, account string
	if err := w.admin.QueryRowContext(w.ctx, `SELECT owner_id, account_id FROM robotelos_tellings WHERE decision = 'ENDED'`).Scan(&owner, &account); err != nil || owner != "bob" || account != "acct_1" {
		t.Errorf("the telling taken back is %s's in %s (%v), want bob's in acct_1", owner, account, err)
	}
}

// A step that ended the thing takes its telling back, and nothing is told when the time comes. A drop that did not do what it promises
// takes nothing back.
func TestAThingThatWasEndedIsNotTold(t *testing.T) {
	w := worldOf(t, tellingCatalog(), nil)
	st := w.run("acct_1")
	w.take(st, "S-1", time.Now().Add(-time.Second))
	w.drop(w.run("acct_1"), "S-1", "refused")
	if got := w.decisions(); got != "OPEN" {
		t.Fatalf("after a drop that was refused the telling is %q, want it open", got)
	}
	w.drop(w.run("acct_1"), "S-1", "dropped")
	if got := w.decisions(); got != "ENDED" {
		t.Fatalf("after the drop the telling is %q, want it ended", got)
	}
	if w.tellDue() {
		t.Error("a thing that was ended is told")
	}
}

// A thing that is recorded after its time is told at once and is not late: lateness counts from when it could first be told. One that
// waited longer than the window is late.
func TestLatenessCountsFromWhenTheThingCouldBeTold(t *testing.T) {
	w := worldOf(t, tellingCatalog(), nil)
	w.take(w.run("acct_1"), "S-1", time.Now().Add(-3*time.Hour))
	if !w.tellDue() || w.decisions() != "TOLD" {
		t.Fatalf("a thing recorded after its time is %q, want told and not late", w.decisions())
	}
	w.take(w.runOf("acct_1", "conv_2", "bob"), "S-2", time.Now().Add(-3*time.Hour))
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_tellings SET created_at = now() - interval '2 hours' WHERE decision IS NULL`); err != nil {
		t.Fatal(err)
	}
	if !w.tellDue() || w.decisions() != "TOLD_LATE,TOLD" {
		t.Fatalf("tellings %q, want the one that waited two hours told late", w.decisions())
	}
	var subject, conversation string
	if err := w.admin.QueryRowContext(w.ctx, `SELECT r.request::jsonb -> 'origin' ->> 'Subject', r.conversation_id FROM robotelos_tellings g
		JOIN robotelos_engine_runs r ON r.run_id = g.notice_run_id WHERE g.decision = 'TOLD_LATE'`).Scan(&subject, &conversation); err != nil || subject != "bob" || conversation != "conv_2" {
		t.Errorf("the late one is told to %s in %s (%v), want bob in conv_2", subject, conversation, err)
	}
}

// A telling whose run is gone is decided as lost and does not hold up the ones behind it.
func TestATellingWhoseRunIsGoneIsLostAndDoesNotBlockTheNext(t *testing.T) {
	w := worldOf(t, tellingCatalog(), nil)
	w.take(w.run("acct_1"), "S-1", time.Now().Add(-2*time.Second))
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_tellings SET run_id = 'run_gone'`); err != nil {
		t.Fatal(err)
	}
	w.take(w.runOf("acct_1", "conv_2", "bob"), "S-2", time.Now().Add(-time.Second))
	for w.tellDue() {
	}
	if got := w.decisions(); got != "LOST,TOLD" {
		t.Errorf("tellings %q, want the first lost and the second told", got)
	}
}
