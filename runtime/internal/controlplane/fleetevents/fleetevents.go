// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package fleetevents reads what happened on the fleets that serve an account: the transitions of its releases that
// the fleets reported (a release applied, ready, degraded, a split applied or not). It is not the audit trail, which
// is the decisions of people and is kept as long as compliance requires: these are made by machines, are many, and
// are pruned after a few weeks. An account sees only the events about its own releases; the events about a fleet
// itself (a pool, a connection) are for the platform's administrators and are read through the fleets service.
package fleetevents

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

// Event is one transition a fleet reported.
type Event struct {
	ID               int64
	FleetID          string
	Kind             string
	AgentID          string
	Environment      string
	Generation       int64
	Phase            string
	Digest           string
	CandidateDigest  string
	CandidatePercent int
	Message          string
	CreatedAt        time.Time
}

// Filter narrows a listing. Every field is optional.
type Filter struct {
	// AgentID selects the events of one agent, Environment those of one environment.
	AgentID     string
	Environment string
	// Limit is the page size, 1 to 200 (default 50). Before is the id of the last event of the previous page; 0 starts from the newest.
	Limit  int
	Before int64
}

// Service reads the events of an account under row-level security.
type Service struct{ pool *pgxpool.Pool }

// New returns the service over the application role's pool.
func New(pool *pgxpool.Pool) (*Service, error) {
	if pool == nil {
		return nil, errors.New("PostgreSQL pool is required")
	}
	return &Service{pool: pool}, nil
}

// PageSize validates a page request and says how many events one page holds: the limit, 50 when it is not set, at most 200.
func PageSize(limit int, before int64) (int, error) {
	if limit < 0 || before < 0 {
		return 0, core.Errorf(core.ErrInvalid, "the page size and the cursor cannot be negative")
	}
	if limit == 0 {
		limit = 50
	}
	return min(limit, 200), nil
}

// Trim cuts the one event that was read beyond the page and returns the cursor of the next page, which is the id of the
// last event kept, or 0 when this is the last page.
func Trim(out []Event, limit int) ([]Event, int64) {
	if len(out) <= limit {
		return out, 0
	}
	out = out[:limit]
	return out, out[limit-1].ID
}

// validate checks a filter and returns the size of the page it asks for.
func (f Filter) validate() (int, error) {
	limit, err := PageSize(f.Limit, f.Before)
	if err != nil {
		return 0, err
	}
	if f.AgentID != "" && !core.IsUUID(f.AgentID) {
		return 0, core.Errorf(core.ErrInvalid, "the agent must be an agent id")
	}
	switch f.Environment {
	case "", "dev", "stg", "prod":
	default:
		return 0, core.Errorf(core.ErrInvalid, "the environment is dev, stg or prod")
	}
	return limit, nil
}

// List returns one page of the events about the caller's account, newest first, and the cursor of the next page. It needs
// deployments.read, as the rollouts and their history do.
func (s *Service) List(ctx context.Context, actor core.Actor, f Filter) ([]Event, int64, error) {
	limit, err := f.validate()
	if err != nil {
		return nil, 0, err
	}
	var out []Event
	var next int64
	err = core.InTx(ctx, s.pool, actor, core.PermDeploymentsRead, func(ctx context.Context, tx pgx.Tx) error {
		out, next = nil, 0
		rows, err := tx.Query(ctx, `SELECT id, fleet_id::text, kind, COALESCE(agent_id::text, ''), COALESCE(environment, ''), COALESCE(generation, 0), phase, digest,
				candidate_digest, candidate_percent, message, created_at
			FROM fleet_events
			WHERE ($1 = '' OR agent_id = NULLIF($1, '')::uuid) AND ($2 = '' OR environment = $2) AND ($3 = 0 OR id < $3)
			ORDER BY id DESC LIMIT $4`, f.AgentID, f.Environment, f.Before, limit+1)
		if err != nil {
			return fmt.Errorf("list the fleet events: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var e Event
			if err := rows.Scan(&e.ID, &e.FleetID, &e.Kind, &e.AgentID, &e.Environment, &e.Generation, &e.Phase, &e.Digest, &e.CandidateDigest, &e.CandidatePercent, &e.Message, &e.CreatedAt); err != nil {
				return err
			}
			out = append(out, e)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		out, next = Trim(out, limit)
		return nil
	})
	return out, next, err
}
