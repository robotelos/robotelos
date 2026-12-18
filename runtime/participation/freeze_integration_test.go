//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"database/sql"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robotelos/robotelos/faultkit/wait"
)

// Issue #750: the child freezes while a renewal of its lease holds the lock on the call inside a transaction of the store.

// activationsLock is the transaction of this process that locks the table of the activations, and the session of the child that
// waits for it.
type activationsLock struct {
	tx    *sql.Tx
	child int // the backend of the child
}

// lockActivations locks the table of the activations. The next renewal of the child writes its lease, and so holds the lock on the
// call, and then waits to read the activations. It returns when that renewal waits.
func (c *stoppedCall) lockActivations() *activationsLock {
	c.t.Helper()
	ctx := c.t.Context()
	tx, err := c.b.admin.BeginTx(ctx, nil)
	if err != nil {
		c.t.Fatal(err)
	}
	c.t.Cleanup(func() { _ = tx.Rollback() })
	var gate int
	if err := tx.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&gate); err != nil {
		c.t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `LOCK TABLE robotelos_participations IN ACCESS EXCLUSIVE MODE`); err != nil {
		c.t.Fatal(err)
	}
	l := &activationsLock{tx: tx}
	wait.Eventually(c.t, "a renewal of the child behind the lock on the activations", processWait, func() bool {
		err := c.b.admin.QueryRowContext(ctx,
			`SELECT pid FROM pg_stat_activity WHERE $1::int = ANY (pg_blocking_pids(pid)) LIMIT 1`, gate).Scan(&l.child)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			c.t.Fatal(err)
		}
		return err == nil
	})
	return l
}

// freezeInsideARenewal stops the child, and then lets its renewal read the activations. The child cannot send the next statement,
// so its session stays idle inside the transaction and keeps the lock on the call. It returns when the child was stopped.
func (c *stoppedCall) freezeInsideARenewal(l *activationsLock) time.Time {
	c.t.Helper()
	if err := c.child.Stop(); err != nil {
		c.t.Fatal(err)
	}
	frozen := time.Now()
	if err := l.tx.Commit(); err != nil {
		c.t.Fatal(err)
	}
	var state string
	wait.Eventually(c.t, "the renewal of the child has read the activations", processWait, func() bool {
		state = c.sessionState(l)
		return state != "active"
	})
	if state != "idle in transaction" {
		c.t.Fatalf("the session of the frozen child is %q, want idle in transaction", state)
	}
	// pg_locks does not show the locks of rows: a lock without a wait shows that the child holds the call.
	_, err := c.b.admin.ExecContext(c.t.Context(), `
		SELECT 1 FROM robotelos_participation_calls WHERE account_id = $1 AND call_id = $2 AND generation = $3
		   FOR NO KEY UPDATE NOWAIT`, c.key.Account, c.key.Call, c.key.Generation)
	if pe, ok := errors.AsType[*pgconn.PgError](err); !ok || pe.Code != "55P03" {
		c.t.Fatalf("the call is not locked by the frozen child: %v", err)
	}
	return frozen
}

// sessionState is the state of the session of the child in pg_stat_activity, or "" when it has ended.
func (c *stoppedCall) sessionState(l *activationsLock) string {
	c.t.Helper()
	var state string
	err := c.b.admin.QueryRowContext(c.t.Context(), `SELECT COALESCE(state, '') FROM pg_stat_activity WHERE pid = $1`, l.child).
		Scan(&state)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		c.t.Fatal(err)
	}
	return state
}
