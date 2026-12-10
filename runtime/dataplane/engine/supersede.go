// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/steps"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// errSupersedeUnknown says that a step cannot be given its key yet: a step of a capability that supersedes this one, for a resource that the
// step made earlier, has an outcome that is not known. The key is not released, and the old key would make the provider answer with the old
// booking as if it were the new one, so the step is not sent (design-superseding-capabilities.md, 3.2).
var errSupersedeUnknown = errors.New("engine: a step that supersedes this one has an outcome that is not known")

// releasedKey is what is added to the key of a capability step (idemKeyFor) when an earlier step with the same name and input made a
// resource that a step of a superseding capability, done since, ended: "" for none, otherwise "/<n>" with n the number of distinct resources
// released. It reads the ledger of the conversation's lineage (the segments of a rollover share one root, runState.Lineage; a row without
// a root counts as its own conversation), across runs, in the transaction of the decision that makes the Operation, and only rows of the
// run's account.
//
// A superseding step that is not done and not refused (AUTHORIZED, DISPATCHING, UNKNOWN) for a resource that is not released yet gives
// errSupersedeUnknown: the caller stops the run as for any outcome that is not known.
func (e *Engine) releasedKey(ctx context.Context, tx *sql.Tx, st *runState, o op) (string, error) {
	supers := taskplanner.Superseders(e.cfg.Catalog, o.Capability)
	declares := false
	if d, ok := e.cfg.Catalog.Lookup(o.Capability); ok {
		declares = len(d.Supersedes) > 0
	}
	if len(supers) == 0 && !declares {
		return "", nil
	}
	// A step that supersedes and a step that is superseded are decided one after the other in a conversation: the cancel that committed is
	// seen by the rebooking, or the rebooking is keyed before the cancel exists. The lock ends with the transaction. The run row is locked
	// first by commit, so two runs cannot wait for each other. The lock is the lineage's, so it holds across a rollover.
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "supersede/"+st.Account+"/"+st.lineage()); err != nil {
		return "", fmt.Errorf("lock the conversation: %w", err)
	}
	if len(supers) == 0 {
		return "", nil
	}
	// field[capability] is the input field of the superseding capability that names the resource, and the output field of o.Capability.
	field := map[string]string{}
	for _, s := range supers {
		for _, d := range s.Supersedes {
			if d.Capability == o.Capability {
				field[s.ID] = d.Field
			}
		}
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT o.created_at, o.result::text
		FROM robotelos_engine_operations o JOIN robotelos_engine_runs r ON r.run_id = o.run_id
		WHERE COALESCE(r.lineage_root, r.conversation_id) = $1 AND r.account_id = $2 AND o.account_id = $2
		  AND o.op_key = $3 AND o.requested_digest = $4 AND o.capability = $5 AND o.state = 'SUCCEEDED' AND o.run_id <> $6
		ORDER BY o.created_at, o.run_id`, st.lineage(), st.Account, o.Key, o.Digest, o.Capability, st.ID)
	if err != nil {
		return "", fmt.Errorf("read the earlier steps: %w", err)
	}
	type earlier struct {
		created time.Time
		result  json.RawMessage
	}
	var before []earlier
	for rows.Next() {
		var b earlier
		var result sql.NullString
		if err := rows.Scan(&b.created, &result); err != nil {
			_ = rows.Close()
			return "", fmt.Errorf("read the earlier steps: %w", err)
		}
		b.result = json.RawMessage(result.String)
		before = append(before, b)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return "", fmt.Errorf("read the earlier steps: %w", err)
	}
	_ = rows.Close()
	if len(before) == 0 {
		return "", nil
	}
	// The steps of the superseding capabilities in this conversation, with the resource each names.
	type superseding struct {
		created                     time.Time
		capability, state, resource string
		attempt                     int
	}
	rows, err = tx.QueryContext(ctx, `
		SELECT o.created_at, o.capability, o.state, o.attempt, o.input::text
		FROM robotelos_engine_operations o JOIN robotelos_engine_runs r ON r.run_id = o.run_id
		WHERE COALESCE(r.lineage_root, r.conversation_id) = $1 AND r.account_id = $2 AND o.account_id = $2 AND o.kind = 'capability' AND o.capability = ANY($3)`,
		st.lineage(), st.Account, supersederIDs(supers))
	if err != nil {
		return "", fmt.Errorf("read the superseding steps: %w", err)
	}
	var after []superseding
	for rows.Next() {
		var s superseding
		var input string
		if err := rows.Scan(&s.created, &s.capability, &s.state, &s.attempt, &input); err != nil {
			_ = rows.Close()
			return "", fmt.Errorf("read the superseding steps: %w", err)
		}
		s.resource = stringField(json.RawMessage(input), field[s.capability])
		after = append(after, s)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return "", fmt.Errorf("read the superseding steps: %w", err)
	}
	_ = rows.Close()

	released, open := map[string]bool{}, map[string]bool{}
	for _, b := range before {
		for _, s := range after {
			if s.resource == "" || !s.created.After(b.created) {
				continue
			}
			id := stringField(b.result, field[s.capability])
			if id == "" || id != s.resource {
				continue
			}
			switch steps.OpState(s.state) {
			case steps.StateSucceeded:
				released[id] = true
			case steps.StateAuthorized, steps.StateDispatching, steps.StateUnknown:
				open[id] = true
			case steps.StateFailed:
				// A FAILED row may be a refusal with evidence (outcome_code NOT_APPLIED) or a plain failure; this check does not
				// read the code, so it keeps the safe reading. It blocks, as an outcome that is not known does, until a person looks.
				open[id] = true
			case steps.StateCancelled:
				// Cancelled before it was ever sent (attempt 0): it did nothing, it neither blocks nor releases. Sent, it may have
				// taken effect.
				if s.attempt > 0 {
					open[id] = true
				}
			default:
				return "", fmt.Errorf("a superseding step is in the state %q, which the release rule does not know", s.state)
			}
		}
	}
	for id := range open {
		if !released[id] {
			return "", errSupersedeUnknown
		}
	}
	if len(released) == 0 {
		return "", nil
	}
	return "/" + strconv.Itoa(len(released)), nil
}

func supersederIDs(defs []taskplanner.CapabilityDef) []string {
	ids := make([]string, 0, len(defs))
	for _, d := range defs {
		ids = append(ids, d.ID)
	}
	return ids
}

// stringField reads one string field of a JSON object; "" when it is missing or not a string.
func stringField(raw json.RawMessage, name string) string {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return ""
	}
	var s string
	if json.Unmarshal(m[name], &s) != nil {
		return ""
	}
	return s
}
