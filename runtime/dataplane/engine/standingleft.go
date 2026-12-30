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
// it, because only they may change it (robotelos/robotelos#920). So before each step a round looks whether they are still there, whatever
// made it fall due, a time or an event. If they are not, the round ends where it is, nothing is posted, and the goal is paused: the person
// finds it in their list and can end it, or resume it once they are back. A round that may already have changed something in the world is
// not cut off: it goes on to its end, so that what it did is settled and told.

// starterLeft says that nobody asked for the run just now (it is a round of a standing goal, a notice about one, or work done again because
// its effect was undone), that the person it acts for is no longer in the conversation, and that it can end where it is.
func (e *Engine) starterLeft(ctx context.Context, st *runState) (bool, error) {
	r := st.Request
	if e.cfg.Joined == nil || (r.Slot == nil && r.Notice == nil && r.Follows == "") || r.Origin.Principal == "" || e.mayHaveActed(st) {
		return false, nil
	}
	in, err := e.cfg.Joined(ctx, r.AccountID, r.ConversationID, r.Origin.Principal)
	if err != nil {
		return false, fmt.Errorf("engine: is the person of %s in its conversation: %w", st.ID, err)
	}
	return !in, nil
}

// mayHaveActed says that a step of the run that changes something was sent.
func (e *Engine) mayHaveActed(st *runState) bool {
	for _, o := range st.Ops {
		if o.Kind != "model" && o.Attempt > 0 && o.Capability != ReportCapability && o.Capability != ProgressCapability && !e.readOnly(o.Capability) {
			return true
		}
	}
	return false
}

// restWithoutStarter pauses the standing goal of the round and ends the round, whose own goal is given up. The goal is paused first: a crash
// between the two leaves a round that ends at its next step.
func (e *Engine) restWithoutStarter(ctx context.Context, st *runState) error {
	if slot := st.Request.Slot; slot != nil {
		rest := goals.Standing{Status: goals.StandingActive}.Leave()
		if err := e.fenceOnly(ctx, st, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, `
				UPDATE robotelos_standing_goals SET status = $2, end_reason = $3, updated_at = now() WHERE standing_id = $1 AND status = 'ACTIVE'`,
				slot.Standing, rest.Status, rest.Reason); err != nil {
				return fmt.Errorf("engine: pause standing goal %s: %w", slot.Standing, pglock.Classify(err))
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return e.cancelAfterStop(ctx, st, "the person left the conversation")
}
