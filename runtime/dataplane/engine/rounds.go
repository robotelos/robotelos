// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// The questions of a plan are asked in rounds of at most taskplanner.MaxQuestions values (issue 37). Every step that lacks a value waits
// from the moment the plan is adopted, so that no such step is sent; the rounds only say when the person is told. A round holds whole
// steps, in plan order, as long as the number of values stays at or under the limit; a step with more values than that is a round of
// its own. A step that is a handoff is in no round: its question is opened and told when the tree reaches it (handoff.go). The round of a
// question is kept in its payload under "round"; a question without one is in round 1.

// inputTTL is how long a question waits for its answer where nothing says how long the answer is of use, within the limit of the agent.
func (e *Engine) inputTTL(ctx context.Context, st *runState) (time.Duration, error) {
	limit, err := e.questionLimit(ctx, st)
	if err != nil {
		return 0, err
	}
	if e.cfg.InputTTL > 0 {
		return min(e.cfg.InputTTL, limit), nil
	}
	return min(DefaultInputTTL, limit), nil
}

// askRounds numbers the rounds of the steps that ask, from 1, in the order the asks list them (the order of the plan).
func askRounds(asks []taskplanner.Ask) (order []string, round map[string]int) {
	count := map[string]int{}
	for _, a := range asks {
		if a.Step == "" {
			continue
		}
		if _, seen := count[a.Step]; !seen {
			order = append(order, a.Step)
		}
		count[a.Step]++
	}
	round = map[string]int{}
	n, size := 1, 0
	for _, step := range order {
		if size > 0 && size+count[step] > taskplanner.MaxQuestions {
			n, size = n+1, 0
		}
		round[step] = n
		size += count[step]
	}
	return order, round
}

// firstRoundAsks are the asks the person is told when the plan is adopted.
func firstRoundAsks(asks []taskplanner.Ask) []taskplanner.Ask {
	_, round := askRounds(asks)
	var out []taskplanner.Ask
	for _, a := range asks {
		if a.Step != "" && round[a.Step] == 1 {
			out = append(out, a)
		}
	}
	return out
}

// reportRound is the Operation that tells the person what a later round asks.
func reportRound(n int) string { return reportOpenInput + "/" + strconv.Itoa(n) }

// openNextRound tells the person what the next round asks, when every question of the earlier rounds is answered, and renews the
// time of that round's questions: they were opened with the plan and may have used it up. It is one decision, so that a pass that is
// taken twice reports once and renews once; the report is written once per round, and the renewal only with it. It reports whether it
// decided anything.
func (e *Engine) openNextRound(ctx context.Context, st *runState) (bool, error) {
	rows, err := e.cfg.DB.QueryContext(ctx, `
		SELECT coalesce((payload::jsonb->>'round')::int, 1), wait_id, payload::text FROM robotelos_engine_waits
		 WHERE run_id = $1 AND kind = 'INPUT' AND task_key <> '' AND status = 'OPEN' AND payload::jsonb->>'handoff' IS NULL
		 ORDER BY 1, task_key`, st.ID)
	if err != nil {
		return false, fmt.Errorf("engine: read the rounds of %s: %w", st.ID, err)
	}
	defer func() { _ = rows.Close() }()
	next := 0
	var entries []map[string]any
	var kept []KeptField
	confirm := guessRefs{} // the refs of the guesses the round asks to confirm, beside the facts
	for rows.Next() {
		var round int
		var id, payload string
		if err := rows.Scan(&round, &id, &payload); err != nil {
			return false, fmt.Errorf("engine: scan a round: %w", err)
		}
		if next == 0 {
			next = round
		}
		if round != next {
			break
		}
		o := Obligation{ID: id}
		if err := o.readPayload(payload); err != nil {
			return false, err
		}
		asked := reaskEntries(o.Asks, nil)
		confirm.mark(asked, o.Asks, func(taskplanner.Ask) string { return id }, nil)
		entries = append(entries, asked...)
		kept = append(kept, o.Kept()...)
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	if err := rows.Close(); err != nil {
		return false, fmt.Errorf("engine: close the read of the rounds of %s: %w", st.ID, err)
	}
	key := reportRound(next)
	if next <= 1 || len(entries) == 0 {
		return false, nil // the first round was told with the plan
	}
	if _, told := st.Ops[key]; told {
		return false, nil
	}
	in, err := reportInputAsking(st, key, narratorFact("plan.needs_input", needsInputData(entries, kept)), confirm)
	if err != nil {
		return false, err
	}
	usual, err := e.inputTTL(ctx, st)
	if err != nil {
		return false, err
	}
	err = e.decide(ctx, st, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `
			UPDATE robotelos_engine_waits SET expires_at = greatest(expires_at, now() + $3 * interval '1 second'), updated_at = now()
			 WHERE run_id = $1 AND kind = 'INPUT' AND task_key <> '' AND status = 'OPEN' AND coalesce((payload::jsonb->>'round')::int, 1) = $2`,
			st.ID, next, int64(usual/time.Second)); err != nil {
			return fmt.Errorf("engine: renew the questions of round %d: %w", next, err)
		}
		return e.insertOp(ctx, tx, st, op{Key: key, Kind: "capability", Capability: ReportCapability, Input: in})
	})
	return err == nil, err
}
