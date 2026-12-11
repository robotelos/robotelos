// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package inspect

import (
	"context"
	"database/sql"
	"fmt"
)

// countWorking reports runs_working: what the system still has to do for the conversation without the person. It is the number of
// RUNNING runs that (a) hold a live lease, an open wait or not; (b) have a wake time and no open question or approval (queued, or
// backing off before a retry; a wait sets a wake time too, at its expiry); or (c) have a command the engine would claim them for
// (the predicate of the claim in runtime/dataplane/engine, which leaves a replan of a suspended goal alone); each run once. To these
// the agent turns of the conversation that are queued or claimed are added, and (d) the PAUSED runs the engine would claim to apply a stop
// the person asked for (the same predicate as the claim: a pending ABANDON, none applied before, not before the pause after a failed try), and the revisable PAUSED runs with a pending REPLAN or FACT_CHANGED (robotelos/robotelos#293).
// Finished runs, and paused runs with any other command, do not count.
func countWorking(ctx context.Context, tx *sql.Tx, conversation string, out Counts) error {
	var n int
	if err := tx.QueryRowContext(ctx, `
		SELECT (SELECT count(*) FROM robotelos_engine_runs r
		         WHERE r.conversation_id = $1 AND r.status = 'RUNNING'
		           AND (r.lease_until > now()
		                OR (r.wake_at IS NOT NULL
		                    AND NOT EXISTS (SELECT 1 FROM robotelos_engine_waits w
		                                     WHERE w.run_id = r.run_id AND w.kind IN ('INPUT', 'APPROVAL') AND w.status = 'OPEN'))
		                OR EXISTS (SELECT 1 FROM robotelos_engine_commands c WHERE c.run_id = r.run_id AND c.status = 'PENDING'
		                            AND (c.kind NOT IN ('REPLAN', 'FACT_CHANGED')
		                                 OR NOT EXISTS (SELECT 1 FROM robotelos_goals g WHERE g.goal_id = r.goal_id AND g.status = 'SUSPENDED')))))
		     + (SELECT count(*) FROM robotelos_engine_runs r
		         WHERE r.conversation_id = $1 AND r.status = 'PAUSED' AND (r.wake_at IS NULL OR r.wake_at <= now())
		           AND ((EXISTS (SELECT 1 FROM robotelos_engine_commands c WHERE c.run_id = r.run_id AND c.kind = 'ABANDON' AND c.status = 'PENDING')
		           AND NOT EXISTS (SELECT 1 FROM robotelos_engine_commands c WHERE c.run_id = r.run_id AND c.kind = 'ABANDON' AND c.status = 'APPLIED'))
		                OR (r.revisable AND EXISTS (SELECT 1 FROM robotelos_engine_commands c WHERE c.run_id = r.run_id AND c.kind IN ('REPLAN', 'FACT_CHANGED') AND c.status = 'PENDING'))))
		     + (SELECT count(*) FROM robotelos_agent_turns WHERE conversation_id = $1 AND status IN ('ENQUEUED', 'CLAIMED'))`, conversation).
		Scan(&n); err != nil {
		return fmt.Errorf("inspect: count the work under way: %w", err)
	}
	out["runs_working"] = n
	return nil
}
