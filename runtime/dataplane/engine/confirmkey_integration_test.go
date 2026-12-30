//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"database/sql"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// Issue #522, part 3a: the key of a guess is the same whether it is computed from the planner's ask or from the question read back from
// the database, and every report that asks a guess carries the keys of what it asks beside its facts.

// guessAsks are the planner's asks of step a: three guesses as the planner's bytes spell them, and a missing value.
func guessAsks() []taskplanner.Ask {
	return []taskplanner.Ask{
		{Step: "a", Capability: staleEffect, Field: "name", Reason: taskplanner.AskConfirm, Assumed: json.RawMessage(` "Tom & Jerry" `)},
		{Step: "a", Capability: staleEffect, Field: "qty", Reason: taskplanner.AskConfirm, Assumed: json.RawMessage(`2.50`)},
		{Step: "a", Capability: staleEffect, Field: "opts", Reason: taskplanner.AskConfirm, Assumed: json.RawMessage(`{ "b" : 1 ,  "a" : "x&y" }`)},
		{Step: "a", Capability: staleEffect, Field: "when", Reason: taskplanner.AskMissing},
	}
}

// readQuestion reads a question as the engine reads it (scanObligation).
func (r *staleRig) readQuestion(id string) Obligation {
	r.t.Helper()
	o, err := scanObligation(r.admin.QueryRowContext(r.ctx, `
		SELECT wait_id, task_key, version, payload::text, array_to_string(responders, ','), expires_at, status
		  FROM robotelos_engine_waits WHERE wait_id = $1`, id))
	if err != nil {
		r.t.Fatal(err)
	}
	return o
}

// reportKeys are the keys beside the facts of the report op, in the order of their refs; each ref is also in the fact's asks.
func (r *staleRig) reportKeys(op string) []string {
	r.t.Helper()
	var in sql.NullString
	if err := r.admin.QueryRowContext(r.ctx, `SELECT input::text FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2`, r.runID, op).Scan(&in); err != nil {
		r.t.Fatalf("the report %s: %v", op, err)
	}
	var got struct {
		ConfirmRefs map[string]string `json:"confirm_refs"`
	}
	if err := json.Unmarshal([]byte(in.String), &got); err != nil {
		r.t.Fatal(err)
	}
	var out []string
	for i := 1; i <= len(got.ConfirmRefs); i++ {
		ref := "g" + strconv.Itoa(i)
		if !strings.Contains(in.String, `"ref":"`+ref+`"`) {
			r.t.Errorf("the fact of %s does not name %s: %s", op, ref, in.String)
		}
		out = append(out, got.ConfirmRefs[ref])
	}
	return out
}

func TestTheKeyOfAGuessIsTheSameFromThePlannerAndFromTheDatabase(t *testing.T) {
	r := newStaleRig(t)
	asks := guessAsks()
	st, err := r.e.load(r.ctx, r.runID)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.e.decide(r.ctx, &st, func(tx *sql.Tx) error {
		return r.e.openTaskInputs(r.ctx, tx, &st, asks, needsInput(taskplanner.Decision{Asks: asks}, r.e.cfg.Catalog), taskplanner.When{Zone: "UTC"}, nil, DefaultInputTTL, nil)
	}); err != nil {
		t.Fatal(err)
	}
	wait := taskWaitID(r.runID, "a")
	var want []string
	for _, a := range asks[:3] {
		want = append(want, ConfirmationKey(wait, a.Field, a.Assumed))
	}
	// The first round's report carries the keys computed from the planner's bytes.
	if got := r.reportKeys(reportOpenInput); !slices.Equal(got, want) {
		t.Fatalf("report keys %v, want %v", got, want)
	}
	// As stored, and after a write through jsonb (which reorders keys, respaces and rewrites numbers), the question gives the same keys.
	if got := keysOf(wait, r.readQuestion(wait).Asks); !slices.Equal(got, want) {
		t.Fatalf("keys read back %v, want %v", got, want)
	}
	r.exec(`UPDATE robotelos_engine_waits SET payload = payload::jsonb::json WHERE wait_id = $1`, wait)
	if got := keysOf(wait, r.readQuestion(wait).Asks); !slices.Equal(got, want) {
		t.Fatalf("keys read back through jsonb %v, want %v", got, want)
	}

	// The question asked again after a refused answer: the guess whose value the contract refused is asked as INVALID and has no key.
	o := r.readQuestion(wait)
	st, err = r.e.load(r.ctx, r.runID)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.e.decide(r.ctx, &st, func(tx *sql.Tx) error {
		return r.e.askAgain(r.ctx, tx, &st, "cmd_again1", "ANSWER_INVALID", false, &o, []FieldFault{{Path: "/qty", Code: "maximum"}})
	}); err != nil {
		t.Fatal(err)
	}
	if got := r.reportKeys("r/ask/again/again1"); !slices.Equal(got, []string{want[0], want[2]}) {
		t.Fatalf("keys of the question asked again %v, want %v", got, []string{want[0], want[2]})
	}
}

// A later round's report carries the keys of the guesses of that round, from the stored question.
func TestALaterRoundCarriesTheKeysOfItsGuesses(t *testing.T) {
	r := newStaleRig(t)
	r.wait("w_a", "a", "RESOLVED", `{"ask":[{"step":"a","capability":"shop.order","field":"x","reason":"MISSING"}],"round":1}`)
	r.wait("w_b", "b", "OPEN", `{"ask":[{"step":"b","capability":"shop.order","field":"y","reason":"CONFIRM","assumed": "Tom & Jerry" },{"step":"b","capability":"shop.order","field":"z","reason":"MISSING"}],"round":2}`)
	st, err := r.e.load(r.ctx, r.runID)
	if err != nil {
		t.Fatal(err)
	}
	if done, err := r.e.openNextRound(r.ctx, &st); err != nil || !done {
		t.Fatalf("round 2 was not told: %v, %v", done, err)
	}
	want := []string{ConfirmationKey("w_b", "y", json.RawMessage(`"Tom & Jerry"`))}
	if got := r.reportKeys(reportRound(2)); !slices.Equal(got, want) {
		t.Fatalf("report keys %v, want %v", got, want)
	}
}

// keysOf are the keys the asks of the question wait give, in their order.
func keysOf(wait string, asks []taskplanner.Ask) []string {
	refs := guessRefs{}
	refs.mark(reaskEntries(asks, nil), asks, func(taskplanner.Ask) string { return wait }, nil)
	var out []string
	for i := 1; i <= len(refs); i++ {
		out = append(out, refs["g"+strconv.Itoa(i)])
	}
	return out
}
