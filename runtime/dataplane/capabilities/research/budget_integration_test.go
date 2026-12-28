//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

func asks(account, run, op string, attempt int) engine.Call {
	return engine.Call{AccountID: account, RunID: run, OpKey: op, Attempt: attempt, Capability: "web.search"}
}

// The limits hold for a task and for an account, count every attempt once, and one account's use never spends another's.
func TestTheBudgetCountsAttemptsPerTaskAndPerAccount(t *testing.T) {
	sch := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	db := pgtest.OpenDB(t, sch.Engine, 4)
	b, err := NewLedgerBudget(db, 2, 3)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for i, step := range []struct {
		call  engine.Call
		spent bool
	}{
		{asks("acct_1", "run_1", "c/a", 1), false},
		{asks("acct_1", "run_1", "c/a", 1), false}, // the same attempt again: counted once
		{asks("acct_1", "run_1", "c/a", 2), false},
		{asks("acct_1", "run_1", "c/b", 1), true}, // the task has sent two
		{asks("acct_1", "run_2", "c/a", 1), false},
		{asks("acct_1", "run_3", "c/a", 1), true}, // the account has sent three
		{asks("acct_2", "run_4", "c/a", 1), false},
	} {
		if err := b.Reserve(ctx, step.call, "fake"); errors.Is(err, ErrBudgetSpent) != step.spent || (err != nil) != step.spent {
			t.Fatalf("step %d: %v, want spent %v", i, err, step.spent)
		}
	}
	// Yesterday's requests are over for the account.
	admin := pgtest.OpenDB(t, sch.Admin, 1)
	if _, err := admin.ExecContext(ctx, `UPDATE robotelos_research_requests SET requested_at = now() - interval '25 hours' WHERE run_id = 'run_1'`); err != nil {
		t.Fatal(err)
	}
	if err := b.Reserve(ctx, asks("acct_1", "run_3", "c/a", 1), "fake"); err != nil {
		t.Errorf("a day later the account may go on: %v", err)
	}
	if err := b.Reserve(ctx, asks("acct_1", "run_1", "c/b", 1), "fake"); !errors.Is(err, ErrBudgetSpent) {
		t.Errorf("a task has its budget once: %v", err)
	}
	// The first outcome of an attempt stands.
	for _, outcome := range []string{outcomeAnswered, outcomeFailed} {
		if err := b.Settle(ctx, asks("acct_2", "run_4", "c/a", 1), outcome, 5000); err != nil {
			t.Fatal(err)
		}
	}
	var outcome string
	var cost int64
	if err := db.QueryRowContext(ctx, `SELECT outcome, cost_micros FROM robotelos_research_requests WHERE run_id = 'run_4'`).Scan(&outcome, &cost); err != nil || outcome != outcomeAnswered || cost != 5000 {
		t.Errorf("settled %s for %d (%v)", outcome, cost, err)
	}
	// An application connection reads the rows of its own account only and writes none.
	app := pgtest.OpenDB(t, sch.App, 1)
	if _, err := app.ExecContext(ctx, `SELECT set_config('robotelos.account_id', 'acct_2', false)`); err != nil {
		t.Fatal(err)
	}
	var visible int
	if err := app.QueryRowContext(ctx, `SELECT count(*) FROM robotelos_research_requests`).Scan(&visible); err != nil || visible != 1 {
		t.Errorf("the account sees %d rows (%v), want its one", visible, err)
	}
	if err := (&LedgerBudget{db: app, perRun: 9, perDay: 9}).Reserve(ctx, asks("acct_2", "run_5", "c/a", 1), "fake"); err == nil {
		t.Error("the application wrote a request")
	}
}

// Many engines ask at once for the last requests of an account: no more than the limit get one.
func TestTheLastRequestIsGivenOnce(t *testing.T) {
	sch := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	b, err := NewLedgerBudget(pgtest.OpenDB(t, sch.Engine, 12), 100, 5)
	if err != nil {
		t.Fatal(err)
	}
	var given atomic.Int64
	var wg sync.WaitGroup
	for i := range 24 {
		wg.Go(func() {
			err := b.Reserve(context.Background(), asks("acct_1", "run_1", "c/a", i+1), "fake")
			if err == nil {
				given.Add(1)
			} else if !errors.Is(err, ErrBudgetSpent) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if given.Load() != 5 {
		t.Errorf("%d requests were given, want 5", given.Load())
	}
}
