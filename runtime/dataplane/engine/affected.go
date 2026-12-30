// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"unicode/utf8"

	"github.com/robotelos/robotelos/runtime/dataplane/foreign"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// What a change to a thing concerns besides the thing (ADR 0059 decision 7, robotelos/robotelos#982). A ride and a reminder that were made for
// a table do not end with it, and only the person knows whether they still want them. So code follows the relations from the thing, and the
// things that rest on it are named in the message that the person gets anyway: the first one of the run that follows an undone effect, or the
// question before a thing is ended on their wish. Naming them is all that happens. No model takes part, nothing is planned for them and
// nothing is cancelled: that is a wish of the person's own, with its own yes.

const (
	// maxAffectedDepth is how many relations are followed from the thing that changed: the reminder of the taxi to the dinner is two away.
	maxAffectedDepth = 3
	// maxAffected bounds how many things are looked for. A message has room for fewer (taskplanner.MaxListedThings) and names the first to take
	// place. What goes beyond any of the limits is said to exist.
	maxAffected = 50
	// maxKeptRunes bounds a value of a named thing, and maxAffectedRunes the values of all of them: a message that is too long is never posted.
	maxKeptRunes, maxAffectedRunes = 60, 500
)

// The members of a fact that name them.
const (
	dataUndoneThing    = "undone_thing"        // the thing that a source reported as undone
	dataMadeForIt      = "made_for_it"         // what rests on the thing
	dataMadeForMore    = "made_for_it_more"    // there is more than is listed
	dataMadeForPrivate = "made_for_it_private" // how many more are kept back, because others read along
	// DataMadeForAlone marks the stored question of an approval that names things of other conversations, because the person was the only reader:
	// who asks it again looks who reads along by then (WithoutPrivate).
	DataMadeForAlone = "made_for_it_alone"
)

// affected are the things that rest on a thing that changed or is about to, as the person is told of them.
type affected struct {
	thing   *taskplanner.ListedThing // the thing itself, when the message does not name it otherwise
	things  []taskplanner.ListedThing
	more    bool
	private int
	alone   bool // something is named only because nobody else reads along
}

// addTo is the data of a fact with what is affected. The data given is not changed.
func (a *affected) addTo(data map[string]any) map[string]any {
	if a == nil || (len(a.things) == 0 && a.private == 0 && !a.more) {
		return data
	}
	out := maps.Clone(data)
	if a.thing != nil {
		out[dataUndoneThing] = a.thing
		markForeign(out, dataUndoneThing)
	}
	if len(a.things) > 0 {
		out[dataMadeForIt] = a.things
		markForeign(out, dataMadeForIt)
	}
	if a.more {
		out[dataMadeForMore] = true
	}
	if a.private > 0 {
		out[dataMadeForPrivate] = a.private
	}
	return out
}

// WithoutPrivate is the data of a stored question as others may read it: when it names things because the person was alone, they are counted.
func WithoutPrivate(data map[string]any) map[string]any {
	if marked, _ := data[DataMadeForAlone].(bool); !marked {
		return data
	}
	out := maps.Clone(data)
	named, _ := out[dataMadeForIt].([]any)
	kept, _ := out[dataMadeForPrivate].(float64)
	delete(out, dataMadeForIt)
	delete(out, dataUndoneThing)
	out[dataMadeForPrivate] = float64(len(named)) + kept
	return out
}

// markForeign names a member of the data as one that holds what a capability brought (foreign.ForeignWords).
func markForeign(data map[string]any, member string) {
	marked, _ := data[foreign.ForeignWords].([]string)
	if !slices.Contains(marked, member) {
		data[foreign.ForeignWords] = append(slices.Clone(marked), member)
	}
}

// loadAffected reads what the undone effect that the run follows concerns, as long as the person was told nothing yet: the first message of the
// run names it, whatever that message is, and no later one does.
func (e *Engine) loadAffected(ctx context.Context, st *runState) error {
	if st.Request.UndoneThing == "" || toldSomething(st) {
		return nil
	}
	a, err := e.affectedBy(ctx, e.cfg.DB, st, st.Request.UndoneThing)
	if err != nil {
		return err
	}
	st.Affected = &a
	return nil
}

// toldSomething says whether the run has a message to the person that was not withdrawn.
func toldSomething(st *runState) bool {
	for _, o := range st.Ops {
		if o.Capability == ReportCapability && o.State != steps.StateCancelled && o.State != steps.StateFailed {
			return true
		}
	}
	return false
}

// affectedBy finds the person's things that rest on the thing and still matter: not over, not undone and not ended. Things of another person or
// another agent are never among them. What was made in another conversation is the person's own, so where others read along it is counted
// and not named (robotelos/robotelos#597).
func (e *Engine) affectedBy(ctx context.Context, q querier, st *runState, thing string) (affected, error) {
	var out affected
	if !e.cfg.KeepThings {
		return out, nil
	}
	alone, err := e.readsAlone(ctx, st)
	if err != nil {
		return out, err
	}
	by := ThingReader{Account: st.Account, Principal: st.Request.Origin.Principal, Agent: st.Request.AgentID}
	all, err := e.restingOn(ctx, q, by, thing, maxAffectedDepth, "", maxAffected+1)
	if err != nil {
		return out, err
	}
	if out.more = len(all) > maxAffected; !out.more {
		deeper, err := e.restingOn(ctx, q, by, thing, maxAffectedDepth+1, "", len(all)+1)
		if err != nil {
			return out, err
		}
		out.more = len(deeper) > len(all)
	}
	all = all[:min(len(all), maxAffected)]
	here, err := e.restingOn(ctx, q, by, thing, maxAffectedDepth, st.lineage(), maxAffected)
	if err != nil {
		return out, err
	}
	told := here
	if elsewhere := max(0, len(all)-len(here)); alone {
		told, out.alone = all, elsewhere > 0
	} else {
		out.private = elsewhere
	}
	slices.SortStableFunc(told, inOrder)
	var cut bool
	out.things, cut = e.namable(told)
	out.more = out.more || cut
	root, err := readThings(ctx, q, by, 1, `t.thing_id = $5 AND ($6::boolean OR `+madeIn(7)+`)`, thing, alone, st.lineage())
	if err != nil {
		return out, err
	}
	if len(root) == 1 {
		l := listed(root[0], e.zone())
		out.thing = &l
	}
	return out, nil
}

// inOrder puts things in the order in which they take place, those without a time last.
func inOrder(a, b KeptThing) int {
	if a.Starts.IsZero() != b.Starts.IsZero() {
		if a.Starts.IsZero() {
			return 1
		}
		return -1
	}
	return cmp.Or(a.Starts.Compare(b.Starts), cmp.Compare(a.ID, b.ID))
}

// namable are the things that a message has room for, with long values shortened; cut says that some are left out.
func (e *Engine) namable(things []KeptThing) (out []taskplanner.ListedThing, cut bool) {
	room := maxAffectedRunes
	for i, t := range things {
		l := listed(t, e.zone())
		l.Values = shortened(l.Values)
		room -= utf8.RuneCount(mustJSON(l.Values))
		if i == taskplanner.MaxListedThings || (i > 0 && room < 0) {
			return out, true
		}
		out = append(out, l)
	}
	return out, false
}

func shortened(values map[string]json.RawMessage) map[string]json.RawMessage {
	out := maps.Clone(values)
	for k, v := range out {
		var s string
		if json.Unmarshal(v, &s) != nil {
			continue
		}
		if r := []rune(s); len(r) > maxKeptRunes {
			out[k] = mustJSON(string(r[:maxKeptRunes]) + "...")
		}
	}
	return out
}

// readsAlone says whether the person whose things they are is the only one who reads the conversation. Without a way to know, others may.
func (e *Engine) readsAlone(ctx context.Context, st *runState) (bool, error) {
	if e.cfg.Alone == nil || st.Request.Origin.Principal == "" {
		return false, nil
	}
	alone, err := e.cfg.Alone(ctx, st.Account, st.Request.ConversationID, st.Request.Origin.Principal)
	if err != nil {
		return false, fmt.Errorf("engine: who reads the conversation of %s: %w", st.ID, err)
	}
	return alone, nil
}

// madeIn says of the thing t that a run of the conversation lineage in the argument $n made it. A thing whose run is gone was made elsewhere.
func madeIn(n int) string {
	return fmt.Sprintf(`EXISTS (SELECT 1 FROM robotelos_engine_runs r WHERE r.run_id = t.run_id AND r.account_id = t.account_id
		       AND COALESCE(r.lineage_root, r.conversation_id) = $%d)`, n)
}

// restingOn lists the things of the reader that rest on the thing over at most depth relations and still matter, the newest first; with a
// lineage only those that were made in it. A thing that is over or gone is not listed, but what rests on it is. Each thing is reached at most
// once for each depth, so relations that form a cycle end the query like any others, and the thing itself is never listed.
func (e *Engine) restingOn(ctx context.Context, q querier, by ThingReader, thing string, depth int, lineage string, limit int) ([]KeptThing, error) {
	var types []string
	for _, d := range e.known().List() {
		if d.Ends != nil && !slices.Contains(types, d.Ends.Type) {
			types = append(types, d.Ends.Type)
		}
	}
	args := append([]any{thing, depth, lineage, e.now()}, e.endedArgs(types)...)
	return readThings(ctx, q, by, limit, `t.thing_id <> $5 AND t.thing_id IN (
		       WITH RECURSIVE resting (thing_id, depth) AS (
		           SELECT $5::text, 0
		            UNION
		           SELECT l.from_thing_id, r.depth + 1 FROM resting r
		             JOIN robotelos_thing_links l ON l.to_thing_id = r.thing_id AND l.ended_at IS NULL AND l.account_id = $1 AND l.owner_id = $2
		            WHERE r.depth < $6)
		       SELECT thing_id FROM resting)
		   AND ($7 = '' OR `+madeIn(7)+`)
		   AND COALESCE(t.ends_at, t.starts_at, 'infinity') > $8 AND `+notUndone+` AND `+notEnded(9), args...)
}

// closeEffects ends the horizon of the effects of a thing that a succeeded step ended, in the transaction of its result: the person wanted it
// gone. When its provider then reports it as cancelled, that is no news, and nobody asks whether it should be made again.
func (e *Engine) closeEffects(ctx context.Context, tx *sql.Tx, st *runState, o op, result json.RawMessage) error {
	def, ends := e.ends(o.Capability)
	if !ends || o.Kind != "capability" {
		return nil
	}
	var fields map[string]json.RawMessage
	if def.Outcome != nil && (json.Unmarshal(result, &fields) != nil || !promiseHolds(*def.Outcome, fields)) {
		return nil
	}
	id := thingID(st.Account, st.Request.Origin.Principal, e.sourceOf(def.ID), def.Ends.Type, stringField(o.Input, def.Ends.Input))
	if err := lockEndings(ctx, tx, st.Account); err != nil { // keepEffect may be keeping such an effect right now
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE robotelos_goal_effects SET valid_until = now()
		 WHERE account_id = $1 AND thing_id = $2 AND undone_at IS NULL AND valid_until > now()`, st.Account, id); err != nil {
		return fmt.Errorf("engine: end the effects of what %s ended: %w", o.Key, pglock.Classify(err))
	}
	return nil
}
