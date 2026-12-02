// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package fleetstatus reads what the control plane knows about the connection of a fleet and what the fleet reports.
// It is one query for two readers: the platform's administrators (as robotelos_control, across all fleets) and an
// account (as robotelos_app, where row level security leaves only the fleets granted to the account and, of what those
// report, the pools and the account's own releases).
package fleetstatus

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

// ConnectedWithin is how recently a fleet must have been heard from to count as connected.
//
// An idle agent sends a heartbeat on its observation stream every 10 seconds (fleet.Options.HeartbeatEvery), and a
// change is sent at once. The control plane writes the last seen time at most once a second (fleetsync touchEvery).
// Three heartbeat intervals therefore tolerate two lost or late heartbeats (a slow database, a busy stream) before a
// fleet is called disconnected, and still show a real outage within half a minute.
const ConnectedWithin = 30 * time.Second

// Status is what is known about one fleet. The zero value is a fleet that never connected.
type Status struct {
	// Connected is derived: the fleet was last seen within ConnectedWithin. The control plane records no disconnect (a
	// killed agent says nothing), so "connected" is a statement about the age of the last sign of life, not a fact the
	// fleet confirmed.
	Connected bool
	// FirstSeen is when the current observation session began; LastSeen is the last sign of life. Both are zero while
	// the fleet has never connected.
	FirstSeen, LastSeen time.Time
	AgentVersion        string
	// ReleasesByPhase counts the observed releases by the phase the fleet reports. Pools counts the observed pools,
	// PoolsReady those with at least one ready replica, and ReadyReplicas the ready replicas of all of them.
	ReleasesByPhase map[string]int
	Pools           int
	PoolsReady      int
	ReadyReplicas   int
}

// Querier is what a pgx transaction or pool offers.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Read returns the status of each of the fleets, keyed by fleet id. A fleet that never reported has the zero Status.
// What the caller's role may not read is not counted: an account sees the pools and its own releases only.
func Read(ctx context.Context, q Querier, fleetIDs []string) (map[string]Status, error) {
	out := make(map[string]Status, len(fleetIDs))
	for _, id := range fleetIDs {
		out[id] = Status{}
	}
	if len(fleetIDs) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT fleet_id::text, agent_version, first_seen_at, last_seen_at, last_seen_at > now() - $2::interval
		FROM fleet_observation_sessions WHERE fleet_id = ANY($1::uuid[])`, fleetIDs, fmt.Sprintf("%d milliseconds", ConnectedWithin.Milliseconds()))
	if err != nil {
		return nil, fmt.Errorf("read the fleets' sessions: %w", err)
	}
	for rows.Next() {
		var id string
		var s Status
		if err := rows.Scan(&id, &s.AgentVersion, &s.FirstSeen, &s.LastSeen, &s.Connected); err != nil {
			rows.Close()
			return nil, fmt.Errorf("read a fleet's session: %w", err)
		}
		out[id] = s
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the fleets' sessions: %w", err)
	}

	rows, err = q.Query(ctx, `SELECT fleet_id::text, kind, phase, count(*), COALESCE(sum(ready_replicas), 0), count(*) FILTER (WHERE ready_replicas > 0)
		FROM fleet_observed_objects WHERE fleet_id = ANY($1::uuid[]) GROUP BY fleet_id, kind, phase`, fleetIDs)
	if err != nil {
		return nil, fmt.Errorf("read what the fleets observe: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, kind, phase string
		var n, ready, readyObjects int
		if err := rows.Scan(&id, &kind, &phase, &n, &ready, &readyObjects); err != nil {
			return nil, fmt.Errorf("read what a fleet observes: %w", err)
		}
		s := out[id]
		switch kind {
		case "release":
			if s.ReleasesByPhase == nil {
				s.ReleasesByPhase = map[string]int{}
			}
			s.ReleasesByPhase[phase] += n
		case "pool":
			s.Pools += n
			s.PoolsReady += readyObjects
			s.ReadyReplicas += ready
		}
		out[id] = s
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read what the fleets observe: %w", err)
	}
	return out, nil
}

// Service lists the fleets granted to an account, under the account's row level security.
type Service struct{ pool *pgxpool.Pool }

// New returns the service over the application role's pool.
func New(pool *pgxpool.Pool) (*Service, error) {
	if pool == nil {
		return nil, errors.New("PostgreSQL pool is required")
	}
	return &Service{pool: pool}, nil
}

// Fleet is a fleet granted to the account, with its status. It carries nothing about the fleet's credentials or its
// other accounts.
type Fleet struct {
	ID, Name, Class, State string
	Observed               Status
}

// ListForAccount returns the fleets the platform granted to the actor's account, by name. It needs deployments.read,
// as the rollouts and the fleet events do. The grant is checked in the query and again by row level security.
func (s *Service) ListForAccount(ctx context.Context, actor core.Actor) ([]Fleet, error) {
	var out []Fleet
	err := core.InTx(ctx, s.pool, actor, core.PermDeploymentsRead, func(ctx context.Context, tx pgx.Tx) error {
		out = nil
		rows, err := tx.Query(ctx, `SELECT f.id::text, f.name, f.fleet_class, f.status FROM fleets f
			WHERE EXISTS (SELECT 1 FROM fleet_account_grants g WHERE g.fleet_id = f.id AND g.account_id = $1) ORDER BY f.name`, actor.AccountID)
		if err != nil {
			return fmt.Errorf("list the account's fleets: %w", err)
		}
		var ids []string
		for rows.Next() {
			var f Fleet
			if err := rows.Scan(&f.ID, &f.Name, &f.Class, &f.State); err != nil {
				rows.Close()
				return fmt.Errorf("read a fleet: %w", err)
			}
			out = append(out, f)
			ids = append(ids, f.ID)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return fmt.Errorf("list the account's fleets: %w", err)
		}
		observed, err := Read(ctx, tx, ids)
		if err != nil {
			return err
		}
		for i := range out {
			out[i].Observed = observed[out[i].ID]
		}
		return nil
	})
	return out, err
}
