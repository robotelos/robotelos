// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// A capability may declare that the person is told when the thing it made starts (taskplanner.Thing.Tells): a reminder is the first
// (robotelos/robotelos#943). Nothing of it is a model's: the engine records a telling with the result that made the thing, and when the time
// has come one transaction decides the telling once and makes the run that tells the person, an ordinary notice in the conversation the
// thing was made in. The row of the telling is locked for the decision, so a crash leaves nothing half done and two engines do not tell
// twice; whether and on which channel the person is notified of the message is the notifier's, as for every other message.

// DefaultTellingWindow is how late a telling may be found and still be told as in time. One found later is told all the same, and
// says that it is late.
const DefaultTellingWindow = 15 * time.Minute

// reasonThingDue is the reason of the notice of a telling, and factThingDue the kind of the fact it is told from (narrator.KindThingDue).
const (
	reasonThingDue = "THING_DUE"
	factThingDue   = "thing.due"
)

// The decisions about a telling.
const (
	tellingTold     = "TOLD"
	tellingToldLate = "TOLD_LATE"
	tellingLost     = "LOST"  // the run that made the thing is gone, so nobody can be told
	tellingEnded    = "ENDED" // the person had the thing ended before its time, so there is nothing to tell
)

// TellingRef names the Operation that made the thing a notice tells the person about.
type TellingRef struct {
	RunID string `json:"run_id"`
	OpKey string `json:"op_key"`
	// Late says that the time of the thing had passed by more than the window when the telling was found.
	Late bool `json:"late,omitempty"`
}

func (e *Engine) tellingWindow() time.Duration {
	if e.cfg.TellingWindow > 0 {
		return e.cfg.TellingWindow
	}
	return DefaultTellingWindow
}

// keepTelling records, in the transaction of a succeeded Operation's result, that the person is to be told when the thing it made
// starts. The same thing recorded again changes nothing. A thing without a readable start has no telling, and neither has the result of a
// run without a person (Origin.Principal): there is nobody to tell. A round of a schedule that a person set up has one.
func (e *Engine) keepTelling(ctx context.Context, tx *sql.Tx, st *runState, o op, result json.RawMessage) error {
	made, ok := e.madeBy(st, o, result)
	if !ok || !made.def.Tells {
		return nil
	}
	starts, _ := made.def.When(o.Input, result, e.zone())
	if starts == nil {
		e.log.Warn("a thing that tells has no readable start, so nobody is told", "run", st.ID, "operation", o.Key, "capability", o.Capability)
		return nil
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO robotelos_tellings (telling_id, account_id, owner_id, run_id, op_key, due_at)
		VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (telling_id) DO NOTHING`, made.id, st.Account, made.owner, st.ID, o.Key, *starts); err != nil {
		return fmt.Errorf("engine: keep the telling of %s: %w", o.Key, err)
	}
	return nil
}

// endTelling takes back the telling of a thing that a succeeded step ended, in the transaction of its result: nobody is reminded of what
// they cancelled. It reads the thing as closeEffects does. A telling that was decided already stays as it is.
func (e *Engine) endTelling(ctx context.Context, tx *sql.Tx, st *runState, o op, result json.RawMessage) error {
	def, ends := e.ends(o.Capability)
	if !ends || o.Kind != "capability" {
		return nil
	}
	var fields map[string]json.RawMessage
	if def.Outcome != nil && (json.Unmarshal(result, &fields) != nil || !promiseHolds(*def.Outcome, fields)) {
		return nil
	}
	id := thingID(st.Account, st.Request.Origin.Principal, e.sourceOf(def.ID), def.Ends.Type, stringField(o.Input, def.Ends.Input))
	if _, err := tx.ExecContext(ctx, `
		UPDATE robotelos_tellings SET decision = $3, decided_at = now() WHERE account_id = $1 AND telling_id = $2 AND decision IS NULL`,
		st.Account, id, tellingEnded); err != nil {
		return fmt.Errorf("engine: take back the telling of %s: %w", o.Key, pglock.Classify(err))
	}
	return nil
}

// TellDue decides one telling whose time has come, if there is one: it makes the run that tells the person and records the decision,
// in one transaction. It reports whether it decided one.
func (e *Engine) TellDue(ctx context.Context) (bool, error) {
	tx, err := e.cfg.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("engine: begin telling: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var (
		id, madeBy, opKey string
		raw, env          sql.NullString
		due, now          time.Time // due is the time of the thing, or when it was recorded if that was later: such a one is not late
	)
	err = tx.QueryRowContext(ctx, `
		SELECT g.telling_id, g.run_id, g.op_key, greatest(g.due_at, g.created_at), r.request, r.owner_environment, now()
		  FROM robotelos_tellings g LEFT JOIN robotelos_engine_runs r ON r.run_id = g.run_id AND r.account_id = g.account_id
		 WHERE g.decision IS NULL AND g.due_at <= now()
		 ORDER BY g.due_at LIMIT 1 FOR UPDATE OF g SKIP LOCKED`).Scan(&id, &madeBy, &opKey, &due, &raw, &env, &now)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("engine: claim a telling: %w", pglock.Classify(err))
	}
	decision, notice := tellingLost, ""
	var first Request
	if raw.Valid && json.Unmarshal([]byte(raw.String), &first) == nil && first.ConversationID != "" {
		decision = tellingTold
		late := now.Sub(due) > e.tellingWindow()
		if late {
			decision = tellingToldLate
		}
		if first.Environment == "" {
			first.Environment = env.String // work from before the owner was recorded: the engine gave its row the environment
		}
		r := Request{
			AccountID: first.AccountID, ConversationID: first.ConversationID, AgentID: first.AgentID, Environment: first.Environment,
			Text: first.Text, Origin: first.Origin, TriggerEventID: "telling/" + id, Class: ClassBackground,
			Notice: &Notice{Reason: reasonThingDue, Telling: &TellingRef{RunID: madeBy, OpKey: opKey, Late: late}},
		}
		if notice, err = insertRunAfter(ctx, tx, r, 0); err != nil {
			return false, err
		}
	} else {
		e.log.Warn("the run that made a thing is gone, so nobody is told that it starts", "telling", id, "run", madeBy)
	}
	e.log.Info("a telling was decided", "telling", id, "decision", decision, "notice_run", notice)
	if _, err := tx.ExecContext(ctx, `
		UPDATE robotelos_tellings SET decision = $2, notice_run_id = NULLIF($3, ''), decided_at = now() WHERE telling_id = $1`, id, decision, notice); err != nil {
		return false, fmt.Errorf("engine: decide telling %s: %w", id, pglock.Classify(err))
	}
	if h := e.cfg.Hooks.BeforeTellingCommit; h != nil {
		if err := h(id); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("engine: commit telling %s: %w", id, err)
	}
	return true, nil
}

// tellingFact is what the notice of a telling says: the thing by its type, the few values a person recognises it by, and when it starts,
// read from the Operation that made it. The words are the narrator's.
func (e *Engine) tellingFact(ctx context.Context, st *runState, t TellingRef) (map[string]any, error) {
	data := map[string]any{"objective": st.Request.Text, "zone": e.zone()}
	if t.Late {
		data["late"] = true
	}
	var capability string
	var input, result sql.NullString
	err := e.cfg.DB.QueryRowContext(ctx, `
		SELECT capability, input, result FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2 AND account_id = $3`,
		t.RunID, t.OpKey, st.Account).Scan(&capability, &input, &result)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("engine: read what %s tells about: %w", st.ID, err)
	}
	def, ok := e.capDef(capability)
	if err != nil || !ok || def.Makes == nil {
		return narratorFact(factThingDue, data), nil
	}
	in, out := json.RawMessage(input.String), json.RawMessage(result.String)
	data["type"] = def.Makes.Type
	if kept := def.Makes.Kept(in, out); len(kept) > 0 {
		values := make(map[string]any, len(kept))
		for k, v := range kept {
			values[k] = v
		}
		data["values"] = values
	}
	if starts, _ := def.Makes.When(in, out, e.zone()); starts != nil {
		if loc, err := time.LoadLocation(e.zone()); err == nil {
			data["at"] = starts.In(loc).Format("2006-01-02 15:04")
		}
	}
	return narratorFact(factThingDue, data), nil
}
