// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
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
	// cancelled: a cancel of what was asked for was accepted since (markCancelled).
	cancelled bool
}

// The ways a request stands.
const (
	requestOpen      = "open"
	requestConfirmed = "confirmed"
	requestRefused   = "refused"
	// A cancel was accepted meanwhile: the reading then says it is gone, or, against that, that it is confirmed.
	requestCancelled = "cancelled"
	requestDisputed  = "disputed"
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
	if !ok || !asked(def, o.Result) || def.Outcome == nil {
		return nil, false
	}
	// A booking is read by the identifier its result names, a cancel by the one it was sent with.
	var field, id string
	switch {
	case def.Makes != nil:
		field = def.Makes.ID
		id, _ = def.Makes.Identifier(o.Result)
	case def.Ends != nil:
		field = def.Ends.Input
		id = stringField(o.Input, field)
	}
	if id == "" {
		return nil, false
	}
	input, err := json.Marshal(map[string]string{field: id})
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

// markCancelled notes the requests whose booking the person had cancelled meanwhile. Such a request is still read: a confirmation that
// arrives after the cancel is never ignored (ADR 0061 decision 3).
func (e *Engine) markCancelled(ctx context.Context, st *runState) error {
	for key, p := range st.Unanswered {
		o := st.Ops[key]
		def, ok := e.cfg.Catalog.Lookup(o.Capability)
		if !ok || def.Makes == nil {
			continue
		}
		id, ok := def.Makes.Identifier(o.Result)
		source := e.sourceOf(o.Capability)
		if !ok || len(e.enders(def.Makes.Type, source)) == 0 {
			continue
		}
		ending, err := e.endingSteps(ctx, e.cfg.DB, st.Account, def.Makes.Type, source, []string{id})
		if err != nil {
			return err
		}
		for _, s := range ending {
			done, _, err := s.effect()
			if err != nil {
				return err
			}
			p.cancelled = p.cancelled || done
		}
	}
	return nil
}

// cancelledWait is why a run stops whose request was cancelled meanwhile: stopDisputed when a reading says it is confirmed all the same,
// stopCancelledWait otherwise. "" when nothing that was asked for was cancelled.
func (st *runState) cancelledWait() string {
	why := ""
	for key, p := range st.Unanswered {
		if !p.cancelled {
			continue
		}
		if how, _ := st.standing(key); how == requestDisputed {
			return stopDisputed
		}
		why = stopCancelledWait
	}
	return why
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
		if p.cancelled {
			return requestDisputed, true
		}
		return requestConfirmed, true
	}
	if holds, err := p.watch.Holds(last.Result, nil); err == nil && holds {
		if p.cancelled {
			return requestCancelled, true
		}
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
		switch how, _ := st.standing(opKey); how {
		case requestConfirmed:
		case requestCancelled, requestDisputed:
			return behavior.Failed, true // nothing else is tried in its place without the person
		default:
			return behavior.Refused, true
		}
	}
	return ob.Outcome, true
}

// cancelRefusedLater says whether the run holds a cancel that was taken and then refused.
func (e *Engine) cancelRefusedLater(st *runState) bool {
	for _, o := range st.Ops {
		if _, ends := e.ends(o.Capability); !ends {
			continue
		}
		if how, ok := st.standing(o.Key); ok && how == requestRefused {
			return true
		}
	}
	return false
}

// cancellable says whether what the capability makes can be cancelled here: a capability that is served ends things of its type.
func (e *Engine) cancellable(capability string) (taskplanner.Thing, bool) {
	def, ok := e.cfg.Catalog.Lookup(capability)
	if !ok || def.Makes == nil {
		return taskplanner.Thing{}, false
	}
	for _, d := range taskplanner.Enders(e.cfg.Catalog, def.Makes.Type) {
		if _, served := e.cfg.Providers[d.ID]; served {
			return *def.Makes, true
		}
	}
	return taskplanner.Thing{}, false
}

// cancelTermsOf says what a cancel costs, from what a thing keeps (ADR 0061 decision 3). A fee nobody stated is unknown, never free.
// The terms are taken out of the values.
func cancelTermsOf(values map[string]any) map[string]any {
	terms := map[string]any{"fee": "unknown"}
	if fee := values[taskplanner.KeptFee]; fee != nil {
		terms["fee"] = fee
	}
	if until := values[taskplanner.KeptFreeUntil]; until != nil {
		terms["freeUntil"] = until
	}
	delete(values, taskplanner.KeptFee)
	delete(values, taskplanner.KeptFreeUntil)
	return terms
}

// openRequests lists, in the words of the capabilities, what was asked for and is neither confirmed nor refused: it may still happen.
// What can be cancelled here says at what terms.
func (e *Engine) openRequests(st *runState) []map[string]any {
	open := []map[string]any{}
	for _, o := range orderedOps(st) {
		how, ok := st.standing(o.Key)
		cancelled := ok && st.Unanswered[o.Key].cancelled
		if ok && (how == requestOpen && !cancelled || how == requestDisputed) {
			entry := e.whatOf(o)
			if thing, ok := e.cancellable(o.Capability); ok && !cancelled {
				var kept map[string]any
				_ = json.Unmarshal(mustJSON(thing.Kept(o.Input, o.Result)), &kept)
				entry["cancel"] = cancelTermsOf(kept)
			}
			open = append(open, entry)
		}
	}
	return open
}

// notDone says whether the Operation is nothing that was done: a reading, or a request that is not confirmed.
func (st *runState) notDone(o op) bool {
	if strings.HasSuffix(baseKey(o.Key), readSuffix) || strings.HasSuffix(baseKey(o.Key), earlySuffix) {
		return true
	}
	how, ok := st.standing(o.Key)
	return ok && how != requestConfirmed
}

// tellRequested tells the person, once for each, that a request was taken and is not confirmed yet, or that a cancel is sent again once
// the booking is. It reports whether it did anything.
func (e *Engine) tellRequested(ctx context.Context, st *runState, objective string) (bool, error) {
	keys := slices.Collect(maps.Keys(st.Unanswered))
	for k := range st.Early {
		if _, ok := st.Unanswered[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, opKey := range keys {
		_, early := st.Early[opKey]
		suffix := readSuffix
		if early {
			suffix = earlySuffix
		}
		if _, _, read := lastCycleOp(st.Ops, opKey+suffix); read || st.current(opKey) != opKey {
			continue
		}
		key := "r/requested/" + opKey
		if early {
			key = "r/requested/early/" + opKey
		}
		rep, made := st.Ops[key]
		switch {
		case !made:
			data := map[string]any{"objective": objective}
			if _, ends := e.ends(st.Ops[opKey].Capability); ends {
				data["cancel"] = true // what was asked for is that something is cancelled
			}
			if early {
				data["early"] = true // refused for now: it is sent again once the booking is confirmed
			}
			in, err := e.reportInput(st, key, st.Request.Text, "work.requested", data)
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
	if parent, ok := strings.CutSuffix(baseKey(o.Key), earlySuffix); ok {
		if a, ok := st.Early[parent]; ok {
			return e.keepTerms(ctx, tx, st, o, st.Ops[parent].Capability, a.thing, result)
		}
		return nil
	}
	parent, isReading := strings.CutSuffix(baseKey(o.Key), readSuffix)
	p, ok := st.Unanswered[parent]
	if !isReading || !ok {
		return nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(result, &fields) != nil {
		return nil
	}
	made := st.Ops[parent].Capability
	if def, ok := e.cfg.Catalog.Lookup(made); ok && def.Makes != nil {
		if err := e.keepTerms(ctx, tx, st, o, made, *def.Makes, result); err != nil {
			return err
		}
	}
	if promiseHolds(p.confirmed, fields) {
		// A cancel that is accepted now ends what a report could have undone, as one accepted at once does.
		return e.closeEffects(ctx, tx, st, st.Ops[parent], result)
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
