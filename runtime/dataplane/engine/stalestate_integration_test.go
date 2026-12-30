//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// These tests are the race of two engines on one Operation: engine A's lease expires during a slow
// call, engine B claims the run and loads the Operation, A records its result, and only then B
// decides on what it loaded. B's change of state must not overwrite A's result.

type staleCatalog map[string]taskplanner.CapabilityDef

func (c staleCatalog) Lookup(id string) (taskplanner.CapabilityDef, bool) {
	d, ok := c[id]
	return d, ok
}

func (c staleCatalog) List() []taskplanner.CapabilityDef {
	out := make([]taskplanner.CapabilityDef, 0, len(c))
	for _, d := range c {
		out = append(out, d)
	}
	return out
}

type staleAllow struct{}

func (staleAllow) Authorize(context.Context, taskplanner.Question) (taskplanner.Ruling, error) {
	return taskplanner.Ruling{}, nil
}

type staleModel struct{}

func (staleModel) Complete(context.Context, ModelRequest) (json.RawMessage, error) {
	return nil, errors.New("the model is not asked in this test")
}

// staleProvider has no evidence of any call, and counts the calls it is sent.
type staleProvider struct{ invoked, looked atomic.Int32 }

func (p *staleProvider) Invoke(context.Context, Call) (json.RawMessage, error) {
	p.invoked.Add(1)
	return json.RawMessage(`{"ok":true}`), nil
}

func (p *staleProvider) Lookup(context.Context, Call) (json.RawMessage, bool, error) {
	p.looked.Add(1)
	return nil, false, nil
}

type staleRig struct {
	t        *testing.T
	ctx      context.Context
	admin    *sql.DB
	sch      pgtest.Schema
	e        *Engine
	provider *staleProvider
	runID    string
}

const (
	staleEffect = "shop.order"  // an ACTION that is retry-safe
	staleQuery  = "shop.lookup" // a QUERY
	staleKey    = "c/1/order"
)

func newStaleRig(t *testing.T) *staleRig {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	sch := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	r := &staleRig{t: t, ctx: ctx, sch: sch, admin: pgtest.OpenDB(t, sch.Admin, 2), provider: &staleProvider{}}
	id, _, err := Submit(ctx, pgtest.OpenDB(t, sch.App, 2), Request{
		AgentID: "agent", Origin: Origin{Principal: "par_test"}, AccountID: "acct_1", ConversationID: "conv_stale", TriggerEventID: "evt_stale", Text: "order it",
	})
	if err != nil {
		t.Fatal(err)
	}
	r.runID = id
	r.e, err = New(Config{
		DB: pgtest.OpenDB(t, sch.Engine, 4), Owner: "engine-B", Model: staleModel{}, Policy: staleAllow{},
		Catalog: staleCatalog{
			staleEffect: {ID: staleEffect, Version: "1", Kind: taskplanner.KindAction, Approval: taskplanner.AskUnattended, RetrySafe: true},
			staleQuery:  {ID: staleQuery, Version: "1", Kind: taskplanner.KindQuery, RetrySafe: true},
		},
		Providers: map[string]Provider{staleEffect: r.provider, staleQuery: r.provider},
		Progress:  ProgressPolicy{Off: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *staleRig) exec(q string, args ...any) {
	r.t.Helper()
	if _, err := r.admin.ExecContext(r.ctx, q, args...); err != nil {
		r.t.Fatalf("%s: %v", q, err)
	}
}

// seed writes the Operation as engine A left it, and lets engine B hold the run: its epoch moves on.
func (r *staleRig) seed(kind, capability string, state steps.OpState, attempt int) {
	r.t.Helper()
	r.exec(`
		INSERT INTO robotelos_engine_operations (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state, attempt, dispatch_epoch)
		VALUES ($1, $2, 'acct_1', $3, $4, '{}', 'sha256:x', $1 || '/' || $2, $5, $6, 1)`,
		r.runID, staleKey, kind, capability, state, attempt)
	r.exec(`UPDATE robotelos_engine_runs SET epoch = 2, owner = 'engine-B', lease_until = now() + interval '1 minute' WHERE run_id = $1`, r.runID)
}

// loadAsB is what engine B read when it claimed the run.
func (r *staleRig) loadAsB() (runState, op) {
	r.t.Helper()
	st, err := r.e.load(r.ctx, r.runID)
	if err != nil {
		r.t.Fatal(err)
	}
	o, ok := st.Ops[staleKey]
	if !ok {
		r.t.Fatalf("the operation %s was not loaded", staleKey)
	}
	return st, o
}

// recordAsA is engine A's late result: recorded whatever the epoch, against its attempt.
func (r *staleRig) recordAsA(st runState, o op) {
	r.t.Helper()
	if err := r.e.recordTx(r.ctx, &st, o, o.Attempt, "SUCCEEDED", "", json.RawMessage(`{"ok":true}`), nil, ""); err != nil {
		r.t.Fatalf("record A's result: %v", err)
	}
}

func (r *staleRig) str(q string) string {
	r.t.Helper()
	var s sql.NullString
	if err := r.admin.QueryRowContext(r.ctx, q, r.runID).Scan(&s); err != nil {
		r.t.Fatalf("%s: %v", q, err)
	}
	return s.String
}

// requireResultKept asserts that the stale write was refused benignly: B is told to decide again,
// A's result is in the row, the run is not failed and no Operation was marked FAILED.
func (r *staleRig) requireResultKept(err error) {
	r.t.Helper()
	if !errors.Is(err, errStale) {
		r.t.Errorf("the stale decision returned %v, want errStale so that the run is read again", err)
	}
	if got := r.str(`SELECT state FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = '` + staleKey + `'`); got != "SUCCEEDED" {
		r.t.Errorf("operation state = %s, want SUCCEEDED (A's recorded result was overwritten)", got)
	}
	if got := r.str(`SELECT coalesce(result_digest, '') FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = '` + staleKey + `'`); got == "" {
		r.t.Error("the result digest of A's result is gone")
	}
	if got := r.str(`SELECT status FROM robotelos_engine_runs WHERE run_id = $1`); got != "RUNNING" {
		r.t.Errorf("run status = %s, want RUNNING", got)
	}
	if got := r.str(`SELECT count(*)::text FROM robotelos_engine_operations WHERE run_id = $1 AND state = 'FAILED'`); got != "0" {
		r.t.Errorf("%s operations were marked FAILED", got)
	}
}

// requireNoSecondAttempt advances the Operation once more from a fresh read, as the next pass of
// process would: a succeeded effect is not sent again.
func (r *staleRig) requireNoSecondAttempt() {
	r.t.Helper()
	st, o := r.loadAsB()
	if err := r.e.advanceOp(r.ctx, &st, o); err != nil {
		r.t.Fatalf("advance from a fresh read: %v", err)
	}
	if n := r.provider.invoked.Load(); n != 0 {
		r.t.Errorf("the provider was sent %d more attempts of an effect that succeeded", n)
	}
	if got := r.str(`SELECT attempt::text FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = '` + staleKey + `'`); got != "1" {
		r.t.Errorf("attempt = %s, want 1", got)
	}
}

// (a) B loaded DISPATCHING; A recorded SUCCEEDED; B's move to UNKNOWN must not apply.
func TestStaleDispatchingDoesNotOverwriteASucceededResult(t *testing.T) {
	r := newStaleRig(t)
	r.seed("capability", staleEffect, "DISPATCHING", 1)
	st, o := r.loadAsB()
	r.recordAsA(st, o)
	r.requireResultKept(r.e.advanceOp(r.ctx, &st, o))
	r.requireNoSecondAttempt()
}

// (b) B loaded UNKNOWN; A's SUCCEEDED is recorded from UNKNOWN; reconcile finds no evidence of a
// retry-safe effect and would authorize attempt 2: that must not apply, and nothing is sent again.
func TestStaleUnknownDoesNotSendASucceededEffectAgain(t *testing.T) {
	r := newStaleRig(t)
	r.seed("capability", staleEffect, "UNKNOWN", 1)
	st, o := r.loadAsB()
	r.recordAsA(st, o)
	r.requireResultKept(r.e.advanceOp(r.ctx, &st, o))
	if n := r.provider.looked.Load(); n != 1 {
		t.Fatalf("the provider was asked for evidence %d times, want 1 (the test must reach the reconcile path)", n)
	}
	r.requireNoSecondAttempt()
}

// (c) A model Operation: retryOrFail must not move a recorded answer back to AUTHORIZED, nor to FAILED.
func TestStaleModelRetryDoesNotOverwriteAnAnswer(t *testing.T) {
	for _, attempt := range []int{1, maxModelAttempts} {
		t.Run(map[int]string{1: "retry", maxModelAttempts: "give_up"}[attempt], func(t *testing.T) {
			r := newStaleRig(t)
			r.seed("model", "model.plan", "DISPATCHING", attempt)
			st, o := r.loadAsB()
			r.recordAsA(st, o)
			r.requireResultKept(r.e.advanceOp(r.ctx, &st, o))
		})
	}
}

// (d) An abandoned run: settling it must not cancel a model answer, nor move a recorded effect to UNKNOWN.
func TestStaleAbandonDoesNotOverwriteAResult(t *testing.T) {
	for _, c := range []struct{ name, kind, capability string }{
		{"model", "model", "model.plan"},
		{"query", "capability", staleQuery},
		{"effect", "capability", staleEffect},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newStaleRig(t)
			r.seed(c.kind, c.capability, "DISPATCHING", 1)
			r.exec(`
				INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, reason, status, outcome)
				VALUES ('cmd_stale', 'acct_1', 'conv_stale', $1, 'ABANDON', 'stop', 'APPLIED', 'ABANDONED')`, r.runID)
			st, o := r.loadAsB()
			if st.Abandon == nil {
				t.Fatal("the abandonment was not loaded")
			}
			r.recordAsA(st, o)
			_, err := r.e.settleAbandoned(r.ctx, &st)
			r.requireResultKept(err)
		})
	}
}

// A dispatch whose move to DISPATCHING finds the Operation no longer AUTHORIZED sends nothing.
func TestStaleDispatchSendsNothing(t *testing.T) {
	r := newStaleRig(t)
	r.seed("capability", staleEffect, "AUTHORIZED", 0)
	st, o := r.loadAsB()
	r.exec(`UPDATE robotelos_engine_operations SET state = 'DISPATCHING', attempt = 1 WHERE run_id = $1`, r.runID)
	if err := r.e.advanceOp(r.ctx, &st, o); !errors.Is(err, errStale) {
		t.Errorf("the stale dispatch returned %v, want errStale", err)
	}
	if n := r.provider.invoked.Load(); n != 0 {
		t.Errorf("the provider was sent %d calls by a dispatch that did not take the Operation", n)
	}
}
