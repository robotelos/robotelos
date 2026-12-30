// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// outcome is what a pass learned about the rows of its claim. Every claimed row is in exactly one part.
type outcome struct {
	forwarded []string          // the meter accepted them
	held      map[string]string // refused by the meter or not rateable: a rejection, with the reason
	unsent    []string          // not sent, or the outcome is unknown: they back off and are sent again
	why       string            // the failure that left rows unsent
}

func (o outcome) size() int { return len(o.forwarded) + len(o.held) + len(o.unsent) }

// fence is the condition every write of a result carries: the row still belongs to this claim, the claim has not ended, and no
// one forwarded the row since. A forwarder whose claim ended, or a replica of an older version that ignores claims, changes
// nothing a later owner wrote.
const fence = `claim_token = @token AND claim_until > now() AND forwarded_at IS NULL`

// recorder writes the result of a pass in one short transaction and releases the claim of every row it writes.
type recorder struct {
	pool    *pgxpool.Pool
	now     func() time.Time
	maxWait time.Duration
	logger  *slog.Logger
}

// record writes o for the rows of the claim token and returns how many rows it marked forwarded. Rows whose claim was lost are
// left as they are, counted and logged.
func (r recorder) record(ctx context.Context, token string, o outcome) (int, error) {
	if o.size() == 0 {
		return 0, nil
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin the record: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	written := 0
	forwarded := 0
	held := 0 // held rows whose hold was written: only those count as forward failures
	if len(o.forwarded) > 0 {
		tag, err := tx.Exec(ctx, `UPDATE usage_inbox SET forwarded_at = @at, last_error = '', claim_token = NULL, claim_until = NULL
			WHERE source_key = ANY(@keys) AND `+fence, pgx.NamedArgs{"keys": o.forwarded, "token": token, "at": r.now()})
		if err != nil {
			return 0, fmt.Errorf("mark rows forwarded: %w", err)
		}
		forwarded = int(tag.RowsAffected())
		written += forwarded
	}
	var quarantined []string
	for key, why := range o.held {
		var rejections int
		err := tx.QueryRow(ctx, `UPDATE usage_inbox SET attempts = attempts + 1, rejections = rejections + 1, last_error = @why,
			next_attempt_at = @next, claim_token = NULL, claim_until = NULL WHERE source_key = @key AND `+fence+` RETURNING rejections`,
			pgx.NamedArgs{"key": key, "why": truncate(why), "next": r.now().Add(r.maxWait), "token": token}).Scan(&rejections)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return 0, fmt.Errorf("hold the row %s: %w", key, err)
		}
		written++
		held++
		if rejections == MaxRejections {
			quarantined = append(quarantined, key)
		}
	}
	if len(o.unsent) > 0 {
		// 5 seconds, doubling with every attempt up to maxWait.
		tag, err := tx.Exec(ctx, `UPDATE usage_inbox SET attempts = attempts + 1, last_error = @why,
			next_attempt_at = @at::timestamptz + make_interval(secs => LEAST(5 * power(2, LEAST(attempts, 10)), @wait::int)),
			claim_token = NULL, claim_until = NULL WHERE source_key = ANY(@keys) AND `+fence,
			pgx.NamedArgs{"keys": o.unsent, "why": truncate(o.why), "at": r.now(), "wait": int(r.maxWait.Seconds()), "token": token})
		if err != nil {
			return 0, fmt.Errorf("back off the rows: %w", err)
		}
		written += int(tag.RowsAffected())
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit the record: %w", err)
	}
	// Counted after the commit: a rolled back record counts nothing. A held row whose claim was lost counts as lost below.
	forwardFailures.Add(ctx, int64(held))
	for _, key := range quarantined {
		quarantinedCount.Add(ctx, 1)
		r.logger.Error("usage: a row is quarantined and no longer forwarded", "source_key", key, "reason", o.held[key])
	}
	if lost := o.size() - written; lost > 0 {
		claimsLost.Add(ctx, int64(lost))
		r.logger.Warn("usage: the claim of rows ended before their result was recorded; another forwarder sends them again",
			"rows", lost, "sent_and_accepted", len(o.forwarded)-forwarded)
	}
	return forwarded, nil
}
