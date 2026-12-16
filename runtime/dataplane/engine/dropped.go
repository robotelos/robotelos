// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// recordChangedFact writes what the source says is true now: the goal reads it, and a step that rested on the old value no longer counts
// as having what it promised.
func recordChangedFact(ctx context.Context, tx *sql.Tx, st *runState) error {
	value, err := json.Marshal(st.Replan.Fact.To)
	if err != nil {
		return fmt.Errorf("engine: encode the changed fact: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO robotelos_facts (account_id, scope_kind, scope_id, key, value, source)
		VALUES ($1, 'goal', $2, $3, $4, $5)
		ON CONFLICT (account_id, scope_kind, scope_id, key)
		DO UPDATE SET value = EXCLUDED.value, source = EXCLUDED.source, recorded_at = now()`,
		st.Account, st.GoalID, st.Replan.Fact.Fact, string(value), "observed/"+st.Replan.ID); err != nil {
		return fmt.Errorf("engine: record the changed fact: %w", err)
	}
	return nil
}

// droppedStopKey is the report of a fact-change revision that was stopped because it left out a promised outcome: one per command. It
// lies under stopReportRoot, so that step sends it before anything else, as it sends the report of any run that stops.
func droppedStopKey(c *replanCmd) string { return stopReportRoot + c.ID }

// stopDroppedOutcome is decision A of a fact-change revision that cannot keep every outcome the goal promised (issue #292): in one
// fenced commit the changed fact is recorded, the invalidated steps that were never sent are cancelled with their open approvals and
// questions, and the stop report is written. The command stays pending, so that executing does not ask again for a step that goes;
// finishDroppedStop, decision B, rejects it and pauses the run once the report was sent or failed. The goal stays ACTIVE.
func (e *Engine) stopDroppedOutcome(ctx context.Context, st *runState, dropped []taskplanner.Issue) error {
	key := droppedStopKey(st.Replan)
	inv, err := taskplanner.Invalidate(*st.Plan, []string{st.Replan.Fact.Fact})
	if err != nil {
		return fmt.Errorf("engine: what the change puts in question: %w", err)
	}
	effective := keptSteps(st)
	cancel, awaits, inputs := []string{}, []string{}, []string{}
	staleOps := map[string]bool{}
	for _, k := range inv.Invalidated {
		if _, isStep := planStep(st.Plan, k); !isStep {
			continue
		}
		if slices.Contains(effective, k) {
			staleOps[opKeyFor(st.Plan, "cap:"+k)] = true
			continue
		}
		cancel = append(cancel, opKeyFor(st.Plan, "cap:"+k))
		for n := range st.Approvals["await:"+k].Asked {
			cancel = append(cancel, approvalReportKey(k, n))
		}
		awaits = append(awaits, "await:"+k)
		inputs = append(inputs, k)
	}
	// What took effect on the old value of the fact no longer holds: the person is not told it is done.
	effects := e.effectsOfExcept(st, staleOps)
	data := map[string]any{"objective": e.objectiveOf(ctx, st), "reason": stopChanged, "effects": effects}
	maps.Copy(data, e.stopSkipped(st)) // the steps passed over after a refusal (robotelos/robotelos#49), as stopWith adds them
	in, err := e.reportInput(st, key, st.Request.Text, "work.stopped", data)
	if err != nil {
		return err
	}
	awaitsJSON, err := json.Marshal(awaits)
	if err != nil {
		return fmt.Errorf("engine: encode the approvals that close: %w", err)
	}
	inputsJSON, err := json.Marshal(inputs)
	if err != nil {
		return fmt.Errorf("engine: encode the questions that close: %w", err)
	}
	e.log.Warn("a revision after a changed fact left out a promised outcome", "run", st.ID, "dropped", len(dropped))
	err = e.decide(ctx, st, func(tx *sql.Tx) error {
		if err := recordChangedFact(ctx, tx, st); err != nil {
			return err
		}
		for _, k := range cancel {
			if _, err := tx.ExecContext(ctx, `
				UPDATE robotelos_engine_operations SET state = 'CANCELLED', updated_at = now()
				 WHERE run_id = $1 AND op_key = $2 AND state = 'AUTHORIZED' AND attempt = 0`, st.ID, k); err != nil {
				return fmt.Errorf("engine: cancel what was never sent: %w", err)
			}
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE robotelos_engine_waits SET status = 'CANCELLED', resolution = $3, updated_at = now()
			 WHERE run_id = $1 AND kind = 'APPROVAL' AND status = 'OPEN' AND node_key IN (SELECT jsonb_array_elements_text($2::jsonb))`,
			st.ID, string(awaitsJSON), resolutionPlanChanged); err != nil {
			return fmt.Errorf("engine: close the approvals of what goes: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE robotelos_engine_waits SET status = 'CANCELLED', resolution = $3, updated_at = now()
			 WHERE run_id = $1 AND kind = 'INPUT' AND status = 'OPEN' AND task_key IN (SELECT jsonb_array_elements_text($2::jsonb))`,
			st.ID, string(inputsJSON), resolutionPlanChanged); err != nil {
			return fmt.Errorf("engine: close the questions of what goes: %w", err)
		}
		return e.insertOp(ctx, tx, st, op{Key: key, Kind: "capability", Capability: ReportCapability, Input: in})
	})
	if err != nil {
		return err
	}
	e.tel.stopReport(ctx, stopChanged)
	if h := e.cfg.Hooks.AfterIntent; h != nil {
		return h(key)
	}
	return nil
}

// effectsOfExcept is effectsOf without the Operations named in except.
func (e *Engine) effectsOfExcept(st *runState, except map[string]bool) []map[string]any {
	if len(except) == 0 {
		return e.effectsOf(st)
	}
	trimmed := *st
	trimmed.Ops = map[string]op{}
	for k, o := range st.Ops {
		if !except[k] {
			trimmed.Ops[k] = o
		}
	}
	return e.effectsOf(&trimmed)
}

// finishDroppedStop is decision B: once the stop report was sent, or failed, the command is rejected and the run pauses with a reason,
// in one commit. After a crash between the two decisions it runs again and does the same, once; the report is not written again.
func (e *Engine) finishDroppedStop(ctx context.Context, st *runState, rep op) (bool, error) {
	switch rep.State {
	case steps.StateAuthorized, steps.StateDispatching, steps.StateUnknown:
		return true, e.advanceOp(ctx, st, rep)
	}
	reason := "a fact changed and the revised plan left out an outcome the goal promised: a person has to decide"
	if rep.State == steps.StateFailed {
		reason += "; the report failed: " + rep.Error
	}
	e.log.Warn("run paused", "run", st.ID, "reason", reason)
	err := e.decide(ctx, st, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `
			UPDATE robotelos_engine_commands SET status = 'REJECTED', outcome = 'DROPPED_OUTCOME', updated_at = now() WHERE command_id = $1`, st.Replan.ID); err != nil {
			return fmt.Errorf("engine: refuse the command %s: %w", st.Replan.ID, err)
		}
		// The stop of a dropped outcome is for a person to decide: never revisable (robotelos/robotelos#293).
		if _, err := tx.ExecContext(ctx, `UPDATE robotelos_engine_runs SET status = 'PAUSED', pause_reason = $2, wake_at = NULL, revisable = false WHERE run_id = $1`, st.ID, reason); err != nil {
			return fmt.Errorf("engine: pause run %s: %w", st.ID, err)
		}
		return nil
	})
	if err == nil {
		e.tel.replan(ctx, "rejected", st.Replan.kindLabel())
		event(ctx, "robotelos.command.applied", obs.KeyKind.String(st.Replan.kindLabel()), obs.KeyOutcome.String("rejected"))
		e.runEnded(ctx, st, "paused")
		e.tel.paused(ctx, false)
		event(ctx, "robotelos.run.paused", obs.KeyReason.String("dropped_outcome"))
	}
	return true, err
}
