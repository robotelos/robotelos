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

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// A provider may refuse a cancel only because it has not processed the request yet (ADR 0061 decision 3, robotelos/robotelos#1035). The
// booking is then read until it is confirmed, and the cancel is sent again, as a new Operation under the yes the person gave, when the
// terms are the ones that yes was asked with. With other terms nothing is sent: the person is told them and can ask again.

const (
	// earlySuffix names the readings of the booking after the cancel that was refused: <step>~early#<cycle>.
	earlySuffix = "~early"
	// againSuffix names the cancel that is sent again.
	againSuffix = "~again"
)

// early is a cancel refused while the booking was only requested, and what has to be read before it may be sent again.
type early struct {
	watch     taskplanner.Watch
	read      string
	input     json.RawMessage
	confirmed taskplanner.Outcome
	thing     taskplanner.Thing
	made      json.RawMessage // the input of the step that made the booking
	step      string          // the step whose question holds the terms the yes was asked with
}

// What an early cancel comes to.
const (
	earlyWaits   = ""
	earlyResends = "resend"
)

// current is the Operation that speaks for a step: the cancel that was sent again, when there is one.
func (st *runState) current(opKey string) string {
	if _, ok := st.Ops[opKey+againSuffix]; ok {
		return opKey + againSuffix
	}
	return opKey
}

// verdict is what the readings say about an early cancel: earlyWaits, earlyResends, stopTermsChanged or stopNothingToCancel, with the
// terms as they are now.
func (st *runState) verdict(opKey string) (string, map[string]any) {
	a := st.Early[opKey]
	last, _, read := lastCycleOp(st.Ops, opKey+earlySuffix)
	var fields map[string]json.RawMessage
	if !read || json.Unmarshal(last.Result, &fields) != nil {
		return earlyWaits, nil
	}
	if !promiseHolds(a.confirmed, fields) {
		if holds, err := a.watch.Holds(last.Result, nil); err == nil && holds {
			return stopNothingToCancel, nil
		}
		return earlyWaits, nil
	}
	var kept map[string]any
	_ = json.Unmarshal(mustJSON(a.thing.Kept(a.made, last.Result)), &kept)
	now := cancelTermsOf(kept)
	if shown := shownTerms(st, a.step); shown == nil || !sameValue(mustJSON(shown), mustJSON(now)) {
		return stopTermsChanged, now
	}
	return earlyResends, now
}

// earlyStop is why a run stops whose early cancel is not sent again, with the data the person is told; "" when there is no such cancel.
func (st *runState) earlyStop() (string, map[string]any) {
	for _, key := range slices.Sorted(maps.Keys(st.Early)) {
		if st.current(key) != key {
			continue
		}
		switch why, terms := st.verdict(key); why {
		case stopTermsChanged:
			return why, map[string]any{"terms": terms}
		case stopNothingToCancel:
			return why, nil
		}
	}
	return "", nil
}

// markEarly notes the cancels of the run that were refused while their booking was only requested.
func (e *Engine) markEarly(ctx context.Context, st *runState) error {
	if st.Plan == nil {
		return nil
	}
	for _, step := range st.Plan.Steps {
		key := opKeyFor(st.Plan, "cap:"+step.Key)
		o, ok := st.Ops[key]
		if !ok {
			continue
		}
		def, ends := e.ends(o.Capability)
		if !ends {
			continue
		}
		how, _ := st.standing(key)
		if how != requestRefused && (o.State != "FAILED" || o.OutcomeCode != codeNotApplied) {
			continue
		}
		a, err := e.earlyFor(ctx, st, step.Key, def, o)
		if err != nil {
			return err
		}
		if a != nil {
			if st.Early == nil {
				st.Early = map[string]*early{}
			}
			st.Early[key] = a
		}
	}
	return nil
}

// makers are the capabilities that make things of the type and may answer later, by id.
func (e *Engine) makers(thing string) []string {
	var out []string
	for _, d := range e.cfg.Catalog.List() {
		if d.Makes != nil && d.Makes.Type == thing && d.AnsweredLater != nil && d.Outcome != nil {
			out = append(out, d.ID)
		}
	}
	slices.Sort(out)
	return out
}

// earlyFor is what an early cancel waits for; nil when the booking was not waiting for an answer when the cancel was made.
func (e *Engine) earlyFor(ctx context.Context, st *runState, stepKey string, def taskplanner.CapabilityDef, o op) (*early, error) {
	makers := e.makers(def.Ends.Type)
	id := stringField(o.Input, def.Ends.Input)
	if len(makers) == 0 || id == "" {
		return nil, nil
	}
	rows, err := e.cfg.DB.QueryContext(ctx, `
		SELECT run_id, op_key, capability, input::text, result::text FROM robotelos_engine_operations
		 WHERE account_id = $1 AND kind = 'capability' AND state = 'SUCCEEDED' AND capability = ANY($2) AND created_at < $3
		 ORDER BY created_at DESC`, st.Account, makers, o.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("engine: read the booking of %s: %w", o.Key, err)
	}
	var run, opKey, capability, input, result string
	found := false
	for rows.Next() && !found {
		if err := rows.Scan(&run, &opKey, &capability, &input, &result); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("engine: read the booking of %s: %w", o.Key, err)
		}
		maker, _ := e.cfg.Catalog.Lookup(capability)
		made, ok := maker.Makes.Identifier(json.RawMessage(result))
		found = ok && made == id && asked(maker, json.RawMessage(result)) && e.sourceOf(capability) == e.sourceOf(def.ID)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("engine: read the booking of %s: %w", o.Key, err)
	}
	if !found {
		return nil, nil
	}
	maker, _ := e.cfg.Catalog.Lookup(capability)
	field, value := promiseArgs(maker)
	var confirmed bool
	if err := e.cfg.DB.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM robotelos_engine_operations
		 WHERE account_id = $1 AND run_id = $2 AND starts_with(op_key, $3) AND state = 'SUCCEEDED' AND created_at < $4
		   AND result::jsonb -> $5 = $6::jsonb)`, st.Account, run, opKey+readSuffix, o.CreatedAt, field, value).Scan(&confirmed); err != nil {
		return nil, fmt.Errorf("engine: read the readings of the booking of %s: %w", o.Key, err)
	}
	if confirmed {
		return nil, nil // it was confirmed when the cancel was made: the refusal is about something else
	}
	read, err := json.Marshal(map[string]string{maker.Makes.ID: id})
	if err != nil {
		return nil, fmt.Errorf("engine: encode the reading of %s: %w", o.Key, err)
	}
	later := maker.AnsweredLater
	until := o.UpdatedAt.Add(time.Duration(later.WithinSeconds) * time.Second)
	if maker.Lasting != nil {
		if matters, ok := maker.Lasting.EffectUntil(json.RawMessage(input), e.zone()); ok && matters.Before(until) {
			until = matters
		}
	}
	return &early{
		read: later.Read, input: read, confirmed: *maker.Outcome, thing: *maker.Makes, made: json.RawMessage(input), step: stepKey,
		watch: taskplanner.Watch{
			EverySeconds: later.EverySeconds, Field: later.Requested.Field, Op: taskplanner.WatchNE, Value: later.Requested.Value,
			Until: until.UTC().Format(time.RFC3339),
		},
	}, nil
}

// shownTerms are the terms of the cancel in the question the person said yes to; nil when they cannot be read.
func shownTerms(st *runState, stepKey string) map[string]any {
	a, ok := st.Approvals["await:"+stepKey]
	if !ok || a.Asked < 1 {
		return nil
	}
	var asked struct {
		Facts []struct {
			Data struct {
				Details struct {
					Cancel map[string]any `json:"cancel"`
				} `json:"details"`
			} `json:"data"`
		} `json:"facts"`
	}
	if json.Unmarshal(st.Ops[approvalReportKey(stepKey, a.Asked-1)].Input, &asked) != nil {
		return nil
	}
	for _, f := range asked.Facts {
		if f.Data.Details.Cancel != nil {
			return f.Data.Details.Cancel
		}
	}
	return nil
}

// keepTerms keeps the terms that a reading of a booking names, so that the next question names them as they are now.
func (e *Engine) keepTerms(ctx context.Context, tx *sql.Tx, st *runState, o op, capability string, thing taskplanner.Thing, result json.RawMessage) error {
	external, ok := thing.Identifier(result)
	if thing.CancelTerms == nil || !ok {
		return nil
	}
	id := thingID(st.Account, st.Request.Origin.Principal, e.sourceOf(capability), thing.Type, external)
	kept := thing.Kept(nil, result)
	for _, name := range []string{taskplanner.KeptFee, taskplanner.KeptFreeUntil} {
		value := "null"
		if v, ok := kept[name]; ok {
			value = string(v)
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO robotelos_facts (account_id, scope_kind, scope_id, key, value, source)
			SELECT $1, 'resource', $2, $3, $4::json, $5 WHERE EXISTS (SELECT 1 FROM robotelos_things WHERE thing_id = $2)
			ON CONFLICT (account_id, scope_kind, scope_id, key) DO UPDATE SET value = EXCLUDED.value, source = EXCLUDED.source, recorded_at = now()`,
			st.Account, id, name, value, st.ID+"/"+o.Key); err != nil {
			return fmt.Errorf("engine: keep the terms of %s: %w", id, pglock.Classify(err))
		}
	}
	return nil
}

// stepOpKey is the Operation key of the step that a reading or a cancel sent again belongs to.
func stepOpKey(opKey string) string {
	return strings.TrimSuffix(strings.TrimSuffix(baseKey(opKey), readSuffix), againSuffix)
}
