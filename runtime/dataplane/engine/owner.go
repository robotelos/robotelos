// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/goals"
)

// Owner is who a piece of work belongs to (ADR 0065 decision 1): the instance of ADR 0063, of which every row already holds the
// account. Runs, goals and standing goals record it; nothing finds or steers work by it yet (robotelos/robotelos#594, slice 0a).
type Owner = goals.Owner

// OwnerOf is the owner of the work a request asks for: the verified principal that sent the message, the agent it was sent to and
// the environment that agent serves. It is the zero Owner when no principal sent it or no agent is named: such work has no owner and
// finishes under the rules of its conversation (ADR 0065 decision 10). A run the engine makes itself (a round of a standing goal, an
// answer, a follow-up) is made from a request that carries the origin and the environment of the run it comes from, so it has the
// same owner.
func OwnerOf(r Request) Owner {
	if r.Origin.Subject == "" || r.AgentID == "" {
		return Owner{}
	}
	return Owner{Environment: r.Environment, Agent: r.AgentID, Principal: r.Origin.Subject}
}

// FillOwnerEnvironment gives the open runs, goals and standing goals that have an owner but no environment the environment env. The
// migration that added the owner filled open rows from their requests, which did not record an environment; one engine serves one
// environment, so the engine that finds such rows when it starts is the one they belong to. It returns how many rows it filled. A
// row it does not find open stays without an environment, as ended work is never read by owner.
func FillOwnerEnvironment(ctx context.Context, db *sql.DB, env string) (int64, error) {
	var filled int64
	for _, q := range []string{
		`UPDATE robotelos_engine_runs SET owner_environment = $1 WHERE owner_principal IS NOT NULL AND owner_environment IS NULL AND status IN ('RUNNING', 'PAUSED')`,
		`UPDATE robotelos_goals SET owner_environment = $1 WHERE owner_principal IS NOT NULL AND owner_environment IS NULL AND status IN ('PROPOSED', 'ACTIVE', 'BLOCKED', 'SUSPENDED')`,
		`UPDATE robotelos_standing_goals SET owner_environment = $1 WHERE owner_principal IS NOT NULL AND owner_environment IS NULL AND status IN ('ACTIVE', 'PAUSED')`,
	} {
		res, err := db.ExecContext(ctx, q, env)
		if err != nil {
			return filled, fmt.Errorf("engine: fill the environment of the owners: %w", err)
		}
		n, _ := res.RowsAffected()
		filled += n
	}
	return filled, nil
}
