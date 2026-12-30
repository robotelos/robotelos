//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package retention

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"
)

const period = 90 * 24 * time.Hour

func thingID(n int) string { return fmt.Sprintf("thing_%032d", n) }

// run inserts an engine run in the status.
func (f fixture) run(t *testing.T, id, status string) {
	t.Helper()
	f.exec(t, `INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request, status)
		VALUES ($1, 'acct', 'c', '{}', $2)`, id, status)
}

// thing inserts thing n, made by the run, with one value. starts and ends are days from now, nil for none.
func (f fixture) thing(t *testing.T, n int, run string, created int, starts, ends any) {
	t.Helper()
	f.exec(t, `INSERT INTO robotelos_things (thing_id, account_id, owner_id, agent_id, source, type, external_id, run_id, op_key, created_at, starts_at, ends_at)
		VALUES ($1, 'acct', 'alice', '', 'bistro', 'reservation', $6, $2, 'c/1', now() + make_interval(days => $3),
		        now() + make_interval(days => $4::int), now() + make_interval(days => $5::int))`,
		thingID(n), run, created, starts, ends, fmt.Sprintf("R-%d", n))
	f.exec(t, `INSERT INTO robotelos_facts (account_id, scope_kind, scope_id, key, value, source) VALUES ('acct', 'resource', $1, 'name', '"Anna"', 'r/c/1')`, thingID(n))
}

func (f fixture) link(t *testing.T, from, to int, ended bool) {
	t.Helper()
	f.exec(t, `INSERT INTO robotelos_thing_links (account_id, owner_id, from_thing_id, relation, to_thing_id, basis, run_id, op_key, ended_at)
		VALUES ('acct', 'alice', $1, 'for', $2, 'chosen', 'done', 'c/1', CASE WHEN $3 THEN now() END)`, thingID(from), thingID(to), ended)
}

func (f fixture) kept(t *testing.T) []int {
	t.Helper()
	rows, err := f.admin.QueryContext(context.Background(), `SELECT right(thing_id, 4)::int FROM robotelos_things ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []int
	for rows.Next() {
		var n int
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func (f fixture) pass(t *testing.T) Result {
	t.Helper()
	res, err := f.p.RunOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestPurgeDeletesAThingThePeriodAfterItIsOver(t *testing.T) {
	f := newFixture(t, Config{ThingRetention: period})
	f.run(t, "done", "COMPLETED")
	f.thing(t, 1, "done", -200, -100, nil) // started long ago
	f.thing(t, 2, "done", -200, -100, -91) // ended long ago
	f.thing(t, 3, "done", -200, -100, -89) // ended lately
	f.thing(t, 4, "done", -200, 5, nil)    // still to come
	f.thing(t, 5, "done", -91, nil, nil)   // no time of its own, made long ago
	f.thing(t, 6, "done", -89, nil, nil)
	f.link(t, 1, 3, false)
	f.link(t, 4, 2, true)
	f.link(t, 3, 4, false)
	f.exec(t, `INSERT INTO robotelos_facts (account_id, scope_kind, scope_id, key, value, source) VALUES ('acct', 'goal', $1, 'name', '"Anna"', 'r/c/1')`, thingID(1))

	if res := f.pass(t); res.ThingsDeleted != 3 {
		t.Fatalf("deleted %d things, want 3 (%+v)", res.ThingsDeleted, res)
	}
	if got := f.kept(t); !slices.Equal(got, []int{3, 4, 6}) {
		t.Fatalf("kept %v, want 3, 4 and 6", got)
	}
	if n := f.count(t, `SELECT count(*) FROM robotelos_thing_links`); n != 1 {
		t.Fatalf("%d links left, want the one between two kept things", n)
	}
	if n := f.count(t, `SELECT count(*) FROM robotelos_facts WHERE scope_kind = 'resource'`); n != 3 {
		t.Fatalf("%d values of things left, want 3", n)
	}
	if n := f.count(t, `SELECT count(*) FROM robotelos_facts WHERE scope_kind = 'goal'`); n != 1 {
		t.Fatal("a fact of another scope was deleted")
	}
}

func TestPurgeKeepsAThingThatIsStillInUse(t *testing.T) {
	f := newFixture(t, Config{ThingRetention: period})
	f.run(t, "done", "COMPLETED")
	f.run(t, "stopped", "CANCELLED")
	f.run(t, "running", "RUNNING")
	f.run(t, "paused", "PAUSED")
	f.thing(t, 1, "running", -200, -100, nil) // its run is open
	f.thing(t, 2, "paused", -200, -100, nil)
	f.thing(t, 3, "done", -200, -100, nil)    // an open run ends it
	f.thing(t, 4, "done", -200, -100, nil)    // a goal is worked on with it
	f.thing(t, 5, "done", -200, -100, nil)    // an achieved goal keeps an effect on it that still holds
	f.thing(t, 6, "stopped", -200, -100, nil) // nothing holds these
	f.thing(t, 7, "done", -200, -100, nil)
	f.exec(t, `INSERT INTO robotelos_engine_operations (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state)
		VALUES ('running', 'c/9', 'acct', 'capability', 'restaurant.cancel', '{"reservation_id":"R-3"}', 'd', 'k', 'AUTHORIZED')`)
	// An input that is no object does not stop the pass.
	f.exec(t, `INSERT INTO robotelos_engine_operations (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state)
		VALUES ('running', 'm1', 'acct', 'model', 'plan', '["R-6"]', 'd', 'k', 'SUCCEEDED')`)
	for _, g := range []struct{ id, status string }{{"g-open", "ACTIVE"}, {"g-done", "ACHIEVED"}} {
		f.exec(t, `INSERT INTO robotelos_goals (goal_id, account_id, conversation_id, objective, criteria, status, revision, definition_revision)
			VALUES ($1, 'acct', 'c', 'o', '[]', $2, 1, 1)`, g.id, g.status)
	}
	effect := func(goal string, n, validDays int) {
		f.exec(t, `INSERT INTO robotelos_goal_effects (account_id, key, goal_id, run_id, capability, valid_until, undone_when, thing_id)
			VALUES ('acct', $1, $2, 'done', 'restaurant.reserve', now() + make_interval(days => $3), '{}', $4)`, fmt.Sprintf("k%d", n), goal, validDays, thingID(n))
	}
	effect("g-open", 4, -100)
	effect("g-done", 5, 5)
	effect("g-done", 7, -100)

	f.pass(t)
	if got := f.kept(t); !slices.Equal(got, []int{1, 2, 3, 4, 5}) {
		t.Fatalf("kept %v, want 1 to 5", got)
	}
}

func TestPurgeDeletesNoThingWithoutAPeriodAndOnlyABatchOfThem(t *testing.T) {
	f := newFixture(t, Config{})
	f.run(t, "done", "COMPLETED")
	for n := 1; n <= 3; n++ {
		f.thing(t, n, "done", -400, -300, nil)
	}
	f.pass(t)
	if got := f.kept(t); len(got) != 3 {
		t.Fatalf("kept %v without a period, want all", got)
	}

	p, err := New(f.p.db, Config{ThingRetention: period, BatchSize: 2}, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.RunOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.ThingsDeleted != 3 {
		t.Fatalf("deleted %d, want all three in batches of two", res.ThingsDeleted)
	}
}
