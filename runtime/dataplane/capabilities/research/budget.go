// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// The default limits of LedgerBudget: what one task may send, and what an account may send in 24 hours, attempts included.
const (
	DefaultRunRequests     = 20
	DefaultAccountRequests = 500
)

// LedgerBudget counts the requests in the database (robotelos_research_requests), so that the limits hold over restarts and over any
// number of engines. The row is written before the request is sent and holds no query: who asked (account, run, operation, attempt),
// which source, what became of it and what it cost.
type LedgerBudget struct {
	db             *sql.DB
	perRun, perDay int
}

var _ Budget = (*LedgerBudget)(nil)

// NewLedgerBudget builds the budget over the database role of the engine. Zero selects the defaults.
func NewLedgerBudget(db *sql.DB, perRun, perDay int) (*LedgerBudget, error) {
	if db == nil {
		return nil, errors.New("research: the budget needs a database")
	}
	if perRun <= 0 {
		perRun = DefaultRunRequests
	}
	if perDay <= 0 {
		perDay = DefaultAccountRequests
	}
	return &LedgerBudget{db: db, perRun: perRun, perDay: perDay}, nil
}

// Reserve implements Budget. The requests of one account are counted one after the other (a lock held for the transaction), so two
// engines cannot both take the last one.
func (b *LedgerBudget) Reserve(ctx context.Context, c engine.Call, source string) error {
	tx, err := b.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("research: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 779))`, c.AccountID); err != nil {
		return fmt.Errorf("research: lock the budget: %w", err)
	}
	var again bool
	var inRun, inDay int
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM robotelos_research_requests WHERE run_id = $2 AND op_key = $3 AND attempt = $4),
		       (SELECT count(*) FROM robotelos_research_requests WHERE run_id = $2),
		       (SELECT count(*) FROM robotelos_research_requests WHERE account_id = $1 AND requested_at > now() - interval '1 day')`,
		c.AccountID, c.RunID, c.OpKey, c.Attempt).Scan(&again, &inRun, &inDay); err != nil {
		return fmt.Errorf("research: count the requests: %w", err)
	}
	switch {
	case again:
		return nil
	case inRun >= b.perRun:
		return fmt.Errorf("%w: the task has sent %d", ErrBudgetSpent, inRun)
	case inDay >= b.perDay:
		return fmt.Errorf("%w: the account has sent %d within a day", ErrBudgetSpent, inDay)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO robotelos_research_requests (run_id, op_key, attempt, account_id, capability, source)
		VALUES ($1, $2, $3, $4, $5, $6)`, c.RunID, c.OpKey, c.Attempt, c.AccountID, c.Capability, source); err != nil {
		return fmt.Errorf("research: record the request: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("research: commit the request: %w", err)
	}
	return nil
}

// Settle implements Budget. A request that was settled keeps its outcome.
func (b *LedgerBudget) Settle(ctx context.Context, c engine.Call, outcome string, costMicros int64) error {
	if _, err := b.db.ExecContext(ctx, `
		UPDATE robotelos_research_requests SET outcome = $4, cost_micros = $5, settled_at = now()
		 WHERE run_id = $1 AND op_key = $2 AND attempt = $3 AND outcome IS NULL`, c.RunID, c.OpKey, c.Attempt, outcome, costMicros); err != nil {
		return fmt.Errorf("research: record the outcome: %w", err)
	}
	return nil
}
