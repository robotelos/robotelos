// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/goals"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// The decision about one slot is the same whatever made the slot fall due, a time or an event: a failed round pauses the goal, a used
// budget pauses it, a firing limit, a round still working or a full conversation skip the slot, and otherwise the slot makes a run. A
// skip is told once per streak. The caller holds the lock of the standing goal's row for the whole transaction.

// slotGoal is what deciding the slots of one standing goal needs, read once under the row's lock.
type slotGoal struct {
	id, account, conversation, agent, overlap string
	tmpl                                      Request
	jitter                                    time.Duration
	// state is the state of the goal, which its rules (goals.Standing) move from slot to slot. limitPeriod is the period of its firing
	// limit.
	state       goals.Standing
	limitPeriod time.Duration
	// failed says whether the latest round failed, and before is the decision of the slot before the one being decided, other than a
	// catch-up skip.
	failed bool
	before goals.SlotDecision
}

// slotEvent is the event that made a slot fall due.
type slotEvent struct {
	Key     string
	Version int64
}

// loadSlotGoal reads what deciding the slots of an active standing goal needs besides its row.
func loadSlotGoal(ctx context.Context, tx *sql.Tx, id, account, conversation, agent, overlap string, tmpl Request, maxSlots int, jitter time.Duration) (*slotGoal, error) {
	g := &slotGoal{id: id, account: account, conversation: conversation, agent: agent, overlap: overlap, tmpl: tmpl, jitter: jitter}
	g.state = goals.Standing{Status: goals.StandingActive, MaxRounds: maxSlots, Overlapping: overlap == OverlapQueue}
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM robotelos_standing_slots WHERE standing_id = $1 AND decision = $2`, id, goals.SlotSpawned).Scan(&g.state.Rounds); err != nil {
		return nil, fmt.Errorf("engine: count the slots of %s: %w", id, err)
	}
	_ = tx.QueryRowContext(ctx, `SELECT decision FROM robotelos_standing_slots WHERE standing_id = $1 AND decision <> 'SKIPPED_CATCHUP' ORDER BY slot DESC LIMIT 1`, id).Scan(&g.before)
	failed, err := lastRoundFailed(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	g.failed = failed
	if g.tmpl.Environment == "" && g.tmpl.Origin.Principal != "" {
		// A standing goal made before requests carried the environment: its rounds take the one its owner was given (ADR 0065), so a
		// round has the owner of its standing goal.
		var env sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT owner_environment FROM robotelos_standing_goals WHERE standing_id = $1`, id).Scan(&env); err != nil {
			return nil, fmt.Errorf("engine: read the owner of %s: %w", id, err)
		}
		g.tmpl.Environment = env.String
	}
	return g, nil
}

// decide decides slot d by the rules of a standing goal (goals.Standing.Decide), makes its run or its notice and records it; the state of
// the goal after it is in g.state. late says that the slot was found later than its window; period bounds the jitter of its run.
func (g *slotGoal) decide(ctx context.Context, tx *sql.Tx, d slotDue, late bool, period time.Duration, ev *slotEvent) error {
	facts, err := g.facts(ctx, tx, late)
	if err != nil {
		return err
	}
	next, decision, err := g.state.Decide(facts)
	if err != nil {
		return fmt.Errorf("engine: decide slot %d of %s: %w", d.N, g.id, err)
	}
	g.state = next
	runID := ""
	if decision == goals.SlotSpawned {
		r := g.request(fmt.Sprintf("standing/%s/%d", g.id, d.N))
		r.Slot = &SlotRef{Standing: g.id, Slot: d.N}
		if runID, err = insertRunAfter(ctx, tx, r, jitterOf(g.id, d.N, g.jitter, period)); err != nil {
			return err
		}
	} else if why := noticeFor(decision); why != "" && g.before != decision {
		r := g.request(fmt.Sprintf("standing/%s/%d/notice", g.id, d.N))
		r.Notice = &Notice{Reason: why}
		if _, err = insertRunAfter(ctx, tx, r, 0); err != nil {
			return err
		}
	}
	return g.record(ctx, tx, d, decision, runID, ev)
}

// facts reads what is true now for the next slot of the goal.
func (g *slotGoal) facts(ctx context.Context, tx *sql.Tx, late bool) (goals.SlotFacts, error) {
	f := goals.SlotFacts{Failed: g.failed, Late: late}
	if g.state.Limit > 0 {
		if err := tx.QueryRowContext(ctx, `
			SELECT count(*) FROM robotelos_standing_slots
			 WHERE standing_id = $1 AND decision = 'SPAWNED' AND due_at > now() - make_interval(secs => $2)`,
			g.id, g.limitPeriod.Seconds()).Scan(&f.Recent); err != nil {
			return f, fmt.Errorf("engine: count the recent rounds of %s: %w", g.id, err)
		}
	}
	var err error
	if f.Working, err = slotWorking(ctx, tx, g.id); err != nil {
		return f, err
	}
	// A round is added to the conversation under the lock Submit takes (insertRunAfter decides its lineage root).
	return f, lockConversation(ctx, tx, g.conversation)
}

// request is the request of a run of the goal, keyed by trigger: background work, since the schedule started it and nobody waits for
// it now (robotelos/robotelos#772).
func (g *slotGoal) request(trigger string) Request {
	r := g.tmpl
	r.AccountID, r.ConversationID, r.AgentID = g.account, g.conversation, g.agent
	r.TriggerEventID = trigger
	r.Class = ClassBackground
	return r
}

// record stores the decision about slot d, once.
func (g *slotGoal) record(ctx context.Context, tx *sql.Tx, d slotDue, decision goals.SlotDecision, runID string, ev *slotEvent) error {
	var key sql.NullString
	var version sql.NullInt64
	if ev != nil {
		key, version = sql.NullString{String: ev.Key, Valid: true}, sql.NullInt64{Int64: ev.Version, Valid: true}
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO robotelos_standing_slots (standing_id, slot, account_id, due_at, decision, run_id, event_key, event_version)
		VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), $7, $8) ON CONFLICT DO NOTHING`, g.id, d.N, g.account, d.Due, decision, runID, key, version); err != nil {
		return fmt.Errorf("engine: decide slot %d of %s: %w", d.N, g.id, pglock.Classify(err))
	}
	if decision != goals.SlotSkippedCatchUp { // a silent skip does not break a streak
		g.before = decision
	}
	return nil
}
