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
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/goals"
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
	ErrStandingEnded     = goals.ErrStandingEnded
	ErrStandingNeedsMore = goals.ErrStandingNeedsMore
	ErrStandingLeft      = errors.New("the person is no longer in the conversation the schedule reports to, so it cannot go on there")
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
	// Next is when the next round falls due, in the goal's zone; empty for a goal that is paused or that events start.
	Next string `json:"next,omitempty"`
	// Last is the latest round that fell due, nil before the first.
	Last *StandingRound `json:"last,omitempty"`
	// Elsewhere says that the person set it up in another of their conversations.
	Elsewhere bool `json:"elsewhere,omitempty"`

	// For the runtime only.
	id, starter   string    // the standing goal, and the principal who set it up
	number        int       // its place among all the standing goals read (the conversation's and the owner's), ended or not
	next, updated time.Time // when its next round falls due, and when it last changed
}

// Ref is the identifier of the standing goal, for StandingChange.Ref. It is for the runtime only: no person and no model is shown it.
func (v StandingView) Ref() string { return v.id }

// StandingRound is one round of a standing goal as a person is told about it: when it fell due and how it went. Outcome is one of
// "running", "done" (its work ended; how it went is in what it reported), "stopped" (it stopped and waits for someone to look at it),
// "cancelled", "unknown" (its run is gone), or "skipped" with Why (late, overlap, full,
// budget, failed, limit, catch-up).
type StandingRound struct {
	At      string `json:"at"`
	Outcome string `json:"outcome"`
	Why     string `json:"why,omitempty"`
}

// roundStatus is the SQL expression for how the run r of a round stands, as roundOutcome reads it: its status, or WAITING while it is
// running and a question for the person is open. A run that stopped by itself is PAUSED: nobody was asked anything.
const roundStatus = `CASE WHEN r.status = 'RUNNING' AND EXISTS (SELECT 1 FROM robotelos_engine_waits w WHERE w.run_id = r.run_id
	AND w.kind IN ('APPROVAL', 'INPUT') AND w.status = 'OPEN' AND w.expires_at > now()) THEN 'WAITING' ELSE r.status END`

// roundOutcome tells how a round went from the decision of its slot and the status of its run (roundStatus).
func roundOutcome(decision, runStatus string) (outcome, why string) {
	if decision != "SPAWNED" {
		return "skipped", strings.ReplaceAll(strings.ToLower(strings.TrimPrefix(decision, "SKIPPED_")), "catchup", "catch-up")
	}
	switch runStatus {
	case "COMPLETED":
		return "done", ""
	case "PAUSED":
		return "stopped", ""
	case "CANCELLED":
		return "cancelled", ""
	case "RUNNING":
		return "running", ""
	case "WAITING":
		return "waiting", ""
	default:
		return "unknown", ""
	}
}

// ListStanding lists the standing goals of a conversation that have not ended, oldest first.
func ListStanding(ctx context.Context, db *sql.DB, account, conversation string) ([]StandingView, error) {
	return listStanding(ctx, db, account, conversation, "", Owner{}, 0, 0)
}

// ListStandingFor lists the standing goals that have not ended of a conversation and, when subject is set, those that this person set up in
// any other conversation of the account (robotelos/robotelos#597): what runs for a person, wherever they asked for it. Those are marked
// Elsewhere. Oldest first.
func ListStandingFor(ctx context.Context, db *sql.DB, account, conversation, subject string) ([]StandingView, error) {
	return listStanding(ctx, db, account, conversation, subject, Owner{}, 0, 0)
}

// listStanding is ListStandingFor, and also lists the standing goals of the owner in every conversation (ADR 0065); it also lists the last
// ended ones of the conversation, at most ended of them. The number of a goal counts all the standing goals read, ended or not, oldest
// first, so that two goals of two conversations never share one (GoalViews reads it; ListStandingFor does not).
func listStanding(ctx context.Context, q querier, account, conversation, subject string, owner Owner, ended int, endedWithin time.Duration) ([]StandingView, error) {
	in, args := scope{account, conversation, owner}.runs("robotelos_standing_goals", 6)
	rows, err := q.QueryContext(ctx, `
		SELECT g.standing_id, g.number, g.next_slot_at, g.updated_at, g.request, g.every_seconds, g.calendar, to_jsonb(g.trigger_keys), g.max_per_period, g.limit_period_seconds, g.until_at, g.status, g.end_reason, g.max_slots,
		       (SELECT count(*) FROM robotelos_standing_slots s WHERE s.standing_id = g.standing_id AND s.decision = 'SPAWNED'),
		       l.due_at, COALESCE(l.decision, ''), COALESCE(`+roundStatus+`, ''), g.conversation_id <> $2
		  FROM (SELECT *, row_number() OVER (ORDER BY created_at, standing_id) AS number,
		               row_number() OVER (PARTITION BY conversation_id, status = 'ENDED' ORDER BY updated_at DESC, standing_id) AS latest
		          FROM robotelos_standing_goals
		         WHERE account_id = $1 AND (`+in+` OR ($3 <> '' AND request->'origin'->>'Subject' = $3))) g
		  LEFT JOIN LATERAL (SELECT s.due_at, s.decision, s.run_id FROM robotelos_standing_slots s WHERE s.standing_id = g.standing_id
		                      ORDER BY s.slot DESC LIMIT 1) l ON true
		  LEFT JOIN robotelos_engine_runs r ON r.run_id = l.run_id
		 WHERE g.status <> 'ENDED' OR (g.conversation_id = $2 AND g.latest <= $4) OR g.updated_at > now() - make_interval(secs => $5)
		 ORDER BY g.created_at, g.standing_id`, append([]any{account, conversation, subject, ended, endedWithin.Seconds()}, args...)...)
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
			lastAt               sql.NullTime
			lastDecision, runSt  string
			v                    StandingView
		)
		if err := rows.Scan(&v.id, &v.number, &v.next, &v.updated, &raw, &every, &calRaw, &keysRaw, &limit, &limitSeconds, &until, &v.Status, &v.Reason, &v.Rounds, &v.Done,
			&lastAt, &lastDecision, &runSt, &v.Elsewhere); err != nil {
			return nil, fmt.Errorf("engine: read a schedule: %w", err)
		}
		var r Request
		if err := json.Unmarshal(raw, &r); err != nil {
			return nil, fmt.Errorf("engine: read the task of a schedule: %w", err)
		}
		v.Task, v.starter = r.Text, r.Origin.Subject
		loc := time.UTC
		if keysRaw != nil && string(keysRaw) != "null" { // alone, or beside a period or a calendar
			if err := json.Unmarshal(keysRaw, &v.On); err != nil {
				return nil, fmt.Errorf("engine: read the keys of a schedule: %w", err)
			}
			v.Limit = map[string]any{"runs": limit, "per": periodWords(time.Duration(limitSeconds) * time.Second)}
		}
		switch {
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
		case every.Valid:
			v.Every = periodWords(time.Duration(every.Int64) * time.Second)
		}
		if v.Zone == "" {
			v.Zone = "UTC" // the times below are in it
		}
		const shown = "2006-01-02 15:04"
		v.Until = until.In(loc).Format(shown)
		if v.Status == "ACTIVE" && (v.On == nil || v.Every != nil || v.At != "") {
			v.Next = v.next.In(loc).Format(shown)
		}
		if lastAt.Valid {
			outcome, why := roundOutcome(lastDecision, runSt)
			v.Last = &StandingRound{At: lastAt.Time.In(loc).Format(shown), Outcome: outcome, Why: why}
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// changeable is the SQL condition on a standing goal g that the person $4 may change from the conversation $2 (robotelos/robotelos#597): one
// of the conversation that nobody set up, or one they set up themselves, in any conversation of the account. A goal another person set up is
// theirs to change, as their approvals and answers are.
const changeable = `(g.conversation_id = $2 AND COALESCE(g.request->'origin'->>'Subject', '') = '' OR ($4 <> '' AND g.request->'origin'->>'Subject' = $4))`

// named is the SQL condition that a standing goal g is the one the change is about: the one with the identifier $5, or without one, any
// whose task has the words $3.
const named = `CASE WHEN $5 <> '' THEN g.standing_id = $5 ELSE strpos(lower(g.request->>'text'), $3) > 0 END`

// StandingChange is one change a person asks for.
type StandingChange struct {
	Account, Conversation string
	// Subject, when set, is the person who asks: the goals they set up in any conversation of the account are theirs to change too.
	Subject string
	// Words name the goal: words of its task, as the person said them. Empty matches the only goal there is to change.
	Words string
	// Ref, when set, is the goal itself (StandingView.Ref): the words do not matter. Whether the person may change it is checked all the
	// same.
	Ref    string
	Action string
	// More is how many rounds a resume adds to a goal that used up its budget.
	More int
	// Key is the idempotency key of the call: a change with the key of the last change is not made again.
	Key string
	// Joined, when set, says whether a person has joined a conversation: a goal is not resumed while the person who asks is not in the
	// conversation it reports to, where it would only pause again (robotelos/robotelos#920).
	Joined func(ctx context.Context, account, conversation, subject string) (bool, error)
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
		SELECT standing_id, status, end_reason, last_change_key, every_seconds, calendar, COALESCE(to_jsonb(trigger_keys), '[]'), next_slot_at, until_at, max_slots, now(),
		       g.conversation_id = $2, g.conversation_id
		  FROM robotelos_standing_goals g
		 WHERE g.account_id = $1 AND `+changeable+` AND g.status <> 'ENDED' AND `+named+`
		 FOR UPDATE`, c.Account, c.Conversation, words, c.Subject, c.Ref)
	if err != nil {
		return "", fmt.Errorf("engine: find the schedule: %w", err)
	}
	type goal struct {
		id, status, reason, last, conversation string
		horizon

		now        time.Time
		maxSlots   int
		here, left bool
		ahead      time.Time // the next round by the clock after now
	}
	var found []goal
	for rows.Next() {
		var g goal
		var calendar, keys []byte
		if err := rows.Scan(&g.id, &g.status, &g.reason, &g.last, &g.every, &calendar, &keys, &g.next, &g.until, &g.maxSlots, &g.now, &g.here, &g.conversation); err != nil {
			_ = rows.Close()
			return "", fmt.Errorf("engine: read the schedule: %w", err)
		}
		if err := g.read(calendar, keys); err != nil {
			_ = rows.Close()
			return "", err
		}
		if g.ahead, g.left, err = g.roundLeft(g.now); err != nil {
			_ = rows.Close()
			return "", err
		}
		found = append(found, g)
	}
	if err := rows.Close(); err != nil {
		return "", fmt.Errorf("engine: find the schedule: %w", err)
	}
	if len(found) > 1 {
		// One that will have no round any more, such as one whose end passed while it was paused, does not stand in the way of one that has.
		if live := slices.DeleteFunc(slices.Clone(found), func(g goal) bool { return !g.left }); len(live) > 0 {
			found = live
		}
	}
	if len(found) > 1 {
		// Words that name one goal of the conversation asked in name that one, even when they also match one set up elsewhere.
		var here []goal
		for _, g := range found {
			if g.here {
				here = append(here, g)
			}
		}
		if len(here) == 1 {
			found = here
		}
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
	was := goals.Standing{Status: goals.StandingStatus(g.status), Reason: goals.StandingReason(g.reason), MaxRounds: g.maxSlots}
	now, next := was, g.next
	switch c.Action {
	case StandingPause:
		now, err = was.Pause()
	case StandingEnd:
		now, err = was.End()
	case StandingResume:
		now, err = was.Resume(c.More)
	}
	if err != nil {
		return "", err
	}
	// Its end came while it was paused, or comes before its next time: resumed, it would never run again (robotelos/robotelos#918).
	if c.Action == StandingResume && !g.left {
		return "", ErrStandingEnded
	}
	if c.Action == StandingResume && c.Joined != nil && c.Subject != "" {
		if in, err := c.Joined(ctx, c.Account, g.conversation, c.Subject); err != nil {
			return "", fmt.Errorf("engine: is the person in %s: %w", g.conversation, err)
		} else if !in {
			return "", ErrStandingLeft
		}
	}
	// A resumed schedule goes on at its next time after now: the rounds it missed while paused are not made now. A goal that events start
	// has no next time; the events that came while it was paused started nothing.
	if was.Status == goals.StandingPaused && now.Status == goals.StandingActive {
		next = g.ahead
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE robotelos_standing_goals
		   SET status = $2, end_reason = $3, next_slot_at = $4, max_slots = $5, last_change_key = $6, updated_at = now(),
		       failure_seen_slot = CASE WHEN $7 THEN (SELECT COALESCE(max(slot), 0) FROM robotelos_standing_slots WHERE standing_id = $1)
		                                ELSE failure_seen_slot END
		 WHERE standing_id = $1`, g.id, now.Status, now.Reason, next, now.MaxRounds, c.Key, c.Action == StandingResume); err != nil {
		return "", fmt.Errorf("engine: change the schedule %s: %w", g.id, err)
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("engine: commit the change of the schedule %s: %w", g.id, err)
	}
	return string(now.Status), nil
}

// endedMatches says that the words match a goal of the conversation that has ended.
func endedMatches(ctx context.Context, tx *sql.Tx, c StandingChange, words string) bool {
	var n int
	_ = tx.QueryRowContext(ctx, `SELECT count(*) FROM robotelos_standing_goals
		  g WHERE g.account_id = $1 AND `+changeable+` AND g.status = 'ENDED' AND `+named,
		c.Account, c.Conversation, words, c.Subject, c.Ref).Scan(&n)
	return n > 0
}

// LastStandingChange says whether the change with this key was made, and the status it left: the evidence of a call in doubt.
func LastStandingChange(ctx context.Context, db *sql.DB, account, key string) (string, bool, error) {
	var status string
	err := db.QueryRowContext(ctx, `SELECT status FROM robotelos_standing_goals WHERE account_id = $1 AND last_change_key = $2 ORDER BY updated_at DESC LIMIT 1`, account, key).Scan(&status)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", false, nil
	case err != nil:
		return "", false, fmt.Errorf("engine: look up the change %s: %w", key, err)
	}
	return status, true, nil
}

// StandingRoundOfChange says what the round of the standing goal that the change with this key changed is doing now, in the
// words of the list (roundOutcome): "running", "waiting" (for an answer or a yes, and going on once it has one), "stopped" (it did not work,
// and nobody was asked anything) or "" when none is under way. A pause or an end stops the rounds to come, not the
// one under way: it goes on to its end unless the person cancels it as any other work in the conversation.
func StandingRoundOfChange(ctx context.Context, db *sql.DB, account, key string) (string, error) {
	var status string
	err := db.QueryRowContext(ctx, `
		SELECT COALESCE((SELECT `+roundStatus+` FROM robotelos_standing_slots s JOIN robotelos_engine_runs r ON r.run_id = s.run_id
		                  WHERE s.standing_id = g.standing_id AND s.decision = 'SPAWNED' ORDER BY s.slot DESC LIMIT 1), '')
		  FROM robotelos_standing_goals g WHERE g.account_id = $1 AND g.last_change_key = $2
		 ORDER BY g.updated_at DESC LIMIT 1`, account, key).Scan(&status)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", nil
	case err != nil:
		return "", fmt.Errorf("engine: read the round of the schedule changed by %s: %w", key, err)
	}
	switch outcome, _ := roundOutcome("SPAWNED", status); outcome {
	case "running", "waiting", "stopped":
		return outcome, nil
	}
	return "", nil
}
