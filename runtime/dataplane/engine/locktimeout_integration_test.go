//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/robotelos/robotelos/internal/pgdsn"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// holdTx begins a transaction in a second session, runs q in it and returns the function that releases it.
func holdTx(t *testing.T, admin *sql.DB, q string, args ...any) (release func()) {
	t.Helper()
	ctx := context.Background()
	tx, err := admin.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, q, args...); err != nil {
		_ = tx.Rollback()
		t.Fatalf("hold %s: %v", q, err)
	}
	done := false
	release = func() {
		if !done {
			done = true
			_ = tx.Rollback()
		}
	}
	t.Cleanup(release)
	return release
}

// withBound gives the engine of the rig, and returns an admin pool, connections that carry the lock bound d as a
// startup parameter (what ROBOTELOS_DB_LOCK_TIMEOUT does in production).
func withBound(t *testing.T, r *staleRig, d time.Duration) (admin *sql.DB) {
	t.Helper()
	open := func(u string, n int) *sql.DB {
		b, err := pgdsn.WithLockTimeoutDSN(u, d)
		if err != nil {
			t.Fatal(err)
		}
		return pgtest.OpenDB(t, b, n)
	}
	r.e.cfg.DB = open(r.sch.Engine, 4)
	return open(r.sch.Admin, 2)
}

// within asserts that fn fails with a lock timeout after about bound, and not much later.
func within(t *testing.T, bound time.Duration, fn func() error) {
	t.Helper()
	start := time.Now()
	err := fn()
	elapsed := time.Since(start)
	if !errors.Is(err, pglock.ErrLockTimeout) {
		t.Fatalf("err = %v, want ErrLockTimeout", err)
	}
	if elapsed < bound/2 || elapsed > bound+3*time.Second {
		t.Fatalf("returned after %v, want about %v", elapsed, bound)
	}
}

func TestCommitWaitingForTheRunRowTimesOutWithinTheBound(t *testing.T) {
	r := newStaleRig(t)
	st, err := r.e.load(r.ctx, r.runID)
	if err != nil {
		t.Fatal(err)
	}
	const bound = 400 * time.Millisecond
	withBound(t, r, bound)
	holdTx(t, r.admin, `SELECT 1 FROM robotelos_engine_runs WHERE run_id = $1 FOR UPDATE`, r.runID)
	calls := 0
	within(t, bound, func() error {
		return r.e.fenceOnly(r.ctx, &st, func(*sql.Tx) error { calls++; return nil })
	})
	if calls != 0 {
		t.Fatal("the change ran although the lock was not taken")
	}
}

func TestCommitSucceedsWhenTheHolderReleasesBeforeTheBound(t *testing.T) {
	r := newStaleRig(t)
	st, err := r.e.load(r.ctx, r.runID)
	if err != nil {
		t.Fatal(err)
	}
	const bound = 3 * time.Second
	withBound(t, r, bound)
	release := holdTx(t, r.admin, `SELECT 1 FROM robotelos_engine_runs WHERE run_id = $1 FOR UPDATE`, r.runID)
	time.AfterFunc(bound-time.Second, release)
	if err := r.e.fenceOnly(r.ctx, &st, func(*sql.Tx) error { return nil }); err != nil {
		t.Fatalf("err = %v, want success: the holder released 1s before the bound", err)
	}
}

func TestSubmitWaitingForTheConversationLockTimesOutWithinTheBound(t *testing.T) {
	r := newStaleRig(t)
	const bound = 400 * time.Millisecond
	adm := withBound(t, r, bound)
	holdTx(t, r.admin, `SELECT pg_advisory_xact_lock(hashtext($1))`, "goals/conv_stale")
	within(t, bound, func() error {
		_, _, err := Submit(r.ctx, adm, Request{AgentID: "agent", Origin: Origin{Principal: "par_test"}, AccountID: "acct_1", ConversationID: "conv_stale", TriggerEventID: "evt_two", Text: "again"})
		return err
	})
	if n := r.str(`SELECT count(*)::text FROM robotelos_engine_runs WHERE $1 = $1`); n != "1" {
		t.Fatalf("%s runs, want only the first: a timed-out submit makes no run", n)
	}
}

func TestSubmitSucceedsWhenTheConversationLockIsReleasedBeforeTheBound(t *testing.T) {
	r := newStaleRig(t)
	const bound = 3 * time.Second
	adm := withBound(t, r, bound)
	release := holdTx(t, r.admin, `SELECT pg_advisory_xact_lock(hashtext($1))`, "goals/conv_stale")
	time.AfterFunc(bound-time.Second, release)
	if _, _, err := Submit(r.ctx, adm, Request{AgentID: "agent", Origin: Origin{Principal: "par_test"}, AccountID: "acct_1", ConversationID: "conv_stale", TriggerEventID: "evt_two", Text: "again"}); err != nil {
		t.Fatalf("err = %v, want success", err)
	}
}

func TestKeepPartialWaitingForTheQuestionRowTimesOutWithinTheBound(t *testing.T) {
	r := newStaleRig(t)
	r.exec(`INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at, task_key, responders)
		VALUES ('w1', 'acct_1', 'conv_stale', $1, 'INPUT', 'q', '{}', 1, now() + interval '1 hour', 't1', '{person}')`, r.runID)
	const bound = 400 * time.Millisecond
	adm := withBound(t, r, bound)
	holdTx(t, r.admin, `SELECT 1 FROM robotelos_engine_waits WHERE wait_id = 'w1' FOR UPDATE`)
	within(t, bound, func() error {
		_, _, err := KeepPartial(r.ctx, adm, PartialAnswerRequest{
			AccountID: "acct_1", ConversationID: "conv_stale", TriggerEventID: "evt_p", ObligationID: "w1", By: "person",
		})
		return err
	})
}

// waitUntilBlocked polls until a session of the engine waits for a lock.
func waitUntilBlocked(t *testing.T, r *staleRig) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var n int
		if err := r.admin.QueryRowContext(r.ctx,
			`SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database() AND pid <> pg_backend_pid()`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("no session waited for a lock")
}

func (r *staleRig) recordAsync(st runState, o op) <-chan error {
	done := make(chan error, 1)
	go func() {
		done <- r.e.recordTx(r.ctx, &st, o, o.Attempt, "SUCCEEDED", "", json.RawMessage(`{"ok":true}`), nil, "")
	}()
	return done
}

// recordTx must lock the run row first, like commit does. An outside transaction that holds the run row and then
// updates the Operation row must not deadlock with a recording that waits for the run row.
func TestRecordLocksTheRunRowBeforeTheOperationRow(t *testing.T) {
	r := newStaleRig(t)
	r.seed("capability", staleEffect, "DISPATCHING", 1)
	st, o := r.loadAsB()
	withBound(t, r, 10*time.Second)
	tx, err := r.admin.BeginTx(r.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback() })
	if _, err := tx.ExecContext(r.ctx, `SELECT 1 FROM robotelos_engine_runs WHERE run_id = $1 FOR UPDATE`, r.runID); err != nil {
		t.Fatal(err)
	}
	recordOnceCalls.Store(0)
	done := r.recordAsync(st, o)
	waitUntilBlocked(t, r)
	if _, err := tx.ExecContext(r.ctx, `UPDATE robotelos_engine_operations SET updated_at = now() WHERE run_id = $1 AND op_key = $2`, r.runID, staleKey); err != nil {
		t.Fatalf("the outside update of the Operation row failed (deadlock): %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("the outside commit failed: %v", err)
	}
	if got := r.str(`SELECT state FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = '` + staleKey + `'`); got != "DISPATCHING" {
		t.Fatalf("state = %s before the recording finished, want DISPATCHING", got)
	}
	if err := <-done; err != nil {
		t.Fatalf("recordTx: %v", err)
	}
	if got := r.str(`SELECT state FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = '` + staleKey + `'`); got != "SUCCEEDED" {
		t.Fatalf("state = %s, want SUCCEEDED", got)
	}
	if n := recordOnceCalls.Load(); n != 1 {
		t.Fatalf("%d attempts, want 1: the lock order must not need a retry", n)
	}
}

func TestRecordGivesUpWithALockTimeoutAndLeavesTheOperationDispatching(t *testing.T) {
	r := newStaleRig(t)
	r.seed("capability", staleEffect, "DISPATCHING", 1)
	st, o := r.loadAsB()
	withBound(t, r, 200*time.Millisecond)
	holdTx(t, r.admin, `SELECT 1 FROM robotelos_engine_runs WHERE run_id = $1 FOR UPDATE`, r.runID)
	err := r.e.recordTx(r.ctx, &st, o, o.Attempt, "SUCCEEDED", "", json.RawMessage(`{"ok":true}`), nil, "")
	if !errors.Is(err, pglock.ErrLockTimeout) {
		t.Fatalf("err = %v, want ErrLockTimeout", err)
	}
	if got := r.str(`SELECT state FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = '` + staleKey + `'`); got != "DISPATCHING" {
		t.Fatalf("state = %s, want DISPATCHING", got)
	}
}

func TestRecordCommitsOnALaterAttemptAfterATransientHold(t *testing.T) {
	r := newStaleRig(t)
	r.seed("capability", staleEffect, "DISPATCHING", 1)
	st, o := r.loadAsB()
	withBound(t, r, 400*time.Millisecond)
	release := holdTx(t, r.admin, `SELECT 1 FROM robotelos_engine_runs WHERE run_id = $1 FOR UPDATE`, r.runID)
	time.AfterFunc(600*time.Millisecond, release)
	if err := r.e.recordTx(r.ctx, &st, o, o.Attempt, "SUCCEEDED", "", json.RawMessage(`{"ok":true}`), nil, ""); err != nil {
		t.Fatalf("recordTx: %v", err)
	}
	if got := r.str(`SELECT state FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = '` + staleKey + `'`); got != "SUCCEEDED" {
		t.Fatalf("state = %s, want SUCCEEDED", got)
	}
}
