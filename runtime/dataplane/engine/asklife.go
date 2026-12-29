// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// How long a question to the person stays open (robotelos/robotelos#1052). It is open for as long as the answer is of use: until the time
// that the step is about, as its capability declares it (taskplanner.Lasting.Until), or until the next round of a schedule. Where nothing
// says that, it stays open for the default. A lifetime that the operator set is used as it is.

// MaxQuestionLife is how long a question stays open at most, however far away the matter is.
const MaxQuestionLife = 24 * time.Hour

// questionLife is how long a question about the step stays open. input is what the step would run with, configured what the operator set,
// or zero, and usual the default.
func (e *Engine) questionLife(ctx context.Context, st *runState, step taskplanner.Step, input json.RawMessage, configured, usual time.Duration) (time.Duration, error) {
	if configured > 0 {
		return configured, nil
	}
	var matters time.Time
	if def, ok := e.capDef(step.Capability); ok && def.Lasting != nil && !slices.ContainsFunc(def.Lasting.Until, func(f string) bool { return slices.Contains(step.Open, f) }) {
		if at, known := def.Lasting.EffectUntil(input, e.zone()); known {
			matters = at
		}
	}
	var round time.Time
	if st.Request.Slot != nil {
		err := e.cfg.DB.QueryRowContext(ctx, `SELECT next_slot_at FROM robotelos_standing_goals WHERE standing_id = $1 AND status = 'ACTIVE'`, st.Request.Slot.Standing).Scan(&round)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return 0, fmt.Errorf("engine: read the next round of %s: %w", st.Request.Slot.Standing, err)
		}
	}
	return lifeUntil(time.Now(), matters, round, usual), nil
}

// lifeUntil is how long a question asked now stays open when its matter comes at matters and the next round of its schedule at round; each
// may be unknown (zero). A matter that is near ends the question early, since a later answer is of no use; the next round does not, so
// that a frequent schedule leaves the person the usual time. What is past says nothing.
func lifeUntil(now, matters, round time.Time, usual time.Duration) time.Duration {
	life := usual
	if left := round.Sub(now); !round.IsZero() && left > usual {
		life = left
	}
	if left := matters.Sub(now); !matters.IsZero() && left > 0 && (left < life || round.IsZero()) {
		life = left
	}
	return min(life, max(usual, MaxQuestionLife))
}
