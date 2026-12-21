// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// The decision about one slot is the same whatever made the slot fall due, a time or an event: a failed round pauses the goal, a used
// budget pauses it, a firing limit, a round still working or a full conversation skip the slot, and otherwise the slot makes a run. A
// skip is told once per streak. The caller holds the lock of the standing goal's row for the whole transaction.

// slotGoal is what deciding the slots of one standing goal needs, read once under the row's lock.
type slotGoal struct {
	id, account, conversation, agent, overlap string
	tmpl                                      Request
	maxSlots                                  int
	jitter                                    time.Duration
	// limit and limitPeriod are the firing limit of an event-triggered goal: at most limit runs within any limitPeriod. Zero sets none.
	limit       int
	limitPeriod time.Duration
	// spawned is the number of slots that made a run, failed whether the latest round failed, and before the decision of the slot before
	// the one being decided, other than a catch-up skip.
	spawned int
	failed  bool
	before  string
}

// slotEvent is the event that made a slot fall due.
type slotEvent struct {
	Key     string
	Version int64
}

// loadSlotGoal reads what deciding the slots of a standing goal needs besides its row.
func loadSlotGoal(ctx context.Context, tx *sql.Tx, id, account, conversation, agent, overlap string, tmpl Request, maxSlots int, jitter time.Duration) (*slotGoal, error) {
	g := &slotGoal{id: id, account: account, conversation: conversation, agent: agent, overlap: overlap, tmpl: tmpl, maxSlots: maxSlots, jitter: jitter}
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM robotelos_standing_slots WHERE standing_id = $1 AND decision = $2`, id, slotSpawned).Scan(&g.spawned); err != nil {
		return nil, fmt.Errorf("engine: count the slots of %s: %w", id, err)
	}
	_ = tx.QueryRowContext(ctx, `SELECT decision FROM robotelos_standing_slots WHERE standing_id = $1 AND decision <> 'SKIPPED_CATCHUP' ORDER BY slot DESC LIMIT 1`, id).Scan(&g.before)
	failed, err := lastRoundFailed(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	g.failed = failed
	return g, nil
}

// decide decides slot d, makes its run or its notice and records it. late says that the slot was found later than its window; period
// bounds the jitter of its run. It reports whether the goal pauses, and why.
func (g *slotGoal) decide(ctx context.Context, tx *sql.Tx, d slotDue, late bool, period time.Duration, ev *slotEvent) (paused bool, reason string, err error) {
	var decision string
	switch {
	case g.failed:
		// The round before failed and waits for someone to look at it (Temporal's pause on failure): the goal pauses, it does not make
		// round after round that fail the same way unseen.
		decision, paused, reason = slotSkippedFailed, true, "failure"
	case late:
		decision = slotSkippedLate
	case g.maxSlots > 0 && g.spawned >= g.maxSlots:
		decision, paused, reason = slotSkippedBudget, true, "budget"
	default:
		if decision, err = g.admit(ctx, tx); err != nil {
			return false, "", err
		}
	}
	runID := ""
	if decision == slotSpawned {
		r := g.request(fmt.Sprintf("standing/%s/%d", g.id, d.N))
		r.Slot = &SlotRef{Standing: g.id, Slot: d.N}
		if runID, err = insertRunAfter(ctx, tx, r, jitterOf(g.id, d.N, g.jitter, period)); err != nil {
			return false, "", err
		}
		g.spawned++
	} else if why := noticeFor(decision); why != "" && g.before != decision {
		r := g.request(fmt.Sprintf("standing/%s/%d/notice", g.id, d.N))
		r.Notice = &Notice{Reason: why}
		if _, err = insertRunAfter(ctx, tx, r, 0); err != nil {
			return false, "", err
		}
	}
	return paused, reason, g.record(ctx, tx, d, decision, runID, ev)
}

// admit decides a slot that neither the last round nor the budget holds back: the firing limit, a round still working and a full
// conversation skip it; otherwise it makes a run.
func (g *slotGoal) admit(ctx context.Context, tx *sql.Tx) (string, error) {
	if g.limit > 0 {
		var recent int
		if err := tx.QueryRowContext(ctx, `
			SELECT count(*) FROM robotelos_standing_slots
			 WHERE standing_id = $1 AND decision = 'SPAWNED' AND due_at > now() - make_interval(secs => $2)`,
			g.id, g.limitPeriod.Seconds()).Scan(&recent); err != nil {
			return "", fmt.Errorf("engine: count the recent rounds of %s: %w", g.id, err)
		}
		if recent >= g.limit {
			return slotSkippedLimit, nil
		}
	}
	if g.overlap == OverlapSkip {
		working, err := slotWorking(ctx, tx, g.id)
		if err != nil {
			return "", err
		}
		if working {
			return slotSkippedOverlap, nil
		}
	}
	full, err := conversationFull(ctx, tx, g.conversation)
	if err != nil {
		return "", err
	}
	if full {
		return slotSkippedFull, nil
	}
	return slotSpawned, nil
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
func (g *slotGoal) record(ctx context.Context, tx *sql.Tx, d slotDue, decision, runID string, ev *slotEvent) error {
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
	if decision != slotSkippedCatchUp { // a silent skip does not break a streak
		g.before = decision
	}
	return nil
}
