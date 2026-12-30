// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// A wish said again (robotelos/robotelos#56). A person who asks for the same thing again in a conversation is asked for their yes as for
// any step that waits for one, and the question says that it was done before. A yes to that question is a yes to doing it once more: the
// step is sent under a key of its own, because under the key of the first the provider would answer with what it made then, and the
// person would be told that something was done that was not. A step that asks nothing is as it was.

// doneBeforeKey is the key of a question's data that says that an earlier run did the same (narrator.DataDoneBefore; the engine keeps its
// own copy, as for the stop reasons).
const doneBeforeKey = "done_before"

// newRequestKey is the key of the wait payload that says that a yes to the question is a new request to the provider, because what the step
// would make was made before, for this person or for another one in the conversation. It is the engine's: nobody is told of what another
// person has (withoutPin).
const newRequestKey = "new_request"

// before says what is there already of what a step would make.
type before struct {
	// mine: the person who started the run has it, which they are told.
	mine bool
	// any: somebody in the conversation has it, so the provider knows the key of the step.
	any bool
}

// doneBefore says whether another run of the conversation's lineage already did what the capability does with this input, and it still
// stands: the step succeeded and kept its promise, and what it made was neither ended by a later step nor undone by the world. hidden are
// the fields of the input that the person is not shown, such as the id of a record that an earlier step of the run made: they differ from
// run to run and do not make it another thing.
func (e *Engine) doneBefore(ctx context.Context, tx *sql.Tx, st *runState, capability string, input json.RawMessage, hidden []string) (before, error) {
	var out before
	def, ok := e.cfg.Catalog.Lookup(capability)
	if !ok || def.Kind != taskplanner.KindAction || def.Ends != nil || st.Conversation == "" {
		return out, nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(input, &fields) != nil || fields == nil {
		return out, nil // no object: there is nothing to compare
	}
	field, value := promiseArgs(def)
	rows, err := tx.QueryContext(ctx, `
		SELECT o.created_at, o.result::text, COALESCE(r.request::jsonb -> 'origin' ->> 'Subject', '') = $3
		  FROM robotelos_engine_operations o
		  JOIN robotelos_engine_runs r ON r.run_id = o.run_id
		  CROSS JOIN (SELECT $6::text AS field, $7::text AS value) d
		 WHERE COALESCE(r.lineage_root, r.conversation_id) = $1 AND r.account_id = $2 AND o.account_id = $2
		   AND o.kind = 'capability' AND o.capability = $4 AND CASE WHEN jsonb_typeof(o.input::jsonb) = 'object' THEN o.input::jsonb - $9::text[] = $5::jsonb - $9::text[] ELSE false END AND starts_with(o.op_key, 'c/')
		   AND o.state = 'SUCCEEDED' AND o.run_id <> $8 AND `+showsPromise,
		st.lineage(), st.Account, st.Request.Origin.Principal, capability, string(input), field, value, st.ID, append([]string{}, hidden...))
	if err != nil {
		return out, fmt.Errorf("engine: read whether %s was done before: %w", capability, pglock.Classify(err))
	}
	defer func() { _ = rows.Close() }()
	var made []madeBefore
	for rows.Next() {
		var m madeBefore
		var result sql.NullString
		if err := rows.Scan(&m.at, &result, &m.mine); err != nil {
			return out, fmt.Errorf("engine: read whether %s was done before: %w", capability, err)
		}
		m.result = json.RawMessage(result.String)
		made = append(made, m)
	}
	if err := rows.Err(); err != nil {
		return out, fmt.Errorf("engine: read whether %s was done before: %w", capability, pglock.Classify(err))
	}
	_ = rows.Close() // the connection of the transaction is needed for the next read
	for _, m := range made {
		gone, err := e.isGone(ctx, tx, st.Account, def, m)
		if err != nil {
			return before{}, err
		}
		if !gone {
			out.any, out.mine = true, out.mine || m.mine
		}
	}
	return out, nil
}

// madeBefore is what an earlier step left behind.
type madeBefore struct {
	at     time.Time
	result json.RawMessage
	mine   bool // the person who started the run has it
}

// isGone says whether what an earlier step of the capability made no longer stands: a later step ended it, or the world undid it.
func (e *Engine) isGone(ctx context.Context, tx *sql.Tx, account string, def taskplanner.CapabilityDef, m madeBefore) (bool, error) {
	if def.Lasting != nil {
		if key, ok := def.Lasting.EffectKey(m.result); ok {
			var undone bool
			if err := tx.QueryRowContext(ctx, `
				SELECT EXISTS (SELECT 1 FROM robotelos_goal_effects WHERE account_id = $1 AND key = $2 AND undone_at IS NOT NULL)`, account, key).Scan(&undone); err != nil {
				return false, fmt.Errorf("engine: read whether an earlier %s was undone: %w", def.ID, pglock.Classify(err))
			}
			if undone {
				return true, nil
			}
		}
	}
	if def.Makes == nil {
		return false, nil
	}
	id, ok := def.Makes.Identifier(m.result)
	source := e.sourceOf(def.ID)
	if !ok || len(e.enders(def.Makes.Type, source)) == 0 {
		return false, nil
	}
	ending, err := e.endingSteps(ctx, tx, account, def.Makes.Type, source, []string{id})
	if err != nil {
		return false, err
	}
	for _, s := range ending {
		if s.done && s.created.After(m.at) {
			return true, nil
		}
	}
	return false, nil
}

// onceMoreKey is what is added to the key of a step (op.KeySuffix) that the person said yes to although the same was made before: the id of
// the question, so that each such yes is one new request to the provider and a retry of it is not. It is empty without that yes, and when the
// yes was given for another step than the one that is sent now.
func onceMoreKey(st *runState, stepKey string) string {
	node := "await:" + stepKey
	a, ok := st.Approvals[node]
	if !ok || !a.NewRequest || a.state() != taskplanner.ApprovalApproved || a.Fingerprint != expectedFingerprint(st, node) {
		return ""
	}
	return "/" + a.ID
}
