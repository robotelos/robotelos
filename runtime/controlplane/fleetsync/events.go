// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsync

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/robotelos/robotelos/fleet"
)

// A fleet event is a transition a fleet reported, written as it is applied: a release whose phase, generation or
// applied split changed, a pool whose observed generation or ready replicas changed, an observation session that
// began. A report that changes nothing writes nothing, so the table grows with what happens and not with the
// heartbeat. It is kept apart from the audit trail (migration 20261118300000).
type fleetEvent struct {
	fleetID, accountID, kind, agentID, environment string
	generation                                     int64
	phase, digest, candidateDigest                 string
	candidatePercent                               int
	message                                        string
}

func recordEvent(ctx context.Context, tx pgx.Tx, e fleetEvent) error {
	var account, agent, env any
	if e.accountID != "" {
		account = e.accountID
	}
	if e.agentID != "" {
		agent = e.agentID
	}
	if e.environment != "" {
		env = e.environment
	}
	_, err := tx.Exec(ctx, `INSERT INTO fleet_events (fleet_id, account_id, kind, agent_id, environment, generation, phase, digest, candidate_digest, candidate_percent, message)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
		e.fleetID, account, e.kind, agent, env, e.generation, e.phase, e.digest, e.candidateDigest, e.candidatePercent, e.message)
	if err != nil {
		return fmt.Errorf("record a fleet event: %w", err)
	}
	return nil
}

// observation is what a fleet last reported about one release.
type observation struct {
	found            bool
	generation       int64
	phase, digest    string
	candidateDigest  string
	candidatePercent int
	// revision and candidateRevision are the effective revisions the fleet reported it stored (ADR 0049).
	revision, candidateRevision string
}

func previousObservation(ctx context.Context, tx pgx.Tx, accountID, agentID, envID, fleetID string) (observation, error) {
	o := observation{found: true}
	err := tx.QueryRow(ctx, `SELECT observed_generation, phase, COALESCE(observed_release_digest, ''), observed_candidate_digest, observed_candidate_percent,
			observed_effective_revision, observed_candidate_effective_revision
		FROM agent_rollout_observations WHERE account_id = $1 AND agent_id = $2 AND environment_id = $3 AND fleet_id = $4`,
		accountID, agentID, envID, fleetID).Scan(&o.generation, &o.phase, &o.digest, &o.candidateDigest, &o.candidatePercent, &o.revision, &o.candidateRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		return observation{}, nil
	}
	if err != nil {
		return observation{}, fmt.Errorf("read the previous observation: %w", err)
	}
	return o, nil
}

// changedBy says whether a report is a transition of what was observed before it: new, or a different phase,
// generation, digest, applied split or stored revision. A report of an older generation was not applied and is not one.
func (o observation) changedBy(r fleet.StatusReport) bool {
	if !o.found {
		return true
	}
	if r.Generation < o.generation {
		return false
	}
	return r.Generation != o.generation || r.Phase != o.phase || r.Digest != o.digest ||
		r.CandidateDigest != o.candidateDigest || r.CandidatePercent != o.candidatePercent ||
		r.EffectiveRevision != o.revision || r.CandidateEffectiveRevision != o.candidateRevision
}
