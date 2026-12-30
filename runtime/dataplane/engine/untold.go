// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// A question that could not be told (docs/architecture/design-lost-question.md, L1b). The wait is the question; the report that asks
// only tells it. When that report gives up, the run does not pause: it sleeps on the question until it lapses, the question is marked
// untold, and the agent's turn for the person's next message asks it. The marks are columns of the wait and not its payload, so that
// writing them raises no version and leaves an open answer current.

// askReportRoot is the prefix of every report that asks a step's question: the first round (reportOpenInput), a later round
// (reportRound) and the question asked again after a refused answer or change (askAgain).
const askReportRoot = "r/ask/"

func isAskReport(key string) bool { return strings.HasPrefix(key, askReportRoot) }

// askScope says which open questions of the run a report that asks was to tell, from its key. It covers every key that is built:
//
//	r/ask/open                    reportOpenInput: the questions of round 1
//	r/ask/open/<n>                reportRound(n): the questions of round n
//	r/ask/again/<command>         askAgain for a refused answer: the question of that answer (the command's subject)
//	r/ask/again/<command>/<wait>  askAgain for a refused change (changes.go): the question <wait>
//	r/ask/handoff/<wait>          handOver: the question <wait>
//	r/ask/remind/<wait>/<n>       remindHandoff: the question <wait>
//	r/ask/remind/<wait>/last      remindLapsing: the question or the approval <wait>
//
// known is false for any other key. Such a report, and an answer command that cannot be found, fail safe (askScopeWhere): giving up
// marks every open question of the run's steps untold, and being posted marks none told.
func askScope(key string) (command, wait string, round int, known bool) {
	if rest, again := strings.CutPrefix(key, askReportRoot+"again/"); again {
		if cmd, w, perWait := strings.Cut(rest, "/"); perWait {
			return "", w, 0, cmd != "" && w != ""
		}
		return rest, "", 0, rest != ""
	}
	if w, handoff := strings.CutPrefix(key, handoffRoot); handoff {
		return "", w, 0, w != ""
	}
	if rest, remind := strings.CutPrefix(key, reminderRoot); remind {
		w, _, ok := strings.Cut(rest, "/")
		return "", w, 0, ok && w != ""
	}
	if key == reportOpenInput {
		return "", "", 1, true
	}
	if rest, ok := strings.CutPrefix(key, reportOpenInput+"/"); ok {
		if n, err := strconv.Atoi(rest); err == nil && n > 0 {
			return "", "", n, true
		}
	}
	return "", "", 0, false
}

// askScopeWhere is the condition on robotelos_engine_waits for the questions of the run $1 that a report was to tell: the wait $3, the
// subject of the answer command $2, or the round $4 (askScope). With $5 (fail safe, for marking untold) a key of unknown form, or an
// answer command that is not found, takes every open question of the run's steps; without it, none.
const askScopeWhere = `run_id = $1 AND kind = 'INPUT' AND task_key <> '' AND status = 'OPEN' AND (
	($3 <> '' AND wait_id = $3)
	OR ($2 <> '' AND wait_id = coalesce((SELECT c.subject FROM robotelos_engine_commands c
	                                       WHERE c.run_id = $1 AND c.kind = 'ANSWER' AND c.command_id IN ('cmd_' || $2, $2) LIMIT 1),
	                                     CASE WHEN $5 THEN wait_id END))
	OR ($2 = '' AND $3 = '' AND $4 > 0 AND coalesce((payload::jsonb->>'round')::int, 1) = $4)
	OR ($2 = '' AND $3 = '' AND $4 = 0 AND $5))`

// markUntold marks the questions the report with key was to tell as not told, in the transaction in which it gave up. A question that
// was untold already keeps the instant it was first not told; the message that told it before is forgotten.
func markUntold(ctx context.Context, tx *sql.Tx, runID, key string) error {
	command, wait, round, _ := askScope(key)
	if _, err := tx.ExecContext(ctx, `
		UPDATE robotelos_engine_waits SET untold_since = coalesce(untold_since, now()), untold_trigger = NULL
		 WHERE `+askScopeWhere, runID, command, wait, round, true); err != nil {
		return fmt.Errorf("engine: mark the questions of %s untold: %w", runID, err)
	}
	return nil
}

// markAskTold marks the questions the report with key told as told, in the transaction that records that it was posted.
func markAskTold(ctx context.Context, tx *sql.Tx, runID, key string) error {
	command, wait, round, known := askScope(key)
	if !known {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE robotelos_engine_waits SET untold_since = NULL, untold_trigger = NULL
		 WHERE (untold_since IS NOT NULL OR untold_trigger IS NOT NULL) AND `+askScopeWhere, runID, command, wait, round, false); err != nil {
		return fmt.Errorf("engine: mark the questions of %s told: %w", runID, err)
	}
	return nil
}

// Untold says whether the agent's turn for the message trigger is to ask this question: it was not told, or that same message told it
// before and is processed again (a lost lease, a reply made again), when the post of the first reply may not have been committed.
func (o Obligation) Untold(trigger string) bool {
	return !o.UntoldSince.IsZero() || (trigger != "" && o.UntoldTrigger == trigger)
}

// MarkTold records that the reply to the message trigger asked the question, as it was read: the mark is cleared only while it is the
// one read, so a question that was marked again since, or told by another turn, is left alone. It reports whether it changed the
// question; nothing to change is no error. It raises no version. It connects as the application role, bound to the account by row
// level security.
func MarkTold(ctx context.Context, db *sql.DB, account string, o Obligation, trigger string) (bool, error) {
	if o.UntoldSince.IsZero() {
		return false, nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("engine: begin marking %s told: %w", o.ID, err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, account); err != nil {
		return false, fmt.Errorf("engine: set account: %w", err)
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE robotelos_engine_waits SET untold_since = NULL, untold_trigger = $3
		 WHERE wait_id = $1 AND untold_since = $2`, o.ID, o.UntoldSince, trigger)
	if err != nil {
		return false, fmt.Errorf("engine: mark %s told: %w", o.ID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("engine: mark %s told: %w", o.ID, err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("engine: commit marking %s told: %w", o.ID, err)
	}
	return n > 0, nil
}

// untoldColumns reads the marks of a question into o.
func (o *Obligation) untoldColumns(since sql.NullTime, trigger sql.NullString) {
	o.UntoldSince, o.UntoldTrigger = time.Time{}, trigger.String
	if since.Valid {
		o.UntoldSince = since.Time
	}
}
