// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// ErrNotYourWork is returned when a person asks to approve, change or stop a run that another principal started. A run acts
// with the authority of the person who started it (its delegation names them), so only that person can make it go on, change
// it or stop it; what anybody else says is their own request. A run that was started without a principal acts with nobody's
// authority, so nobody commands it (ADR 0050, decisions 3 and 7).
var ErrNotYourWork = errors.New("engine: this work was started by someone else")

// requireStarter refuses a command from anyone but the principal that started the run whose request is given. An empty by is
// refused: a caller that does not say who asks is not trusted. A run without a starter refuses everyone.
func requireStarter(request []byte, by string) error {
	var r Request
	if err := json.Unmarshal(request, &r); err != nil {
		return fmt.Errorf("engine: read the request of the run: %w", err)
	}
	if r.Origin.Principal == "" || r.Origin.Principal != by {
		return ErrNotYourWork
	}
	return nil
}

// RequireStarter returns ErrNotYourWork when by did not start the run, by the rule RequestApproval and the other commands apply, so that
// a caller can know before it acts for a command that would be refused. It connects as the application role, bound to the account by row
// level security.
func RequireStarter(ctx context.Context, db *sql.DB, account, runID, by string) error {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return fmt.Errorf("engine: begin the read of the starter: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, account); err != nil {
		return fmt.Errorf("engine: set account: %w", err)
	}
	return requireStarterOf(ctx, tx, runID, by)
}

// requireStarterOf reads the request of the run in the transaction and applies requireStarter.
func requireStarterOf(ctx context.Context, tx *sql.Tx, runID, by string) error {
	var request []byte
	if err := tx.QueryRowContext(ctx, `SELECT request FROM robotelos_engine_runs WHERE run_id = $1`, runID).Scan(&request); err != nil {
		return fmt.Errorf("engine: read the run %s: %w", runID, err)
	}
	return requireStarter(request, by)
}
