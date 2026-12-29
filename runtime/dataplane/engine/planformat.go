// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"errors"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// Plans that this engine cannot run (robotelos/robotelos#1056). A plan of a format that it does not know is not claimed: another release wrote it,
// and an engine that knows it takes the run. A plan that is damaged is nobody's to run: the run is paused for an operator, once, and is not
// tried again and again.

var (
	errPlanUnreadable = errors.New("engine: the stored plan is damaged")
	errPlanFormat     = errors.New("engine: the stored plan has a format that this engine does not know")
)

// codePlanDamaged is the pause code of a run whose stored plan is damaged.
const codePlanDamaged = "plan_damaged"

// unreadablePause is how long a paused run with a damaged plan rests before a stop that the person asked for is tried again: the stop needs
// the plan, which only an operator can put right.
const unreadablePause = 5 * time.Minute

// planFormat is the highest format of a plan that this engine knows.
func (e *Engine) planFormat() int {
	if n := e.cfg.Hooks.PlanFormat; n > 0 {
		return n
	}
	return taskplanner.PlanFormat
}

// parkUnreadable pauses a run whose plan is damaged. The state holds only what was read before the plan, which is all that a pause needs.
func (e *Engine) parkUnreadable(ctx context.Context, st *runState, why error) error {
	if st.Status != runRunning {
		e.giveBack(ctx, st.ID, st.Epoch, st.FactSeq, true, unreadablePause, false)
		return why
	}
	if err := e.pause(ctx, st, codePlanDamaged, why.Error()); err != nil {
		e.release(ctx, st.ID, st.Epoch, st.FactSeq, true, 0)
		return errors.Join(why, err)
	}
	e.release(ctx, st.ID, st.Epoch, st.FactSeq, false, 0)
	return why
}
