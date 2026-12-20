// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package usage

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// AllowanceState says whether the meter holds the allowance that was saved last. It is derived from the row's apply sequence and
// stored nowhere else.
type AllowanceState string

const (
	// AllowanceApplied: the meter confirmed the allowance that was saved last.
	AllowanceApplied AllowanceState = "applied"
	// AllowanceWaiting: the allowance is saved and the meter does not hold it yet; the usage role applies it.
	AllowanceWaiting AllowanceState = "waiting"
	// AllowanceRefusedByPlan: the meter refused the allowance because a plan manages the account's grants; nobody retries it.
	AllowanceRefusedByPlan AllowanceState = "refused"
)

// allowanceStateSQL derives the state of a row of usage_allowances.
const allowanceStateSQL = `CASE WHEN applied_seq = apply_seq THEN 'applied' WHEN refused_seq = apply_seq THEN 'refused' ELSE 'waiting' END`

// allowanceFence is the condition every record carries: the row still belongs to this claim, the claim has not ended, and nobody
// saved or re-applied the row since it was claimed. A caller that stalled, or whose value was replaced, changes nothing.
const allowanceFence = `account_id = @account AND claim_token = @token AND apply_seq = @seq AND claim_until > now()`

// AllowanceClaim is one allowance that one caller applies to the meter. Seq is the apply sequence it claimed.
type AllowanceClaim struct {
	AccountID    string
	Credits      int64
	Version, Seq int64
	Token        string
}

// previousAllowance is the row as it was before a save, for the restore after the meter refused the save; nil when there was none.
type previousAllowance struct {
	credits, version int64
	updatedAt        time.Time
	updatedBy        *string
}

// AllowanceStore claims allowances that wait for the meter and records what the meter answered. Every statement is short and none
// is open while the meter is called; a claim's token is new for every claim, and every record is fenced (allowanceFence).
type AllowanceStore struct {
	pool    *pgxpool.Pool
	maxWait time.Duration
}

// NewAllowanceStore returns a store over the control database (robotelos_control).
func NewAllowanceStore(pool *pgxpool.Pool) (*AllowanceStore, error) {
	if pool == nil {
		return nil, errors.New("allowance store: a pool is required")
	}
	return &AllowanceStore{pool: pool, maxWait: 5 * time.Minute}, nil
}

// querier is a transaction or the pool: a save claims inside its own transaction, a re-apply on the pool.
type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// claim claims the account's row for one apply when it waits for the meter and nobody holds an unended claim. It returns false
// when the row is applied, refused, missing or held by another caller. The claim ends d after the statement's now().
func (s *AllowanceStore) claim(ctx context.Context, q querier, accountID string, d time.Duration) (AllowanceClaim, bool, error) {
	c := AllowanceClaim{AccountID: accountID, Token: uuid.NewString()}
	err := q.QueryRow(ctx, `UPDATE usage_allowances SET claim_token = $2, claim_until = now() + make_interval(secs => $3)
		WHERE account_id = $1 AND (claim_until IS NULL OR claim_until <= now())
			AND applied_seq < apply_seq AND refused_seq IS DISTINCT FROM apply_seq
		RETURNING credits, version, apply_seq`, accountID, c.Token, d.Seconds()).Scan(&c.Credits, &c.Version, &c.Seq)
	if errors.Is(err, pgx.ErrNoRows) {
		return AllowanceClaim{}, false, nil
	}
	if err != nil {
		return AllowanceClaim{}, false, fmt.Errorf("claim the allowance: %w", err)
	}
	return c, true, nil
}

// ClaimDue claims the one allowance that waits longest for the meter, is due and is not claimed, or whose claim has ended. It is
// one statement; replicas take different rows (SKIP LOCKED). It returns false when no row is due.
func (s *AllowanceStore) ClaimDue(ctx context.Context, d time.Duration) (AllowanceClaim, bool, error) {
	c := AllowanceClaim{Token: uuid.NewString()}
	err := s.pool.QueryRow(ctx, `WITH due AS (
			SELECT account_id FROM usage_allowances
			WHERE applied_seq < apply_seq AND refused_seq IS DISTINCT FROM apply_seq AND next_attempt_at <= now()
				AND (claim_until IS NULL OR claim_until <= now())
			ORDER BY next_attempt_at LIMIT 1 FOR UPDATE SKIP LOCKED)
		UPDATE usage_allowances a SET claim_token = $1, claim_until = now() + make_interval(secs => $2)
		FROM due WHERE a.account_id = due.account_id
		RETURNING a.account_id::text, a.credits, a.version, a.apply_seq`, c.Token, d.Seconds()).
		Scan(&c.AccountID, &c.Credits, &c.Version, &c.Seq)
	if errors.Is(err, pgx.ErrNoRows) {
		return AllowanceClaim{}, false, nil
	}
	if err != nil {
		return AllowanceClaim{}, false, fmt.Errorf("claim a waiting allowance: %w", err)
	}
	return c, true, nil
}

// markPending makes the account's allowance wait for the meter again, under a new apply sequence, and due now. It returns false
// when the account has no allowance.
func (s *AllowanceStore) markPending(ctx context.Context, accountID string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE usage_allowances SET apply_seq = apply_seq + 1, next_attempt_at = now(), attempts = 0, last_error = ''
		WHERE account_id = $1`, accountID)
	if err != nil {
		return false, fmt.Errorf("mark the allowance for a new apply: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// RecordApplied records that the meter holds the claimed allowance, and returns the row's state afterwards.
func (s *AllowanceStore) RecordApplied(ctx context.Context, c AllowanceClaim) (AllowanceState, error) {
	return s.record(ctx, c, `applied_seq = apply_seq, attempts = 0, last_error = ''`, nil)
}

// RecordRefused records that the meter refused the claimed allowance because a plan manages the account's grants. Nobody retries
// it until the allowance is saved or re-applied again.
func (s *AllowanceStore) RecordRefused(ctx context.Context, c AllowanceClaim, why string) (AllowanceState, error) {
	return s.record(ctx, c, `refused_seq = apply_seq, last_error = @why`, pgx.NamedArgs{"why": truncateError(why)})
}

// RecordFailed records that the claimed allowance could not be applied, and backs it off: 5 seconds, doubling with every attempt,
// up to five minutes.
func (s *AllowanceStore) RecordFailed(ctx context.Context, c AllowanceClaim, why string) (AllowanceState, error) {
	return s.record(ctx, c, `attempts = attempts + 1, last_error = @why,
		next_attempt_at = now() + make_interval(secs => LEAST(5 * power(2, LEAST(attempts, 10)), @wait::int))`,
		pgx.NamedArgs{"why": truncateError(why), "wait": int(s.maxWait.Seconds())})
}

// record writes set to the claimed row, fenced, and releases the claim. When the fence misses because the row was saved or
// re-applied since, the claim is released anyway, so the newer value does not wait for the claim's end. The state is the one the
// row has afterwards, read from the database.
func (s *AllowanceStore) record(ctx context.Context, c AllowanceClaim, set string, args pgx.NamedArgs) (AllowanceState, error) {
	named := pgx.NamedArgs{"account": c.AccountID, "token": c.Token, "seq": c.Seq}
	maps.Copy(named, args)
	var state string
	err := s.pool.QueryRow(ctx, `UPDATE usage_allowances SET `+set+`, claim_token = NULL, claim_until = NULL
		WHERE `+allowanceFence+` RETURNING `+allowanceStateSQL, named).Scan(&state)
	if err == nil {
		return AllowanceState(state), nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("record the allowance: %w", err)
	}
	if err := s.release(ctx, c); err != nil {
		return "", err
	}
	return s.state(ctx, c.AccountID)
}

// release clears the claim if this caller still holds it. The row keeps its state.
func (s *AllowanceStore) release(ctx context.Context, c AllowanceClaim) error {
	if _, err := s.pool.Exec(ctx, `UPDATE usage_allowances SET claim_token = NULL, claim_until = NULL WHERE account_id = $1 AND claim_token = $2`,
		c.AccountID, c.Token); err != nil {
		return fmt.Errorf("release the allowance: %w", err)
	}
	return nil
}

// state reads the state of the account's allowance; "" when the account has no allowance row.
func (s *AllowanceStore) state(ctx context.Context, accountID string) (AllowanceState, error) {
	var state string
	err := s.pool.QueryRow(ctx, `SELECT `+allowanceStateSQL+` FROM usage_allowances WHERE account_id = $1`, accountID).Scan(&state)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read the allowance state: %w", err)
	}
	return AllowanceState(state), nil
}

// restorePrevious puts the row back as it was before the claimed save, after the meter refused that save because a plan manages
// the account: the credits, the version and who changed it when, or no row when there was none. The apply sequence does not go
// back; it grows, so the restored row waits and the usage role confirms it against the meter. Both writes are fenced: after a
// newer save, or a ClearAllowance, nothing is restored or brought back.
func (s *AllowanceStore) restorePrevious(ctx context.Context, c AllowanceClaim, prev *previousAllowance) error {
	named := pgx.NamedArgs{"account": c.AccountID, "token": c.Token, "seq": c.Seq}
	var err error
	if prev == nil {
		_, err = s.pool.Exec(ctx, `DELETE FROM usage_allowances WHERE `+allowanceFence, named)
	} else {
		named["credits"], named["version"], named["at"], named["by"] = prev.credits, prev.version, prev.updatedAt, prev.updatedBy
		_, err = s.pool.Exec(ctx, `UPDATE usage_allowances SET credits = @credits, version = @version, updated_at = @at, updated_by = @by,
			apply_seq = apply_seq + 1, next_attempt_at = now(), attempts = 0, last_error = '', claim_token = NULL, claim_until = NULL
			WHERE `+allowanceFence, named)
	}
	if err != nil {
		return fmt.Errorf("restore the previous allowance: %w", err)
	}
	return s.release(ctx, c)
}

func truncateError(s string) string {
	if len(s) > 500 {
		return s[:500]
	}
	return s
}
