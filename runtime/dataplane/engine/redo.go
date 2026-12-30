// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// What a run does that follows an achieved goal whose effect the world undid (effects.go). The request may have asked for more than what is
// gone: a table and a taxi, of which only the table was cancelled. So the work is not planned again from the request. Code takes the step that
// made the effect from the plan of the run that did it (taskplanner.Plan.Redo), with the values the person agreed to last, and no model
// takes part. What else those goals did still stands: the messages say so, and it is never asked about nor done again.

// redo plans the run from the step that is done again. When that step cannot be planned any more, the person is told that what was arranged is
// gone, and nothing is done: the whole request is never planned in its place.
func (e *Engine) redo(ctx context.Context, st *runState) (bool, error) {
	old, err := e.load(ctx, st.Request.Redo.RunID)
	if err != nil && !errors.Is(err, errPlanUnreadable) {
		return false, err
	}
	var proposal taskplanner.Proposal
	if err == nil {
		proposal, err = e.redone(&old, st.Request.Redo.Effect)
	}
	var plan taskplanner.Plan
	if err == nil {
		plan, err = e.admitReadingAgain(ctx, st, e.withRefresh(ctx, st, proposal))
	}
	if err != nil {
		_, broken := errors.AsType[*taskplanner.ValidationError](err)
		if !broken && !errors.Is(err, taskplanner.ErrMalformed) && !errors.Is(err, taskplanner.ErrNotAuthorized) && !errors.Is(err, errNotRedone) && !errors.Is(err, errPlanUnreadable) {
			return false, err
		}
		e.log.Warn("what was undone cannot be done again", "run", st.ID, "of", st.Request.Redo.RunID, "error", err)
		stands, serr := e.stillStanding(ctx, st)
		if serr != nil {
			return false, serr
		}
		objective := st.Request.Text
		if old.Plan != nil {
			objective = old.Plan.Goal.Statement
		}
		effects := make([]map[string]any, len(stands))
		for i, s := range stands {
			effects[i] = map[string]any{"what": s.what}
		}
		return true, e.reportPlanless(ctx, st, reportUnsupported, narratorFact("work.stopped", map[string]any{
			"objective": objective, "reason": stopUndoneWork, "code": stopUndoneWork, "effects": effects, "uncertain": []any{},
		}))
	}
	return e.adopt(ctx, st, plan)
}

// errNotRedone says that the old run does not show which step made the effect, or what a step took from another.
var errNotRedone = errors.New("engine: the step cannot be taken from the earlier plan")

// redone is the part of the plan of the old run that makes the effect again.
func (e *Engine) redone(old *runState, effect string) (taskplanner.Proposal, error) {
	if old.Plan != nil {
		for _, s := range old.Plan.Steps {
			if o, ok := e.tookEffect(old, s); ok {
				if def, _ := e.capDef(s.Capability); effectKey(def, o.Result) != effect {
					continue
				}
				return old.Plan.Redo(s.Key, func(b taskplanner.Binding) (json.RawMessage, error) {
					values, err := boundValues(old, taskplanner.Step{Key: s.Key, Bindings: map[string]taskplanner.Binding{b.Output: b}})
					if err != nil {
						return nil, fmt.Errorf("%w: %w", errNotRedone, err)
					}
					return values[b.Output], nil
				}, e.cfg.Catalog)
			}
		}
	}
	return taskplanner.Proposal{}, fmt.Errorf("%w: no step of %s made %s", errNotRedone, old.ID, effect)
}

// tookEffect is the Operation of the run in which the step took effect: the one it was sent with, or the reading that confirmed it later (later.go).
func (e *Engine) tookEffect(st *runState, s taskplanner.Step) (op, bool) {
	def, ok := e.capDef(s.Capability)
	if !ok || def.Kind != taskplanner.KindAction {
		return op{}, false
	}
	key := opKeyFor(st.Plan, "cap:"+s.Key)
	sent, ok := st.Ops[st.current(key)]
	if !ok || sent.State != steps.StateSucceeded || st.notDone(sent) || !made(def, sent.Result) {
		return op{}, false
	}
	return sent, true
}

// effectKey is the key under which the provider reports a change to what the result says was made; empty when it does not last.
func effectKey(def taskplanner.CapabilityDef, result json.RawMessage) string {
	if def.Lasting == nil {
		return ""
	}
	key, _ := def.Lasting.EffectKey(result)
	return key
}

// standingStep is a step of an earlier goal whose effect still stands.
type standingStep struct {
	step    taskplanner.Step
	what    string          // in the words of its capability
	shown   json.RawMessage // its input as the person may see it
	foreign bool            // the input holds what a capability returned
}

// maxStanding bounds how many steps a message names, and maxFamily how many earlier runs are looked at.
const maxStanding, maxFamily = taskplanner.MaxListedThings, 20

// stillStanding lists what the goals that the run follows did and what still stands: the goal it follows, those that this one followed, and
// what else followed any of them. Listed are the steps that made something that lasts or that a person can point to, and not what was undone
// or ended, nor what is over.
func (e *Engine) stillStanding(ctx context.Context, st *runState) ([]standingStep, error) {
	runs, err := e.runsBefore(ctx, st)
	if err != nil {
		return nil, err
	}
	var out []standingStep
	seen := map[string]bool{} // an effect that two goals hold is one
	for _, id := range runs {
		run, err := e.load(ctx, id)
		if errors.Is(err, errPlanUnreadable) {
			e.log.Warn("what an earlier run did is not named: its plan is damaged", "run", st.ID, "of", id, "error", err)
			continue
		}
		if err != nil {
			return nil, err
		}
		if run.Plan == nil {
			continue
		}
		for _, s := range run.Plan.Steps {
			o, ok := e.tookEffect(&run, s)
			if !ok || len(out) == maxStanding {
				continue
			}
			def, _ := e.capDef(s.Capability)
			key := effectKey(def, o.Result)
			if key == "" {
				key = o.IdemKey // the same request again made nothing new
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			if stands, err := e.stands(ctx, st.Account, def, o); err != nil {
				return nil, err
			} else if !stands {
				continue
			}
			what, _ := e.whatOf(o)["what"].(string)
			out = append(out, standingStep{step: s, what: what, shown: e.shownInput(s.Capability, o.Input), foreign: len(s.Bindings) > 0})
		}
	}
	return out, nil
}

// runsBefore are the runs of the goals that the run follows, the first one first: the goal it follows, those that this one followed, and what
// else followed any of them.
func (e *Engine) runsBefore(ctx context.Context, st *runState) ([]string, error) {
	rows, err := e.cfg.DB.QueryContext(ctx, `
		WITH RECURSIVE up (goal_id, follows) AS (
			SELECT goal_id, follows_goal_id FROM robotelos_goals WHERE account_id = $1 AND goal_id = $2
			 UNION
			SELECT g.goal_id, g.follows_goal_id FROM robotelos_goals g JOIN up ON g.goal_id = up.follows WHERE g.account_id = $1
		), family (goal_id) AS (
			SELECT goal_id FROM up
			 UNION
			SELECT g.goal_id FROM robotelos_goals g JOIN family f ON g.follows_goal_id = f.goal_id WHERE g.account_id = $1
		)
		SELECT run_id FROM robotelos_engine_runs WHERE account_id = $1 AND goal_id IN (SELECT goal_id FROM family) AND run_id <> $3
		 ORDER BY created_at DESC, run_id LIMIT $4`, st.Account, st.Request.Follows, st.ID, maxFamily)
	if err != nil {
		return nil, fmt.Errorf("engine: read the goals before %s: %w", st.ID, pglock.Classify(err))
	}
	var runs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("engine: read a goal before %s: %w", st.ID, err)
		}
		runs = append(runs, id)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("engine: read the goals before %s: %w", st.ID, err)
	}
	slices.Reverse(runs) // the first one first
	return runs, nil
}

// stands says whether what the Operation made still matters: it was neither undone nor ended, and its time has not passed.
func (e *Engine) stands(ctx context.Context, account string, def taskplanner.CapabilityDef, o op) (bool, error) {
	if key := effectKey(def, o.Result); key != "" {
		var kept, holds bool
		err := e.cfg.DB.QueryRowContext(ctx, `
			SELECT count(*) > 0, coalesce(bool_and(undone_at IS NULL AND valid_until > now()), false) FROM robotelos_goal_effects WHERE account_id = $1 AND key = $2`,
			account, key).Scan(&kept, &holds)
		if err != nil {
			return false, fmt.Errorf("engine: read whether %s still stands: %w", o.Key, pglock.Classify(err))
		}
		if kept {
			return holds, nil
		}
	}
	if def.Makes == nil {
		return false, nil // nothing a person can point to, such as a message that was sent
	}
	starts, ends := def.Makes.When(o.Input, o.Result, e.zone())
	over := cmp.Or(ends, starts)
	return over == nil || over.After(e.now()), nil
}

// addStanding puts into the data of a fact what still stands beside what is done again, as the person is told of it.
func addStanding(data map[string]any, stands []standingStep) {
	if len(stands) == 0 {
		return
	}
	list := make([]map[string]any, len(stands))
	foreign := false
	for i, s := range stands {
		var details any = map[string]any{}
		_ = json.Unmarshal(s.shown, &details)
		list[i] = map[string]any{"what": s.what, "details": details}
		foreign = foreign || s.foreign
	}
	data["still_stands"] = list
	if foreign {
		markForeign(data, "still_stands")
	}
}
