// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// FleetClass is the class of fleet that serves an environment: production is served by prod fleets,
// development and staging by nonprod fleets.
func FleetClass(environment string) string {
	if environment == "prod" {
		return "prod"
	}
	return "nonprod"
}

// ExpectedFleets returns the active fleets that must serve an environment for an account.
func ExpectedFleets(ctx context.Context, tx pgx.Tx, accountID, environment string) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT f.id::text FROM fleet_account_grants g JOIN fleets f ON f.id = g.fleet_id
		WHERE g.account_id = $1 AND f.status = 'active' AND f.fleet_class = $2 ORDER BY 1`, accountID, FleetClass(environment))
	if err != nil {
		return nil, fmt.Errorf("read the fleets that serve %s: %w", environment, err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("read a fleet: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err() //nolint:wrapcheck // the cursor's own error
}

// rolloutHealth says how the fleets that must serve the rollout stand at its current generation:
// Ready only when every one of them reports Ready with the desired split. A rollout no fleet serves
// has nothing to wait for and is Ready, so that a canary on a control plane with no fleets still
// moves along the steps it declared.
func rolloutHealth(ctx context.Context, tx pgx.Tx, accountID, agentID string, env envRow, cur Active) (Phase, string, error) {
	expected, err := ExpectedFleets(ctx, tx, accountID, env.name)
	if err != nil {
		return "", "", err
	}
	if len(expected) == 0 {
		return PhaseReady, "", nil
	}
	reported, err := readObservations(ctx, tx, agentID, env.id)
	if err != nil {
		return "", "", err
	}
	byFleet := map[string]Observation{}
	for _, o := range reported {
		byFleet[o.FleetID] = o
	}
	rows := make([]Observation, 0, len(expected))
	for _, id := range expected {
		o, ok := byFleet[id]
		if !ok {
			o = Observation{FleetID: id} // has not reported yet: behind
		}
		rows = append(rows, o)
	}
	phase, msg := Aggregate(cur.Generation, cur.Digest, cur.desiredSplit(), rows)
	return phase, msg, nil
}
