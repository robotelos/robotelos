// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package usagestore

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ReasonSuspended is the reason of an account the platform suspended: it may not spend at all.
const ReasonSuspended = "suspended"

// Limit is what stops one account: the account itself (Reason set) or the members who used up their budget.
type Limit struct {
	AccountID      string
	Reason         string
	BlockedMembers []string
}

// LimitState is the state of the hard stop and the time the control plane computed it.
type LimitState struct {
	ComputedAt time.Time
	Limits     []Limit
}

func (s LimitState) validate() error {
	if s.ComputedAt.IsZero() {
		return errors.New("a limit state needs the time it was computed")
	}
	seen := map[string]bool{}
	for _, l := range s.Limits {
		switch {
		case l.AccountID == "":
			return errors.New("a limit needs an account")
		case l.Reason != "" && l.Reason != ReasonSuspended:
			return fmt.Errorf("a limit has the reason %q, want none or %q", l.Reason, ReasonSuspended)
		case seen[l.AccountID]:
			return fmt.Errorf("the account %s has two limits", l.AccountID)
		}
		seen[l.AccountID] = true
	}
	return nil
}

// LimitsWriter stores the limit state. Connect it as robotelos_usage_reader (the fleet agent).
type LimitsWriter struct{ pool *pgxpool.Pool }

// NewLimitsWriter returns a LimitsWriter over a pool connected as the usage reader role.
func NewLimitsWriter(pool *pgxpool.Pool) (*LimitsWriter, error) {
	if pool == nil {
		return nil, errors.New("a data database pool is required")
	}
	return &LimitsWriter{pool: pool}, nil
}

// Replace stores the state whole in one transaction: a limit that is not in it is gone afterwards, and a reader never sees half.
func (w *LimitsWriter) Replace(ctx context.Context, s LimitState) error {
	if err := s.validate(); err != nil {
		return err
	}
	err := pgx.BeginFunc(ctx, w.pool, func(tx pgx.Tx) error {
		// Two agents (or a slow one that wakes late) must not put an older state over a newer one: the newer stays. The lock makes
		// the check and the replacement one step, so two writers cannot mix their states.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('robotelos.usage_limits_replace'))`); err != nil {
			return fmt.Errorf("lock the limits: %w", err)
		}
		var newer bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM robotelos_usage_limits_state WHERE computed_at > $1)`, s.ComputedAt).Scan(&newer); err != nil {
			return fmt.Errorf("read the time of the stored limits: %w", err)
		}
		if newer {
			return nil
		}
		if _, err := tx.Exec(ctx, `DELETE FROM robotelos_usage_limits`); err != nil {
			return fmt.Errorf("clear the limits: %w", err)
		}
		for _, l := range s.Limits {
			members := l.BlockedMembers
			if members == nil {
				members = []string{}
			}
			if _, err := tx.Exec(ctx, `INSERT INTO robotelos_usage_limits (account_id, reason, blocked_members) VALUES ($1, $2, $3)`, l.AccountID, l.Reason, members); err != nil {
				return fmt.Errorf("store the limit of %s: %w", l.AccountID, err)
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO robotelos_usage_limits_state (singleton, computed_at) VALUES (true, $1)
			ON CONFLICT (singleton) DO UPDATE SET computed_at = EXCLUDED.computed_at`, s.ComputedAt); err != nil {
			return fmt.Errorf("store the time of the limits: %w", err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("replace the usage limits: %w", err)
	}
	return nil
}

// LimitsReader reads the limit state. Connect it as robotelos_app or robotelos_engine; it reads through a definer function.
type LimitsReader struct{ pool *pgxpool.Pool }

// NewLimitsReader returns a LimitsReader over a pool connected as a platform role.
func NewLimitsReader(pool *pgxpool.Pool) (*LimitsReader, error) {
	if pool == nil {
		return nil, errors.New("a data database pool is required")
	}
	return &LimitsReader{pool: pool}, nil
}

// Snapshot returns the state, and false when none was stored yet.
func (r *LimitsReader) Snapshot(ctx context.Context) (LimitState, bool, error) {
	rows, err := r.pool.Query(ctx, `SELECT computed_at, account_id, reason, blocked_members FROM robotelos_usage_limits_snapshot()`)
	if err != nil {
		return LimitState{}, false, fmt.Errorf("read the usage limits: %w", err)
	}
	defer rows.Close()
	var out LimitState
	found := false
	for rows.Next() {
		var (
			at      time.Time
			account *string
			reason  *string
			members []string
		)
		if err := rows.Scan(&at, &account, &reason, &members); err != nil {
			return LimitState{}, false, fmt.Errorf("read the usage limits: %w", err)
		}
		found, out.ComputedAt = true, at.UTC()
		if account != nil {
			l := Limit{AccountID: *account, BlockedMembers: members}
			if reason != nil {
				l.Reason = *reason
			}
			out.Limits = append(out.Limits, l)
		}
	}
	if err := rows.Err(); err != nil {
		return LimitState{}, false, fmt.Errorf("read the usage limits: %w", err)
	}
	return out, found, nil
}
