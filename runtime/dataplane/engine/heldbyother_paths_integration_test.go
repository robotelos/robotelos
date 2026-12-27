//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// The fail-closed and error paths of the rule of the steps under the stored key (design-cancel-with-approval.md, 3.7): a pinned set that
// cannot be read, a resource that is named under another key after the question, a resource without a stored key, and a read that fails. Every one of them writes no superseding Operation.

// kept is the thing that the pair makes and the source calls so.
func (p pair) kept(id string) KeptThing {
	return KeptThing{Type: p.thing, Source: "bistro.example", ExternalID: id}
}

// A question whose pinned set is there but tells nothing (no key, no step, or not an object) binds nothing at the yes.
func TestAPinnedSetThatTellsNothingFailsClosed(t *testing.T) {
	for name, set := range map[string]string{
		"no key":        `{"key":"","rows":[{"run_id":"run_x","op_key":"c/aaaaaaaa/made"}]}`,
		"no step":       `{"key":"some-key","rows":[]}`,
		"not an object": `"some-key"`,
	} {
		t.Run(name, func(t *testing.T) {
			w := newHeldWorld(t, slotPair)
			st := w.asked()
			w.exec(`UPDATE robotelos_engine_waits SET payload = jsonb_set(payload::jsonb, '{`+pinnedRowsKey+`}', $1::jsonb)::json WHERE kind = 'APPROVAL'`, set)
			err := w.create(w.yes(st))
			if !errors.Is(err, errBookingChanged) {
				t.Fatalf("err = %v, want errBookingChanged", err)
			}
			if n := w.enders(); n != 0 {
				t.Errorf("%d superseding operations written, want none", n)
			}
		})
	}
}

// A succeeded step under another stored key that names the pinned resource, landed while the question was open, holds the superseding step
// back at the yes: the engine does not pick one key over the other.
func TestAnotherStoredKeyNamingTheResourceAfterTheQuestionRefuses(t *testing.T) {
	for _, p := range []pair{tablePair, slotPair} {
		t.Run(p.ender, func(t *testing.T) {
			w := newHeldWorld(t, p)
			st := w.asked()
			other := w.run("acct_1")
			if err := w.step(other, "c/dddddddd/made", p.made, p.input, "SUCCEEDED", `{"status":"confirmed","`+p.output+`":"R1"}`); err != nil {
				t.Fatal(err)
			}
			w.finish(other.ID)
			w.requireHeld(w.create(w.yes(st)))
		})
	}
}

// A resource that no succeeded step names has no stored key: the pinned set is refused as an unknown resource, not as an empty set.
func TestPinRowsOfAResourceWithoutAStoredKeyIsUnknown(t *testing.T) {
	w := newHeldWorld(t, slotPair)
	w.land("acct_1", slotPair.input, "SUCCEEDED", "R1")
	w.inTx(func(tx *sql.Tx) {
		pinned, err := w.e.pinRows(w.ctx, tx, "acct_1", slotPair.kept("R2"))
		if !errors.Is(err, errBookingUnknown) {
			t.Fatalf("pinRows = %+v, %v; want errBookingUnknown", pinned, err)
		}
	})
}

// A question pins every step under the key that had ended, with the stored key of those steps.
func TestPinRowsPinsTheKeyAndTheEndedSteps(t *testing.T) {
	w := newHeldWorld(t, slotPair)
	w.land("acct_1", slotPair.input, "SUCCEEDED", "R1")
	w.land("acct_1", slotPair.input, "FAILED", "")
	w.land("acct_1", slotPair.other, "SUCCEEDED", "R2") // another resource, another key
	w.inTx(func(tx *sql.Tx) {
		pinned, err := w.e.pinRows(w.ctx, tx, "acct_1", slotPair.kept("R1"))
		if err != nil {
			t.Fatal(err)
		}
		var first string
		if err := tx.QueryRowContext(w.ctx, `SELECT idempotency_key FROM robotelos_engine_operations WHERE capability = $1 AND state = 'SUCCEEDED' AND result->>$2 = 'R1'`,
			slotPair.made, slotPair.output).Scan(&first); err != nil {
			t.Fatal(err)
		}
		if pinned.Key != first || len(pinned.Rows) != 2 {
			t.Errorf("pinned = %+v, want key %q and the two ended steps", pinned, first)
		}
	})
}

// failingQuerier is the real transaction, except that a query that contains match fails with err.
type failingQuerier struct {
	q     querier
	match string
	err   error
}

func (f failingQuerier) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	if strings.Contains(query, f.match) {
		return nil, f.err
	}
	return f.q.QueryContext(ctx, query, args...)
}

// A read of the rule that fails is that failure, with what was read: not a refusal of the resource, and nothing is written.
func TestAFailedReadOfTheRuleIsAnErrorAndWritesNothing(t *testing.T) {
	const (
		storedKeysQuery = "SELECT o.idempotency_key, o.capability"
		keyedRowsQuery  = "o.idempotency_key = $2"
	)
	w := newHeldWorld(t, slotPair)
	w.asked()
	var payload string
	if err := w.admin.QueryRowContext(w.ctx, `SELECT payload::text FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, match, want string
		call              func(q querier) error
	}{
		{"pinRows, stored keys", storedKeysQuery, "read the stored keys", func(q querier) error { _, err := w.e.pinRows(w.ctx, q, "acct_1", slotPair.kept("R1")); return err }},
		{"pinRows, steps under the key", keyedRowsQuery, "read the steps under the stored key", func(q querier) error { _, err := w.e.pinRows(w.ctx, q, "acct_1", slotPair.kept("R1")); return err }},
		{"checkPinnedRows, stored keys", storedKeysQuery, "read the stored keys", func(q querier) error {
			return w.e.checkPinnedRows(w.ctx, q, "acct_1", slotPair.kept("R1"), json.RawMessage(payload))
		}},
		{"checkPinnedRows, steps under the key", keyedRowsQuery, "read the steps under the stored key", func(q querier) error {
			return w.e.checkPinnedRows(w.ctx, q, "acct_1", slotPair.kept("R1"), json.RawMessage(payload))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			boom := errors.New("the database went away")
			w.inTx(func(tx *sql.Tx) {
				// The same call through the real transaction passes: the failure is only the injected one.
				if err := tc.call(tx); err != nil {
					t.Fatalf("without a failure: %v", err)
				}
				err := tc.call(failingQuerier{q: tx, match: tc.match, err: boom})
				if !errors.Is(err, boom) || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("err = %v, want the failure wrapped with %q", err, tc.want)
				}
				for _, refusal := range []error{errHeldByOther, errBookingUnknown, errBookingChanged, errSupersedeUnknown} {
					if errors.Is(err, refusal) {
						t.Errorf("a failed read is taken for the refusal %v", refusal)
					}
				}
			})
			if n := w.enders(); n != 0 {
				t.Errorf("%d superseding operations written, want none", n)
			}
		})
	}
}

// inTx runs fn in a transaction of the engine's database and rolls it back.
func (w *heldWorld) inTx(fn func(tx *sql.Tx)) {
	w.t.Helper()
	tx, err := w.e.cfg.DB.BeginTx(w.ctx, nil)
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	fn(tx)
}
