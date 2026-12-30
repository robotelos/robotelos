// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// What went with a thing that is gone for good (ADR 0059 decision 14, robotelos/robotelos#1123). The restaurant cancelled the table and the
// person does not want another one: then they are asked whether the taxi should be cancelled too. Code finds what to ask about, and it claims
// nothing: a thing of the same request that by its capability's declaration can be for a thing of that type, or one that has a relation to
// it. The person decides. A yes is work of its own, with a plan of the one step that ends exactly that thing (leftover.go); without a yes it stays.

// maxOffers bounds how many things a person is asked about after one of them is gone. Each is a question of its own.
const maxOffers = 3

// wentWith are the questions to ask when the run ends without the work that it was to do again: one request for each thing that went with
// what is gone, still stands, and can be cancelled here.
func (e *Engine) wentWith(ctx context.Context, st *runState) ([]Request, error) {
	if st.Request.Redo == nil || !e.cfg.KeepThings {
		return nil, nil
	}
	by := ThingReader{Account: st.Account, Principal: st.Request.Origin.Principal, Agent: st.Request.AgentID}
	gone, ok, err := e.goneThing(ctx, st, by)
	if err != nil || !ok {
		return nil, err
	}
	var types []string
	for _, d := range e.cfg.Catalog.List() {
		if d.Makes == nil || d.Refers == nil || !slices.Contains(d.Refers.Types, gone.Type) || slices.Contains(types, d.Makes.Type) {
			continue
		}
		if _, served := e.enderOf(d.Makes.Type); served {
			types = append(types, d.Makes.Type)
		}
	}
	if len(types) == 0 {
		return nil, nil
	}
	ids, err := e.wentWithIDs(ctx, st, by, gone, types)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	things, err := e.currentThings(ctx, e.cfg.DB, by, types, nil, ids, e.now(), maxAffected)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(things, inOrder)
	var out []Request
	for _, t := range things {
		if ender, _ := e.enderOf(t.Type); e.sourceOf(ender) != t.Source || len(out) == maxOffers {
			continue // what can be cancelled here is at another source
		}
		r := st.Request
		out = append(out, Request{
			AccountID: r.AccountID, ConversationID: r.ConversationID, TriggerEventID: st.ID + "/with/" + t.ID,
			AgentID: r.AgentID, Environment: r.Environment, Text: r.Text, Origin: r.Origin, Cancel: &CancelRef{ThingID: t.ID, Type: t.Type, Gone: gone.ID},
		})
	}
	return out, nil
}

// goneThing is the thing of the effect that the run was to do again; false when none was kept of it.
func (e *Engine) goneThing(ctx context.Context, st *runState, by ThingReader) (KeptThing, bool, error) {
	var id string
	err := e.cfg.DB.QueryRowContext(ctx, `
		SELECT thing_id FROM robotelos_goal_effects WHERE account_id = $1 AND key = $2 AND run_id = $3 AND thing_id IS NOT NULL LIMIT 1`,
		st.Account, st.Request.Redo.Effect, st.Request.Redo.RunID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return KeptThing{}, false, nil
	}
	if err != nil {
		return KeptThing{}, false, fmt.Errorf("engine: read what %s was to do again: %w", st.ID, pglock.Classify(err))
	}
	return e.thingByID(ctx, by, id)
}

// thingByID is a thing of the reader, whether or not it still stands.
func (e *Engine) thingByID(ctx context.Context, by ThingReader, id string) (KeptThing, bool, error) {
	found, err := readThings(ctx, e.cfg.DB, by, 1, `t.thing_id = $5`, id)
	if err != nil || len(found) == 0 {
		return KeptThing{}, false, err
	}
	return found[0], true, nil
}

// wentWithIDs are the things of the types that went with what is gone. One with a relation to it does, wherever it was made; where others
// read along only those of this conversation count, as in every message (affectedBy). One without any relation does when the same request
// made it, unless another thing of the type of what is gone still stands from that request: then nobody knows which of the two it was for.
func (e *Engine) wentWithIDs(ctx context.Context, st *runState, by ThingReader, gone KeptThing, types []string) ([]string, error) {
	family, err := e.runsBefore(ctx, st)
	if err != nil {
		return nil, err
	}
	family = append(family, st.ID)
	alike, err := e.currentThings(ctx, e.cfg.DB, by, []string{gone.Type}, nil, nil, e.now(), maxAffected)
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(alike, func(t KeptThing) bool { return t.ID != gone.ID && slices.Contains(family, t.RunID) }) {
		family = nil
	}
	alone, err := e.readsAlone(ctx, st)
	if err != nil {
		return nil, err
	}
	found, err := readThings(ctx, e.cfg.DB, by, maxAffected, `t.type = ANY($5::text[]) AND t.thing_id <> $6 AND (
		       ($7::boolean OR `+madeIn(8)+`) AND EXISTS (SELECT 1 FROM robotelos_thing_links l
		         WHERE l.account_id = $1 AND l.owner_id = $2 AND l.from_thing_id = t.thing_id AND l.to_thing_id = $6 AND l.relation = $9 AND l.ended_at IS NULL)
		    OR t.run_id = ANY($10::text[]) AND NOT EXISTS (SELECT 1 FROM robotelos_thing_links l
		         WHERE l.account_id = $1 AND l.owner_id = $2 AND l.from_thing_id = t.thing_id AND l.ended_at IS NULL))`,
		types, gone.ID, alone, st.lineage(), taskplanner.RelationFor, family)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(found))
	for i, t := range found {
		ids[i] = t.ID
	}
	return ids, nil
}

// askLater stores the questions, in the transaction that ends the run.
func askLater(ctx context.Context, tx *sql.Tx, offers []Request) error {
	for _, r := range offers {
		if _, err := insertRunAfter(ctx, tx, r, 0); err != nil {
			return err
		}
	}
	return nil
}
