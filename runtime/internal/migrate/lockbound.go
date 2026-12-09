// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migrate

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// LockName is the name of the advisory lock that makes migrators and repairs take turns.
const LockName = "robotelos.migrate"

// DefaultLockTimeout bounds how long a migration statement waits for a lock held by another session
// (lock_timeout). It is longer than the runtime bound (pglock.DefaultBound) because every pod runs a migrate
// init container and DDL legitimately waits, for example for another database's role creation.
const DefaultLockTimeout = 60 * time.Second

// releaseTimeout bounds the reset and the unlock that run after the caller's context may have ended.
const releaseTimeout = 5 * time.Second

// Option changes how Apply, DryRun and Repair run.
type Option func(*options)

type options struct{ lockTimeout time.Duration }

// WithLockTimeout sets the bound on every lock wait of the migration SQL (default DefaultLockTimeout). It does not
// bound the wait for the migration advisory lock itself: a migrator queued behind another one keeps waiting until
// its context ends.
func WithLockTimeout(d time.Duration) Option { return func(o *options) { o.lockTimeout = d } }

func resolve(opts []Option) (options, error) {
	o := options{lockTimeout: DefaultLockTimeout}
	for _, f := range opts {
		f(&o)
	}
	if err := pglock.ValidateBound(o.lockTimeout); err != nil {
		return o, fmt.Errorf("migrate: %w", err)
	}
	return o, nil
}

// lockAndBound takes the migration advisory lock on conn, waiting as long as ctx allows, and only then sets the
// session lock_timeout, so that the bound applies to the statements that run under the lock. release resets the
// bound and unlocks, in that order; when either fails the connection is discarded, so that neither the setting
// nor the lock can reach the pool.
func lockAndBound(ctx context.Context, conn *sql.Conn, bound time.Duration) (release func(), err error) {
	// A pool DSN may carry a runtime lock_timeout; the wait for the advisory lock is unbounded by design.
	if _, err := conn.ExecContext(ctx, `SET lock_timeout = 0`); err != nil {
		return nil, fmt.Errorf("migrate: clear the lock timeout: %w", err)
	}
	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock(hashtextextended($1, 0))`, LockName); err != nil {
		return nil, fmt.Errorf("migrate: take the migration lock: %w", err)
	}
	release = func() {
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseTimeout)
		defer cancel()
		_, resetErr := conn.ExecContext(rctx, `RESET lock_timeout`)
		_, unlockErr := conn.ExecContext(rctx, `SELECT pg_advisory_unlock(hashtextextended($1, 0))`, LockName)
		if resetErr != nil || unlockErr != nil {
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		}
	}
	if _, err := conn.ExecContext(ctx, `SELECT set_config('lock_timeout', $1, false)`, fmt.Sprintf("%dms", bound.Milliseconds())); err != nil {
		release()
		return nil, fmt.Errorf("migrate: set the lock timeout: %w", err)
	}
	return release, nil
}

// wrapExec classifies a lock timeout (errors.Is(err, pglock.ErrLockTimeout)) and adds the operation to the error.
func wrapExec(prefix string, err error) error {
	return fmt.Errorf("%s: %w", prefix, pglock.Classify(err))
}
