// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpconn

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Releases says whether the release of an agent is active in an environment, from the serving pointers of the data
// database (serving_releases). It has the method of engine.ReleaseChecker. Connect it as robotelos_engine: its read
// policy on the pointers is not bound to an account, so every query names the account itself.
//
// Active means the pointer of the account, agent and environment exists and is ACTIVE. The digest of the release is
// not compared on purpose: a conversation pinned to an older release keeps calling after a rollout moved the pointer
// on; a revoked or missing pointer refuses.
type Releases struct{ pool *pgxpool.Pool }

// NewReleases returns a Releases over a pool connected to the data database.
func NewReleases(pool *pgxpool.Pool) (*Releases, error) {
	if pool == nil {
		return nil, errors.New("mcpconn: a data database pool is required")
	}
	return &Releases{pool: pool}, nil
}

// ReleaseActive reports whether the pointer of the account, agent and environment is ACTIVE. An account or agent that
// is not an id has no pointer: it is not active, and that is an answer, not an error. releaseDigest is not compared.
func (r *Releases) ReleaseActive(ctx context.Context, accountID, agentID, environment, _ string) (bool, error) {
	acct, err := uuid.Parse(accountID)
	if err != nil {
		return false, nil
	}
	agent, err := uuid.Parse(agentID)
	if err != nil {
		return false, nil
	}
	var active bool
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM serving_releases
		WHERE account_id = $1 AND agent_id = $2 AND environment = $3 AND state = 'ACTIVE')`, acct, agent, environment).Scan(&active); err != nil {
		return false, fmt.Errorf("mcpconn: read the serving pointer: %w", err)
	}
	return active, nil
}
