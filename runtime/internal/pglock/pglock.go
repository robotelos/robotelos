// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package pglock bounds the time a PostgreSQL transaction waits for a lock held by another
// session and gives the resulting error one recognisable identity.
//
// Production pools carry the bound as a connection-level startup parameter
// (internal/pgdsn.WithLockTimeoutDSN), which costs no round trip. SetLockTimeout and
// SetLockTimeoutSQL set the bound for one transaction (SET LOCAL semantics, so it never
// leaks to the next user of a pooled connection) where a caller needs a different value
// than the pool default. A lock wait that reaches the bound fails with SQLSTATE 55P03; Classify turns
// that error into one that satisfies errors.Is(err, ErrLockTimeout) and still carries the
// *pgconn.PgError.
package pglock

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robotelos/robotelos/internal/pgdsn"
)

// DefaultBound is the lock wait bound used when a caller sets none (the bound the conversation store uses).
const DefaultBound = pgdsn.DefaultBound

// sqlstateLockNotAvailable is lock_not_available, raised when lock_timeout expires.
const sqlstateLockNotAvailable = "55P03"

// ErrLockTimeout marks an error caused by a lock wait that reached its bound.
var ErrLockTimeout = errors.New("lock wait timed out")

// Execer is the part of a pgx transaction (or connection) the helper needs.
type Execer interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
}

// ValidateBound reports whether bound can be applied: PostgreSQL treats 0 as "wait forever",
// so a bound under one millisecond is refused.
func ValidateBound(bound time.Duration) error { return pgdsn.ValidateBound(bound) }

// SetLockTimeout sets lock_timeout for the current transaction only (SET LOCAL semantics).
func SetLockTimeout(ctx context.Context, tx Execer, bound time.Duration) error {
	if err := ValidateBound(bound); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('lock_timeout', $1, true)`, fmt.Sprintf("%dms", bound.Milliseconds())); err != nil {
		return fmt.Errorf("set lock timeout: %w", err)
	}
	return nil
}

// Classify wraps an error caused by a lock timeout (SQLSTATE 55P03) so that
// errors.Is(err, ErrLockTimeout) holds; the cause stays reachable. Other errors, and nil,
// are returned unchanged.
func Classify(err error) error {
	if err == nil || errors.Is(err, ErrLockTimeout) {
		return err
	}
	if pe, ok := errors.AsType[*pgconn.PgError](err); ok && pe.Code == sqlstateLockNotAvailable {
		return fmt.Errorf("%w: %w", ErrLockTimeout, err)
	}
	return err
}

// SQLExecer is the part of a database/sql transaction the SQL variant needs.
type SQLExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// SetLockTimeoutSQL is SetLockTimeout for a database/sql transaction (the conversation store, the
// engine and the migration runner use database/sql). The bound ends with the transaction.
func SetLockTimeoutSQL(ctx context.Context, tx SQLExecer, bound time.Duration) error {
	if err := ValidateBound(bound); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `SELECT set_config('lock_timeout', $1, true)`, fmt.Sprintf("%dms", bound.Milliseconds())); err != nil {
		return fmt.Errorf("set lock timeout: %w", err)
	}
	return nil
}
