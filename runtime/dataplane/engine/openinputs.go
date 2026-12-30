// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// The input obligations of the steps of a plan (docs/architecture/robotelos-agent/DESIGN-TASK-CONTRACT.md, sections 2 and 3).
// A step whose values the person has not all given is not sent. It has an open INPUT wait of its own, keyed by the step; the
// run stays RUNNING and sleeps, and the person is told what is asked, once.

// reportOpenInput is the Operation that tells the person what the waiting steps ask. It does not start with the prefix of the
// reports that end a run (planningReportRoot): the run goes on.
const reportOpenInput = "r/ask/open"

// openTaskInputs opens one obligation for each step that has an ask, and the report that tells the person, in the decision that
// adopts the plan. Every step that lacks a value waits from then on; the report tells only the first round (rounds.go), and said is
// what that round asks. lives is how long the question of each step stays open; one that is not in it has the usual time. A question that the step had open from an earlier run of the conversation is superseded: a step has one.
func (e *Engine) openTaskInputs(ctx context.Context, tx *sql.Tx, st *runState, asks []taskplanner.Ask, said map[string]any, when taskplanner.When, answer json.RawMessage, usual time.Duration, lives map[string]time.Duration) error {
	byStep := map[string][]taskplanner.Ask{}
	for _, a := range asks {
		if a.Step != "" {
			byStep[a.Step] = append(byStep[a.Step], a)
		}
	}
	steps, rounds := askRounds(asks)
	request := taskplanner.RequestWithAnswers(st.Request.Text, st.Request.Answers)
	// Only the principal that started the run may answer, as for an approval: the run goes on under that principal's
	// authority, and an answer must not steer what is done with it. A run without a principal has no one to name, and its question is
	// answered by nobody (ADR 0050, decision 7).
	responders := respondersOf(st.Request.Origin.Principal)
	for _, step := range steps {
		for i, a := range byStep[step] {
			byStep[step][i].Description = e.fieldDescription(a.Capability, a.Field)
		}
		// With the asks the question keeps what a date in the answer is composed from (dateanswer.go): the zone of the planning, the days
		// the person had named, and the contract, so that the answer can be tried when it is recorded.
		kept := map[string]any{"ask": byStep[step], "zone": when.Zone, "days": namedDays(when, answer, step, byStep[step]), "otherDays": namedPlanDays(when, answer), "round": rounds[step]}
		if def, ok := e.cfg.Catalog.Lookup(byStep[step][0].Capability); ok {
			kept["schema"] = def.InputSchema
		}
		payload, err := json.Marshal(kept)
		if err != nil {
			return fmt.Errorf("engine: encode the asks of %s: %w", step, err)
		}
		// A question of a later round lives one more time for each round before it: round 1 lapses first, so the run cannot lapse in
		// the gap between the last answer of an earlier round and the telling of the next (openNextRound renews it then).
		life := usual * time.Duration(rounds[step])
		if own, ok := lives[step]; ok && (rounds[step] == 1 || own > life) {
			life = own
		}
		id := taskWaitID(st.ID, step)
		if _, err := tx.ExecContext(ctx, `
			UPDATE robotelos_engine_waits SET status = 'CANCELLED', resolution = 'superseded', untold_since = NULL, updated_at = now()
			 WHERE run_id = $1 AND kind = 'INPUT' AND task_key = $2 AND status = 'OPEN' AND wait_id <> $3`,
			st.ID, step, id); err != nil {
			return fmt.Errorf("engine: supersede the open question of %s: %w", step, err)
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at, task_key, version, responders)
			VALUES ($1, $2, $3, $4, 'INPUT', $5, $6, $7, now() + $8 * interval '1 second', $9, 1, $10::text[])
			ON CONFLICT (wait_id) DO NOTHING`,
			id, st.Account, st.Conversation, st.ID, request, string(payload), st.Request.Asked+1, int64(math.Ceil(life.Seconds())), step, responders); err != nil {
			return fmt.Errorf("engine: open the question of %s: %w", step, err)
		}
	}
	// The guesses the first round asks to confirm get a ref in what is said, and their keys go beside the facts (confirmkey.go). said
	// lists the first round's asks in the order of firstRoundAsks.
	confirm := guessRefs{}
	if entries, ok := said["ask"].([]map[string]any); ok {
		confirm.mark(entries, firstRoundAsks(asks), func(a taskplanner.Ask) string { return taskWaitID(st.ID, a.Step) }, nil)
	}
	in, err := reportInputAsking(st, reportOpenInput, narratorFact("plan.needs_input", said), confirm)
	if err != nil {
		return err
	}
	return e.insertOp(ctx, tx, st, op{Key: reportOpenInput, Kind: "capability", Capability: ReportCapability, Input: in})
}

// fieldDescription is what a field of a capability means, in the owner's words; the name of the field when there are none.
func (e *Engine) fieldDescription(capability, field string) string {
	if def, ok := e.cfg.Catalog.Lookup(capability); ok {
		props, _ := def.InputSchema["properties"].(map[string]any)
		if spec, ok := props[field].(map[string]any); ok {
			if text, ok := spec["description"].(string); ok && text != "" {
				return text
			}
		}
	}
	return field
}

// loadOpenInputs reads the steps of the run that wait for input.
func (e *Engine) loadOpenInputs(ctx context.Context, st *runState) error {
	rows, err := e.cfg.DB.QueryContext(ctx, `
		SELECT task_key, status, expires_at, wait_id, untold_since IS NOT NULL FROM robotelos_engine_waits
		 WHERE run_id = $1 AND kind = 'INPUT' AND status IN ('OPEN', 'EXPIRED') AND task_key <> ''`, st.ID)
	if err != nil {
		return fmt.Errorf("engine: read the open questions of %s: %w", st.ID, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var step, status, wait string
		var until time.Time
		var untold bool
		if err := rows.Scan(&step, &status, &until, &wait, &untold); err != nil {
			return fmt.Errorf("engine: scan an open question: %w", err)
		}
		if status == waitExpired {
			st.LapsedInputs++
			continue
		}
		if st.OpenInputs == nil {
			st.OpenInputs, st.InputUntil, st.InputWait, st.InputUntold = map[string]bool{}, map[string]time.Time{}, map[string]string{}, map[string]bool{}
		}
		st.OpenInputs[step], st.InputUntil[step], st.InputWait[step], st.InputUntold[step] = true, until, wait, untold
	}
	return rows.Err()
}

// lapseInputs closes the questions of the run whose time is up. It does not send anything: the next pass sees them lapsed and stops
// the run. It reports whether it changed anything, so that a clock that differs from the database's cannot make it spin.
func (e *Engine) lapseInputs(ctx context.Context, st *runState) (bool, error) {
	changed := false
	err := e.decide(ctx, st, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			UPDATE robotelos_engine_waits SET status = 'EXPIRED', resolution = 'lapsed', untold_since = NULL, updated_at = now()
			 WHERE run_id = $1 AND kind = 'INPUT' AND task_key <> '' AND status = 'OPEN' AND expires_at <= now()`, st.ID)
		if err != nil {
			return fmt.Errorf("engine: lapse the questions of %s: %w", st.ID, err)
		}
		n, _ := res.RowsAffected()
		changed = n > 0
		return nil
	})
	if err == nil && changed {
		e.tel.wait(ctx, "input", "expired")
	}
	return changed, err
}

// taskWaitID is derived from the run and the step, so that a decision taken twice opens one question.
func taskWaitID(runID, step string) string {
	sum := sha256.Sum256([]byte(runID + "/input/" + step))
	return "wait_" + hex.EncodeToString(sum[:12])
}
