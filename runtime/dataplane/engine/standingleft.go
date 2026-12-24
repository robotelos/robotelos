// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/goals"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// A round of a standing goal acts for the person who set it up and reports to the conversation they set it up in. When they left it, or
// were removed, a round would read in their name and tell people they no longer share the conversation with, and nobody there could stop
// it, because only they may change it (robotelos/robotelos#920). So a round first looks whether they are still there, whatever made it
// fall due, a time or an event. If they are not, the round ends before a model or a source is asked, nothing is posted, and the goal is
// paused: the person finds it in their list and can end it, or resume it once they are back.

// starterLeft says that the run is a round of a standing goal, or a notice about one, whose person is no longer in the conversation.
func (e *Engine) starterLeft(ctx context.Context, st *runState) (bool, error) {
	if e.cfg.Joined == nil || (st.Request.Slot == nil && st.Request.Notice == nil) || st.Request.Origin.Subject == "" {
		return false, nil
	}
	in, err := e.cfg.Joined(ctx, st.Request.AccountID, st.Request.ConversationID, st.Request.Origin.Subject)
	if err != nil {
		return false, fmt.Errorf("engine: is the person of round %s in its conversation: %w", st.ID, err)
	}
	return !in, nil
}

// restWithoutStarter ends the round and pauses its standing goal, in one decision. A notice has no standing goal to name: it only ends.
func (e *Engine) restWithoutStarter(ctx context.Context, st *runState) error {
	err := e.decide(ctx, st, func(tx *sql.Tx) error {
		if slot := st.Request.Slot; slot != nil {
			rest := goals.Standing{Status: goals.StandingActive}.Leave()
			if _, err := tx.ExecContext(ctx, `
				UPDATE robotelos_standing_goals SET status = $2, end_reason = $3, updated_at = now() WHERE standing_id = $1 AND status = 'ACTIVE'`,
				slot.Standing, rest.Status, rest.Reason); err != nil {
				return fmt.Errorf("engine: pause standing goal %s: %w", slot.Standing, pglock.Classify(err))
			}
		}
		return e.endCancelled(ctx, tx, st, nil, 0, nil)
	})
	if err == nil {
		e.runEnded(ctx, st, "cancelled")
	}
	return err
}
