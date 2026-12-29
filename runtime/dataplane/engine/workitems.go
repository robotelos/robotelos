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
	// Status is ACTIVE, FINISHING (the goal is achieved and the run is telling the person), SUSPENDED (the person asked the work to wait), PLANNING (no goal yet) or PAUSED (the run stopped by itself,
	// after a refusal or an outcome that is not known, and its goal is not achieved: it can only be dropped, see abandonable).
	Status string
	// Planned says whether the run has a plan: only then its plan can be revised.
	Planned bool
	// Revisable says that a PAUSED run stopped for a business reason a revised plan could take up (robotelos/robotelos#293): the person
	// who started it can change its plan, which takes it up again.
	Revisable bool
}

// Amendable is the filter of a change of the plan the person asks for (REPLAN): work that goes on, or that stopped revisable, and has a
// plan. The interpreter's candidates (goalagent) use the same filter, so the engine and the agent agree on which work a change is about.
func (w WorkItem) Amendable() bool {
	return (w.Status == "ACTIVE" || w.Status == "PAUSED" && w.Revisable) && w.Planned
}

// OpenWorkItems lists the work that has not ended and that a person's words in the conversation can be about, oldest first: the work of
// the conversation and, for an owner, the owner's work in every other conversation (ADR 0065). It connects as the application role,
// bound to the account by row level security.
func OpenWorkItems(ctx context.Context, db *sql.DB, account, conversation string, owner Owner) ([]WorkItem, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("engine: begin the read of the work items: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, account); err != nil {
		return nil, fmt.Errorf("engine: set account: %w", err)
	}
	items, err := openWorkItems(ctx, tx, scope{account: account, conversation: conversation, owner: owner})
	out := items[:0]
	for _, it := range items {
		if it.Status != "FINISHING" {
			out = append(out, it)
		}
	}
	return out, err
}

// openWorkItems numbers every run of the scope, ended or not, oldest first, and keeps those that are open. A ref names one run as long
// as the scope stays the same: a person who joins or leaves the conversation, or old work that gets its owner (FillOwners), changes
// which runs are numbered. Every read of one turn numbers the same way, and a ref is resolved within the turn that read it.
func openWorkItems(ctx context.Context, tx *sql.Tx, s scope) ([]WorkItem, error) {
	in, args := s.runs("r", 1)
	rows, err := tx.QueryContext(ctx, `
		SELECT n.run_id, n.rank, n.status, n.request, coalesce(g.objective, ''), coalesce(g.status, ''), n.planned, n.revisable
		  FROM (SELECT run_id, goal_id, status, request::text AS request, plan IS NOT NULL AS planned, revisable, `+leftBehind("r")+` AS left_behind, row_number() OVER (ORDER BY created_at, run_id) AS rank
		          FROM robotelos_engine_runs r WHERE `+in+`) n
		  LEFT JOIN robotelos_goals g ON g.goal_id = n.goal_id
		 WHERE n.status IN ('RUNNING', 'PAUSED') AND NOT n.left_behind
		   AND (g.goal_id IS NULL OR g.status IN ('PROPOSED', 'ACTIVE', 'BLOCKED', 'SUSPENDED', 'ACHIEVED'))
		   AND NOT EXISTS (SELECT 1 FROM robotelos_engine_commands c WHERE c.run_id = n.run_id AND c.kind = 'ABANDON')
		 ORDER BY n.rank`, args...)
	if err != nil {
		return nil, fmt.Errorf("engine: read the work items of %s: %w", s.conversation, err)
	}
	defer func() { _ = rows.Close() }()
	var out []WorkItem
	for rows.Next() {
		var w WorkItem
		var rank int
		var runStatus RunStatus
		var request, objective, goalStatus string
		var planned bool
		if err := rows.Scan(&w.RunID, &rank, &runStatus, &request, &objective, &goalStatus, &planned, &w.Revisable); err != nil {
			return nil, fmt.Errorf("engine: scan a work item: %w", err)
		}
		w.Ref = "g" + strconv.Itoa(rank)
		w.Planned = planned
		w.Revisable = w.Revisable && runStatus == runPaused
		w.Objective = objective
		if w.Objective == "" {
			w.Objective = objectiveOf([]byte(request))
		}
		var open bool
		if w.Status, open = itemStatus(runStatus, goalStatus); open {
			out = append(out, w)
		}
	}
	return out, rows.Err()
}

// itemStatus is the status of a work item from the status of its run and of its goal, and whether the item is open work at all. A run
// that paused after its goal was achieved (its report could not be posted) is not: there is nothing left to stop, and the person is never
// offered it.
func itemStatus(run RunStatus, goal string) (status string, open bool) {
	switch {
	case run == runPaused && goal == "ACHIEVED":
		return "", false
	case run == runPaused:
		return "PAUSED", true
	case goal == "":
		return "PLANNING", true
	case goal == "SUSPENDED":
		return "SUSPENDED", true
	case goal == "ACHIEVED":
		return "FINISHING", true
	}
	return "ACTIVE", true
}

// The filters of the wishes about work. A stop is about every PAUSED run: the person who started it can always drop it. A change of the
// plan is also about a run that stopped revisable (WorkItem.Amendable), which takes it up again (robotelos/robotelos#293). No other wish
// is about PAUSED work.

// abandonable is the filter of a stop: every piece of open work, PAUSED work too.
func abandonable(WorkItem) bool { return true }

// replannable is the filter of a change of values (CHANGE): work that goes on and has a plan. A revisable paused run is not: its values
// are changed by a change of its plan (WorkItem.Amendable).
func replannable(w WorkItem) bool { return w.Status == "ACTIVE" && w.Planned }

// withStatus is the filter of a wait ("ACTIVE") and of a go-on ("SUSPENDED").
func withStatus(status string) func(WorkItem) bool {
	return func(w WorkItem) bool { return w.Status == status }
}

// resolveWork picks the run a wish is about from the open work of the scope (pickWork).
func resolveWork(ctx context.Context, tx *sql.Tx, s scope, named string, allowed func(WorkItem) bool) (WorkItem, error) {
	items, err := openWorkItems(ctx, tx, s)
	if err != nil {
		return WorkItem{}, err
	}
	return pickWork(items, named, allowed)
}

// pickWork picks the run a wish is about: the named one if it is open work and passes the filter, the only one that passes the filter if
// none is named, ErrAmbiguous if several do, and none (sql.ErrNoRows) if there is none. The filter says which items the wish can be about
// (a stop: abandonable; "wait": the active ones; "go on": the suspended ones); of these filters only abandonable lets PAUSED work through.
func pickWork(items []WorkItem, named string, allowed func(WorkItem) bool) (WorkItem, error) {
	var candidates, finishing []WorkItem
	for _, it := range items {
		if !allowed(it) {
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
