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
	if r.Origin.Principal == "" || r.AgentID == "" {
		return Owner{}
	}
	return Owner{Environment: r.Environment, Agent: r.AgentID, Principal: r.Origin.Principal}
}

// pathOf is the column owner_via of a run: the path by which its owner came in. A run without an owner has no path, and a path that was
// not recorded stays unknown. FillOwners never fills it.
func pathOf(r Request) sql.NullString {
	if OwnerOf(r) == (Owner{}) || r.Origin.Via == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: r.Origin.Via, Valid: true}
}

// fillOwnerQueries give open work without an owner the principal and agent of its request (as the migration did, again for rows an
// older gateway stored while the new schema was already in place), then the environment env to open work that has an owner but no
// environment. Ended work is left alone: nothing reads it by owner.
var fillOwnerQueries = []string{
	`UPDATE robotelos_engine_runs SET owner_agent = request->>'agent_id', owner_principal = request->'origin'->>'Subject'
	  WHERE owner_principal IS NULL AND status IN ('RUNNING', 'PAUSED')
	    AND COALESCE(request->>'agent_id', '') <> '' AND COALESCE(request->'origin'->>'Subject', '') <> ''
	    AND char_length(request->>'agent_id') <= 256 AND char_length(request->'origin'->>'Subject') <= 512`,
	`UPDATE robotelos_goals g SET owner_agent = r.owner_agent, owner_principal = r.owner_principal
	   FROM robotelos_engine_runs r
	  WHERE r.run_id = 'run_' || substr(g.goal_id, 6) AND r.goal_id = g.goal_id AND r.owner_principal IS NOT NULL
	    AND g.owner_principal IS NULL AND g.status IN ('PROPOSED', 'ACTIVE', 'BLOCKED', 'SUSPENDED')`,
	`UPDATE robotelos_standing_goals SET owner_agent = agent_id, owner_principal = request->'origin'->>'Subject'
	  WHERE owner_principal IS NULL AND status IN ('ACTIVE', 'PAUSED')
	    AND agent_id <> '' AND char_length(agent_id) <= 256
	    AND COALESCE(request->'origin'->>'Subject', '') <> '' AND char_length(request->'origin'->>'Subject') <= 512`,
	`UPDATE robotelos_engine_runs SET owner_environment = $1 WHERE owner_principal IS NOT NULL AND owner_environment IS NULL AND status IN ('RUNNING', 'PAUSED')`,
	`UPDATE robotelos_goals SET owner_environment = $1 WHERE owner_principal IS NOT NULL AND owner_environment IS NULL AND status IN ('PROPOSED', 'ACTIVE', 'BLOCKED', 'SUSPENDED')`,
	`UPDATE robotelos_standing_goals SET owner_environment = $1 WHERE owner_principal IS NOT NULL AND owner_environment IS NULL AND status IN ('ACTIVE', 'PAUSED')`,
}

// FillOwners gives open work stored without an owner, or with an owner but no environment, its owner. The migration filled open rows
// from their requests, which did not record an environment, and a gateway of the release before keeps storing rows without an owner
// until it is replaced; one engine serves one environment, the one the gateways of its installation serve (ROBOTELOS_ENGINE_ENVIRONMENT
// and ROBOTELOS_GATEWAY_ENVIRONMENT name the same), so the engine that finds such rows when it starts gives them its environment. An
// engine that states no environment fills only principal and agent, so that a later engine that states one can still fill the rest. It
// returns how many rows it changed; running it again changes nothing.
func FillOwners(ctx context.Context, db *sql.DB, env string) (int64, error) {
	queries := fillOwnerQueries
	if env == "" {
		queries = queries[:3]
	}
	var filled int64
	for i, q := range queries {
		var args []any
		if i >= 3 {
			args = []any{env}
		}
		res, err := db.ExecContext(ctx, q, args...)
		if err != nil {
			return filled, fmt.Errorf("engine: fill the owners of open work: %w", err)
		}
		n, _ := res.RowsAffected()
		filled += n
	}
	return filled, nil
}

// ownerLockSpace keeps the locks of owners apart from the one-key locks of conversations: a lock of two keys is never the same lock as a
// lock of one, so an owner and a conversation whose names hash alike never wait for each other in reverse order.
const ownerLockSpace = 594

// ownerLock names the lock of an owner's admissions (ADR 0065 decision 4), in ownerLockSpace. The parts are separated by a byte no id
// holds.
func ownerLock(account string, o Owner) string {
	return "goals/" + account + "\x1f" + o.Environment + "\x1f" + o.Agent + "\x1f" + o.Principal
}

// admitAtRate refuses a new goal of the owner when the owner started perMinute of them within the last minute (zero selects
// DefaultAdmissionsPerMinute). It runs under the owner's lock, so two requests that arrive together are counted one after the other. A new
// goal is a run a person's words or press started: not the answer to a question, a round of a schedule, a notice, a follow-up or an
// offer to cancel what a stop found.
func admitAtRate(ctx context.Context, tx *sql.Tx, account string, o Owner, perMinute int) error {
	if perMinute <= 0 {
		perMinute = DefaultAdmissionsPerMinute
	}
	var recent int
	if err := tx.QueryRowContext(ctx, `
		SELECT count(*) FROM robotelos_engine_runs r
		 WHERE r.account_id = $1 AND r.owner_principal = $2 AND r.owner_agent = $3 AND COALESCE(r.owner_environment, $4) = $4
		   AND r.created_at > now() - make_interval(secs => $5)
		   AND r.request->>'wait_id' IS NULL AND r.request->'slot' IS NULL AND r.request->'notice' IS NULL
		   AND r.request->>'follows' IS NULL AND r.request->'cancel' IS NULL`, account, o.Principal, o.Agent, o.Environment, admissionWindow.Seconds()).Scan(&recent); err != nil {
		return fmt.Errorf("engine: count the goals the owner started: %w", err)
	}
	if recent >= perMinute {
		return ErrAdmissionRate
	}
	return nil
}
