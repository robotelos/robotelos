// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import "errors"

// DefaultMaxModelCalls is the budget of model calls of one run when Config.MaxModelCalls is zero (robotelos/robotelos#771). It
// is far above what a goal_task run needs (planning, at most two revisions, a selection) and bounds a run that nobody watches:
// once a run has made this many model calls, it makes no further one and ends with stopBudgetSpent.
const DefaultMaxModelCalls = 64

// stopBudgetSpent: the run used up its budget of model calls. Only the engine sets it; the run ends CANCELLED, its goal is given up
// with the reason budget_spent and is never ACHIEVED.
const stopBudgetSpent = "BUDGET_SPENT"

// errBudgetSpent is returned by createOp instead of committing a model call that would go beyond the budget. process turns it into
// the stop of the run, so the call is never made.
var errBudgetSpent = errors.New("engine: the run used up its model calls")

// modelCalls is the number of model calls the run has made or committed to make, derived from the ledger alone: an Operation of
// kind model is one call, whatever its state, so a restart counts the same calls and starts no more.
func modelCalls(st *runState) int {
	n := 0
	for _, o := range st.Ops {
		if o.Kind == "model" {
			n++
		}
	}
	return n
}

// overBudget says whether committing the Operation would go beyond the run's budget of model calls.
func (e *Engine) overBudget(st *runState, o op) bool {
	return o.Kind == "model" && modelCalls(st) >= e.cfg.MaxModelCalls
}
