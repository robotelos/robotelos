//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// The supersede ledger, the idempotency key and the supersede lock are scoped by the lineage root of a conversation, so the segments of a
// rollover share them (docs/architecture/design-cancel-with-approval.md 3.6, issue #300). The goal agent finds the candidate root; the engine
// stores it, and a conversation that has a run already keeps the root of that run.

// runIn submits a new run of a conversation with a candidate lineage root and reads it.
func (w *supersedeWorld) runIn(account, conversation, root string) *runState {
	w.t.Helper()
	w.n++
	id, _, err := Submit(w.ctx, w.app, Request{AgentID: "agent", Origin: Origin{Principal: "par_test"}, AccountID: account, ConversationID: conversation, TriggerEventID: fmt.Sprintf("evt_%d", w.n), Text: "x", LineageRoot: root})
	if err != nil {
		w.t.Fatal(err)
	}
	st, err := w.e.load(w.ctx, id)
	if err != nil {
		w.t.Fatal(err)
	}
	return &st
}

func (w *supersedeWorld) bookIn(account, conversation, root, id string) (key string) {
	w.t.Helper()
	st := w.runIn(account, conversation, root)
	if err := w.step(st, bookKey, "table.book", `{"party_size":"2"}`, "SUCCEEDED", `{"status":"confirmed","reservation_id":"`+id+`"}`); err != nil {
		w.t.Fatal(err)
	}
	return w.keyOf(st.ID, bookKey)
}

func (w *supersedeWorld) cancelIn(account, conversation, root, id, state string) {
	w.t.Helper()
	st := w.runIn(account, conversation, root)
	if err := w.step(st, "c/bbbbbbbb/cancel", "table.cancel", `{"reservation_id":"`+id+`"}`, state, `{"status":"cancelled","reservation_id":"`+id+`"}`); err != nil {
		w.t.Fatal(err)
	}
}

func (w *supersedeWorld) storedRoot(runID string) (string, bool) {
	w.t.Helper()
	var root *string
	if err := w.admin.QueryRowContext(w.ctx, `SELECT lineage_root FROM robotelos_engine_runs WHERE run_id = $1`, runID).Scan(&root); err != nil {
		w.t.Fatal(err)
	}
	if root == nil {
		return "", false
	}
	return *root, true
}

// forgetRoots plays a conversation whose runs an older binary wrote: their lineage_root is NULL.
func (w *supersedeWorld) forgetRoots(conversation string) {
	w.t.Helper()
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_engine_runs SET lineage_root = NULL WHERE conversation_id = $1`, conversation); err != nil {
		w.t.Fatal(err)
	}
}

func TestARunWithoutACandidateHasItsConversationAsRoot(t *testing.T) {
	w := newSupersedeWorld(t, true)
	st := w.runIn("acct_1", "conv_a", "")
	if root, ok := w.storedRoot(st.ID); !ok || root != "conv_a" {
		t.Errorf("stored root %q (set %v), want conv_a", root, ok)
	}
	if st.Lineage != "conv_a" {
		t.Errorf("loaded root %q, want conv_a", st.Lineage)
	}
	if key := w.bookIn("acct_1", "conv_a", "", "R1"); !strings.HasPrefix(key, "conv_a/"+bookKey+"/") {
		t.Errorf("key %q: without a rollover the key is the conversation's, as before", key)
	}
}

// A -> B -> C, with runs only in B: B took the root A (the first segment), C took B's root. C sees B's booking and keys as B did.
func TestARolloverChainSharesTheLedgerAndTheKey(t *testing.T) {
	w := newSupersedeWorld(t, true)
	inB := w.bookIn("acct_1", "conv_b", "conv_a", "R1")
	if !strings.HasPrefix(inB, "conv_a/"+bookKey+"/") {
		t.Fatalf("the key in B is %q, want it under the root conv_a", inB)
	}
	if got := w.bookIn("acct_1", "conv_c", "conv_a", "R1"); got != inB {
		t.Errorf("the same booking in C has key %q, want B's %q", got, inB)
	}
	w.cancelIn("acct_1", "conv_c", "conv_a", "R9", "SUCCEEDED")
	if got := w.bookIn("acct_1", "conv_c", "conv_a", "R1"); got != inB {
		t.Errorf("key %q in C after a cancel of another reservation, want B's %q", got, inB)
	}
	w.cancelIn("acct_1", "conv_c", "conv_a", "R1", "SUCCEEDED")
	if got := w.bookIn("acct_1", "conv_c", "conv_a", "R2"); got != inB+"/1" {
		t.Errorf("the rebooking in C after a cancel in C of B's booking has key %q, want %q", got, inB+"/1")
	}
}

func TestReserveCancelRolloverRebookGetsTheReleasedKey(t *testing.T) {
	w := newSupersedeWorld(t, true)
	first := w.bookIn("acct_1", "conv_a", "", "R1")
	w.cancelIn("acct_1", "conv_a", "", "R1", "SUCCEEDED")
	if got := w.bookIn("acct_1", "conv_b", "conv_a", "R2"); got != first+"/1" {
		t.Errorf("the rebooking in the successor has key %q, want %q", got, first+"/1")
	}
}

func TestAnUnreleasedBookingBeforeTheRolloverBlocksTheRebooking(t *testing.T) {
	w := newSupersedeWorld(t, true)
	w.bookIn("acct_1", "conv_a", "", "R1")
	w.cancelIn("acct_1", "conv_a", "", "R1", "UNKNOWN")
	st := w.runIn("acct_1", "conv_b", "conv_a")
	err := w.e.createOp(w.ctx, st, op{Key: bookKey, Kind: "capability", Capability: "table.book", Input: json.RawMessage(`{"party_size":"2"}`)})
	if !errors.Is(err, errSupersedeUnknown) {
		t.Fatalf("createOp in the successor = %v, want errSupersedeUnknown", err)
	}
}

func TestBookRolloverBookKeepsTheKey(t *testing.T) {
	w := newSupersedeWorld(t, true)
	first := w.bookIn("acct_1", "conv_a", "", "R1")
	if got := w.bookIn("acct_1", "conv_b", "conv_a", "R1"); got != first {
		t.Errorf("the same booking after a rollover has key %q, want %q", got, first)
	}
}

// A conversation that rolled over before the column existed: its runs have NULL roots, and a new run in it keeps its own conversation id
// as the root, whatever the walk proposes, so its key does not change.
func TestAConversationRolledOverBeforeTheColumnKeepsItsKey(t *testing.T) {
	w := newSupersedeWorld(t, true)
	first := w.bookIn("acct_1", "conv_b", "", "R1")
	w.forgetRoots("conv_b")
	st := w.runIn("acct_1", "conv_b", "conv_a")
	if st.Lineage != "conv_b" {
		t.Errorf("the new run took the root %q, want conv_b (the root of the NULL rows)", st.Lineage)
	}
	if got := w.bookIn("acct_1", "conv_b", "conv_a", "R1"); got != first {
		t.Errorf("key %q, want the key from before %q", got, first)
	}
}

// A NULL row is read as its own conversation in the ledger: a successor whose root is that conversation sees its booking.
func TestANullRootRowIsPartOfItsConversationsLedger(t *testing.T) {
	w := newSupersedeWorld(t, true)
	first := w.bookIn("acct_1", "conv_a", "", "R1")
	w.forgetRoots("conv_a")
	st, err := w.e.load(w.ctx, RunID(Request{AgentID: "agent", Origin: Origin{Principal: "par_test"}, AccountID: "acct_1", ConversationID: "conv_a", TriggerEventID: "evt_1"}))
	if err != nil {
		t.Fatal(err)
	}
	if st.Lineage != "conv_a" {
		t.Errorf("a NULL row loads with the root %q, want conv_a", st.Lineage)
	}
	w.cancelIn("acct_1", "conv_b", "conv_a", "R1", "SUCCEEDED")
	if got := w.bookIn("acct_1", "conv_b", "conv_a", "R2"); got != first+"/1" {
		t.Errorf("key %q, want %q: the NULL booking and the cancel in the successor are one ledger", got, first+"/1")
	}
}

// Another account with the same root string is another ledger.
func TestTheSameRootInAnotherAccountIsAnotherLedger(t *testing.T) {
	w := newSupersedeWorld(t, true)
	first := w.bookIn("acct_1", "conv_a", "", "R1")
	w.bookIn("acct_2", "conv_x", "conv_a", "R1")
	w.cancelIn("acct_2", "conv_x", "conv_a", "R1", "SUCCEEDED")
	if got := w.bookIn("acct_1", "conv_b", "conv_a", "R1"); got != first {
		t.Errorf("key %q after a cancel in another account under the same root, want %q", got, first)
	}
	w.cancelIn("acct_2", "conv_x", "conv_a", "R1", "UNKNOWN")
	st := w.runIn("acct_1", "conv_b", "conv_a")
	if err := w.step(st, bookKey, "table.book", `{"party_size":"2"}`, "AUTHORIZED", ""); err != nil {
		t.Errorf("another account's unknown cancel under the same root blocked the booking: %v", err)
	}
}

// The root of a conversation is decided once: a later run keeps it, whatever it is given, and the stored request does not carry it.
func TestSubmitKeepsTheStoredRoot(t *testing.T) {
	w := newSupersedeWorld(t, true)
	first := w.runIn("acct_1", "conv_b", "conv_a")
	later := w.runIn("acct_1", "conv_b", "conv_z")
	if root, _ := w.storedRoot(first.ID); root != "conv_a" {
		t.Errorf("first root %q, want conv_a", root)
	}
	if root, _ := w.storedRoot(later.ID); root != "conv_a" {
		t.Errorf("the later run stored %q, want the conversation's root conv_a", root)
	}
	no := w.runIn("acct_1", "conv_b", "")
	if root, _ := w.storedRoot(no.ID); root != "conv_a" {
		t.Errorf("a run without a candidate stored %q, want conv_a", root)
	}
	var request string
	if err := w.admin.QueryRowContext(w.ctx, `SELECT request::text FROM robotelos_engine_runs WHERE run_id = $1`, first.ID).Scan(&request); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(request, "conv_a") || strings.Contains(strings.ToLower(request), "lineage") {
		t.Errorf("the stored request carries the root: %s", request)
	}
}

// Two first submits of one conversation with different candidates store one root.
func TestConcurrentFirstSubmitsStoreOneRoot(t *testing.T) {
	w := newSupersedeWorld(t, true)
	const n = 4
	var wg sync.WaitGroup
	ids := make([]string, n)
	errs := make([]error, n)
	for i := range n {
		wg.Go(func() {
			ids[i], _, errs[i] = Submit(w.ctx, w.app, Request{AgentID: "agent", Origin: Origin{Principal: "par_test"}, AccountID: "acct_1", ConversationID: "conv_c", TriggerEventID: fmt.Sprintf("evt_c%d", i), Text: "x", LineageRoot: fmt.Sprintf("conv_root%d", i)})
		})
	}
	wg.Wait()
	roots := map[string]bool{}
	for i := range n {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		root, _ := w.storedRoot(ids[i])
		roots[root] = true
	}
	if len(roots) != 1 {
		t.Errorf("concurrent first submits stored the roots %v, want one", roots)
	}
}

// The lock is the account's: a thing can be cancelled from any conversation, so a rebooking in any of them waits while it is held.
func TestTheLockOfTheEndingsIsTheAccounts(t *testing.T) {
	w := newSupersedeWorld(t, true)
	w.bookIn("acct_1", "conv_a", "", "R1")
	rebook := w.runIn("acct_1", "conv_b", "conv_a")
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
		done <- w.e.createOp(w.ctx, rebook, op{Key: bookKey, Kind: "capability", Capability: "table.book", Input: json.RawMessage(`{"party_size":"2"}`)})
	}()
	select {
	case err := <-done:
		t.Fatalf("the rebooking in the successor was decided while the endings of the account were locked: %v", err)
	case <-time.After(700 * time.Millisecond):
	}
	if err := hold.Commit(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("the rebooking after the lock was released: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the rebooking did not go on after the lock was released")
	}
}

// LineageRoot tells the goal agent the root of a conversation's runs, in its account only.
func TestLineageRootReadsTheRootOfAConversationsRuns(t *testing.T) {
	w := newSupersedeWorld(t, true)
	if _, ok, err := LineageRoot(w.ctx, w.app, "acct_1", "conv_b"); err != nil || ok {
		t.Fatalf("a conversation without runs: ok %v, err %v; want none", ok, err)
	}
	w.runIn("acct_1", "conv_b", "conv_a")
	if root, ok, err := LineageRoot(w.ctx, w.app, "acct_1", "conv_b"); err != nil || !ok || root != "conv_a" {
		t.Errorf("LineageRoot = %q, %v, %v; want conv_a", root, ok, err)
	}
	if _, ok, err := LineageRoot(w.ctx, w.app, "acct_2", "conv_b"); err != nil || ok {
		t.Errorf("another account sees the runs of conv_b: ok %v, err %v", ok, err)
	}
	w.runIn("acct_1", "conv_old", "")
	w.forgetRoots("conv_old")
	if root, ok, err := LineageRoot(w.ctx, w.app, "acct_1", "conv_old"); err != nil || !ok || root != "conv_old" {
		t.Errorf("LineageRoot of NULL rows = %q, %v, %v; want conv_old", root, ok, err)
	}
}
