// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package accounts

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// begin starts a transaction whose lock waits end at the bound of the pool (ROBOTELOS_DB_LOCK_TIMEOUT). The returned transaction maps a lock
// timeout raised by any of its statements, including its rows and commit, to pglock.ErrLockTimeout.
func (s *Service) begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, pglock.Classify(err)
	}
	return boundTx{tx}, nil
}

// boundTx classifies the error of every statement so a wait that reached the bound satisfies
// errors.Is(err, pglock.ErrLockTimeout) wherever PostgreSQL reports it (Exec, Query, Scan, rows, Commit).
type boundTx struct{ pgx.Tx }

func (t boundTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	tag, err := t.Tx.Exec(ctx, sql, args...)
	return tag, pglock.Classify(err)
}

func (t boundTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	rows, err := t.Tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, pglock.Classify(err)
	}
	return boundRows{rows}, nil
}

func (t boundTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return boundRow{t.Tx.QueryRow(ctx, sql, args...)}
}

func (t boundTx) Commit(ctx context.Context) error { return pglock.Classify(t.Tx.Commit(ctx)) }

type boundRow struct{ pgx.Row }

func (r boundRow) Scan(dest ...any) error { return pglock.Classify(r.Row.Scan(dest...)) }

type boundRows struct{ pgx.Rows }

func (r boundRows) Err() error { return pglock.Classify(r.Rows.Err()) }
