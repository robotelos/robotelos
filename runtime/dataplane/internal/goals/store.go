// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goals

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// The store functions take the caller's transaction. A Goal never commits on its
// own: it commits together with whatever caused it (the engine's decision), so the
// state, the events and the engine's progress move as one.

// Insert writes a new Goal and its first events.
func Insert(ctx context.Context, tx *sql.Tx, g Goal, events []Event) error {
	criteria, err := json.Marshal(g.Criteria)
	if err != nil {
		return fmt.Errorf("goals: encode criteria: %w", err)
	}
	env, agent, principal := g.Owner.Columns()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO robotelos_goals (goal_id, account_id, conversation_id, objective, criteria, status, revision, definition_revision, created_at, updated_at, follows_goal_id,
		                             owner_environment, owner_agent, owner_principal)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, NULLIF($11, ''), $12, $13, $14)`,
		g.ID, g.AccountID, g.ConversationID, g.Objective, string(criteria), string(g.Status), g.Revision, g.DefinitionRevision, g.CreatedAt, g.UpdatedAt, g.Follows,
		env, agent, principal); err != nil {
		return fmt.Errorf("goals: insert %s: %w", g.ID, err)
	}
	return appendEvents(ctx, tx, g, 0, events)
}

// Save writes the changed Goal and appends its events, if the stored Goal still has
// the revision the change was computed from.
func Save(ctx context.Context, tx *sql.Tx, g Goal, fromRevision int64, events []Event) error {
	criteria, err := json.Marshal(g.Criteria)
	if err != nil {
		return fmt.Errorf("goals: encode the criteria of %s: %w", g.ID, err)
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE robotelos_goals SET status = $3, revision = $4, definition_revision = $5, updated_at = $6, criteria = $7, objective = $8
		WHERE goal_id = $1 AND revision = $2`,
		g.ID, fromRevision, string(g.Status), g.Revision, g.DefinitionRevision, g.UpdatedAt, string(criteria), g.Objective)
	if err != nil {
		return fmt.Errorf("goals: save %s: %w", g.ID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrRevisionChanged
	}
	return appendEvents(ctx, tx, g, fromRevision, events)
}

// appendEvents numbers the events after the revision they follow, so the journal
// has one entry per revision with no gap.
func appendEvents(ctx context.Context, tx *sql.Tx, g Goal, fromRevision int64, events []Event) error {
	for i, e := range events {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO robotelos_goal_events (goal_id, seq, account_id, type, data, created_at) VALUES ($1, $2, $3, $4, $5, $6)`,
			g.ID, fromRevision+int64(i)+1, g.AccountID, e.Type, string(e.Data), g.UpdatedAt); err != nil {
			return fmt.Errorf("goals: append %s to %s: %w", e.Type, g.ID, err)
		}
	}
	return nil
}

// Load reads a Goal. It returns sql.ErrNoRows wrapped when there is none.
func Load(ctx context.Context, q interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}, id string,
) (Goal, error) {
	var g Goal
	var criteria []byte
	var status string
	err := q.QueryRowContext(ctx, `
		SELECT goal_id, account_id, conversation_id, objective, criteria, status, revision, definition_revision, created_at, updated_at, COALESCE(follows_goal_id, '')
		FROM robotelos_goals WHERE goal_id = $1`, id).
		Scan(&g.ID, &g.AccountID, &g.ConversationID, &g.Objective, &criteria, &status, &g.Revision, &g.DefinitionRevision, &g.CreatedAt, &g.UpdatedAt, &g.Follows)
	if errors.Is(err, sql.ErrNoRows) {
		return Goal{}, fmt.Errorf("goals: %s: %w", id, err)
	}
	if err != nil {
		return Goal{}, fmt.Errorf("goals: load %s: %w", id, err)
	}
	g.Status = Status(status)
	if err := json.Unmarshal(criteria, &g.Criteria); err != nil {
		return Goal{}, fmt.Errorf("goals: decode criteria of %s: %w", id, err)
	}
	return g, nil
}
