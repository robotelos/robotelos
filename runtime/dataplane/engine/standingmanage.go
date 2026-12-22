// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// A person manages their standing goals in words (robotelos/robotelos#829): the planner plans schedule.list, schedule.pause,
// schedule.resume or schedule.end like any other capability, and their provider calls these functions. A standing goal is named by
// words of its task, within one conversation; no match and several matches are refused, so a change never lands on a goal the person
// did not mean. Every change is one statement under the row's lock and is idempotent by the call's key.

// The changes a person can make to a standing goal.
const (
	StandingPause  = "pause"
	StandingResume = "resume"
	StandingEnd    = "end"
)

// Why a change was refused. The words are for the person: they say what to do, not how the runtime works.
var (
	ErrStandingNotFound  = errors.New("no schedule matches those words")
	ErrStandingAmbiguous = errors.New("more than one schedule matches those words")
	ErrStandingEnded     = errors.New("the schedule has ended and cannot be resumed")
	ErrStandingNeedsMore = errors.New("the schedule used up its rounds: say how many more")
)

// StandingView is a standing goal as a person is told about it.
type StandingView struct {
	Task  string         `json:"task"`
	Every map[string]any `json:"every,omitempty"`
	At    string         `json:"at,omitempty"`
	Days  []string       `json:"days,omitempty"`
	Zone  string         `json:"zone,omitempty"`
	// On are the keys whose events start a round, and Limit how many rounds they may start within a period, for a goal that events
	// start.
	On     []string       `json:"on,omitempty"`
	Limit  map[string]any `json:"limit,omitempty"`
	Until  string         `json:"until"`
	Status string         `json:"status"`
	Reason string         `json:"reason,omitempty"`
	Rounds int            `json:"rounds,omitempty"` // the budget, when one is set
	Done   int            `json:"done"`             // rounds made so far

	// For the runtime only.
	id, starter   string    // the standing goal, and the principal who set it up
	number        int       // its place among all the standing goals of the conversation, ended or not: it stays the same
	next, updated time.Time // when its next round falls due, and when it last changed
}

// ListStanding lists the standing goals of a conversation that have not ended, oldest first.
func ListStanding(ctx context.Context, db *sql.DB, account, conversation string) ([]StandingView, error) {
	return listStanding(ctx, db, account, conversation, 0)
}

// listStanding is ListStanding; it also lists the last ended ones, at most ended of them.
func listStanding(ctx context.Context, q querier, account, conversation string, ended int) ([]StandingView, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT g.standing_id, g.number, g.next_slot_at, g.updated_at, g.request, g.every_seconds, g.calendar, to_jsonb(g.trigger_keys), g.max_per_period, g.limit_period_seconds, g.until_at, g.status, g.end_reason, g.max_slots,
		       (SELECT count(*) FROM robotelos_standing_slots s WHERE s.standing_id = g.standing_id AND s.decision = 'SPAWNED')
		  FROM (SELECT *, row_number() OVER (ORDER BY created_at, standing_id) AS number,
		               row_number() OVER (PARTITION BY status = 'ENDED' ORDER BY updated_at DESC, standing_id) AS latest
		          FROM robotelos_standing_goals WHERE account_id = $1 AND conversation_id = $2) g
		 WHERE g.status <> 'ENDED' OR g.latest <= $3
		 ORDER BY g.number`, account, conversation, ended)
	if err != nil {
		return nil, fmt.Errorf("engine: list the schedules of %s: %w", conversation, err)
	}
	defer func() { _ = rows.Close() }()
	out := []StandingView{}
	for rows.Next() {
		var (
			raw, calRaw, keysRaw []byte
			every                sql.NullInt64
			limit, limitSeconds  int
			until                time.Time
			v                    StandingView
		)
		if err := rows.Scan(&v.id, &v.number, &v.next, &v.updated, &raw, &every, &calRaw, &keysRaw, &limit, &limitSeconds, &until, &v.Status, &v.Reason, &v.Rounds, &v.Done); err != nil {
			return nil, fmt.Errorf("engine: read a schedule: %w", err)
		}
		var r Request
		if err := json.Unmarshal(raw, &r); err != nil {
			return nil, fmt.Errorf("engine: read the task of a schedule: %w", err)
		}
		v.Task, v.starter = r.Text, r.Origin.Subject
		loc := time.UTC
		switch {
		case keysRaw != nil && string(keysRaw) != "null":
			if err := json.Unmarshal(keysRaw, &v.On); err != nil {
				return nil, fmt.Errorf("engine: read the keys of a schedule: %w", err)
			}
			v.Limit = map[string]any{"runs": limit, "per": periodWords(time.Duration(limitSeconds) * time.Second)}
		case calRaw != nil:
			var c Calendar
			if err := json.Unmarshal(calRaw, &c); err != nil {
				return nil, fmt.Errorf("engine: read the calendar of a schedule: %w", err)
			}
			if l, err := time.LoadLocation(c.Zone); err == nil {
				loc = l
			}
			v.At, v.Zone = c.At, c.Zone
			for _, d := range c.Days {
				v.Days = append(v.Days, strings.ToLower(d.String()))
			}
		default:
			v.Every = periodWords(time.Duration(every.Int64) * time.Second)
		}
		v.Until = until.In(loc).Format("2006-01-02 15:04")
		out = append(out, v)
	}
	return out, rows.Err()
}

// StandingChange is one change a person asks for.
type StandingChange struct {
	Account, Conversation string
	// Words name the goal: words of its task, as the person said them. Empty matches the only goal of the conversation.
	Words  string
	Action string
	// More is how many rounds a resume adds to a goal that used up its budget.
	More int
	// Key is the idempotency key of the call: a change with the key of the last change is not made again.
	Key string
}

// ChangeStanding makes the change and returns the status the goal has after it ("PAUSED", "ACTIVE" or "ENDED").
func ChangeStanding(ctx context.Context, db *sql.DB, c StandingChange) (string, error) {
	if c.Account == "" || c.Conversation == "" || c.Key == "" {
		return "", errors.New("engine: a change of a schedule needs the account, the conversation and the key of the call")
	}
	if c.Action != StandingPause && c.Action != StandingResume && c.Action != StandingEnd {
		return "", fmt.Errorf("engine: %q is no change of a schedule", c.Action)
	}
	if c.More < 0 || c.More > 1000 {
		return "", errors.New("engine: more rounds are from 0 to 1000")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("engine: begin the change of a schedule: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	words := strings.ToLower(strings.TrimSpace(c.Words))
	rows, err := tx.QueryContext(ctx, `
		SELECT standing_id, status, end_reason, last_change_key, every_seconds, calendar, trigger_keys IS NOT NULL, next_slot_at, max_slots, now()
		  FROM robotelos_standing_goals
		 WHERE account_id = $1 AND conversation_id = $2 AND status <> 'ENDED' AND strpos(lower(request->>'text'), $3) > 0
		 FOR UPDATE`, c.Account, c.Conversation, words)
	if err != nil {
		return "", fmt.Errorf("engine: find the schedule: %w", err)
	}
	type goal struct {
		id, status, reason, last string
		every                    sql.NullInt64
		calRaw                   []byte
		next, now                time.Time
		maxSlots                 int
		onEvents                 bool
	}
	var found []goal
	for rows.Next() {
		var g goal
		if err := rows.Scan(&g.id, &g.status, &g.reason, &g.last, &g.every, &g.calRaw, &g.onEvents, &g.next, &g.maxSlots, &g.now); err != nil {
			_ = rows.Close()
			return "", fmt.Errorf("engine: read the schedule: %w", err)
		}
		found = append(found, g)
	}
	if err := rows.Close(); err != nil {
		return "", fmt.Errorf("engine: find the schedule: %w", err)
	}
	switch {
	case len(found) == 0 && c.Action == StandingResume && endedMatches(ctx, tx, c, words):
		return "", ErrStandingEnded
	case len(found) == 0:
		return "", ErrStandingNotFound
	case len(found) > 1:
		return "", ErrStandingAmbiguous
	}
	g := found[0]
	if g.last == c.Key { // this call was made already
		return g.status, nil
	}
	status, reason, next, maxSlots := g.status, g.reason, g.next, g.maxSlots
	switch c.Action {
	case StandingPause:
		if status == "ACTIVE" {
			status, reason = "PAUSED", "person"
		}
	case StandingEnd:
		status, reason = "ENDED", "person"
	case StandingResume:
		if status == "PAUSED" {
			if reason == "budget" {
				if c.More == 0 {
					return "", ErrStandingNeedsMore
				}
				maxSlots += c.More
			}
			// The schedule goes on at its next time after now: the rounds it missed while paused are not made now. A goal that events
			// start has no next time; the events that came while it was paused started nothing.
			if !g.onEvents {
				step, err := scheduleStep(g.every, g.calRaw)
				if err != nil {
					return "", err
				}
				for !next.After(g.now) {
					next = step(next)
				}
			}
			status, reason = "ACTIVE", ""
		}
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE robotelos_standing_goals
		   SET status = $2, end_reason = $3, next_slot_at = $4, max_slots = $5, last_change_key = $6, updated_at = now(),
		       failure_seen_slot = CASE WHEN $7 THEN (SELECT COALESCE(max(slot), 0) FROM robotelos_standing_slots WHERE standing_id = $1)
		                                ELSE failure_seen_slot END
		 WHERE standing_id = $1`, g.id, status, reason, next, maxSlots, c.Key, c.Action == StandingResume); err != nil {
		return "", fmt.Errorf("engine: change the schedule %s: %w", g.id, err)
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("engine: commit the change of the schedule %s: %w", g.id, err)
	}
	return status, nil
}

// endedMatches says that the words match a goal of the conversation that has ended.
func endedMatches(ctx context.Context, tx *sql.Tx, c StandingChange, words string) bool {
	var n int
	_ = tx.QueryRowContext(ctx, `SELECT count(*) FROM robotelos_standing_goals
		WHERE account_id = $1 AND conversation_id = $2 AND status = 'ENDED' AND strpos(lower(request->>'text'), $3) > 0`,
		c.Account, c.Conversation, words).Scan(&n)
	return n > 0
}

// LastStandingChange says whether the change with this key was made, and the status it left: the evidence of a call in doubt.
func LastStandingChange(ctx context.Context, db *sql.DB, account, key string) (string, bool, error) {
	var status string
	err := db.QueryRowContext(ctx, `SELECT status FROM robotelos_standing_goals WHERE account_id = $1 AND last_change_key = $2`, account, key).Scan(&status)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", false, nil
	case err != nil:
		return "", false, fmt.Errorf("engine: look up the change %s: %w", key, err)
	}
	return status, true, nil
}

// scheduleStep is the step from one slot to the next of a stored schedule.
func scheduleStep(every sql.NullInt64, calRaw []byte) (func(time.Time) time.Time, error) {
	if calRaw != nil {
		var c Calendar
		if err := json.Unmarshal(calRaw, &c); err != nil {
			return nil, fmt.Errorf("engine: read the calendar: %w", err)
		}
		return c.after, nil
	}
	period := time.Duration(every.Int64) * time.Second
	if period <= 0 {
		return nil, errors.New("engine: the schedule has no period")
	}
	return func(t time.Time) time.Time { return t.Add(period) }, nil
}
