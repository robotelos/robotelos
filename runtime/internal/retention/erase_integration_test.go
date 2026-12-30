//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package retention

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func (f fixture) runOf(t *testing.T, id, owner, status string) {
	t.Helper()
	f.exec(t, `INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request, status)
		VALUES ($1, 'acct', 'c', json_build_object('origin', json_build_object('Subject', $2::text)), $3)`, id, owner, status)
}

func TestEraseAsksOpenWorkToStopAndErasesOnlyWhenNoneIsLeft(t *testing.T) {
	f := newFixture(t, Config{BatchSize: 2})
	f.runOf(t, "done", "alice", "COMPLETED")
	f.runOf(t, "running", "alice", "RUNNING")
	f.runOf(t, "paused", "alice", "PAUSED")
	f.runOf(t, "bobs", "bob", "RUNNING")
	for n := 1; n <= 3; n++ {
		f.thing(t, n, "done", -1, 5, nil)
	}
	f.thing(t, 4, "done", -1, 5, nil)
	f.exec(t, `UPDATE robotelos_things SET owner_id = 'bob' WHERE thing_id = $1`, thingID(4))
	f.link(t, 1, 2, false)

	res, err := f.p.Erase(context.Background(), "acct", "alice")
	if !errors.Is(err, ErrStillOpen) || res != (Erasure{Asked: 2, OpenRuns: 2}) {
		t.Fatalf("with open work: %+v, %v", res, err)
	}
	if res, err = f.p.Erase(context.Background(), "acct", "alice"); !errors.Is(err, ErrStillOpen) || res.Asked != 0 {
		t.Fatalf("asked again: %+v, %v", res, err)
	}
	if n := f.count(t, `SELECT count(*) FROM robotelos_engine_commands WHERE kind = 'ABANDON' AND run_id IN ('running', 'paused')`); n != 2 {
		t.Fatalf("%d commands to stop, want one for each open run", n)
	}
	if got := f.kept(t); len(got) != 4 {
		t.Fatalf("kept %v while work is open, want all", got)
	}

	f.exec(t, `UPDATE robotelos_engine_runs SET status = 'CANCELLED' WHERE run_id IN ('running', 'paused')`)
	f.exec(t, `INSERT INTO robotelos_standing_goals (standing_id, account_id, conversation_id, request, every_seconds, next_slot_at, until_at)
		VALUES ('s', 'acct', 'c', '{"origin":{"Subject":"alice"}}', 60, now(), now() + interval '1 day')`)
	if res, err = f.p.Erase(context.Background(), "acct", "alice"); !errors.Is(err, ErrStillOpen) || res.Standing != 1 {
		t.Fatalf("with a standing goal: %+v, %v", res, err)
	}
	f.exec(t, `UPDATE robotelos_standing_goals SET status = 'ENDED'`)
	if res, err = f.p.Erase(context.Background(), "acct", "alice"); err != nil || res.Things != 3 {
		t.Fatalf("erasure: %+v, %v", res, err)
	}
	if got := f.kept(t); !slices.Equal(got, []int{4}) {
		t.Fatalf("kept %v, want bob's", got)
	}
	if n := f.count(t, `SELECT count(*) FROM robotelos_facts`) + f.count(t, `SELECT count(*) FROM robotelos_thing_links`); n != 1 {
		t.Fatalf("%d values and links left, want bob's value", n)
	}
}
