// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/goals"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// The horizon and the successor of an achieved goal (ADR 0052 decisions 4 and 5, robotelos/robotelos#835). When a step succeeds, each effect
// whose capability declares that it lasts (taskplanner.Lasting) is kept with the goal: the observation key under
// which its provider reports a change, and the time it matters until, derived by code from the step's typed input. An observation of
// that key before that time whose value shows the effect undone marks it undone, records goal.undone on the goal, which stays
// ACHIEVED, and starts one successor run that does that work again, and no other, and whose goal follows the old one (redo.go). After that time, or for
// an effect without a time, nothing starts and no model is called. Everything is decided by code in the transaction of the
// observation.

// keepEffect keeps the lasting effect that a succeeded Operation made, if its capability declares one and the input gives its horizon. It
// is kept as soon as the result is recorded, not only when the goal is achieved, so that a report about it that comes while the goal is
// still worked on, or after the person stopped the work, is not lost (robotelos/robotelos#1006). An effect that is kept already is left.
func (e *Engine) keepEffect(ctx context.Context, tx *sql.Tx, st *runState, goalID string, o op, result json.RawMessage) error {
	def, ok := e.cfg.Catalog.Lookup(o.Capability)
	if !ok || def.Lasting == nil {
		return nil
	}
	if !made(def, result) {
		return nil // the provider answered without doing it, such as a declined booking: there is nothing that could be undone
	}
	zone := e.cfg.Zone
	if zone == "" {
		zone = "UTC"
	}
	key, okKey := def.Lasting.EffectKey(result)
	until, okUntil := def.Lasting.EffectUntil(o.Input, zone)
	if !okKey || !okUntil {
		return nil
	}
	when, err := json.Marshal(def.Lasting.Undone)
	if err != nil {
		return fmt.Errorf("engine: encode the undone condition of %s: %w", o.Capability, err)
	}
	// The thing that the same Operation made, if it was kept: another goal may have recorded it first.
	made, _ := e.thingOf(st, o, result)
	if made.id != "" {
		// What the person ended before the goal was achieved no longer matters (closeEffects). The lock is the one its result is recorded under.
		if err := lockEndings(ctx, tx, st.Account); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO robotelos_goal_effects (account_id, key, goal_id, run_id, capability, valid_until, undone_when, thing_id)
		SELECT $1, $2, $3, $4, $5, $6, $7, (SELECT thing_id FROM robotelos_things WHERE thing_id = $8)
		 WHERE NOT EXISTS (SELECT 1 FROM robotelos_things t WHERE t.thing_id = $8 AND NOT `+notEnded(9)+`) ON CONFLICT DO NOTHING`,
		append([]any{st.Account, key, goalID, st.ID, o.Capability, until, string(when), made.id}, e.endedArgs([]string{made.def.Type})...)...); err != nil {
		return fmt.Errorf("engine: keep the effect %s of %s: %w", key, goalID, pglock.Classify(err))
	}
	return nil
}

// liveEffect is a kept effect that has not been undone.
type liveEffect struct {
	goalID, runID, capability string
	undoneWhen                taskplanner.Outcome
	validUntil, now           time.Time
	thing                     string // the thing the effect is about, if one was kept
}

// undoEffects is the part of an observation that concerns kept effects, in its transaction. It returns how many successors started.
// The condition that says an effect is undone is the one the capability declared when the goal was achieved, kept with the effect.
func undoEffects(ctx context.Context, tx *sql.Tx, o Observation, value json.RawMessage) (int, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT goal_id, run_id, capability, undone_when, valid_until, now(), COALESCE(thing_id, '') FROM robotelos_goal_effects
		 WHERE account_id = $1 AND key = $2 AND undone_at IS NULL ORDER BY goal_id FOR UPDATE`, o.AccountID, o.Key)
	if err != nil {
		return 0, fmt.Errorf("engine: read the effects of %s: %w", o.Key, pglock.Classify(err))
	}
	var live []liveEffect
	for rows.Next() {
		var l liveEffect
		var when []byte
		if err := rows.Scan(&l.goalID, &l.runID, &l.capability, &when, &l.validUntil, &l.now, &l.thing); err != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("engine: read an effect of %s: %w", o.Key, err)
		}
		if err := json.Unmarshal(when, &l.undoneWhen); err != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("engine: read the undone condition of an effect of %s: %w", o.Key, err)
		}
		live = append(live, l)
	}
	if err := rows.Close(); err != nil {
		return 0, fmt.Errorf("engine: read the effects of %s: %w", o.Key, err)
	}
	started := 0
	for _, l := range live {
		if !l.now.Before(l.validUntil) { // past the horizon: it no longer matters (S34b)
			continue
		}
		if !(taskplanner.Lasting{Undone: l.undoneWhen}).UndoneBy(value) {
			continue
		}
		successor, err := follow(ctx, tx, o, l)
		if err != nil {
			return started, err
		}
		if successor != "" {
			started++
		}
	}
	return started, nil
}

// follow marks one effect undone and records it on its goal, once. An achieved goal gets a successor run that does the work again, and the
// successor's run id is returned: it is derived from the goal and the key. A goal that is still worked on is not achieved on what is gone:
// its run is stopped and the person is told (stopUndone). A goal that was stopped holds what stayed: the person is told once. Neither books
// anything again.
func follow(ctx context.Context, tx *sql.Tx, o Observation, l liveEffect) (string, error) {
	goal, err := goals.Load(ctx, tx, l.goalID)
	if err != nil {
		return "", fmt.Errorf("engine: load the goal of %s: %w", o.Key, err)
	}
	achieved := goal.Status == goals.Achieved
	record := goal.Undo
	if !achieved {
		record = goal.Lose
	}
	undone, evs, err := record(o.Key, l.now)
	over := errors.Is(err, goals.ErrWrongStatus) // the person stopped the work: nothing is recorded on it
	if err != nil && !over {
		return "", fmt.Errorf("engine: undo %s of %s: %w", o.Key, l.goalID, err)
	}
	if !over {
		if err := goals.Save(ctx, tx, undone, goal.Revision, evs); err != nil {
			return "", fmt.Errorf("engine: record the undo of %s: %w", l.goalID, err)
		}
	}
	var raw []byte
	var ownerEnv string
	if err := tx.QueryRowContext(ctx, `SELECT request, COALESCE(owner_environment, '') FROM robotelos_engine_runs WHERE run_id = $1`, l.runID).
		Scan(&raw, &ownerEnv); err != nil {
		return "", fmt.Errorf("engine: read the request of %s: %w", l.runID, err)
	}
	var first Request
	if err := json.Unmarshal(raw, &first); err != nil {
		return "", fmt.Errorf("engine: decode the request of %s: %w", l.runID, err)
	}
	if first.Environment == "" {
		first.Environment = ownerEnv // a run asked before requests carried the environment (ADR 0065), as load does
	}
	news, err := firstUndone(ctx, tx, o.AccountID, l.thing)
	if err != nil {
		return "", err
	}
	trigger := "undone/" + l.goalID + "/" + o.Key
	runID := ""
	if !achieved && !over {
		if runID, err = stopUndone(ctx, tx, o, l); err != nil {
			return "", err
		}
	}
	if runID == "" {
		// The work that was undone, asked again by the system: the step that did it (redo.go), or the button they pressed (planned again from the
		// same report), each without a model, and nothing of the waits of the first run. What the person said and answered goes with it, for the
		// language of the messages and for a change they may ask for. For a goal that was not achieved, a run that only tells the person.
		r := Request{
			AccountID: first.AccountID, ConversationID: first.ConversationID, AgentID: first.AgentID, Environment: first.Environment, Text: first.Text,
			Origin: first.Origin, Answers: first.Answers, Strategy: first.Strategy, History: first.History, Press: first.Press,
			TriggerEventID: trigger,
			Class:          ClassBackground,
			Follows:        l.goalID,
		}
		if achieved {
			// What the person answered or changed after they asked goes with the work (robotelos/robotelos#1009). A press keeps what the button does.
			later, err := agreedSince(ctx, tx, l.runID)
			if err != nil {
				return "", err
			}
			r.Answers = append(slices.Clone(first.Answers), later...)
			if first.Press == nil {
				r.Redo = &RedoRef{RunID: l.runID, Effect: o.Key}
			}
		}
		if !achieved {
			r = Request{
				AccountID: first.AccountID, ConversationID: first.ConversationID, AgentID: first.AgentID, Environment: first.Environment, Text: goal.Objective,
				Origin: first.Origin, TriggerEventID: trigger, Class: ClassBackground, Notice: &Notice{Reason: stopUndoneWork},
			}
		}
		if news {
			r.UndoneThing = l.thing
		}
		if runID, err = insertRunAfter(ctx, tx, r, 0); err != nil {
			return "", err
		}
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE robotelos_goal_effects SET undone_at = $4, successor_run_id = $5
		 WHERE account_id = $1 AND key = $2 AND goal_id = $3`, o.AccountID, o.Key, l.goalID, l.now, runID); err != nil {
		return "", fmt.Errorf("engine: mark %s of %s undone: %w", o.Key, l.goalID, pglock.Classify(err))
	}
	if !achieved {
		return "", nil // no successor was started
	}
	return runID, nil
}

// stopUndone asks the engine to stop the run of a goal that lost what it had reached, and returns the run. It returns "" when the run
// cannot be asked: it has ended, or somebody already asked to stop it.
func stopUndone(ctx context.Context, tx *sql.Tx, o Observation, l liveEffect) (string, error) {
	payload, err := json.Marshal(map[string]string{"undone": o.Key})
	if err != nil {
		return "", fmt.Errorf("engine: encode the stop for %s: %w", o.Key, err)
	}
	sum := sha256.Sum256([]byte("undone\x1f" + o.AccountID + "\x1f" + l.runID + "\x1f" + o.Key))
	res, err := tx.ExecContext(ctx, `
		INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, reason, payload)
		SELECT $1, account_id, conversation_id, run_id, 'ABANDON', 'what was arranged is gone', $3::json FROM robotelos_engine_runs r
		 WHERE r.run_id = $2 AND r.status IN ('RUNNING', 'PAUSED')
		   AND NOT EXISTS (SELECT 1 FROM robotelos_engine_commands c WHERE c.run_id = r.run_id AND c.kind = 'ABANDON')`,
		"cmd_"+hex.EncodeToString(sum[:12]), l.runID, string(payload))
	if err != nil {
		return "", fmt.Errorf("engine: stop the work of %s: %w", l.runID, pglock.Classify(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", nil
	}
	return l.runID, nil
}

// firstUndone says whether the thing was not reported as undone before. Two goals can hold an effect of one thing, and each gets its successor;
// what rests on the thing is brought up once, by the first of them (affected.go).
func firstUndone(ctx context.Context, tx *sql.Tx, account, thing string) (bool, error) {
	if thing == "" {
		return false, nil
	}
	var before bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM robotelos_goal_effects WHERE account_id = $1 AND thing_id = $2 AND undone_at IS NOT NULL)`, account, thing).Scan(&before); err != nil {
		return false, fmt.Errorf("engine: was %s undone before: %w", thing, pglock.Classify(err))
	}
	return !before, nil
}

// undoneKey is what is added to the key of a capability step (idemKeyFor) when an earlier step of the conversation's lineage with the
// same name and input made an effect that the world undid since (a kept effect marked undone): "" for none, otherwise "/undone-<n>"
// with n the number of distinct undone effects. A successor asks for the same work again, and the provider must see a new request, not
// the old one it would answer with the cancelled booking. It is the counterpart of releasedKey for a resource that the world, not a
// step of the run, ended.
func (e *Engine) undoneKey(ctx context.Context, tx *sql.Tx, st *runState, o op) (string, error) {
	def, ok := e.cfg.Catalog.Lookup(o.Capability)
	if !ok || def.Lasting == nil {
		return "", nil
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT o.result::text
		FROM robotelos_engine_operations o JOIN robotelos_engine_runs r ON r.run_id = o.run_id
		WHERE COALESCE(r.lineage_root, r.conversation_id) = $1 AND r.account_id = $2 AND o.account_id = $2
		  AND o.op_key = $3 AND o.requested_digest = $4 AND o.capability = $5 AND o.state = 'SUCCEEDED' AND o.run_id <> $6`,
		st.lineage(), st.Account, o.Key, o.Digest, o.Capability, st.ID)
	if err != nil {
		return "", fmt.Errorf("engine: read the earlier steps of %s: %w", o.Key, pglock.Classify(err))
	}
	var keys []string
	for rows.Next() {
		var result sql.NullString
		if err := rows.Scan(&result); err != nil {
			_ = rows.Close()
			return "", fmt.Errorf("engine: read an earlier step of %s: %w", o.Key, err)
		}
		if k, ok := def.Lasting.EffectKey(json.RawMessage(result.String)); ok && !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	if err := rows.Close(); err != nil {
		return "", fmt.Errorf("engine: read the earlier steps of %s: %w", o.Key, err)
	}
	if len(keys) == 0 {
		return "", nil
	}
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(DISTINCT key) FROM robotelos_goal_effects WHERE account_id = $1 AND key = ANY($2) AND undone_at IS NOT NULL`,
		st.Account, keys).Scan(&n); err != nil {
		return "", fmt.Errorf("engine: count the undone effects of %s: %w", o.Key, pglock.Classify(err))
	}
	if n == 0 {
		return "", nil
	}
	return fmt.Sprintf("/undone-%d", n), nil
}
