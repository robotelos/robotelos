// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// A stop can find that a booking which was being sent went through all the same (robotelos/robotelos#1007). The person wanted no booking and
// has one, so they are asked whether to cancel exactly that one: a run of its own, made with the end of the stopped run, whose plan is the one
// step that ends the thing. It is not planned by a model, and it is sent only after the person's yes, like any step that ends a thing.

// foundAfterStop marks, in the ledger, a result that became known after the person stopped the run.
const foundAfterStop = "found_after_stop"

// enderOf is a served capability that ends a thing of the type.
func (e *Engine) enderOf(thingType string) (string, bool) {
	for _, d := range taskplanner.Enders(e.cfg.Catalog, thingType) {
		if _, served := e.cfg.Providers[d.ID]; served {
			return d.ID, true
		}
	}
	return "", false
}

// offerToCancel makes, in the transaction that ends a run the person stopped, one run for each thing that the stop found to stand, when
// something here can end it.
func (e *Engine) offerToCancel(ctx context.Context, tx *sql.Tx, st *runState) error {
	if st.Abandon == nil || st.Abandon.Undone != "" || !e.cfg.KeepThings {
		return nil // nobody stopped anything: the world took something back
	}
	for _, o := range orderedOps(st) {
		if o.Kind != "capability" || o.State != steps.StateSucceeded || o.Error != foundAfterStop {
			continue
		}
		made, ok := e.cancellable(o.Capability)
		if !ok {
			continue
		}
		source := e.sourceOf(o.Capability)
		var id string
		err := tx.QueryRowContext(ctx, `
			SELECT thing_id FROM robotelos_things WHERE account_id = $1 AND run_id = $2 AND op_key = $3 AND type = $4 AND source = $5`,
			st.Account, st.ID, o.Key, made.Type, source).Scan(&id)
		if err == sql.ErrNoRows {
			continue // nothing is kept of it, so the person could not be told which one it is
		}
		if err != nil {
			return fmt.Errorf("engine: read what %s made: %w", o.Key, err)
		}
		r := st.Request
		next := Request{
			AccountID: r.AccountID, ConversationID: r.ConversationID, TriggerEventID: st.Abandon.ID + "/cancel/" + o.Key,
			AgentID: r.AgentID, Environment: r.Environment, Text: r.Text, Origin: r.Origin, Cancel: &CancelRef{ThingID: id, Type: made.Type},
		}
		if _, err := insertRunAfter(ctx, tx, next, 0); err != nil {
			return err
		}
	}
	return nil
}

// cancelPlan plans the run of an offer to cancel: the one step that ends the thing, with no model asked.
func (e *Engine) cancelPlan(ctx context.Context, st *runState) (bool, error) {
	ender, ok := e.enderOf(st.Request.Cancel.Type)
	if !ok {
		return e.stop(ctx, st, "plan_refused", "nothing here can end "+st.Request.Cancel.Type, stopInternal)
	}
	allowed, err := e.allowedCatalog(ctx, st)
	if err != nil {
		return false, err
	}
	answer, err := json.Marshal(map[string]any{
		"planFormat": "semantic-v2", "status": "PLAN",
		"goal":  map[string]any{"statement": "Cancel what stayed of: " + st.Request.Text},
		"steps": []any{map[string]any{"key": "cancel", "capability": ender, "input": map[string]any{}}},
	})
	if err != nil {
		return false, fmt.Errorf("engine: encode the plan of a cancel: %w", err)
	}
	call, err := e.planningCallFor(ctx, st, allowed)
	if err != nil {
		return false, err
	}
	seen := frozenCatalog(call.Input.Catalog)
	d := taskplanner.NextPlanningFor([]json.RawMessage{answer}, seen,
		taskplanner.When{Request: call.Input.Request, Now: call.Input.Now, Zone: call.Input.Zone})
	if d.Kind != taskplanner.DecidePlan {
		return e.stop(ctx, st, "plan_refused", "the plan of the cancel was not taken: "+d.Reason, stopInternal)
	}
	plan, err := e.admit(ctx, st, d.Proposal)
	if errors.Is(err, errNoRuling) {
		return false, err
	}
	if err != nil {
		return e.stop(ctx, st, "plan_refused", "the plan was refused: "+err.Error(), stopNotAllowed)
	}
	return e.adopt(ctx, st, plan)
}
