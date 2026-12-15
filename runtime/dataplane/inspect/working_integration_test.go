//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package inspect_test

import (
	"context"
	"errors"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/inspect"
)

// runs_working is what the system still has to do for a conversation without the person: each case
// is a conversation of its own, so that its count is the case's alone.
func TestRunsWorkingCountsWhatIsStillToBeDoneWithoutThePerson(t *testing.T) {
	r, exec := world(t)
	seq := 0
	next := func() string { seq++; return string(rune('a'+seq/26)) + string(rune('a'+seq%26)) }
	// run adds a run with the given status; lease and wake are SQL expressions.
	run := func(conv, status, lease, wake string) string {
		id := "run_w" + next()
		exec(`INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request, status, lease_until, wake_at) VALUES ($1, 'acct_1', $2, '{}', $3, `+lease+`, `+wake+`)`, id, conv, status)
		return id
	}
	wait := func(conv, run, kind, status string) {
		exec(`INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, status, request, payload, asked, expires_at) VALUES ($1, 'acct_1', $2, $3, $4, $5, 'x', '{}', 1, now() + interval '1 hour')`, "w_"+next(), conv, run, kind, status)
	}
	command := func(conv, run, kind, status string) {
		exec(`INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, status) VALUES ($1, 'acct_1', $2, $3, $4, $5)`, "cmd_"+next(), conv, run, kind, status)
	}
	goal := func(conv, run, status string) {
		id := "g_" + next()
		exec(`INSERT INTO robotelos_goals (goal_id, account_id, conversation_id, objective, criteria, status, revision, definition_revision) VALUES ($1, 'acct_1', $2, 'x', '[]', $3, 1, 1)`, id, conv, status)
		exec(`UPDATE robotelos_engine_runs SET goal_id = $1 WHERE run_id = $2`, id, run)
	}
	turn := func(conv, status string) {
		exec(`INSERT INTO robotelos_conversations (conversation_id, account_id) VALUES ($1, 'acct_1') ON CONFLICT DO NOTHING`, conv)
		id := "turn_" + next()
		exec(`INSERT INTO robotelos_agent_turns (turn_id, account_id, conversation_id, kind, participant_id, agent_id, trigger_event_id, history_up_to, status) VALUES ($1, 'acct_1', $2, 'reply', 'p', 'a', $1, 1, $3)`, id, conv, status)
	}
	const (
		none    = "NULL"
		live    = "now() + interval '1 hour'"
		expired = "now() - interval '1 hour'"
		due     = "now()"
		later   = "now() + interval '1 hour'"
	)
	cases := []struct {
		name string
		want int
		seed func(conv string)
	}{
		{"a live lease", 1, func(c string) { run(c, "RUNNING", live, none) }},
		{"a live lease with an open question", 1, func(c string) { id := run(c, "RUNNING", live, later); wait(c, id, "INPUT", "OPEN") }},
		{"a live lease of a paused run", 0, func(c string) { run(c, "PAUSED", live, none) }},
		{"a live lease of a finished run", 0, func(c string) { run(c, "COMPLETED", live, due) }},
		{"a queued run", 1, func(c string) { run(c, "RUNNING", none, due) }},
		{"a retry backoff", 1, func(c string) { run(c, "RUNNING", none, later) }},
		{"an expired lease with a wake time", 1, func(c string) { run(c, "RUNNING", expired, later) }},
		{"an expired lease without a wake time", 0, func(c string) { run(c, "RUNNING", expired, none) }},
		{"nothing to do", 0, func(c string) { run(c, "RUNNING", none, none) }},
		{"waiting for an answer until it expires", 0, func(c string) { id := run(c, "RUNNING", none, later); wait(c, id, "INPUT", "OPEN") }},
		{"waiting for an approval until it expires", 0, func(c string) { id := run(c, "RUNNING", none, later); wait(c, id, "APPROVAL", "OPEN") }},
		{"an answered question", 1, func(c string) { id := run(c, "RUNNING", none, due); wait(c, id, "INPUT", "RESOLVED") }},
		{"a paused run with a wake time", 0, func(c string) { run(c, "PAUSED", none, due) }},
		{"a cancelled run with a wake time", 0, func(c string) { run(c, "CANCELLED", none, due) }},
		{"a pending command", 1, func(c string) { command(c, run(c, "RUNNING", none, none), "ABANDON", "PENDING") }},
		{"a pending command while a question is open", 1, func(c string) {
			id := run(c, "RUNNING", none, later)
			wait(c, id, "INPUT", "OPEN")
			command(c, id, "REPLAN", "PENDING")
		}},
		{"an applied command", 0, func(c string) { command(c, run(c, "RUNNING", none, none), "ABANDON", "APPLIED") }},
		// The engine takes a paused run up only to apply a stop the person asked for (robotelos/robotelos#291), and not before the pause
		// after a failed try.
		{"a stop of a paused run", 1, func(c string) { command(c, run(c, "PAUSED", none, none), "ABANDON", "PENDING") }},
		{"a stop of a paused run that waits after a failed try", 0, func(c string) { command(c, run(c, "PAUSED", none, later), "ABANDON", "PENDING") }},
		{"another command of a paused run", 0, func(c string) { command(c, run(c, "PAUSED", none, none), "REPLAN", "PENDING") }},
		// A revisable paused run is claimed for a change of its plan or of a fact (robotelos/robotelos#293), not before the pause after a failed try.
		{"a change of a revisable paused run", 1, func(c string) {
			id := run(c, "PAUSED", none, none)
			exec(`UPDATE robotelos_engine_runs SET revisable = true WHERE run_id = $1`, id)
			command(c, id, "REPLAN", "PENDING")
		}},
		{"a fact change of a revisable paused run", 1, func(c string) {
			id := run(c, "PAUSED", none, none)
			exec(`UPDATE robotelos_engine_runs SET revisable = true WHERE run_id = $1`, id)
			command(c, id, "FACT_CHANGED", "PENDING")
		}},
		{"a change of a revisable paused run that waits after a failed try", 0, func(c string) {
			id := run(c, "PAUSED", none, later)
			exec(`UPDATE robotelos_engine_runs SET revisable = true WHERE run_id = $1`, id)
			command(c, id, "REPLAN", "PENDING")
		}},
		{"an applied change of a revisable paused run", 0, func(c string) {
			id := run(c, "PAUSED", none, none)
			exec(`UPDATE robotelos_engine_runs SET revisable = true WHERE run_id = $1`, id)
			command(c, id, "REPLAN", "APPLIED")
		}},
		{"an applied stop of a paused run", 0, func(c string) { command(c, run(c, "PAUSED", none, none), "ABANDON", "APPLIED") }},
		{"a second stop of a paused run whose first was applied", 0, func(c string) {
			id := run(c, "PAUSED", none, none)
			command(c, id, "ABANDON", "APPLIED")
			command(c, id, "ABANDON", "PENDING")
		}},
		{"a command of a finished run", 0, func(c string) { command(c, run(c, "COMPLETED", none, none), "ABANDON", "PENDING") }},
		{"a replan of a suspended goal", 0, func(c string) {
			id := run(c, "RUNNING", none, none)
			goal(c, id, "SUSPENDED")
			command(c, id, "REPLAN", "PENDING")
		}},
		{"a changed fact of a suspended goal", 0, func(c string) {
			id := run(c, "RUNNING", none, none)
			goal(c, id, "SUSPENDED")
			command(c, id, "FACT_CHANGED", "PENDING")
		}},
		{"an abandon of a suspended goal", 1, func(c string) {
			id := run(c, "RUNNING", none, none)
			goal(c, id, "SUSPENDED")
			command(c, id, "ABANDON", "PENDING")
		}},
		{"a replan of an active goal", 1, func(c string) {
			id := run(c, "RUNNING", none, none)
			goal(c, id, "ACTIVE")
			command(c, id, "REPLAN", "PENDING")
		}},
		{"one run with every reason counts once", 1, func(c string) {
			id := run(c, "RUNNING", live, due)
			command(c, id, "ABANDON", "PENDING")
			command(c, id, "REPLAN", "PENDING")
		}},
		{"a queued turn", 1, func(c string) { turn(c, "ENQUEUED") }},
		{"a claimed turn", 1, func(c string) { turn(c, "CLAIMED") }},
		{"a finished turn", 0, func(c string) { turn(c, "DONE") }},
		{"two runs and a turn", 3, func(c string) {
			run(c, "RUNNING", live, none)
			run(c, "RUNNING", none, due)
			turn(c, "ENQUEUED")
		}},
	}
	for i, c := range cases {
		conv := "conv_w" + next()
		cases[i].seed(conv)
		exec(`INSERT INTO robotelos_conversations (conversation_id, account_id) VALUES ($1, 'acct_1') ON CONFLICT DO NOTHING`, conv)
		exec(`INSERT INTO robotelos_conversation_members (conversation_id, participant_id, account_id, kind, role, membership) VALUES ($1, 'par_1', 'acct_1', 'user', 'owner', 'join')`, conv)
		got, err := r.Conversation(context.Background(), inspect.Caller{Account: "acct_1", Participant: "par_1"}, conv)
		if err != nil {
			t.Fatal(err)
		}
		if n, ok := got["runs_working"]; !ok || n != c.want {
			t.Errorf("%s: runs_working = %d (reported %v), want %d", c.name, n, ok, c.want)
		}
		// Row level security: another account sees nothing at work there, not even a zero.
		if other, err := r.Conversation(context.Background(), inspect.Caller{Account: "acct_2", Participant: "par_1"}, conv); !errors.Is(err, inspect.ErrNotFound) || other != nil {
			t.Errorf("%s: another account sees %v %v", c.name, other, err)
		}
	}
}
