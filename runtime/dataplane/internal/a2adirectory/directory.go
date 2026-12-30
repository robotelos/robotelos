// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package a2adirectory

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/a2abinding"
)

// Directory is the a2abinding.Directory over the data database. Connect its pool as robotelos_app:
// row level security then lets each query see one account, the one bound below.
type Directory struct {
	pool        *pgxpool.Pool
	environment string
}

var _ a2abinding.Directory = (*Directory)(nil)

// New returns a Directory that serves the releases active in environment (dev, stg or prod).
func New(pool *pgxpool.Pool, environment string) (*Directory, error) {
	if pool == nil {
		return nil, errors.New("a2adirectory: a data database pool is required")
	}
	switch environment {
	case "dev", "stg", "prod":
	default:
		return nil, fmt.Errorf("a2adirectory: unknown environment %q", environment)
	}
	return &Directory{pool: pool, environment: environment}, nil
}

// PublicAgent returns the public agent called name that is active in account. Unknown accounts,
// unknown names, agents of other accounts, internal agents, revoked pointers and personal agents
// (a release that answers for one principal only) are all ErrAgentNotFound. A canary candidate is
// not served: only the stable release is. An artifact that is not JSON never matches (pg_input_is_valid, PostgreSQL 16 or
// later) instead of failing the lookup. Should two served releases of the account carry one name, as when an agent was
// renamed and its old release is still served, the pointer that moved last answers, whatever its visibility: a newer
// internal agent of that name hides an older public one.
func (d *Directory) PublicAgent(ctx context.Context, account, name string) (a2abinding.Agent, error) {
	acct, err := uuid.Parse(account)
	if err != nil {
		return a2abinding.Agent{}, a2abinding.ErrAgentNotFound
	}
	var artifact, digest string
	err = pgx.BeginTxFunc(ctx, d.pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, acct.String()); err != nil {
			return fmt.Errorf("bind the account: %w", err)
		}
		return tx.QueryRow(ctx, `
			SELECT artifact, digest FROM (
			  SELECT r.artifact, r.digest, r.artifact::jsonb -> 'agent' ->> 'visibility' AS visibility
			    FROM serving_releases a
			    JOIN compiled_releases r ON r.account_id = a.account_id AND r.release_id = a.release_id AND r.digest = a.digest
			   WHERE a.account_id = $1 AND a.environment = $2 AND a.state = 'ACTIVE' AND a.allowed_subject = ''
			     AND CASE WHEN pg_input_is_valid(r.artifact, 'jsonb')
			              THEN r.artifact::jsonb -> 'agent' ->> 'name' = $3 ELSE false END
			   ORDER BY a.updated_at DESC, a.release_id
			   LIMIT 1) newest
			 WHERE visibility = 'public'`, acct, d.environment, name).Scan(&artifact, &digest)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return a2abinding.Agent{}, a2abinding.ErrAgentNotFound
	}
	if err != nil {
		return a2abinding.Agent{}, fmt.Errorf("a2adirectory: read the active release of %q: %w", name, err)
	}
	return Parse(artifact, digest)
}
