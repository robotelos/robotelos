// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
)

// Several goals in one conversation (docs/architecture/robotelos-agent/DESIGN-MULTI-GOAL.md, layer 1). A conversation can hold several runs at
// the same time, each for its own goal. What the person says about "the work" is about one of them: the wish names the run, or there
// is only one candidate, or the wish is ambiguous and nothing is recorded (ErrAmbiguous: the caller asks the person which).

// ErrAmbiguous is returned when a wish is about work and the conversation has several pieces of work it could be about, and the wish does not
// name one.
var ErrAmbiguous = errors.New("engine: the wish could be about several pieces of work, and names none")

// ErrNoSuchWork is returned when a wish names a run that is not open work of the conversation.
var ErrNoSuchWork = errors.New("engine: the named work is not open in this conversation")

// WorkItem is a piece of work the person can talk about: a run that is going on (or waits for a person) and has not ended.
type WorkItem struct {
	RunID string
	// Ref is a short label that stays with the run for as long as the conversation lasts: g1 is the first run of the conversation, g2 the
	// second, and a ref is never given to another run. It is shown to the interpreter, never to the person.
	Ref       string
	Objective string // the goal's own words once there is a goal, the person's otherwise
	// Status is ACTIVE, FINISHING (the goal is achieved and the run is telling the person), SUSPENDED (the person asked the work to wait), PLANNING (no goal yet) or PAUSED (the run waits for a person to
	// decide: an outcome that is not known).
	Status string
	// Planned says whether the run has a plan: only then its plan can be revised.
	Planned bool
}

// OpenWorkItems lists the work of the conversation that has not ended, oldest first. It connects as the application role, bound to the
// account by row level security.
func OpenWorkItems(ctx context.Context, db *sql.DB, account, conversation string) ([]WorkItem, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("engine: begin the read of the work items: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, account); err != nil {
		return nil, fmt.Errorf("engine: set account: %w", err)
	}
	items, err := openWorkItems(ctx, tx, conversation)
	out := items[:0]
	for _, it := range items {
		if it.Status != "FINISHING" {
			out = append(out, it)
		}
	}
	return out, err
}

// openWorkItems numbers every run of the conversation, ended or not, so that a ref is stable and is never reused, and keeps those that are
// open.
func openWorkItems(ctx context.Context, tx *sql.Tx, conversation string) ([]WorkItem, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT n.run_id, n.rank, n.status, n.request, coalesce(g.objective, ''), coalesce(g.status, ''), n.planned
		  FROM (SELECT run_id, goal_id, status, request::text AS request, plan IS NOT NULL AS planned, row_number() OVER (ORDER BY created_at, run_id) AS rank
		          FROM robotelos_engine_runs WHERE conversation_id = $1) n
		  LEFT JOIN robotelos_goals g ON g.goal_id = n.goal_id
		 WHERE n.status IN ('RUNNING', 'PAUSED')
		   AND (g.goal_id IS NULL OR g.status IN ('PROPOSED', 'ACTIVE', 'BLOCKED', 'SUSPENDED', 'ACHIEVED'))
		   AND NOT EXISTS (SELECT 1 FROM robotelos_engine_commands c WHERE c.run_id = n.run_id AND c.kind = 'ABANDON')
		 ORDER BY n.rank`, conversation)
	if err != nil {
		return nil, fmt.Errorf("engine: read the work items of %s: %w", conversation, err)
	}
	defer func() { _ = rows.Close() }()
	var out []WorkItem
	for rows.Next() {
		var w WorkItem
		var rank int
		var runStatus RunStatus
		var request, objective, goalStatus string
		var planned bool
		if err := rows.Scan(&w.RunID, &rank, &runStatus, &request, &objective, &goalStatus, &planned); err != nil {
			return nil, fmt.Errorf("engine: scan a work item: %w", err)
		}
		w.Ref = "g" + strconv.Itoa(rank)
		w.Planned = planned
		w.Objective = objective
		if w.Objective == "" {
			w.Objective = objectiveOf([]byte(request))
		}
		switch {
		case runStatus == runPaused:
			w.Status = "PAUSED"
		case goalStatus == "":
			w.Status = "PLANNING"
		case goalStatus == "SUSPENDED":
			w.Status = "SUSPENDED"
		case goalStatus == "ACHIEVED":
			w.Status = "FINISHING"
		default:
			w.Status = "ACTIVE"
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// resolveWork picks the run a wish is about: the named one if it is open work of the conversation and passes the filter, the only one
// that passes the filter if none is named, ErrAmbiguous if several do, and none (sql.ErrNoRows) if there is none. The filter says which
// items the wish can be about (a stop: all; "wait": the active ones; "go on": the suspended ones).
func resolveWork(ctx context.Context, tx *sql.Tx, conversation, named string, allowed func(WorkItem) bool) (WorkItem, error) {
	items, err := openWorkItems(ctx, tx, conversation)
	if err != nil {
		return WorkItem{}, err
	}
	var candidates, finishing []WorkItem
	for _, it := range items {
		if !allowed(it) || it.Status == "PAUSED" {
			continue
		}
		if it.Status == "FINISHING" {
			finishing = append(finishing, it)
			continue
		}
		candidates = append(candidates, it)
	}
	// Work that is only telling the person that it is done is what a wish is about when nothing else is going on: it is then told that it
	// is too late.
	if len(candidates) == 0 {
		candidates = finishing
	}
	if named != "" {
		candidates = append(candidates, finishing...)
		for _, it := range candidates {
			if it.RunID == named {
				return it, nil
			}
		}
		return WorkItem{}, ErrNoSuchWork
	}
	switch len(candidates) {
	case 0:
		return WorkItem{}, sql.ErrNoRows
	case 1:
		return candidates[0], nil
	default:
		return WorkItem{}, ErrAmbiguous
	}
}
