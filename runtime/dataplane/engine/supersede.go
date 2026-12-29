// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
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
// resource that a step that ends such things, done since, ended: "" for none, otherwise "/<n>" with n the number of distinct resources
// released. It reads the ledger of the conversation's lineage (the segments of a rollover share one root, runState.Lineage; a row without
// a root counts as its own conversation), across runs, in the transaction of the decision that makes the Operation, and only rows of the
// run's account.
//
// A superseding step that is not done and not refused (AUTHORIZED, DISPATCHING, UNKNOWN) for a resource that is not released yet gives
// errSupersedeUnknown: the caller stops the run as for any outcome that is not known.
func (e *Engine) releasedKey(ctx context.Context, tx *sql.Tx, st *runState, o op) (string, error) {
	def, ok := e.cfg.Catalog.Lookup(o.Capability)
	if !ok || (def.Ends == nil && def.Makes == nil) {
		return "", nil
	}
	source := e.sourceOf(o.Capability)
	if def.Ends == nil && len(e.enders(def.Makes.Type, source)) == 0 {
		return "", nil
	}
	if err := lockEndings(ctx, tx, st.Account); err != nil {
		return "", err
	}
	if def.Ends != nil {
		return "", nil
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
	made := map[string]time.Time{} // when each thing was made first
	var ids []string
	for rows.Next() {
		var created time.Time
		var result sql.NullString
		if err := rows.Scan(&created, &result); err != nil {
			_ = rows.Close()
			return "", fmt.Errorf("read the earlier steps: %w", err)
		}
		id, ok := def.Makes.Identifier(json.RawMessage(result.String))
		if _, known := made[id]; ok && !known {
			made[id] = created
			ids = append(ids, id)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return "", fmt.Errorf("read the earlier steps: %w", err)
	}
	_ = rows.Close()
	if len(ids) == 0 {
		return "", nil
	}
	ending, err := e.endingSteps(ctx, tx, st.Account, def.Makes.Type, source, ids)
	if err != nil {
		return "", err
	}
	released, held := map[string]bool{}, newHolds()
	for _, s := range ending {
		if !s.created.After(made[s.thing]) {
			continue
		}
		done, holding, err := s.effect()
		if err != nil {
			return "", err
		}
		if done {
			released[s.thing] = true
		}
		if holding {
			held.add(s.thing, s.state, s.code)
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

// enders are the capabilities of the source that end things of the type, with the input that each takes the identifier in. One that has no
// provider any more counts too (endedAt): the old key would bring a cancelled booking back.
func (e *Engine) enders(thing, source string) map[string]string {
	out := map[string]string{}
	for _, d := range taskplanner.Enders(e.known(), thing) {
		if at := e.endedAt(d.ID); at == "" || at == source {
			out[d.ID] = d.Ends.Input
		}
	}
	return out
}

// endingStep is a step that ends, or tried to end, the thing with the identifier.
type endingStep struct {
	thing, code string
	state       steps.OpState
	attempt     int
	created     time.Time
	done        bool // it succeeded and did what it promises
	early       bool // it was refused because the booking was not processed yet, which is read as confirmed since
}

// endingSteps are the steps of the account that end one of the things of the type and the source, whichever conversation they are of.
func (e *Engine) endingSteps(ctx context.Context, q querier, account, thing, source string, ids []string) ([]endingStep, error) {
	field := e.enders(thing, source)
	enders := slices.Sorted(maps.Keys(field))
	promised, values := make([]string, len(enders)), make([]string, len(enders))
	// booked and confirmed are how a reading says that the booking is confirmed, for a type whose maker may answer later.
	booked, confirmed := make([]string, len(enders)), make([]string, len(enders))
	var madeField, madeValue string
	if makers := e.makers(thing); len(makers) > 0 {
		def, _ := e.cfg.Catalog.Lookup(makers[0])
		madeField, madeValue = promiseArgs(def)
	} else {
		madeField, madeValue = "", "null"
	}
	for i, id := range enders {
		def, _ := e.known().Lookup(id)
		promised[i], values[i] = promiseArgs(def)
		booked[i], confirmed[i] = madeField, madeValue
	}
	rows, err := q.QueryContext(ctx, `
		SELECT o.created_at, o.capability, o.state, o.attempt, o.input::text, COALESCE(o.outcome_code, ''),
		       COALESCE(o.state = 'SUCCEEDED' AND `+showsPromise+`, false),
		       EXISTS (SELECT 1 FROM robotelos_engine_operations rd
		                WHERE rd.run_id = o.run_id AND rd.account_id = o.account_id AND rd.state = 'SUCCEEDED'
		                  AND starts_with(rd.op_key, o.op_key || '~early') AND rd.result::jsonb -> d.booked = d.confirmed::jsonb)
		FROM robotelos_engine_operations o
		  JOIN unnest($2::text[], $3::text[], $4::text[], $5::text[], $6::text[]) AS d (capability, field, value, booked, confirmed)
		       ON d.capability = o.capability
		WHERE o.account_id = $1 AND o.kind = 'capability'`, account, enders, promised, values, booked, confirmed)
	if err != nil {
		return nil, fmt.Errorf("engine: read the steps that end things: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []endingStep
	for rows.Next() {
		var s endingStep
		var capability, state, input string
		if err := rows.Scan(&s.created, &capability, &state, &s.attempt, &input, &s.code, &s.done, &s.early); err != nil {
			return nil, fmt.Errorf("engine: read the steps that end things: %w", err)
		}
		s.thing, s.state = stringField(json.RawMessage(input), field[capability]), steps.OpState(state)
		if slices.Contains(ids, s.thing) {
			out = append(out, s)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("engine: read the steps that end things: %w", err)
	}
	return out, nil
}

// effect says what the step means for its thing: done, it is ended; holding, it may be. A FAILED step holds whether it is a refusal with
// evidence (outcome_code NOT_APPLIED) or a plain failure (owner decision, design-cancel-with-approval.md, 3.8): nothing is released by itself.
// A step cancelled before it was ever sent (attempt 0) did nothing; sent, it may have taken effect.
func (s endingStep) effect() (done, holding bool, err error) {
	if s.early && !s.done {
		return false, false, nil // the refusal was about the time it was asked, not about the booking (ADR 0061 decision 3)
	}
	switch s.state {
	case steps.StateSucceeded:
		// One that was only taken, and not accepted yet or refused later, holds like one whose outcome is not known.
		return s.done, !s.done, nil
	case steps.StateAuthorized, steps.StateDispatching, steps.StateUnknown, steps.StateFailed:
		return false, true, nil
	case steps.StateCancelled:
		return false, s.attempt > 0, nil
	}
	return false, false, fmt.Errorf("engine: a step that ends a thing is in the state %q, which the rule does not know", s.state)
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
		if !ok || d.Ends == nil {
			continue
		}
		if o.OutcomeCode != codeNotApplied {
			return false
		}
		refused = true
	}
	return refused
}
