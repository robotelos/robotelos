//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package inspect_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/inspect"
	"github.com/robotelos/robotelos/runtime/internal/pgtest"
)

const migrationsDir = "../../../db/migrations"

// world seeds two accounts with one conversation each, and returns a reader as the application.
func world(t *testing.T) (inspect.Reader, func(string, ...any)) {
	t.Helper()
	sch := pgtest.NewSchema(t, pgtest.BaseURL(t), migrationsDir)
	admin := pgtest.OpenDB(t, sch.Admin, 2)
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := admin.Exec(q, a...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	for _, r := range [][]string{{"run_a1", "acct_1", "conv_a", "COMPLETED"}, {"run_a2", "acct_1", "conv_a", "CANCELLED"}, {"run_a3", "acct_1", "conv_a", "RUNNING"}, {"run_b1", "acct_2", "conv_b", "COMPLETED"}} {
		exec(`INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request, status) VALUES ($1, $2, $3, '{}', $4)`, r[0], r[1], r[2], r[3])
	}
	for _, g := range [][]string{{"g1", "acct_1", "conv_a", "ACHIEVED"}, {"g2", "acct_1", "conv_a", "ABANDONED"}, {"g3", "acct_2", "conv_b", "ACTIVE"}} {
		exec(`INSERT INTO robotelos_goals (goal_id, account_id, conversation_id, objective, criteria, status, revision, definition_revision) VALUES ($1, $2, $3, 'x', '[]', $4, 1, 1)`, g[0], g[1], g[2], g[3])
	}
	exec(`UPDATE robotelos_engine_runs SET goal_id = 'g1' WHERE run_id = 'run_a1'`)
	exec(`UPDATE robotelos_engine_runs SET goal_id = 'g2' WHERE run_id = 'run_a2'`)
	exec(`INSERT INTO robotelos_reminders (reminder_id, account_id, idempotency_key, text, remind_at, zone) VALUES ('rem_1', 'acct_1', 'run_a1/c/x', 'x', now(), 'UTC'), ('rem_2', 'acct_2', 'run_b1/c/x', 'x', now(), 'UTC'), ('rem_3', 'acct_1', 'conv_a/c/x/0123456789ab', 'x', now(), 'UTC')`)
	exec(`INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, status, request, payload, asked, expires_at) VALUES ('w1', 'acct_1', 'conv_a', 'run_a1', 'INPUT', 'RESOLVED', 'x', '{}', 1, now()), ('w2', 'acct_1', 'conv_a', 'run_a1', 'INPUT', 'OPEN', 'x', '{}', 2, now() + interval '1 hour')`)
	exec(`INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, status, request, payload, asked, expires_at) VALUES ('w3', 'acct_1', 'conv_a', 'run_a1', 'APPROVAL', 'CANCELLED', 'x', '{}', 1, now())`)
	exec(`UPDATE robotelos_engine_runs SET plan_revision = 2 WHERE run_id = 'run_a1'`)
	exec(`INSERT INTO robotelos_engine_operations (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state) VALUES
		('run_a1', 'c/1/walk', 'acct_1', 'capability', 'test.walk', '{}', 'd', 'k1', 'SUCCEEDED'),
		('run_a1', 'm1', 'acct_1', 'model', 'planner', '{}', 'd', 'k2', 'SUCCEEDED'),
		('run_b1', 'c/1/ride', 'acct_2', 'capability', 'test.ride', '{}', 'd', 'k3', 'SUCCEEDED')`)
	exec(`INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, status) VALUES ('cmd1', 'acct_1', 'conv_a', 'run_a2', 'ABANDON', 'APPLIED')`)
	return inspect.Reader{DB: pgtest.OpenDB(t, sch.App, 2), Capabilities: []string{"test.ride", "test.walk"}}, exec
}

func TestAConversationIsCountedWithItsGoalsRunsRemindersWaitsAndCommands(t *testing.T) {
	r, _ := world(t)
	got, err := r.Conversation(context.Background(), "acct_1", "conv_a")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{
		"runs": 3, "runs_running": 1, "runs_completed": 1, "runs_paused": 0, "runs_cancelled": 1,
		"goals": 2, "goals_proposed": 0, "goals_active": 0, "goals_blocked": 0, "goals_suspended": 0, "goals_achieved": 1, "goals_abandoned": 1,
		"reminders": 2, "waits_open": 1, "waits_resolved": 1, "waits_cancelled": 1,
		"waits_approval_open": 0, "waits_approval_resolved": 0, "waits_approval_cancelled": 1, "plan_revisions": 1,
		"waits_input_open": 1, "waits_input_resolved": 1, "waits_input_cancelled": 0,
		// which goal is in which state: the refs are those of OpenWorkItems (the order of the runs of the conversation)
		"goal_g1_achieved": 1, "goal_g2_abandoned": 1,
		// the ride of the other account does not count, and a model call is not an operation on a capability
		"operations_test_walk_succeeded": 1, "operations_test_ride_succeeded": 0,
		"commands_applied": 1, "commands_rejected": 0,
		// the running run has neither a lease, a wake time, a command nor a turn
		"runs_working": 0,
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %d, want %d", k, got[k], v)
		}
	}
	for _, c := range []string{"test_ride", "test_walk"} { // every state of a named capability is always reported
		for _, st := range []string{"authorized", "dispatching", "succeeded", "failed", "unknown", "cancelled"} {
			if _, ok := want["operations_"+c+"_"+st]; !ok {
				want["operations_"+c+"_"+st] = 0
			}
		}
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			t.Errorf("unexpected key %s: a new key is a new promise", k)
		}
	}
}

// Another account's conversation is invisible, whatever the id says: row level security answers,
// not the code of the reader.
func TestAnotherAccountsConversationCountsAsNothing(t *testing.T) {
	r, _ := world(t)
	got, err := r.Conversation(context.Background(), "acct_2", "conv_a")
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range got {
		if v != 0 {
			t.Errorf("%s = %d: acct_2 must see nothing of conv_a", k, v)
		}
	}
	if own, _ := r.Conversation(context.Background(), "acct_2", "conv_b"); own["runs"] != 1 || own["goals_active"] != 1 || own["reminders"] != 1 {
		t.Errorf("an account sees its own: %v", own)
	}
}

// The account comes from the token of the caller, never from the request: a caller can only ever
// count what their own account has.
func TestTheHandlerAnswersTheAuthenticatedAccountWithCountsAndNeverWithContent(t *testing.T) {
	r, _ := world(t)
	h := inspect.Handler(r, func(req *http.Request) (string, bool) {
		switch req.Header.Get("Authorization") {
		case "Bearer one":
			return "acct_1", true
		case "Bearer two":
			return "acct_2", true
		}
		return "", false
	})
	mux := http.NewServeMux()
	mux.Handle("GET /v1/inspect/conversations/{id}", h)
	get := func(token, id string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/v1/inspect/conversations/"+id, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		mux.ServeHTTP(rec, req)
		return rec
	}

	rec := get("one", "conv_a")
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var body struct {
		Conversation string         `json:"conversation"`
		Counts       map[string]int `json:"counts"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Conversation != "conv_a" || body.Counts["goals_abandoned"] != 1 {
		t.Fatalf("%v %s", err, rec.Body)
	}
	for _, leak := range []string{"acct_1", "acct_2", "objective", "run_a1", "rem_1", "never mind"} {
		if strings.Contains(rec.Body.String(), leak) {
			t.Errorf("the answer names %q: only counts may leave", leak)
		}
	}

	if rec := get("", "conv_a"); rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") == "" {
		t.Errorf("no token: %d", rec.Code)
	}
	if rec := get("nobody", "conv_a"); rec.Code != http.StatusUnauthorized {
		t.Errorf("a token that is not known: %d", rec.Code)
	}
	// Another account asks for conv_a: the same answer as for a conversation that does not exist,
	// so that the id of someone else's conversation cannot be probed.
	other, unknown := get("two", "conv_a"), get("two", "conv_nowhere")
	if other.Code != 200 || other.Body.String() != strings.ReplaceAll(unknown.Body.String(), "conv_nowhere", "conv_a") {
		t.Errorf("another account must not tell conv_a from nothing:\n%s\n%s", other.Body, unknown.Body)
	}
}
