// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package conversationaccess

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// FleetStore resolves the fleet of a token in the control database, as the accounts' login (robotelos_app): row level
// security limits every read to the account's own environments and grants.
type FleetStore struct {
	pool *pgxpool.Pool
}

// NewFleetStore returns a resolver over the control database.
func NewFleetStore(pool *pgxpool.Pool) (*FleetStore, error) {
	if pool == nil {
		return nil, errors.New("PostgreSQL pool is required")
	}
	return &FleetStore{pool: pool}, nil
}

// ResolveFleet implements FleetResolver. The environment is checked first, so an unknown or disabled one is not reported
// as a missing fleet. A fleet counts when it is active, granted to the account and of the class that serves the environment
// (fleet_class_of is the database's answer); an unknown, disabled, foreign or wrong-class fleet looks alike.
func (s *FleetStore) ResolveFleet(ctx context.Context, accountID, environment, fleetID string) (string, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return "", fmt.Errorf("begin the fleet lookup: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, accountID); err != nil {
		return "", fmt.Errorf("set the account of the fleet lookup: %w", err)
	}
	var enabled bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM environments WHERE account_id = $1 AND environment_name = $2 AND enabled)`,
		accountID, environment).Scan(&enabled); err != nil {
		return "", fmt.Errorf("look up the environment of a conversation token: %w", err)
	}
	if !enabled {
		return "", ErrEnvironmentUnavailable
	}
	// At most two rows: one is the answer, two mean the caller has to name the fleet.
	rows, err := tx.Query(ctx, `SELECT f.id::text FROM fleets f JOIN fleet_account_grants g ON g.fleet_id = f.id
		WHERE g.account_id = $1 AND f.status = 'active' AND f.fleet_class = fleet_class_of($2) AND ($3 = '' OR f.id::text = $3)
		ORDER BY f.id LIMIT 2`, accountID, environment, fleetID)
	if err != nil {
		return "", fmt.Errorf("look up the fleet of a conversation token: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return "", fmt.Errorf("read the fleet of a conversation token: %w", err)
	}
	switch len(ids) {
	case 0:
		return "", ErrFleetNotFound
	case 1:
		return ids[0], nil
	default:
		return "", ErrFleetAmbiguous
	}
}
