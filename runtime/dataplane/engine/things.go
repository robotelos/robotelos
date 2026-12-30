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
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/goals"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// The things that capabilities make (ADR 0059, robotelos/robotelos#980). When an Operation whose capability declares a thing
// (taskplanner.Thing) succeeds, the thing is kept in the transaction that records the result: its type, the person it belongs to, the
// agent that made it, its source and the identifier there, its time, and the Operation. The few values it copies are facts of the scope
// "resource" under its id. All of it is read by code from the typed input and the result; no model takes part, and the engine knows no
// kind of thing. The ledger stays the record of what happened.

// maxThingText bounds the source and the identifier of a thing, in bytes.
const maxThingText = 200

// sourceOf names the system whose identifiers the provider of the capability returns.
func (e *Engine) sourceOf(capability string) string {
	if s, ok := e.cfg.Providers[capability].(Sourced); ok {
		return s.Source()
	}
	return "capability/" + capability
}

// endedAt is the source whose things a step of the capability ended: "" for any, when the capability has no provider now. What it ended while
// it had one stays ended.
func (e *Engine) endedAt(capability string) string {
	if _, served := e.cfg.Providers[capability]; !served {
		return ""
	}
	return e.sourceOf(capability)
}

// checkSources refuses a provider that makes or ends things and names no usable source, and one that ends things when none are kept: found
// at start, and not at the first booking.
func (e *Engine) checkSources() error {
	for _, id := range slices.Sorted(maps.Keys(e.cfg.Providers)) {
		d, ok := e.cfg.Catalog.Lookup(id)
		if !ok || (d.Makes == nil && d.Ends == nil) {
			continue
		}
		if !e.cfg.KeepThings {
			if d.Ends != nil {
				return fmt.Errorf("engine: %s ends things, and none are kept (KeepThings)", d.ID)
			}
			continue
		}
		if _, named := e.cfg.Providers[id].(Sourced); d.Ends != nil && !named {
			return fmt.Errorf("engine: the provider of %s must name its source: it ends only things of that source", d.ID)
		}
		if !thingText(e.sourceOf(d.ID)) {
			return fmt.Errorf("engine: the provider of %s must name its source in 1 to %d bytes", d.ID, maxThingText)
		}
	}
	return nil
}

// thingText says whether a text can be stored as part of the identity of a thing. PostgreSQL stores no zero byte
// and nothing that is not UTF-8, and a failed insert would keep the result of a booking from being recorded.
func thingText(s string) bool {
	return s != "" && len(s) <= maxThingText && utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

// thingID derives the id of a thing from its identity, so that the same thing has the same id whoever records it. Each part is encoded as
// a JSON string, so no two identities give the same text.
func thingID(account, owner, source, kind, externalID string) string {
	identity, _ := json.Marshal([]string{account, owner, source, kind, externalID})
	sum := sha256.Sum256(identity)
	return "thing_" + hex.EncodeToString(sum[:16])
}

// madeThing is the thing that a succeeded Operation made, by its identity.
type madeThing struct {
	id, owner, source, externalID string
	def                           taskplanner.Thing
}

// thingOf reads the thing that a succeeded Operation made from its result; false when there is none to keep: for a run that no person
// started, for a result that does not show what the capability promises, or for one without a usable identifier. It reads nothing else, so
// every Operation that got the same thing gives the same id.
func (e *Engine) thingOf(st *runState, o op, result json.RawMessage) (madeThing, bool) {
	if !e.cfg.KeepThings {
		return madeThing{}, false
	}
	return e.madeBy(st, o, result)
}

// madeBy is thingOf whether or not things are kept: the identity of what the Operation made.
func (e *Engine) madeBy(st *runState, o op, result json.RawMessage) (madeThing, bool) {
	owner := st.Request.Origin.Principal
	if st.Plan == nil || o.Kind != "capability" || owner == "" {
		return madeThing{}, false
	}
	def, ok := e.cfg.Catalog.Lookup(o.Capability)
	if !ok || def.Makes == nil {
		return madeThing{}, false
	}
	if !made(def, result) {
		return madeThing{}, false
	}
	external, ok := def.Makes.Identifier(result)
	if !ok || !thingText(external) {
		e.log.Warn("a result has no usable identifier, so its thing is not kept", "run", st.ID, "operation", o.Key, "capability", o.Capability)
		return madeThing{}, false
	}
	source := e.sourceOf(o.Capability)
	return madeThing{id: thingID(st.Account, owner, source, def.Makes.Type, external), owner: owner, source: source, externalID: external, def: *def.Makes}, true
}

// keepThing keeps the thing that a succeeded Operation made (thingOf), in the transaction of its result. A thing that is known already
// stays as it was first recorded, and so do its values. That there is none to keep never stops the result from being recorded.
//
// The result of a run that the person stopped is kept too. It changes no fact of the goal, but the table is booked all the same.
func (e *Engine) keepThing(ctx context.Context, tx *sql.Tx, st *runState, o op, result json.RawMessage) error {
	made, ok := e.thingOf(st, o, result)
	if !ok {
		return nil
	}
	starts, ends := made.def.When(o.Input, result, e.zone())
	kept := made.def.Kept(o.Input, result)
	keys, values := make([]string, 0, len(kept)), make([]string, 0, len(kept))
	for k := range kept {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		values = append(values, string(kept[k]))
	}
	// One statement: the values are written only with a new thing.
	if _, err := tx.ExecContext(ctx, `
		WITH made AS (
			INSERT INTO robotelos_things (thing_id, account_id, owner_id, agent_id, source, type, external_id, starts_at, ends_at, run_id, op_key)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
			ON CONFLICT DO NOTHING RETURNING account_id, thing_id
		)
		INSERT INTO robotelos_facts (account_id, scope_kind, scope_id, key, value, source)
		SELECT made.account_id, 'resource', made.thing_id, kept.key, kept.value::json, $12
		  FROM made, unnest($13::text[], $14::text[]) AS kept (key, value)`,
		made.id, st.Account, made.owner, st.Request.AgentID, made.source, made.def.Type, made.externalID,
		starts, ends, st.ID, o.Key, st.ID+"/"+o.Key, keys, values); err != nil {
		return fmt.Errorf("engine: keep the thing of %s: %w", o.Key, err)
	}
	return e.linkThing(ctx, tx, st, o, made)
}

// KeptThing is a thing as its owner's agent may see it.
type KeptThing struct {
	ID           string
	Type         string
	Source       string // the system that issued ExternalID
	ExternalID   string
	Starts, Ends time.Time // zero when the thing has no such time
	RunID, OpKey string    // the Operation that made it
	Values       map[string]json.RawMessage
}

// ThingReader names who reads things: the person they belong to and the agent that made them (ADR 0059 decision 8). An empty agent reads
// what runs without an agent made.
type ThingReader struct{ Account, Principal, Agent string }

// notUndone says of the thing t that nothing observed since says that it was undone, such as a table that the restaurant cancelled.
const notUndone = `NOT EXISTS (SELECT 1 FROM robotelos_goal_effects u WHERE u.account_id = t.account_id AND u.thing_id = t.thing_id AND u.undone_at IS NOT NULL)`

// Things lists the things of the reader, the newest first, at most limit of them. Another account, another person of the account and
// another agent of the same person get none of them, and a reader without an account or a principal gets nothing. db connects as the engine's
// role, which row level security does not bind to one account, so the query names the account, the owner and the agent.
func Things(ctx context.Context, db *sql.DB, by ThingReader, limit int) ([]KeptThing, error) {
	return readThings(ctx, db, by, limit, `true`)
}

// currentThings is Things for those of the types that are not over at now, were not undone and were not ended by a step that succeeded.
// With sources or ids that are not nil, for those only.
func (e *Engine) currentThings(ctx context.Context, q querier, by ThingReader, types, sources, ids []string, now time.Time, limit int) ([]KeptThing, error) {
	args := append([]any{types, sources, ids, now}, e.endedArgs(types)...)
	return readThings(ctx, q, by, limit, `t.type = ANY($5::text[]) AND ($6::text[] IS NULL OR t.source = ANY($6::text[]))
		   AND ($7::text[] IS NULL OR t.thing_id = ANY($7::text[]))
		   AND COALESCE(t.ends_at, t.starts_at, 'infinity') > $8 AND `+notUndone+` AND `+notEnded(9), args...)
}

// notEnded says of the thing t that no step that succeeded ended it. Its six arguments, from $first on, are those of endedArgs.
func notEnded(first int) string {
	return fmt.Sprintf(`NOT EXISTS (
		       SELECT 1 FROM robotelos_engine_operations o
		         JOIN unnest($%d::text[], $%d::text[], $%d::text[], $%d::text[], $%d::text[], $%d::text[])
		              AS d (capability, input, type, source, field, value) ON d.capability = o.capability
		        WHERE o.account_id = t.account_id AND o.kind = 'capability' AND o.state = 'SUCCEEDED'
		          AND d.type = t.type AND d.source IN ('', t.source) AND o.input ->> d.input = t.external_id
		          AND `+showsPromise+`)`, first, first+1, first+2, first+3, first+4, first+5)
}

// showsPromise says of a step o that succeeded that it did what d's capability promises (d.field, d.value): its own result shows it, or a
// reading of it does. A cancel that was only taken has ended nothing (ADR 0061 decision 2).
const showsPromise = `(d.field = '' OR o.result::jsonb -> d.field = d.value::jsonb OR EXISTS (
		       SELECT 1 FROM robotelos_engine_operations rd
		        WHERE rd.run_id = o.run_id AND rd.account_id = o.account_id AND rd.state = 'SUCCEEDED'
		          AND starts_with(rd.op_key, o.op_key || '~read') AND rd.result::jsonb -> d.field = d.value::jsonb))`

// promiseArgs are the field and the value by which showsPromise knows that the capability did what it promises; none for one that
// promises nothing a value can be compared with.
func promiseArgs(d taskplanner.CapabilityDef) (field, value string) {
	if d.Outcome == nil || d.Outcome.Op != goals.OpEquals {
		return "", "null"
	}
	return d.Outcome.Field, string(d.Outcome.Value)
}

// endedArgs are the capabilities that end things of the types, each with its input, its type and the source whose things it ended.
func (e *Engine) endedArgs(types []string) []any {
	var ids, inputs, ends, from, fields, values []string
	for _, t := range types {
		for _, d := range taskplanner.Enders(e.known(), t) {
			ids, inputs = append(ids, d.ID), append(inputs, d.Ends.Input)
			ends, from = append(ends, t), append(from, e.endedAt(d.ID))
			field, value := promiseArgs(d)
			fields, values = append(fields, field), append(values, value)
		}
	}
	return []any{ids, inputs, ends, from, fields, values}
}

// known are the capabilities whose earlier steps count for what was ended.
func (e *Engine) known() taskplanner.Catalog {
	if e.cfg.Known != nil {
		return e.cfg.Known
	}
	return e.cfg.Catalog
}

func readThings(ctx context.Context, db querier, by ThingReader, limit int, where string, args ...any) ([]KeptThing, error) {
	if by.Account == "" || by.Principal == "" {
		return nil, nil
	}
	rows, err := db.QueryContext(ctx, `
		SELECT t.thing_id, t.type, t.source, t.external_id, t.starts_at, t.ends_at, t.run_id, t.op_key,
		       (SELECT json_object_agg(f.key, f.value) FROM robotelos_facts f
		         WHERE f.account_id = t.account_id AND f.scope_kind = 'resource' AND f.scope_id = t.thing_id)
		  FROM robotelos_things t
		 WHERE t.account_id = $1 AND t.owner_id = $2 AND t.agent_id = $3 AND `+where+`
		 ORDER BY t.created_at DESC, t.thing_id LIMIT $4`, append([]any{by.Account, by.Principal, by.Agent, limit}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("engine: read the things: %w", pglock.Classify(err))
	}
	defer func() { _ = rows.Close() }()
	var out []KeptThing
	for rows.Next() {
		var t KeptThing
		var starts, ends sql.NullTime
		var values []byte
		if err := rows.Scan(&t.ID, &t.Type, &t.Source, &t.ExternalID, &starts, &ends, &t.RunID, &t.OpKey, &values); err != nil {
			return nil, fmt.Errorf("engine: read a thing: %w", err)
		}
		if len(values) > 0 {
			if err := json.Unmarshal(values, &t.Values); err != nil {
				return nil, fmt.Errorf("engine: read the values of %s: %w", t.ID, err)
			}
		}
		t.Starts, t.Ends = starts.Time, ends.Time
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("engine: read the things: %w", err)
	}
	return out, nil
}

// ThingLink says that the thing From is for the thing To, or is related to it in another declared way.
type ThingLink struct{ From, Relation, To, Basis string }

// ThingLinks lists the relations of the reader's things that hold now, the oldest first.
func ThingLinks(ctx context.Context, db *sql.DB, by ThingReader) ([]ThingLink, error) {
	if by.Account == "" || by.Principal == "" {
		return nil, nil
	}
	rows, err := db.QueryContext(ctx, `
		SELECT l.from_thing_id, l.relation, l.to_thing_id, l.basis
		  FROM robotelos_thing_links l JOIN robotelos_things t ON t.thing_id = l.from_thing_id
		 WHERE l.account_id = $1 AND l.owner_id = $2 AND t.agent_id = $3 AND l.ended_at IS NULL
		 ORDER BY l.began_at, l.from_thing_id, l.to_thing_id`, by.Account, by.Principal, by.Agent)
	if err != nil {
		return nil, fmt.Errorf("engine: read the relations of the things: %w", pglock.Classify(err))
	}
	defer func() { _ = rows.Close() }()
	var out []ThingLink
	for rows.Next() {
		var l ThingLink
		if err := rows.Scan(&l.From, &l.Relation, &l.To, &l.Basis); err != nil {
			return nil, fmt.Errorf("engine: read a relation of a thing: %w", err)
		}
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("engine: read the relations of the things: %w", err)
	}
	return out, nil
}
