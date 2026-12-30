//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"testing"
)

// Gap (a) of design-cancel-with-approval.md, 3.7, through the real stack: while the question about a cancel is open, another run of the
// lineage books the same table again under the stored key of the pinned booking. The provider would answer that key with the booking, so
// the cancel is not created at the yes; the run ends CANCELLED with HELD_BY_OTHER, and the person is told once.

// landSameKey records, in a separate finished run of the account and lineage, a step under the stored key of the booking the run made, in
// the state, as another run that books the same table again would.
func (w *world) landSameKey(state string) {
	w.t.Helper()
	w.exec(`
		INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request, status, fact_seq, lineage_root, owner_environment, owner_agent, owner_principal)
		SELECT 'run_landed_1', r.account_id, r.conversation_id, r.request, 'CANCELLED', 1, COALESCE(r.lineage_root, r.conversation_id), r.owner_environment, r.owner_agent, r.owner_principal
		FROM robotelos_engine_runs r JOIN robotelos_engine_operations o ON o.run_id = r.run_id
		WHERE o.op_key = $1`, cancelQuestion)
	w.exec(`
		INSERT INTO robotelos_engine_operations
		  (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state, attempt, result, result_digest)
		SELECT 'run_landed_1', op_key, account_id, kind, capability, input, requested_digest, idempotency_key, $1, 1,
		  CASE WHEN $1 = 'SUCCEEDED' THEN result END, CASE WHEN $1 = 'SUCCEEDED' THEN result_digest END
		FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve' AND state = 'SUCCEEDED'`, state)
}

func TestASameKeyRebookingDuringTheQuestionHoldsTheCancelBack(t *testing.T) {
	for _, state := range []string{"AUTHORIZED", "UNKNOWN", "SUCCEEDED", "FAILED"} {
		t.Run(state, func(t *testing.T) {
			w, _, stub, _ := askedToCancel(t, "engine-held-"+state)
			w.landSameKey(state)
			if err := w.decide("APPROVE", "evt_yes_cancel"); err != nil {
				t.Fatal(err)
			}
			w.eventually("the run to end CANCELLED", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED' AND run_id NOT LIKE 'run_landed%'`) == 1
			})
			if got := w.stopReason(); got != "HELD_BY_OTHER" {
				t.Errorf("the stop reason is %q, want HELD_BY_OTHER", got)
			}
			if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/stop/%'`); n != 1 {
				t.Errorf("%d stop reports, want exactly 1", n)
			}
			if n := w.cancelsOfTheRun(); n != 0 {
				t.Errorf("%d cancel operations, want none", n)
			}
			if got := len(effectsOf(stub, "restaurant.cancel")); got != 0 {
				t.Errorf("%d cancels at the provider, want none", got)
			}
		})
	}
}

// A rebooking under another key (another table) does not hold the cancel back.
func TestARebookingOfAnotherTableDuringTheQuestionDoesNotHoldTheCancelBack(t *testing.T) {
	w, c, stub, _ := askedToCancel(t, "engine-held-other")
	if err := w.landAs(w.ctx, "", "restaurant.reserve", `{"date": "2030-06-16", "party_size": 4, "time": "20:00"}`, "AUTHORIZED", `{}`); err != nil {
		t.Fatal(err)
	}
	if err := w.decide("APPROVE", "evt_yes_cancel"); err != nil {
		t.Fatal(err)
	}
	c.hear("Done:")
	if got := len(effectsOf(stub, "restaurant.cancel")); got != 1 {
		t.Fatalf("%d cancels at the provider, want 1; the stop reason is %q", got, w.stopReason())
	}
}
