//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"testing"
	"time"
)

// endedRuns stores n runs that ended, one in four of them paused, each with a plan of the usual size and a command that was applied, and
// 100 that are going and not due.
func (r *classRig) endedRuns(n int) {
	r.t.Helper()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request, status, plan)
		  SELECT 'run_ended_' || i, 'acct_1', 'conv_' || (i / 10), '{}', CASE WHEN i % 4 = 0 THEN 'PAUSED' ELSE 'COMPLETED' END,
		         json_build_object('steps', json_build_array(json_build_object('key', 'a', 'input', repeat('x', 1500))))
		    FROM generate_series(1, $1::int) i`, []any{n}},
		{`INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request, status, wake_at)
		  SELECT 'run_open_' || i, 'acct_1', 'conv_open_' || i, '{}', 'RUNNING', now() + interval '1 day' FROM generate_series(1, 100) i`, nil},
		{`ANALYZE robotelos_engine_runs`, nil},
	} {
		if _, err := r.admin.ExecContext(r.ctx, q.sql, q.args...); err != nil {
			r.t.Fatal(err)
		}
	}
}

// The search for the next run does not get slower with every run that ended (robotelos/robotelos#1057).
func TestAClaimIsFastBesideManyEndedRuns(t *testing.T) {
	r := newClassRig(t)
	r.endedRuns(100_000)
	e := r.engine("engine-A")
	best := time.Hour
	for range 10 { // the fastest of a few says what the query costs, whatever else the machine does
		start := time.Now()
		c, err := e.claim(r.ctx)
		if err != nil || c != nil {
			t.Fatalf("claimed %+v (%v), want nothing to do", c, err)
		}
		best = min(best, time.Since(start))
	}
	t.Logf("a claim took %s", best)
	if best > 10*time.Millisecond {
		t.Errorf("a claim took %s beside 100,000 ended runs, want at most 10ms", best)
	}
}

// What the search leaves out must never be something to do: a command wakes a run that sleeps, and a paused one that may take it.
func TestACommandWakesASleepingAndAPausedRunAtOnce(t *testing.T) {
	r := newClassRig(t)
	e := r.engine("engine-A")
	for _, c := range []struct {
		name, set, kind string
		claimed         bool
	}{
		{"asleep", `status = 'RUNNING', wake_at = now() + interval '1 day'`, "ABANDON", true},
		{"asleep without an end", `status = 'RUNNING', wake_at = NULL`, "ABANDON", true},
		{"paused", `status = 'PAUSED', wake_at = NULL`, "ABANDON", true},
		{"paused for a change", `status = 'PAUSED', wake_at = NULL, revisable = true`, "REPLAN", true},
		{"paused for good", `status = 'PAUSED', wake_at = NULL`, "REPLAN", false},
		{"ended", `status = 'COMPLETED', wake_at = NULL`, "ABANDON", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			id := r.run(c.name, ClassInteractive, 0)
			if _, err := r.admin.ExecContext(r.ctx, `UPDATE robotelos_engine_runs SET `+c.set+` WHERE run_id = $1`, id); err != nil {
				t.Fatal(err)
			}
			if got, err := e.claim(r.ctx); err != nil || got != nil {
				t.Fatalf("claimed %+v (%v) before the command", got, err)
			}
			if _, err := r.admin.ExecContext(r.ctx, `
				INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind)
				VALUES ($1, 'acct_1', $2, $3, $4)`, "cmd_"+id, "conv_"+c.name, id, c.kind); err != nil {
				t.Fatal(err)
			}
			got, err := e.claim(r.ctx)
			if err != nil || (got != nil) != c.claimed || got != nil && got.runID != id {
				t.Fatalf("claimed %+v (%v), want claimed %v", got, err, c.claimed)
			}
		})
	}
}
