// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// An event-triggered standing goal (ADR 0052 decisions 7 and 8) is a standing goal whose slots fall due by observations instead of by
// time: an observation of a key the goal names, within its horizon, decides one slot in the transaction that records the observation.
// Nothing else is new. The slot is decided like a slot that time made (standingslot.go) and its run is an ordinary background run that
// plans the task of the goal; the observation's value never reaches it, so an event only starts work and decides nothing (decision 2).
//
// Exactly once, as for a slot that time made: the row of the goal is locked while the slot is decided, the slot is keyed by the event's
// key and version as well as by its number, and the run id derives from the slot. A duplicate or an older version of an event is not
// recorded as an observation and so decides nothing; one that comes again after all is a slot that exists.

// maxEventGoals bounds the standing goals one observation decides a slot for.
const maxEventGoals = 16

// fireStanding decides a slot of every active event-triggered standing goal of the account that names the observation's key and whose
// horizon has not passed. It returns the number of runs it made.
func fireStanding(ctx context.Context, tx *sql.Tx, o Observation) (int, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT standing_id, conversation_id, agent_id, request, max_slots, overlap, jitter_seconds, max_per_period, limit_period_seconds, next_slot, now()
		  FROM robotelos_standing_goals
		 WHERE account_id = $1 AND status = 'ACTIVE' AND trigger_keys @> ARRAY[$2]::text[] AND until_at > now()
		 ORDER BY standing_id LIMIT $3 FOR UPDATE`, o.AccountID, o.Key, maxEventGoals)
	if err != nil {
		return 0, fmt.Errorf("engine: find the schedules that %s starts: %w", o.Key, pglock.Classify(err))
	}
	type found struct {
		id, conversation, agent, overlap string
		raw                              []byte
		maxSlots, jitter, limit, period  int
		next                             int64
		now                              time.Time
	}
	var goals []found
	for rows.Next() {
		var f found
		if err := rows.Scan(&f.id, &f.conversation, &f.agent, &f.raw, &f.maxSlots, &f.overlap, &f.jitter, &f.limit, &f.period, &f.next, &f.now); err != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("engine: read a schedule that %s starts: %w", o.Key, err)
		}
		goals = append(goals, f)
	}
	if err := rows.Close(); err != nil {
		return 0, fmt.Errorf("engine: find the schedules that %s starts: %w", o.Key, err)
	}
	made := 0
	for _, f := range goals {
		var seen bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM robotelos_standing_slots WHERE standing_id = $1 AND event_key = $2 AND event_version = $3)`,
			f.id, o.Key, o.Version).Scan(&seen); err != nil {
			return 0, fmt.Errorf("engine: look for the slot of %s in %s: %w", o.Key, f.id, err)
		}
		if seen { // this event decided its slot already
			continue
		}
		var tmpl Request
		if err := json.Unmarshal(f.raw, &tmpl); err != nil {
			return 0, fmt.Errorf("engine: the request of standing goal %s cannot be read: %w", f.id, err)
		}
		g, err := loadSlotGoal(ctx, tx, f.id, o.AccountID, f.conversation, f.agent, f.overlap, tmpl, f.maxSlots, time.Duration(f.jitter)*time.Second)
		if err != nil {
			return 0, err
		}
		g.limit, g.limitPeriod = f.limit, time.Duration(f.period)*time.Second
		before := g.spawned
		d := slotDue{N: f.next, Due: f.now}
		paused, reason, err := g.decide(ctx, tx, d, false, g.limitPeriod, &slotEvent{Key: o.Key, Version: o.Version})
		if err != nil {
			return 0, err
		}
		status := "ACTIVE"
		if paused {
			status = "PAUSED"
		}
		if _, err := tx.ExecContext(ctx, `UPDATE robotelos_standing_goals SET next_slot = $2, status = $3, end_reason = $4, updated_at = now() WHERE standing_id = $1`,
			f.id, f.next+1, status, reason); err != nil {
			return 0, fmt.Errorf("engine: advance standing goal %s: %w", f.id, pglock.Classify(err))
		}
		made += g.spawned - before
	}
	return made, nil
}
