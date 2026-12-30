// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/robotelos/robotelos/protocol"
)

// What an owner has is told to their clients (ADR 0064). Every change raises the version of the owner's mark (the database does it at the
// commit of the change), and a publisher tells what there is and records the version it told. All of this connects as the engine role.

// GoalPublisher tells the owners' clients about changed goals. The engine calls it from its clock.
type GoalPublisher interface {
	// PublishGoals publishes the goals of one owner who has something new to tell, and reports whether there was one.
	PublishGoals(ctx context.Context) (bool, error)
}

// GoalMark is an owner whose goals changed since they were last told, and the version of the change that is told now.
type GoalMark struct {
	Account string
	Owner   Owner
	Version int64
}

// DueGoalMark is the owner who has waited longest to be told, nil when there is none. An engine that states an environment tells only
// the owners of it. An owner whose last publication failed is left for a while.
func DueGoalMark(ctx context.Context, db *sql.DB, environment string) (*GoalMark, error) {
	m := &GoalMark{}
	err := db.QueryRowContext(ctx, `
		SELECT account_id, environment, agent_id, principal, version FROM robotelos_goal_marks
		 WHERE published < version AND (retry_at IS NULL OR retry_at <= now()) AND ($1 = '' OR environment = $1)
		   -- A change that has just been made may be half of one step (a reading's result, then the timer of the next): it is told once
		   -- nothing more follows, or at the latest after two seconds of changes.
		   AND (touched_at <= clock_timestamp() - interval '100 milliseconds' OR changed_at <= now() - interval '2 seconds')
		 ORDER BY changed_at LIMIT 1`, environment).Scan(&m.Account, &m.Owner.Environment, &m.Owner.Agent, &m.Owner.Principal, &m.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("engine: look for goals to publish: %w", err)
	}
	return m, nil
}

// Published records that the version of the mark was told. A change made since then keeps the owner due.
func (m GoalMark) Published(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `
		UPDATE robotelos_goal_marks SET published = $5, retry_at = NULL, changed_at = CASE WHEN version = $5 THEN changed_at ELSE now() END
		 WHERE account_id = $1 AND environment = $2 AND agent_id = $3 AND principal = $4 AND published < $5`,
		m.Account, m.Owner.Environment, m.Owner.Agent, m.Owner.Principal, m.Version)
	if err != nil {
		return fmt.Errorf("engine: record the published goals: %w", err)
	}
	return nil
}

// Delay leaves the owner alone for a while, after a publication that failed. A change of their goals ends the wait.
func (m GoalMark) Delay(ctx context.Context, db *sql.DB, wait time.Duration) error {
	_, err := db.ExecContext(ctx, `
		UPDATE robotelos_goal_marks SET retry_at = now() + make_interval(secs => $5), changed_at = now()
		 WHERE account_id = $1 AND environment = $2 AND agent_id = $3 AND principal = $4`,
		m.Account, m.Owner.Environment, m.Owner.Agent, m.Owner.Principal, wait.Seconds())
	if err != nil {
		return fmt.Errorf("engine: delay the publication of goals: %w", err)
	}
	return nil
}

// maxGoalTargets bounds the conversations one publication writes to; the latest used are kept.
const maxGoalTargets = 20

// Conversations are the conversations the owner's goals are told in: the primary conversation of the person's assistant, or without one,
// the conversations their goals started in, the latest used first. The caller publishes only into those in which the owner is alone.
func (m GoalMark) Conversations(ctx context.Context, db *sql.DB) ([]string, error) {
	var primary string
	err := db.QueryRowContext(ctx, `
		SELECT conversation_id FROM robotelos_assistant_instances
		 WHERE account_id = $1 AND environment = $2 AND agent_id = $3 AND principal = $4`,
		m.Account, m.Owner.Environment, m.Owner.Agent, m.Owner.Principal).Scan(&primary)
	if err == nil {
		return []string{primary}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("engine: read the primary conversation: %w", err)
	}
	return conversationsOf(ctx, db, `
		SELECT conversation_id FROM (
			SELECT conversation_id, updated_at FROM robotelos_engine_runs
			 WHERE account_id = $1 AND owner_environment = $2 AND owner_agent = $3 AND owner_principal = $4
			 UNION ALL
			SELECT conversation_id, updated_at FROM robotelos_standing_goals
			 WHERE account_id = $1 AND owner_environment = $2 AND owner_agent = $3 AND owner_principal = $4
		) c GROUP BY conversation_id ORDER BY max(updated_at) DESC LIMIT $5`,
		m.Account, m.Owner.Environment, m.Owner.Agent, m.Owner.Principal, maxGoalTargets)
}

// Views are the owner's goals as told in the conversation, with the questions and approvals wherever they are asked.
func (m GoalMark) Views(ctx context.Context, db *sql.DB, conversation string) ([]GoalView, error) {
	asked, err := conversationsOf(ctx, db, `
		SELECT DISTINCT w.conversation_id FROM robotelos_engine_waits w JOIN robotelos_engine_runs r ON r.run_id = w.run_id
		 WHERE r.account_id = $1 AND r.owner_environment = $2 AND r.owner_agent = $3 AND r.owner_principal = $4 AND w.status = 'OPEN'`,
		m.Account, m.Owner.Environment, m.Owner.Agent, m.Owner.Principal)
	if err != nil {
		return nil, err
	}
	views, err := goalViews(ctx, db, m.Account, conversation, m.Owner.Principal, m.Owner, asked, endedStillTold)
	if err != nil {
		return nil, err
	}
	return m.owned(ctx, db, views)
}

// endedStillTold is how long after its end a run is told however many have ended since.
const endedStillTold = time.Hour

// owned keeps the goals that belong to the owner: the views hold every goal of the conversation, also one of another agent or one that
// nobody owns, and none of those is the owner's to show.
func (m GoalMark) owned(ctx context.Context, db *sql.DB, views []GoalView) ([]GoalView, error) {
	ids := make([]string, len(views))
	for i, v := range views {
		ids[i] = v.RunID
		if v.Schedule != nil {
			ids[i] = v.Key
		}
	}
	in, err := json.Marshal(ids)
	if err != nil {
		return nil, fmt.Errorf("engine: encode the goals: %w", err)
	}
	found, err := conversationsOf(ctx, db, `
		SELECT run_id FROM robotelos_engine_runs
		 WHERE account_id = $1 AND owner_environment = $2 AND owner_agent = $3 AND owner_principal = $4 AND run_id IN (SELECT jsonb_array_elements_text($5::jsonb))
		 UNION ALL
		SELECT standing_id FROM robotelos_standing_goals
		 WHERE account_id = $1 AND owner_environment = $2 AND owner_agent = $3 AND owner_principal = $4 AND standing_id IN (SELECT jsonb_array_elements_text($5::jsonb))`,
		m.Account, m.Owner.Environment, m.Owner.Agent, m.Owner.Principal, string(in))
	if err != nil {
		return nil, err
	}
	var out []GoalView
	for i, v := range views {
		if slices.Contains(found, ids[i]) {
			out = append(out, v)
		}
	}
	return out, nil
}

// conversationsOf is the one column of strings that the query returns.
func conversationsOf(ctx context.Context, db *sql.DB, query string, args ...any) ([]string, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("engine: read the owner's conversations: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, fmt.Errorf("engine: read the owner's conversations: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// The kinds of handles besides the kinds of goals.
const handleQuestion = "question"

// Handles gives each key of one kind its handle: the random name under which the owner's clients know it, made at the first use and the
// same ever after.
func (m GoalMark) Handles(ctx context.Context, db *sql.DB, kind string, keys []string) (map[string]string, error) {
	out := map[string]string{}
	if len(keys) == 0 {
		return out, nil
	}
	fresh := make(map[string]string, len(keys))
	prefix := "gl"
	if kind == handleQuestion {
		prefix = "ask"
	}
	for _, k := range keys {
		fresh[k] = protocol.NewID(prefix)
	}
	in, err := json.Marshal(fresh)
	if err != nil {
		return nil, fmt.Errorf("engine: encode the handles: %w", err)
	}
	args := []any{m.Account, m.Owner.Environment, m.Owner.Agent, m.Owner.Principal, kind, string(in)}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO robotelos_goal_handles (account_id, environment, agent_id, principal, kind, internal_key, handle)
		SELECT $1, $2, $3, $4, $5, key, value FROM jsonb_each_text($6::jsonb) ORDER BY key
		ON CONFLICT (account_id, environment, agent_id, principal, kind, internal_key) DO NOTHING`, args...); err != nil {
		return nil, fmt.Errorf("engine: make the handles: %w", err)
	}
	rows, err := db.QueryContext(ctx, `
		SELECT internal_key, handle FROM robotelos_goal_handles
		 WHERE account_id = $1 AND environment = $2 AND agent_id = $3 AND principal = $4 AND kind = $5
		   AND internal_key IN (SELECT jsonb_object_keys($6::jsonb))`, args...)
	if err != nil {
		return nil, fmt.Errorf("engine: read the handles: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var key, handle string
		if err := rows.Scan(&key, &handle); err != nil {
			return nil, fmt.Errorf("engine: read the handles: %w", err)
		}
		out[key] = handle
	}
	return out, rows.Err()
}

// QuestionHandles is Handles for the ids of questions and approvals.
func (m GoalMark) QuestionHandles(ctx context.Context, db *sql.DB, waits []string) (map[string]string, error) {
	return m.Handles(ctx, db, handleQuestion, waits)
}
