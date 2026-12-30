// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"encoding/json"
	"fmt"
)

// What a source holds for the person alone stays with them (ADR 0056 decision 7, robotelos/robotelos#993). A capability declares which
// entries of its result can be private (taskplanner.Private); the engine takes them out before the result is recorded, so that neither
// the ledger nor a model nor the narrator has them.

// told is the result of a call as the people who hear the answer may have it. Every result a provider gives goes through it before it is
// used. A result that cannot be checked is an error: nothing is told that might be private.
func (e *Engine) told(ctx context.Context, st *runState, capability string, result json.RawMessage) (json.RawMessage, error) {
	def, ok := e.capDef(capability)
	if !ok || def.Private == nil || len(result) == 0 {
		return result, nil
	}
	marked, err := def.Private.Marks(result)
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrUnreadable, capability, err)
	}
	alone := false
	if marked {
		if alone, err = e.answersAlone(ctx, st); err != nil {
			return nil, err
		}
	}
	if result, err = def.Private.Told(result, alone); err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrUnreadable, capability, err)
	}
	return result, nil
}

// answersAlone says whether the person the run acts for alone hears its answer: they are the only reader of the conversation, and the run
// is no round of a schedule, which runs unattended and tells whoever is there when it ends (robotelos/robotelos#597).
func (e *Engine) answersAlone(ctx context.Context, st *runState) (bool, error) {
	alone, err := e.readsAlone(ctx, st)
	if err != nil || !alone {
		return false, err
	}
	var round bool
	if err := e.cfg.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM robotelos_standing_slots WHERE run_id = $1)`, st.ID).Scan(&round); err != nil {
		return false, fmt.Errorf("engine: is %s a round of a schedule: %w", st.ID, err)
	}
	return !round, nil
}

// lookup asks the provider for the evidence of an earlier attempt, as told gives it.
func (e *Engine) lookup(ctx context.Context, st *runState, p Provider, o op, attempt int) (json.RawMessage, bool, error) {
	result, found, err := p.Lookup(ctx, callFor(st, o, attempt))
	if err != nil || !found {
		return nil, false, err
	}
	if result, err = e.told(ctx, st, o.Capability, result); err != nil {
		return nil, false, err
	}
	return result, true, nil
}
