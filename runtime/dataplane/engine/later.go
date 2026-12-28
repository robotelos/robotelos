// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/planning/behavior"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// A provider may take a request and answer it later (ADR 0061, robotelos/robotelos#1033, #1034). The call succeeded and the action is not
// done: what was asked for exists, so it is kept as a thing and its provider's reports are waited for, and what depends on the step waits.
// The engine derives a watch from the capability's declaration: it calls the reading once per period, and an event about the booking only
// brings the next reading forward. The reading answers: confirmed, the step is done; anything else but requested, it is refused; no answer
// in time, the run stops and says so. Each reading is an Operation of its own, so the state comes from the ledger alone.

// readSuffix names the readings of a request after the Operation that made it: <step>~read#<cycle>. A step key holds no "~".
const readSuffix = "~read"

// pending is a request that was taken: what reads it, and the promise a reading has to show.
type pending struct {
	watch     taskplanner.Watch
	read      string
	input     json.RawMessage
	confirmed taskplanner.Outcome
}

// The ways a request stands.
const (
	requestOpen      = "open"
	requestConfirmed = "confirmed"
	requestRefused   = "refused"
)

// asked says whether the result says that the request was taken and is not answered yet.
func asked(def taskplanner.CapabilityDef, result json.RawMessage) bool {
	var fields map[string]json.RawMessage
	return def.AnsweredLater != nil && json.Unmarshal(result, &fields) == nil && promiseHolds(def.AnsweredLater.Requested, fields)
}

// made says whether the result shows that there is something to keep: what the capability promises, or a request that was taken.
func made(def taskplanner.CapabilityDef, result json.RawMessage) bool {
	var fields map[string]json.RawMessage
	return def.Outcome == nil || asked(def, result) || json.Unmarshal(result, &fields) == nil && promiseHolds(*def.Outcome, fields)
}

// pendingOf is what has to be read about a request, from the Operation that made it. It waits until the time the capability allows for
// an answer, and no longer than the booking matters.
func (e *Engine) pendingOf(o op) (*pending, bool) {
	def, ok := e.cfg.Catalog.Lookup(o.Capability)
	if !ok || !asked(def, o.Result) || def.Makes == nil || def.Outcome == nil {
		return nil, false
	}
	id, ok := def.Makes.Identifier(o.Result)
	if !ok {
		return nil, false
	}
	input, err := json.Marshal(map[string]string{def.Makes.ID: id})
	if err != nil {
		return nil, false
	}
	later := def.AnsweredLater
	until := o.UpdatedAt.Add(time.Duration(later.WithinSeconds) * time.Second)
	p := &pending{read: later.Read, input: input, confirmed: *def.Outcome, watch: taskplanner.Watch{
		EverySeconds: later.EverySeconds, Field: later.Requested.Field, Op: taskplanner.WatchNE, Value: later.Requested.Value,
	}}
	if def.Lasting != nil {
		zone := e.cfg.Zone
		if zone == "" {
			zone = "UTC"
		}
		if matters, ok := def.Lasting.EffectUntil(o.Input, zone); ok && matters.Before(until) {
			until = matters
		}
		if key, ok := def.Lasting.EffectKey(o.Result); ok {
			p.watch.Keys = []string{key}
		}
	}
	p.watch.Until = until.UTC().Format(time.RFC3339)
	return p, true
}

// markUnanswered notes the Operations of the run whose request was taken and not answered at once.
func (e *Engine) markUnanswered(st *runState) {
	for key, o := range st.Ops {
		if o.Kind != "capability" || o.State != steps.StateSucceeded {
			continue
		}
		if p, ok := e.pendingOf(o); ok {
			if st.Unanswered == nil {
				st.Unanswered = map[string]*pending{}
			}
			st.Unanswered[key] = p
		}
	}
}

// standing is how the request of the Operation stands, by the readings in the ledger. ok is false for an Operation that made no request.
func (st *runState) standing(opKey string) (string, bool) {
	p, ok := st.Unanswered[opKey]
	if !ok {
		return "", false
	}
	last, _, read := lastCycleOp(st.Ops, opKey+readSuffix)
	var fields map[string]json.RawMessage
	if !read || last.State != steps.StateSucceeded || json.Unmarshal(last.Result, &fields) != nil {
		return requestOpen, true
	}
	if promiseHolds(p.confirmed, fields) {
		return requestConfirmed, true
	}
	if holds, err := p.watch.Holds(last.Result, nil); err == nil && holds {
		return requestRefused, true
	}
	return requestOpen, true
}

// requestedOutcome is the outcome of the leaf of a step whose request was not answered at once; set is false when a reading is due.
func requestedOutcome(st *runState, opKey string, ob observation) (behavior.Outcome, bool) {
	if !ob.Set {
		return "", false
	}
	if ob.Outcome == behavior.Succeeded {
		if how, _ := st.standing(opKey); how != requestConfirmed {
			return behavior.Refused, true
		}
	}
	return ob.Outcome, true
}

// openRequests lists, in the words of the capabilities, what was asked for and is neither confirmed nor refused: it may still happen.
func (e *Engine) openRequests(st *runState) []map[string]any {
	open := []map[string]any{}
	for _, o := range orderedOps(st) {
		if how, ok := st.standing(o.Key); ok && how == requestOpen {
			open = append(open, e.whatOf(o))
		}
	}
	return open
}

// notDone says whether the Operation is nothing that was done: a reading, or a request that is not confirmed.
func (st *runState) notDone(o op) bool {
	if strings.HasSuffix(baseKey(o.Key), readSuffix) {
		return true
	}
	how, ok := st.standing(o.Key)
	return ok && how != requestConfirmed
}

// tellRequested tells the person, once for each request, that it was taken and is not confirmed yet. It reports whether it did anything.
func (e *Engine) tellRequested(ctx context.Context, st *runState, objective string) (bool, error) {
	keys := make([]string, 0, len(st.Unanswered))
	for k := range st.Unanswered {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, opKey := range keys {
		if _, _, read := lastCycleOp(st.Ops, opKey+readSuffix); read {
			continue
		}
		key := "r/requested/" + opKey
		rep, made := st.Ops[key]
		switch {
		case !made:
			in, err := e.reportInput(st, key, st.Request.Text, "work.requested", map[string]any{"objective": objective})
			if err != nil {
				return false, err
			}
			return true, e.createOp(ctx, st, op{Key: key, Kind: "capability", Capability: ReportCapability, Input: in})
		case rep.State == steps.StateAuthorized || rep.State == steps.StateDispatching || rep.State == steps.StateUnknown:
			return true, e.advanceOp(ctx, st, rep)
		}
	}
	return false, nil
}

// settleRequest is the part of a recorded result that concerns a request, in its transaction. A request that was taken puts the booking's
// key among what wakes the run. A reading that says it was refused ends what was waited for: there is no booking a report could undo.
func (e *Engine) settleRequest(ctx context.Context, tx *sql.Tx, st *runState, o op, result json.RawMessage) error {
	if p, ok := e.pendingOf(op{Capability: o.Capability, Input: o.Input, Result: result, UpdatedAt: o.UpdatedAt}); ok {
		for _, key := range p.watch.Keys {
			if _, err := tx.ExecContext(ctx, `
				UPDATE robotelos_engine_runs SET watch_keys = array_append(watch_keys, $2) WHERE run_id = $1 AND NOT watch_keys @> ARRAY[$2]::text[]`, st.ID, key); err != nil {
				return fmt.Errorf("engine: watch %s for %s: %w", key, st.ID, pglock.Classify(err))
			}
		}
		return nil
	}
	parent, isReading := strings.CutSuffix(baseKey(o.Key), readSuffix)
	p, ok := st.Unanswered[parent]
	if !isReading || !ok {
		return nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(result, &fields) != nil || promiseHolds(p.confirmed, fields) {
		return nil
	}
	if holds, err := p.watch.Holds(result, nil); err != nil || !holds {
		return nil
	}
	for _, key := range p.watch.Keys {
		if _, err := tx.ExecContext(ctx, `
			UPDATE robotelos_goal_effects SET undone_at = now(), successor_run_id = '' WHERE account_id = $1 AND key = $2 AND run_id = $3 AND undone_at IS NULL`, st.Account, key, st.ID); err != nil {
			return fmt.Errorf("engine: end the wait for %s of %s: %w", key, st.ID, pglock.Classify(err))
		}
	}
	return nil
}
