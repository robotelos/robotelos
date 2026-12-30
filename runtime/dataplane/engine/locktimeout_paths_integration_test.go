// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// insertOpenWait adds an open question w1 to the run of the rig, at version 1.
func insertOpenWait(r *staleRig) {
	r.t.Helper()
	r.exec(`INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at, task_key)
		VALUES ('w1', 'acct_1', 'conv_stale', $1, 'INPUT', 'q', '{}', 1, now() + interval '1 hour', 't1')`, r.runID)
}

func TestSubmitAnswerWaitingForTheQuestionRowTimesOutWithinTheBound(t *testing.T) {
	r := newStaleRig(t)
	insertOpenWait(r)
	const bound = 400 * time.Millisecond
	adm := withBound(t, r, bound)
	holdTx(t, r.admin, `SELECT 1 FROM robotelos_engine_waits WHERE wait_id = 'w1' FOR UPDATE`)
	req := Request{AgentID: "agent", Origin: Origin{Principal: "par_test"}, AccountID: "acct_1", ConversationID: "conv_stale", TriggerEventID: "evt_answer", Text: "yes"}
	within(t, bound, func() error {
		_, _, err := SubmitAnswer(r.ctx, adm, Wait{ID: "w1", Request: "q", Asked: 1}, req)
		return err
	})
	if got := r.str(`SELECT status FROM robotelos_engine_waits WHERE wait_id = 'w1' AND run_id = $1`); got != "OPEN" {
		t.Fatalf("question status = %s, want OPEN: a timed-out answer closes nothing", got)
	}
	answered := req
	answered.Text, answered.WaitID = "q", "w1"
	if n := r.str(`SELECT count(*)::text FROM robotelos_engine_runs WHERE run_id = '` + RunID(answered) + `' AND $1 = $1`); n != "0" {
		t.Fatalf("%s runs for the answer, want 0: a timed-out answer makes no run", n)
	}
}

func TestSubmitInsertWaitingForAnUncommittedSameRunTimesOutWithinTheBound(t *testing.T) {
	r := newStaleRig(t)
	const bound = 400 * time.Millisecond
	adm := withBound(t, r, bound)
	req := Request{AgentID: "agent", Origin: Origin{Principal: "par_test"}, AccountID: "acct_1", ConversationID: "conv_other", TriggerEventID: "evt_same", Text: "same"}
	runID := RunID(req)
	// Another session inserted the same run and has not committed: the insert of Submit waits on the unique key.
	holdTx(t, r.admin, `INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request, wake_at)
		VALUES ($1, 'acct_1', 'conv_other', '{}', now())`, runID)
	within(t, bound, func() error {
		_, _, err := Submit(r.ctx, adm, req)
		return err
	})
	if n := r.str(`SELECT count(*)::text FROM robotelos_engine_runs WHERE run_id = '` + runID + `' AND $1 = $1`); n != "0" {
		t.Fatalf("%s committed runs, want 0: the timed-out submit made none", n)
	}
}

// cancelInBackoff is a context that is cancelled when recordTx itself asks for Done() after the given number of
// attempts, that is, when it enters the backoff before the next attempt. The queries of an attempt see the context
// unchanged, so the attempts end in their lock timeout and not in a cancellation.
type cancelInBackoff struct {
	context.Context
	cancel   context.CancelFunc
	attempts int64
}

func (c *cancelInBackoff) Done() <-chan struct{} {
	pcs := make([]uintptr, 1)
	if runtime.Callers(2, pcs) == 1 {
		frame, _ := runtime.CallersFrames(pcs).Next()
		if strings.HasSuffix(frame.Function, ".(*Engine).recordTx") && recordOnceCalls.Load() >= c.attempts {
			c.cancel()
		}
	}
	return c.Context.Done()
}

func TestRecordReturnsWhenTheContextEndsDuringTheBackoff(t *testing.T) {
	r := newStaleRig(t)
	r.seed("capability", staleEffect, "DISPATCHING", 1)
	st, o := r.loadAsB()
	withBound(t, r, 200*time.Millisecond)
	holdTx(t, r.admin, `SELECT 1 FROM robotelos_engine_runs WHERE run_id = $1 FOR UPDATE`, r.runID)
	parent, cancel := context.WithCancel(r.ctx)
	defer cancel()
	ctx := &cancelInBackoff{Context: parent, cancel: cancel, attempts: 2}
	recordOnceCalls.Store(0)
	err := r.e.recordTx(ctx, &st, o, o.Attempt, "SUCCEEDED", "", json.RawMessage(`{"ok":true}`), nil, "")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	var pe *pgconn.PgError
	if !errors.As(err, &pe) || pe.Code != "55P03" {
		t.Fatalf("err = %v, want it to carry the lock timeout (55P03) of the last attempt", err)
	}
	if !errors.Is(pglock.Classify(pe), pglock.ErrLockTimeout) {
		t.Fatalf("the carried error %v does not classify as a lock timeout", pe)
	}
	if n := recordOnceCalls.Load(); n != 2 {
		t.Fatalf("%d attempts, want 2: the context ended in the backoff before the third", n)
	}
	if got := r.str(`SELECT state FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = '` + staleKey + `'`); got != "DISPATCHING" {
		t.Fatalf("state = %s, want DISPATCHING", got)
	}
}

func TestRestoreKeptWaitingForTheQuestionRowTimesOutWithinTheBound(t *testing.T) {
	r := newStaleRig(t)
	insertOpenWait(r)
	const bound = 400 * time.Millisecond
	adm := withBound(t, r, bound)
	holdTx(t, r.admin, `SELECT 1 FROM robotelos_engine_waits WHERE wait_id = 'w1' FOR UPDATE`)
	tx, err := adm.BeginTx(r.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	kept := map[string]keptValue{"a": {Value: json.RawMessage(`"x"`), At: time.Now(), Trigger: "evt_p"}}
	o := Obligation{ID: "w1", Version: 1, asked: []taskplanner.Ask{{Field: "a"}}, kept: kept}
	var got Obligation
	within(t, bound, func() error {
		var err error
		got, err = restoreKept(r.ctx, tx, o, []string{"a"}, nil)
		return err
	})
	if got.Version != 1 || len(got.kept) != 1 {
		t.Fatalf("obligation = version %d with %d kept values, want it unchanged", got.Version, len(got.kept))
	}
	if p := r.str(`SELECT payload::text FROM robotelos_engine_waits WHERE wait_id = 'w1' AND run_id = $1`); p != "{}" {
		t.Fatalf("payload = %s, want it unchanged", p)
	}
}
