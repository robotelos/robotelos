// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package audit reads the audit trail of an account: who changed what, and when. Entries are
// written by the services in the same transaction as the change (core.Audit) and are append-only.
package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

// Event is one entry of the trail.
type Event struct {
	ID           int64
	ActorUserID  string
	Action       string
	ResourceType string
	ResourceID   string
	Detail       json.RawMessage
	TraceID      string
	CreatedAt    time.Time
}

// Filter narrows a listing. Every field is optional.
type Filter struct {
	// AgentID selects what concerns one agent: its own entries and the promotions that name it.
	AgentID      string
	ResourceType string
	ResourceID   string
	// Action is a prefix, for example "promotion." (it is not a pattern).
	Action      string
	ActorUserID string
	// Limit is the page size, 1 to 200 (default 50). Before is the id of the last entry of the
	// previous page; 0 starts from the newest.
	Limit  int
	Before int64
}

// Service reads the trail under row-level security.
type Service struct{ pool *pgxpool.Pool }

// New returns the service over the application role's pool.
func New(pool *pgxpool.Pool) (*Service, error) {
	if pool == nil {
		return nil, errors.New("PostgreSQL pool is required")
	}
	return &Service{pool: pool}, nil
}

const maxText = 128

func checkText(what, v string) error {
	if len(v) > maxText || !utf8.ValidString(v) || strings.ContainsRune(v, 0) {
		return core.Errorf(core.ErrInvalid, "%s is not a valid filter", what)
	}
	return nil
}

// pageSize validates a filter and says how many entries one page holds: the Limit, 50 when it is not set, and at
// most 200.
func pageSize(f Filter) (int, error) {
	for what, v := range map[string]string{"the agent": f.AgentID, "the resource type": f.ResourceType, "the resource": f.ResourceID, "the action": f.Action} {
		if err := checkText(what, v); err != nil {
			return 0, err
		}
	}
	if f.ActorUserID != "" && !core.IsUUID(f.ActorUserID) {
		return 0, core.Errorf(core.ErrInvalid, "the actor must be a user id")
	}
	if f.Limit < 0 || f.Before < 0 {
		return 0, core.Errorf(core.ErrInvalid, "the page size and the cursor cannot be negative")
	}
	limit := f.Limit
	if limit == 0 {
		limit = 50
	}
	return min(limit, 200), nil
}

// trimPage cuts the one entry that was read beyond the page and returns the cursor of the next page, which is
// the id of the last entry kept, or 0 when this is the last page.
func trimPage(out []Event, limit int) ([]Event, int64) {
	if len(out) <= limit {
		return out, 0
	}
	out = out[:limit]
	return out, out[limit-1].ID
}

// List returns one page of the trail, newest first, and the cursor of the next page (0 when this is
// the last). It needs audit.read, and sees only the caller's account.
func (s *Service) List(ctx context.Context, actor core.Actor, f Filter) ([]Event, int64, error) {
	limit, err := pageSize(f)
	if err != nil {
		return nil, 0, err
	}
	var out []Event
	var next int64
	err = core.InTx(ctx, s.pool, actor, core.PermAuditRead, func(ctx context.Context, tx pgx.Tx) error {
		out, next = nil, 0
		rows, err := tx.Query(ctx, `SELECT id, COALESCE(actor_user_id::text, ''), action, resource_type, resource_id, detail::text, COALESCE(trace_id, ''), created_at
			FROM audit_events
			WHERE ($1 = '' OR resource_type = $1)
			  AND ($2 = '' OR resource_id = $2)
			  AND ($3 = '' OR starts_with(action, $3))
			  AND ($4 = '' OR actor_user_id = NULLIF($4, '')::uuid)
			  AND ($5 = '' OR (resource_type = 'agent' AND resource_id = $5) OR detail ->> 'agentId' = $5)
			  AND ($6 = 0 OR id < $6)
			ORDER BY id DESC LIMIT $7`, f.ResourceType, f.ResourceID, f.Action, f.ActorUserID, f.AgentID, f.Before, limit+1)
		if err != nil {
			return fmt.Errorf("list the audit trail: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var e Event
			var detail string
			if err := rows.Scan(&e.ID, &e.ActorUserID, &e.Action, &e.ResourceType, &e.ResourceID, &detail, &e.TraceID, &e.CreatedAt); err != nil {
				return err
			}
			e.Detail = json.RawMessage(detail)
			out = append(out, e)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		out, next = trimPage(out, limit)
		return nil
	})
	return out, next, err
}
