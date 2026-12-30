// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// Compaction of watch readings (epic #592, M7, R7). A watch that reads every minute for 400 days writes more than half a million
// Operations, and every pass of the run loads them all. What a watch decides from is a short tail of its readings and one reading
// before it (observe.go):
//   - the cycle of the next reading: one more than the highest cycle in the ledger (the high-water mark);
//   - confirmed, frozen and the failures in a row: the last max(Confirm, FrozenAfter, maxObserveFailures) readings;
//   - the baseline of the operator "changed": the first reading that succeeded and was believed.
//
// So when a run parks between two readings, the readings of each waiting watch that are older than that tail and one more are
// deleted, except the baseline. The tail keeps the highest cycle, so a cycle number is never used twice (the key of an Operation and its
// idempotency key name the cycle), and it keeps every reading that a streak can count. Only settled readings (SUCCEEDED or FAILED) are
// deleted; a reading in doubt stays. The engine has no DELETE on the ledger: it calls robotelos_compact_watch, which can delete nothing
// else. This is the amendment to ADR 0002 that the plan named: the ledger is append-only except for the settled readings of a watch
// that no decision can read again.

// compactTail is how many of the latest readings of a watch are kept beyond those that a decision reads.
const compactTail = 1

// keepReadings is how many of the latest readings of the watch a decision can read.
func keepReadings(w *taskplannerWatch) int {
	return max(w.Confirm, w.FrozenAfter, maxObserveFailures, 1) + compactTail
}

// compactWatch deletes the readings of the watch of node that no decision reads again, in the transaction of the park.
func compactWatch(ctx context.Context, tx *sql.Tx, st *runState, node string, last int) error {
	w := watchOfNode(st, node)
	if w == nil || w.PureWait() {
		return nil
	}
	keepFrom := last - keepReadings(w) + 1
	if keepFrom <= 1 {
		return nil
	}
	base := opKeyFor(st.Plan, node)
	keep := ""
	if b, ok := baseline(st.Ops, base, w); ok {
		keep = b.Key
	}
	if _, err := tx.ExecContext(ctx, `SELECT robotelos_compact_watch($1, $2, $3, $4)`, st.ID, base, keepFrom, keep); err != nil {
		return fmt.Errorf("engine: compact %s of %s: %w", node, st.ID, err)
	}
	return nil
}

// watchOfNode is the watch of the step of node.
func watchOfNode(st *runState, node string) *taskplannerWatch {
	if st.Plan == nil {
		return nil
	}
	key := strings.TrimPrefix(node, "cap:")
	for _, s := range st.Plan.Steps {
		if s.Key == key {
			return s.Watch
		}
	}
	return nil
}
