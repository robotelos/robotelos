// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

// Phase is where a deployment stands. The stages are not interchangeable: Accepted means the
// desired state is committed, Distributed that a fleet received it, Applied that the data
// plane verified and activated the exact digest, Ready that a probe passed.
type Phase string

const (
	PhaseAccepted    Phase = "Accepted"
	PhaseProgressing Phase = "Progressing"
	PhaseDistributed Phase = "Distributed"
	PhaseApplied     Phase = "Applied"
	PhaseReady       Phase = "Ready"
	PhaseDegraded    Phase = "Degraded"
)

// Observation is what one fleet reported about one deployment.
type Observation struct {
	FleetID    string
	Generation int64
	Phase      string
	Digest     string
	Message    string
	// CandidateDigest and CandidatePercent are the split the fleet applied; empty and 0 when it
	// serves no candidate.
	CandidateDigest  string
	CandidatePercent int
}

// DesiredSplit is the candidate a rollout wants served next to its stable release, and its share.
// The zero value is no candidate.
type DesiredSplit struct {
	CandidateDigest string
	Percent         int
}

// Status is the desired state next to what the fleets observed.
type Status struct {
	Desired           Active
	DesiredGeneration int64
	Phase             Phase
	Message           string
	Observations      []Observation
}

var phaseRank = map[string]int{"Distributed": 1, "Applied": 2, "Ready": 3}

// Aggregate combines the observations of every reporting fleet into one phase. A fleet that
// reports an older generation makes the deployment Progressing; a fleet that reports the
// desired generation with another digest, or Degraded or Blocked, makes it Degraded; the
// rest take the least advanced phase. Readiness is never inferred from delivery.
func Aggregate(desiredGeneration int64, desiredDigest string, want DesiredSplit, rows []Observation) (Phase, string) {
	if len(rows) == 0 {
		return PhaseAccepted, "no fleet has reported yet"
	}
	behind := false
	least := 99
	for _, r := range rows {
		if r.Generation < desiredGeneration {
			behind = true
			continue
		}
		if r.Phase == "Degraded" || r.Phase == "Blocked" {
			return PhaseDegraded, fmt.Sprintf("a fleet reports %s: %s", r.Phase, r.Message)
		}
		if r.Generation == desiredGeneration && r.Digest != desiredDigest {
			return PhaseDegraded, "a fleet reports a different release digest than the desired one"
		}
		if rank := phaseRank[r.Phase]; r.Generation == desiredGeneration && rank >= phaseRank["Applied"] &&
			(r.CandidateDigest != want.CandidateDigest || r.CandidatePercent != want.Percent) {
			return PhaseDegraded, "a fleet applied another split than the desired one"
		}
		if rank, ok := phaseRank[r.Phase]; ok && rank < least {
			least = rank
		}
	}
	if behind {
		return PhaseProgressing, "a fleet has not reached the desired generation yet"
	}
	for phase, rank := range phaseRank {
		if rank == least {
			return Phase(phase), ""
		}
	}
	return PhaseProgressing, "waiting for fleets"
}

// Status returns the desired state of an agent in an environment and its observed phase.
func (s *Service) Status(ctx context.Context, actor core.Actor, agentID, environment string) (Status, error) {
	var st Status
	err := core.InTx(ctx, s.pool, actor, core.PermDeploymentsRead, func(ctx context.Context, tx pgx.Tx) error {
		env, err := loadEnv(ctx, tx, environment)
		if err != nil {
			return err
		}
		cur, ok, err := currentActive(ctx, tx, agentID, env.id)
		if err != nil {
			return fmt.Errorf("read active version: %w", err)
		}
		if !ok {
			return core.Errorf(core.ErrNotFound, "nothing is deployed to %s", environment)
		}
		st.Desired, st.DesiredGeneration = cur, cur.Generation
		st.Observations, err = readObservations(ctx, tx, agentID, env.id)
		if err != nil {
			return err
		}
		st.Phase, st.Message = Aggregate(cur.Generation, cur.Digest, cur.desiredSplit(), st.Observations)
		if cur.State == "REVOKED" && st.Phase == PhaseAccepted {
			st.Message = "revoked; no fleet has confirmed yet"
		}
		return nil
	})
	return st, err
}

// readObservations returns what each fleet reported for an agent in an environment.
func readObservations(ctx context.Context, tx pgx.Tx, agentID, envID string) ([]Observation, error) {
	rows, err := tx.Query(ctx, `SELECT fleet_id::text, observed_generation, phase, COALESCE(observed_release_digest, ''), message, observed_candidate_digest, observed_candidate_percent
		FROM agent_rollout_observations WHERE agent_id = $1 AND environment_id = $2 ORDER BY fleet_id`, agentID, envID)
	if err != nil {
		return nil, fmt.Errorf("read observations: %w", err)
	}
	defer rows.Close()
	var out []Observation
	for rows.Next() {
		var o Observation
		if err := rows.Scan(&o.FleetID, &o.Generation, &o.Phase, &o.Digest, &o.Message, &o.CandidateDigest, &o.CandidatePercent); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}
