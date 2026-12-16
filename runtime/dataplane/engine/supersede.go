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
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/steps"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// errSupersedeUnknown says that a step cannot be given its key yet: a step of a capability that supersedes this one, for a resource that the
// step made earlier, has an outcome that is not known. The key is not released, and the old key would make the provider answer with the old
// booking as if it were the new one, so the step is not sent (design-superseding-capabilities.md, 3.2).
var errSupersedeUnknown = errors.New("engine: a step that supersedes this one has an outcome that is not known")

// supersedeHeld is errSupersedeUnknown with what holds the step back: refused says that every superseding step that holds a resource back is
// FAILED with the provider's evidence that nothing was done (outcome_code NOT_APPLIED). It changes nothing about the hold, which stays
// exactly as for any FAILED step (owner decision, design-cancel-with-approval.md, 3.8); it only lets the person be told that the provider
// refused the cancellation instead of that its outcome is not clear.
type supersedeHeld struct {
	refused bool
}

func (h *supersedeHeld) Error() string { return errSupersedeUnknown.Error() }
func (h *supersedeHeld) Unwrap() error { return errSupersedeUnknown }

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
		created                           time.Time
		capability, state, resource, code string
		attempt                           int
	}
	rows, err = tx.QueryContext(ctx, `
		SELECT o.created_at, o.capability, o.state, o.attempt, o.input::text, COALESCE(o.outcome_code, '')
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
		if err := rows.Scan(&s.created, &s.capability, &s.state, &s.attempt, &input, &s.code); err != nil {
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

	released, held := map[string]bool{}, newHolds()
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
				held.add(id, steps.OpState(s.state), s.code)
			case steps.StateFailed:
				// A FAILED row blocks whether it is a refusal with evidence (outcome_code NOT_APPLIED) or a plain failure (owner
				// decision, design-cancel-with-approval.md, 3.8): nothing is released by itself. The code is carried only so that the
				// person can be told that the provider refused.
				held.add(id, steps.OpState(s.state), s.code)
			case steps.StateCancelled:
				// Cancelled before it was ever sent (attempt 0): it did nothing, it neither blocks nor releases. Sent, it may have
				// taken effect.
				if s.attempt > 0 {
					held.add(id, steps.OpState(s.state), s.code)
				}
			default:
				return "", fmt.Errorf("a superseding step is in the state %q, which the release rule does not know", s.state)
			}
		}
	}
	var holding []string
	for id := range held.open {
		if !released[id] {
			holding = append(holding, id)
		}
	}
	if len(holding) > 0 {
		return "", held.err(holding)
	}
	if len(released) == 0 {
		return "", nil
	}
	return "/" + strconv.Itoa(len(released)), nil
}

// holds collects, by resource id, the superseding steps that hold a resource back. refused[id] stays true while every such step of id is
// FAILED with outcome_code NOT_APPLIED.
type holds struct {
	open, refused map[string]bool
}

func newHolds() holds { return holds{open: map[string]bool{}, refused: map[string]bool{}} }

func (h holds) add(id string, state steps.OpState, code string) {
	evidence := state == steps.StateFailed && code == codeNotApplied
	if !h.open[id] {
		h.open[id], h.refused[id] = true, evidence
		return
	}
	h.refused[id] = h.refused[id] && evidence
}

// err is the error for the held ids: it says refused only when every step that holds any of them is a refusal with evidence.
func (h holds) err(ids []string) error {
	refused := len(ids) > 0
	for _, id := range ids {
		refused = refused && h.refused[id]
	}
	return &supersedeHeld{refused: refused}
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

// cancelRefusedKey is the key of the stop report's data that says a cancellation was refused by the provider with its evidence that it was
// not carried out (narrator.DataCancelRefused; the engine keeps its own copy, as for the stop reasons).
const cancelRefusedKey = "cancel_refused"

// stopHeld stops a run whose step is held back by a superseding step (errSupersedeUnknown). The hold is the same either way. When every step
// that holds it back is a refusal with the provider's evidence (supersedeHeld.refused), the person is told that the provider refused the
// cancellation and that it was not carried out (REFUSED with cancelRefusedKey); otherwise, as before, that its outcome is not known.
// uncertainReason is the reason of the pause in the second case.
func (e *Engine) stopHeld(ctx context.Context, st *runState, key string, err error, uncertainReason string) (bool, error) {
	if h, ok := errors.AsType[*supersedeHeld](err); ok && h.refused && st.Request.Strategy != steps.StrategyReact {
		return e.stopWith(ctx, st, "operation_failed", key+" is held back: a step that supersedes the booking was refused by the provider",
			stopRefused, map[string]any{cancelRefusedKey: true})
	}
	return e.stopUncertainRun(ctx, st, uncertainReason)
}

// ownCancelRefused says whether the run's refusal is of its own cancel: at least one failed step of the plan is of a capability that
// supersedes another and was refused with evidence (NOT_APPLIED), and no failed step of such a capability lacks that evidence.
func (e *Engine) ownCancelRefused(st *runState) bool {
	refused := false
	for _, o := range st.Ops {
		if o.State != steps.StateFailed || o.Kind != "capability" || !strings.HasPrefix(o.Key, "c/") {
			continue
		}
		d, ok := e.cfg.Catalog.Lookup(o.Capability)
		if !ok || len(d.Supersedes) == 0 {
			continue
		}
		if o.OutcomeCode != codeNotApplied {
			return false
		}
		refused = true
	}
	return refused
}
