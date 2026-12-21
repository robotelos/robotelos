//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"encoding/json"
	"strconv"
	"sync/atomic"
	"testing"
)

// budgetPlanner counts the planning calls it is asked for; its answer is never used in these tests beyond the first call.
type budgetPlanner struct{ asked atomic.Int32 }

func (m *budgetPlanner) Complete(context.Context, ModelRequest) (json.RawMessage, error) {
	m.asked.Add(1)
	return json.RawMessage(`{}`), nil
}

// budgetReporter accepts every report and keeps its input, so that a test can read what the person was told.
type budgetReporter struct {
	invoked atomic.Int32
	last    atomic.Value
}

func (p *budgetReporter) Invoke(_ context.Context, c Call) (json.RawMessage, error) {
	p.invoked.Add(1)
	p.last.Store(string(c.Input))
	return json.RawMessage(`{"event_id":"e"}`), nil
}

func (*budgetReporter) Lookup(context.Context, Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

// newBudgetRig is a goal_task run that has made made model calls already, with an engine whose budget is budget.
func newBudgetRig(t *testing.T, made, budget int) (*staleRig, *budgetPlanner, *budgetReporter) {
	t.Helper()
	r := newStaleRig(t)
	for i := range made {
		r.exec(`
			INSERT INTO robotelos_engine_operations (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state, attempt, dispatch_epoch)
			VALUES ($1, $2, 'acct_1', 'model', 'planner', '{}', 'sha256:x', $1 || '/' || $2, 'SUCCEEDED', 1, 1)`,
			r.runID, "m/earlier"+strconv.Itoa(i))
	}
	planner, reporter := &budgetPlanner{}, &budgetReporter{}
	r.e.cfg.Model, r.e.cfg.MaxModelCalls = planner, budget
	r.e.cfg.Providers[ReportCapability] = reporter
	return r, planner, reporter
}

func (r *staleRig) settle(e *Engine) {
	r.t.Helper()
	for range 8 {
		worked, err := e.RunOnce(r.ctx)
		if err != nil {
			r.t.Fatalf("the pass failed: %v", err)
		}
		if !worked {
			return
		}
	}
}

// A run whose next step is a model call beyond its budget does not make it: it tells the person, ends CANCELLED with the reason
// BUDGET_SPENT, and a restarted engine starts no call either (robotelos/robotelos#771).
func TestARunThatUsedUpItsModelCallsEndsWithoutAnotherCall(t *testing.T) {
	r, planner, reporter := newBudgetRig(t, 3, 3)
	r.settle(r.e)
	if n := planner.asked.Load(); n != 0 {
		t.Fatalf("the planner was asked %d times beyond the budget", n)
	}
	if got := r.str(`SELECT status FROM robotelos_engine_runs WHERE run_id = $1`); got != string(runCancelled) {
		t.Errorf("the run is %s, want %s", got, runCancelled)
	}
	if got := r.str(`SELECT state FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = 'r/stop/budget_spent'`); got != "SUCCEEDED" {
		t.Errorf("the stop report is %q, want SUCCEEDED", got)
	}
	in, _ := reporter.last.Load().(string)
	var post struct {
		Facts []struct {
			Kind string         `json:"kind"`
			Data map[string]any `json:"data"`
		} `json:"facts"`
	}
	if err := json.Unmarshal([]byte(in), &post); err != nil {
		t.Fatalf("the report input %q: %v", in, err)
	}
	told := false
	for _, f := range post.Facts {
		if f.Kind == "work.stopped" && f.Data["reason"] == stopBudgetSpent {
			told = true
		}
	}
	if !told || reporter.invoked.Load() != 1 {
		t.Errorf("the person was told %d times with %s, want once with work.stopped %s", reporter.invoked.Load(), in, stopBudgetSpent)
	}
	// A goal of the run is given up with the budget's reason and never ACHIEVED.
	if got := r.str(`SELECT coalesce(g.status, 'none') FROM robotelos_engine_runs r LEFT JOIN robotelos_goals g ON g.goal_id = r.goal_id WHERE r.run_id = $1`); got == "ACHIEVED" {
		t.Errorf("the goal of a run that used up its budget is %s", got)
	}
	if got := r.str(`SELECT count(*)::text FROM robotelos_engine_operations WHERE run_id = $1 AND kind = 'model'`); got != "3" {
		t.Errorf("%s model calls in the ledger, want the 3 made before", got)
	}

	// A restarted engine finds nothing to do: no model call, no second report.
	cfg := r.e.cfg
	cfg.Owner = "engine-restarted"
	restarted, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	r.exec(`UPDATE robotelos_engine_runs SET wake_at = now() WHERE run_id = $1`, r.runID)
	r.settle(restarted)
	if planner.asked.Load() != 0 || reporter.invoked.Load() != 1 {
		t.Errorf("after the restart the planner was asked %d times and the person told %d times, want 0 and 1", planner.asked.Load(), reporter.invoked.Load())
	}
}

// A run within its budget makes its model call as before. (The planner's empty answer then stops the run for another reason.)
func TestARunWithinItsBudgetMakesItsModelCall(t *testing.T) {
	r, planner, _ := newBudgetRig(t, 3, 4)
	if _, err := r.e.RunOnce(r.ctx); err != nil {
		t.Fatal(err)
	}
	if n := planner.asked.Load(); n != 1 {
		t.Errorf("the planner was asked %d times, want 1", n)
	}
	if got := r.str(`SELECT count(*)::text FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = 'r/stop/budget_spent'`); got != "0" {
		t.Errorf("a run within its budget was stopped for it")
	}
}

// Zero selects the default budget.
func TestTheDefaultBudgetOfModelCalls(t *testing.T) {
	r := newStaleRig(t)
	if r.e.cfg.MaxModelCalls != DefaultMaxModelCalls {
		t.Errorf("the budget is %d, want %d", r.e.cfg.MaxModelCalls, DefaultMaxModelCalls)
	}
}
