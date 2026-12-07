//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// Issue 37: the pass that tells a later round decides once. Run again, it makes no second report and renews the time of the questions
// no second time; run from a state it read before the first decision, it is refused as stale and changes nothing.

func (r *staleRig) wait(id, step string, status string, payload string) {
	r.t.Helper()
	r.exec(`
		INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, status, request, payload, asked, expires_at, task_key, version)
		VALUES ($1, 'acct_1', 'conv_stale', $2, 'INPUT', $3, 'order it', $4, 1, now() + interval '1 minute', $5, 1)`,
		id, r.runID, status, payload, step)
}

func (r *staleRig) expiryOf(step string) bool {
	r.t.Helper()
	// true when the question has been renewed: more than ten minutes left (it was written with one minute).
	return r.str(`SELECT (expires_at > now() + interval '10 minutes')::text FROM robotelos_engine_waits WHERE run_id = $1 AND task_key = '`+step+`'`) == "true"
}

func TestARoundIsToldAndRenewedOnce(t *testing.T) {
	r := newStaleRig(t)
	r.wait("w_a", "a", "RESOLVED", `{"ask":[{"step":"a","capability":"shop.order","field":"x","reason":"MISSING"}],"round":1}`)
	r.wait("w_b", "b", "OPEN", `{"ask":[{"step":"b","capability":"shop.order","field":"y","reason":"MISSING","description":"the y"},{"step":"b","capability":"shop.order","field":"z","reason":"MISSING"}],"round":2,"given":{"z":{"value":1,"at":"2030-01-01T00:00:00Z","trigger":"evt"}}}`)
	r.wait("w_c", "c", "OPEN", `{"ask":[{"step":"c","capability":"shop.order","field":"q","reason":"MISSING"}],"round":3}`)

	first, err := r.e.load(r.ctx, r.runID)
	if err != nil {
		t.Fatal(err)
	}
	done, err := r.e.openNextRound(r.ctx, &first)
	if err != nil || !done {
		t.Fatalf("round 2 was not told: %v, %v", done, err)
	}
	if got := r.str(`SELECT count(*) || ':' || min(op_key) FROM robotelos_engine_operations WHERE run_id = $1`); got != "1:r/ask/open/2" {
		t.Fatalf("operations %s, want the report of round 2 only", got)
	}
	if !r.expiryOf("b") {
		t.Error("the question of round 2 was not renewed")
	}
	if r.expiryOf("c") {
		t.Error("the question of round 3 was renewed with round 2")
	}
	if got := r.str(`SELECT input::text FROM robotelos_engine_operations WHERE run_id = $1`); !strings.Contains(got, `"field":"y"`) || strings.Contains(got, `"field":"z"`) || strings.Contains(got, `"field":"q"`) {
		t.Errorf("the report asks what round 2 still lacks, and nothing of another round: %s", got)
	}

	// The same pass again, from what it reads now: nothing more is decided.
	r.exec(`UPDATE robotelos_engine_waits SET expires_at = now() + interval '1 minute' WHERE run_id = $1`, r.runID)
	second, err := r.e.load(r.ctx, r.runID)
	if err != nil {
		t.Fatal(err)
	}
	if done, err := r.e.openNextRound(r.ctx, &second); err != nil || done {
		t.Fatalf("round 2 was told again: %v, %v", done, err)
	}
	// And from the state read before the first decision: refused as stale.
	if _, err := r.e.openNextRound(r.ctx, &first); !errors.Is(err, errStale) {
		t.Fatalf("a pass on an old state: %v, want errStale", err)
	}
	if r.expiryOf("b") {
		t.Error("the question was renewed a second time")
	}
	if got := r.str(`SELECT count(*)::text FROM robotelos_engine_operations WHERE run_id = $1`); got != "1" {
		t.Errorf("%s operations, want 1", got)
	}
}

func TestNoRoundIsToldWhileAnEarlierOneIsOpen(t *testing.T) {
	r := newStaleRig(t)
	r.wait("w_a", "a", "OPEN", `{"ask":[{"step":"a","capability":"shop.order","field":"x","reason":"MISSING"}]}`)
	r.wait("w_b", "b", "OPEN", `{"ask":[{"step":"b","capability":"shop.order","field":"y","reason":"MISSING"}],"round":2}`)
	st, err := r.e.load(r.ctx, r.runID)
	if err != nil {
		t.Fatal(err)
	}
	if done, err := r.e.openNextRound(r.ctx, &st); err != nil || done {
		t.Fatalf("round 2 was told while round 1 is open (a question without a round is in round 1): %v, %v", done, err)
	}
	if r.expiryOf("b") {
		t.Error("the question was renewed before its round")
	}
}

func TestAskRoundsKeepWholeStepsInPlanOrderUnderTheLimit(t *testing.T) {
	ask := func(step string, n int) []taskplanner.Ask {
		var out []taskplanner.Ask
		for i := 0; i < n; i++ {
			out = append(out, taskplanner.Ask{Step: step, Field: string(rune('a' + i))})
		}
		return out
	}
	var asks []taskplanner.Ask
	for _, s := range []struct {
		step string
		n    int
	}{{"table", 3}, {"taxi", 2}, {"reminder", 2}, {"big", 6}, {"last", 1}} {
		asks = append(asks, ask(s.step, s.n)...)
	}
	order, round := askRounds(asks)
	want := map[string]int{"table": 1, "taxi": 1, "reminder": 2, "big": 3, "last": 4}
	if len(order) != 5 || order[0] != "table" || order[4] != "last" {
		t.Fatalf("order %v", order)
	}
	for step, n := range want {
		if round[step] != n {
			t.Errorf("%s is in round %d, want %d", step, round[step], n)
		}
	}
}
