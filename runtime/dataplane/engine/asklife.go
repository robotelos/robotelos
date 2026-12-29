// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// How long a question to the person stays open (robotelos/robotelos#1052). It is open for as long as the answer is of use: until the time
// that the step is about, as its capability declares it (taskplanner.Lasting.Until), or until the next round of a schedule. Where nothing
// says that, it stays open for the default. A lifetime that the operator set is used as it is.

// MaxQuestionLife is how long a question stays open at most, however far away the matter is, unless the agent sets a limit of its own
// (Agent.QuestionLimit, robotelos/robotelos#1067).
const MaxQuestionLife = 24 * time.Hour

// A question that stays open for at least longQuestion is asked once more lastCall before it lapses.
const (
	longQuestion = 3 * time.Hour
	lastCall     = time.Hour
)

// questionLife is how long a question about the step stays open. input is what the step would run with, configured what the operator set,
// or zero, and usual the default. The limit of the agent holds for both.
func (e *Engine) questionLife(ctx context.Context, st *runState, step taskplanner.Step, input json.RawMessage, configured, usual time.Duration) (time.Duration, error) {
	limit, err := e.questionLimit(ctx, st)
	if err != nil {
		return 0, err
	}
	if configured > 0 {
		return min(configured, limit), nil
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
	return lifeUntil(time.Now(), matters, round, usual, limit), nil
}

// questionLimit is how long a question of the run's agent stays open at most: what its release says, else MaxQuestionLife. An agent that
// is not available to the conversation says nothing.
func (e *Engine) questionLimit(ctx context.Context, st *runState) (time.Duration, error) {
	if e.cfg.Agents == nil || st.Request.AgentID == "" {
		return MaxQuestionLife, nil
	}
	agent, err := e.cfg.Agents.Admit(ctx, st.Account, st.Request.AgentID, st.Conversation, st.Request.Origin)
	switch {
	case errors.Is(err, ErrRefused):
		return MaxQuestionLife, nil
	case err != nil:
		return 0, fmt.Errorf("engine: read how long a question of %s stays open: %w", st.Request.AgentID, err)
	case agent.QuestionLimit <= 0:
		return MaxQuestionLife, nil
	}
	return agent.QuestionLimit, nil
}

// lifeUntil is how long a question asked now stays open when its matter comes at matters and the next round of its schedule at round; each
// may be unknown (zero). A matter that is near ends the question early, since a later answer is of no use; the next round does not, so
// that a frequent schedule leaves the person the usual time. What is past says nothing. No question lives longer than limit.
func lifeUntil(now, matters, round time.Time, usual, limit time.Duration) time.Duration {
	life := usual
	if left := round.Sub(now); !round.IsZero() && left > usual {
		life = left
	}
	if left := matters.Sub(now); !matters.IsZero() && left > 0 && (left < life || round.IsZero()) {
		life = left
	}
	return min(life, limit)
}

// lastCallSQL is when the run has to look at the open wait of the alias again: at the last call of a long question while that is still to
// come, and otherwise when the wait is over. A handoff has reminders of its own (handoff.go).
func lastCallSQL(wait string) string {
	return fmt.Sprintf(`CASE WHEN %[1]s.kind IN ('APPROVAL', 'INPUT') AND %[1]s.payload::jsonb->>'handoff' IS NULL
		AND %[1]s.expires_at - %[1]s.created_at >= interval '%[2]d seconds' AND %[1]s.expires_at - interval '%[3]d seconds' > now()
		THEN %[1]s.expires_at - interval '%[3]d seconds' ELSE %[1]s.expires_at END`, wait, int64(longQuestion/time.Second), int64(lastCall/time.Second))
}

// remindLapsing asks a long question once more before it lapses. The Operation is named after the question, so it is made once, and it is
// not sent when the question was answered meanwhile (staleReminder). It reports whether it asked.
func (e *Engine) remindLapsing(ctx context.Context, st *runState) (bool, error) {
	now := time.Now()
	soon := func(at time.Time) bool { return at.After(now) && !at.After(now.Add(lastCall)) }
	near := map[string]bool{}
	for _, a := range st.Approvals {
		if a.state() == taskplanner.ApprovalOpen && soon(a.ExpiresAt) {
			near[a.ID] = true
		}
	}
	for step, at := range st.InputUntil {
		if soon(at) && !st.InputUntold[step] {
			near[st.InputWait[step]] = true
		}
	}
	for _, wait := range slices.Sorted(maps.Keys(near)) {
		key := reminderRoot + wait + "/last"
		if _, made := st.Ops[key]; made {
			continue
		}
		var kind, payload string
		var round int
		err := e.cfg.DB.QueryRowContext(ctx, `
			SELECT kind, payload::text, coalesce((payload::jsonb->>'round')::int, 1) FROM robotelos_engine_waits
			 WHERE wait_id = $1 AND run_id = $2 AND status = 'OPEN' AND payload::jsonb->>'handoff' IS NULL
			   AND expires_at - created_at >= $3 * interval '1 second'`, wait, st.ID, int64(longQuestion/time.Second)).Scan(&kind, &payload, &round)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return false, fmt.Errorf("engine: read the question %s: %w", wait, err)
		}
		if _, told := st.Ops[reportRound(round)]; round > 1 && !told {
			continue // the person was not asked this yet (rounds.go)
		}
		if kind == "APPROVAL" {
			return e.remindApproval(ctx, st, key, payload)
		}
		return e.remindInput(ctx, st, key, wait)
	}
	return false, nil
}

// remindApproval puts the whole question again: a yes is to what it says. What only the person was to read is left out, since somebody
// may have joined.
func (e *Engine) remindApproval(ctx context.Context, st *runState, key, payload string) (bool, error) {
	data := map[string]any{}
	if err := json.Unmarshal(withoutPin(payload), &data); err != nil {
		return false, fmt.Errorf("engine: read the question to remind of: %w", err)
	}
	data = WithoutPrivate(data)
	delete(data, DataMadeForAlone)
	data["reminder"] = true
	in, err := e.reportInput(st, key, st.Request.Text, "approval.requested", data)
	if err != nil {
		return false, err
	}
	return e.afterReport(key, e.createOp(ctx, st, op{Key: key, Kind: "capability", Capability: ReportCapability, Input: in}))
}

// remindInput asks for what is still open of the question.
func (e *Engine) remindInput(ctx context.Context, st *runState, key, wait string) (bool, error) {
	made := false
	err := e.decide(ctx, st, func(tx *sql.Tx) error {
		o, err := e.openQuestion(ctx, tx, st, wait)
		if err != nil || o == nil {
			return err // it was answered or lapsed in the meantime
		}
		data := needsInputData(reaskEntries(o.Asks, nil), o.Kept())
		data["reminder"], data["objective"] = true, st.Plan.Goal.Statement
		in, err := e.reportInput(st, key, st.Request.Text, "plan.needs_input", data)
		if err != nil {
			return err
		}
		made = true
		return e.insertOp(ctx, tx, st, op{Key: key, Kind: "capability", Capability: ReportCapability, Input: in})
	})
	if err != nil || !made {
		return false, err
	}
	return e.afterReport(key, nil)
}
