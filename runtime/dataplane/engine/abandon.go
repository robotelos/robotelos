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
	"maps"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/goals"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// ErrNothingToCancel is returned when the conversation has no run that could be stopped.
var ErrNothingToCancel = errors.New("engine: nothing is running that could be stopped")

// AbandonRequest is the wish of a person to stop the work that is open in a conversation.
type AbandonRequest struct {
	AccountID      string
	ConversationID string
	TriggerEventID string // the message that asked; it names the command
	Reason         string // the person's own words
	// By is the principal that said it. Only the principal that started the run is taken (ErrNotYourWork).
	By string
	// RunID names the work the wish is about. Empty: the only piece of work that is going on; with several, ErrAmbiguous and nothing is
	// recorded.
	RunID string
	// Owner is the owner of the principal that said it (ADR 0065): the wish can be about the owner's work in any conversation. Zero: the
	// work of the conversation only.
	Owner Owner
}

// AbandonReceipt says which command was recorded and for which run.
type AbandonReceipt struct {
	CommandID string
	RunID     string
	Objective string // what was being worked on, in the person's words
	// Created is false when the same message had been recorded before: a delivery that is
	// repeated names the same command.
	Created bool
}

// runPart is what names the run in the id of a command: nothing when the wish did not name one, so that the id of a wish about the only
// piece of work is the one it always was.
func runPart(runID string) string {
	if runID == "" {
		return ""
	}
	return "\x1f" + runID
}

func commandID(r AbandonRequest) string {
	sum := sha256.Sum256([]byte("abandon\x1f" + r.AccountID + "\x1f" + r.ConversationID + "\x1f" + r.TriggerEventID + runPart(r.RunID)))
	return "cmd_" + hex.EncodeToString(sum[:12])
}

// RequestAbandon records the wish. It does not change a run: the engine, which owns the progress
// of the run, decides what it means. The target is the run of the conversation that is working,
// or that stopped by itself (PAUSED, robotelos/robotelos#291), and has not been asked to stop
// already; the engine takes a paused run up again only to end it. It connects as the application role, bound to the
// account by row level security.
func RequestAbandon(ctx context.Context, db *sql.DB, r AbandonRequest) (AbandonReceipt, error) {
	if r.AccountID == "" || r.ConversationID == "" || r.TriggerEventID == "" {
		return AbandonReceipt{}, errors.New("engine: an abandonment needs account, conversation and trigger event")
	}
	id := commandID(r)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return AbandonReceipt{}, fmt.Errorf("engine: begin abandon: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, r.AccountID); err != nil {
		return AbandonReceipt{}, fmt.Errorf("engine: set account: %w", err)
	}
	rec := AbandonReceipt{CommandID: id}
	var request []byte
	err = tx.QueryRowContext(ctx, `
		SELECT c.run_id, r.request FROM robotelos_engine_commands c JOIN robotelos_engine_runs r USING (run_id) WHERE c.command_id = $1`, id).
		Scan(&rec.RunID, &request)
	switch {
	case err == nil:
		rec.Objective = objectiveOf(request)
		return rec, nil // asked before
	case !errors.Is(err, sql.ErrNoRows):
		return AbandonReceipt{}, fmt.Errorf("engine: look for the command %s: %w", id, err)
	}
	item, err := resolveWork(ctx, tx, scope{r.AccountID, r.ConversationID, r.Owner}, r.RunID, abandonable)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return AbandonReceipt{}, ErrNothingToCancel
	case err != nil:
		return AbandonReceipt{}, err
	}
	rec.RunID = item.RunID
	if err := tx.QueryRowContext(ctx, `SELECT request FROM robotelos_engine_runs WHERE run_id = $1`, rec.RunID).Scan(&request); err != nil {
		return AbandonReceipt{}, fmt.Errorf("engine: read the work of %s: %w", r.ConversationID, err)
	}
	if err := requireStarter(request, r.By); err != nil {
		return AbandonReceipt{}, err
	}
	rec.Objective = objectiveOf(request)
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, reason)
		VALUES ($1, $2, $3, $4, 'ABANDON', $5)`, id, r.AccountID, r.ConversationID, rec.RunID, strings.TrimSpace(r.Reason)); err != nil {
		return AbandonReceipt{}, fmt.Errorf("engine: record the command %s: %w", id, err)
	}
	if err := tx.Commit(); err != nil {
		return AbandonReceipt{}, fmt.Errorf("engine: commit abandon: %w", err)
	}
	rec.Created = true
	return rec, nil
}

// objectiveOf is what the run was asked to do, in the person's words.
func objectiveOf(request []byte) string {
	var r Request
	if json.Unmarshal(request, &r) != nil {
		return ""
	}
	return taskplanner.RequestWithAnswers(r.Text, r.Answers)
}

// abandonCmd is the command of a run that the engine has not finished with.
type abandonCmd struct {
	ID, Reason, Status string
	// WasPaused says that the run was PAUSED when the engine applied the command: a person had
	// already been told that it stopped, and an effect whose outcome is not known stays UNKNOWN.
	WasPaused bool
	// Undone is the key of the effect that the other side undid, when that is why the run is stopped and nobody asked (effects.go).
	Undone string
}

// abandoning carries out a command to stop the run. It comes before everything else a run does:
// once a person has asked to stop, nothing that was never sent is sent.
func (e *Engine) abandoning(ctx context.Context, st *runState) (bool, error) {
	if st.Abandon.Status == "PENDING" {
		return true, e.applyAbandon(ctx, st)
	}
	return e.settleAbandoned(ctx, st)
}

// applyAbandon decides what the command means for this run, in one decision: a run whose goal is
// already finished is too late to stop and the command is rejected; otherwise the goal is
// abandoned and every Operation that was never sent is cancelled. What may have been sent is
// left alone: its outcome is settled by evidence (settleAbandoned). A run that is PAUSED is taken
// up again only to end it, and the command keeps that it was (was_paused): the state of the run
// when the command is applied counts, not when it was recorded. A paused run that is too late to
// stop stays paused, and nothing is reported: the person was told when it stopped.
func (e *Engine) applyAbandon(ctx context.Context, st *runState) error {
	cmd := st.Abandon
	var goal *goals.Goal
	if st.GoalID != "" {
		g, err := goals.Load(ctx, e.cfg.DB, st.GoalID)
		if err != nil {
			return err
		}
		goal = &g
	}
	now := time.Now().UTC()
	var abandoned goals.Goal
	var evs []goals.Event
	tooLate := false
	if goal != nil {
		var err error
		abandoned, evs, err = goal.Abandon(cmd.Reason, now)
		switch {
		case errors.Is(err, goals.ErrWrongStatus):
			tooLate = true
		case err != nil:
			return fmt.Errorf("engine: abandon the goal: %w", err)
		}
	}
	wasPaused := st.Status == runPaused
	err := e.decide(ctx, st, func(tx *sql.Tx) error {
		if tooLate {
			if _, err := tx.ExecContext(ctx, `
				UPDATE robotelos_engine_commands SET status = 'REJECTED', outcome = 'ALREADY_DONE', updated_at = now() WHERE command_id = $1`, cmd.ID); err != nil {
				return fmt.Errorf("engine: reject the command %s: %w", cmd.ID, err)
			}
			if wasPaused {
				return nil
			}
			in, err := e.reportInput(st, "r/cancel/"+cmd.ID, cmd.Reason, "work.none", map[string]any{"reason": "ALREADY_DONE"})
			if err != nil {
				return err
			}
			return e.insertOp(ctx, tx, st, op{Key: "r/cancel/" + cmd.ID, Kind: "capability", Capability: ReportCapability, Input: in})
		}
		if goal != nil {
			if err := goals.Save(ctx, tx, abandoned, goal.Revision, evs); err != nil {
				return fmt.Errorf("engine: save the abandoned goal: %w", err)
			}
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE robotelos_engine_operations SET state = 'CANCELLED', updated_at = now()
			 WHERE run_id = $1 AND state = 'AUTHORIZED' AND attempt = 0`, st.ID); err != nil {
			return fmt.Errorf("engine: cancel what was never sent: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE robotelos_engine_waits SET status = 'CANCELLED', resolution = 'the work was stopped', untold_since = NULL, updated_at = now()
			 WHERE run_id = $1 AND kind IN ('APPROVAL', 'INPUT') AND status = 'OPEN'`, st.ID); err != nil {
			return fmt.Errorf("engine: close the approvals and the questions of a run that was stopped: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE robotelos_engine_commands SET status = 'APPLIED', outcome = 'ABANDONED', updated_at = now(),
			       payload = CASE WHEN $2 THEN (payload::jsonb || '{"was_paused": true}'::jsonb)::json ELSE payload END
			 WHERE command_id = $1`, cmd.ID, wasPaused); err != nil {
			return fmt.Errorf("engine: apply the command %s: %w", cmd.ID, err)
		}
		if wasPaused {
			if _, err := tx.ExecContext(ctx, `
				UPDATE robotelos_engine_runs SET status = 'RUNNING', wake_at = now(), pause_reason = '', revisable = false WHERE run_id = $1 AND status = 'PAUSED'`, st.ID); err != nil {
				return fmt.Errorf("engine: take up %s to end it: %w", st.ID, err)
			}
		}
		return nil
	})
	if err == nil {
		outcome := "applied"
		if tooLate {
			outcome = "rejected"
		}
		e.tel.command(ctx, "abandon", outcome)
		event(ctx, "robotelos.command.applied", obs.KeyKind.String("abandon"), obs.KeyOutcome.String(outcome))
	}
	return err
}

// settleAbandoned brings an abandoned run to an end. Operations that cannot have taken effect
// (a model call, a report) are settled the usual way or cancelled. An Operation that may have
// taken effect is resolved by asking the provider for evidence: a result that is found is
// recorded as a late result, which changes no fact of the goal, and the person is told the
// effect stayed. If there is no evidence, a person has to decide: the run pauses, as always. When
// everything is settled the person is told what was stopped and what was done anyway, and the
// run ends as cancelled.
//
// A run that was PAUSED when the command was applied does not pause again for lack of evidence: an
// effect whose outcome is not known is looked up once, before the report is made, and stays
// UNKNOWN if nothing is found (ADR 0002, decision 7); the report says it may have happened.
func (e *Engine) settleAbandoned(ctx context.Context, st *runState) (bool, error) {
	reportKey := "r/abandon/" + st.Abandon.ID
	if st.Abandon.Undone != "" {
		reportKey = stopReportKey(st, stopUndoneWork) // the report of a stop, which the status of the goal reads (goalview.go)
	}
	_, reported := st.Ops[reportKey]
	var unknown []op
	for _, o := range orderedOps(st) {
		if o.Key == reportKey {
			continue
		}
		switch o.State {
		case steps.StateAuthorized, steps.StateDispatching, steps.StateUnknown:
			switch {
			case o.Kind == "model":
				return true, e.setState(ctx, st, o, steps.StateCancelled, "the run was abandoned")
			case o.Capability == ReportCapability || o.Capability == ProgressCapability:
				return true, e.advanceOp(ctx, st, o)
			case o.State == steps.StateAuthorized && o.Attempt == 0:
				return true, e.setState(ctx, st, o, steps.StateCancelled, "the run was abandoned")
			case e.readOnly(o.Capability):
				// A step that changes nothing in the world has no effect to settle: it is simply
				// not done, and a result that comes later is not looked at.
				return true, e.setState(ctx, st, o, steps.StateCancelled, "the run was abandoned")
			case o.State != steps.StateUnknown:
				return true, e.setState(ctx, st, o, steps.StateUnknown, "")
			case st.Abandon.WasPaused:
				unknown = append(unknown, o) // looked up after everything else is settled, and only before the report
				continue
			}
			return true, e.settleEffect(ctx, st, o)
		}
	}
	if !reported {
		for _, o := range unknown {
			if found, err := e.lookUpEffect(ctx, st, o); found || err != nil {
				return true, err
			}
		}
		return e.reportAbandoned(ctx, st, reportKey)
	}
	rep := st.Ops[reportKey]
	switch rep.State {
	case steps.StateSucceeded:
		err := e.decide(ctx, st, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `UPDATE robotelos_engine_runs SET status = 'CANCELLED', wake_at = NULL WHERE run_id = $1`, st.ID)
			if err != nil {
				return fmt.Errorf("engine: end run %s as cancelled: %w", st.ID, err)
			}
			return e.offerToCancel(ctx, tx, st)
		})
		if err == nil {
			e.runEnded(ctx, st, "cancelled")
		}
		return true, err
	case steps.StateFailed:
		return false, e.pause(ctx, st, "report_failed", "the report of the abandonment failed: "+rep.Error)
	}
	return true, e.advanceOp(ctx, st, rep)
}

// settleEffect asks the provider whether an Operation that may have taken effect did. Evidence is
// recorded as a late result without facts; without evidence, nothing is guessed.
func (e *Engine) settleEffect(ctx context.Context, st *runState, o op) error {
	p, ok := e.cfg.Providers[o.Capability]
	if !ok {
		return e.setState(ctx, st, o, steps.StateFailed, "no provider to ask for evidence")
	}
	attempt := max(o.Attempt, 1)
	result, found, err := p.Lookup(ctx, callFor(st, o, attempt))
	if err != nil {
		return e.lookupFailed(ctx, st, o, err)
	}
	if !found {
		return e.pause(ctx, st, "unknown_outcome", fmt.Sprintf("the run was abandoned while the outcome of %s is unknown: a person has to decide", o.Key))
	}
	return e.recordTx(ctx, st, o, attempt, steps.StateSucceeded, "", result, nil, "") // keeps an outcome code already stored
}

// lookUpEffect asks the provider once whether an Operation that may have taken effect did, for a
// run that was paused when it was stopped. Evidence is recorded as a late result without facts;
// without evidence the Operation stays UNKNOWN and found is false, also when the provider could not be asked and the outcome has been
// unknown for longer than unclearAfter.
func (e *Engine) lookUpEffect(ctx context.Context, st *runState, o op) (bool, error) {
	p, ok := e.cfg.Providers[o.Capability]
	if !ok {
		return false, nil
	}
	attempt := max(o.Attempt, 1)
	result, found, err := p.Lookup(ctx, callFor(st, o, attempt))
	if err != nil {
		if o.Age >= unclearAfter {
			return false, nil // the person who stopped it is not kept waiting for a provider that is away: the report says it may have happened
		}
		return false, lookLater(o, err)
	}
	if !found {
		return false, nil
	}
	return true, e.recordTx(ctx, st, o, attempt, steps.StateSucceeded, "", result, nil, "")
}

// reportAbandoned tells the person what was stopped, what was done anyway, and what may have been
// done (an effect whose outcome is not known).
func (e *Engine) reportAbandoned(ctx context.Context, st *runState, key string) (bool, error) {
	kind, said := "work.cancelled", st.Abandon.Reason
	data := map[string]any{"objective": e.objectiveOf(ctx, st), "effects": e.effectsOf(st), "uncertain": e.uncertainOf(st)}
	if gone := st.Abandon.Undone; gone != "" {
		// Nobody said anything: the person is answered in the words of their request, and what is gone is not listed as done.
		kind, said = "work.stopped", st.Request.Text
		data["reason"], data["code"], data["effects"] = stopUndoneWork, stopUndoneWork, e.effectsWithout(st, gone)
	}
	in, err := e.reportInput(st, key, said, kind, data)
	if err != nil {
		return false, err
	}
	return true, e.createOp(ctx, st, op{Key: key, Kind: "capability", Capability: ReportCapability, Input: in})
}

// objectiveOf is what the run was for, in the Goal's words once there is a Goal and in the person's
// otherwise.
func (e *Engine) objectiveOf(ctx context.Context, st *runState) string {
	objective := objectiveOf(mustJSON(st.Request))
	if st.GoalID != "" {
		if g, err := goals.Load(ctx, e.cfg.DB, st.GoalID); err == nil {
			objective = g.Objective
		}
	}
	return objective
}

// effectsWithout is effectsOf without the Operation whose effect has the key.
func (e *Engine) effectsWithout(st *runState, key string) []map[string]any {
	left := *st
	left.Ops = maps.Clone(st.Ops)
	for k, o := range st.Ops {
		if def, ok := e.capDef(o.Capability); ok && def.Lasting != nil && o.State == steps.StateSucceeded {
			if got, ok := def.Lasting.EffectKey(o.Result); ok && got == key {
				delete(left.Ops, k)
			}
		}
	}
	return e.effectsOf(&left)
}

// effectsOf lists what the run has done so far, in the words of the capabilities: the Operations
// that succeeded, apart from the system's own messages. A report says so when it says anything
// else, because the person must not be told that nothing happened when something did.
func (e *Engine) effectsOf(st *runState) []map[string]any {
	effects := []map[string]any{}
	for _, o := range orderedOps(st) {
		if o.Kind != "capability" || o.State != steps.StateSucceeded || o.Capability == ReportCapability || o.Capability == ProgressCapability ||
			o.Capability == steps.CapSay || st.notDone(o) {
			continue
		}
		effects = append(effects, e.whatOf(o))
	}
	return effects
}

// whatOf names an Operation in the words of its capability.
func (e *Engine) whatOf(o op) map[string]any {
	what := o.Capability
	if def, ok := e.capDef(o.Capability); ok && def.Description != "" {
		what = def.Description
	}
	return map[string]any{"what": what}
}

// uncertainOf lists, in the words of the capabilities, the effects whose outcome is not known: the
// Operations left UNKNOWN. The person must be told that these may have happened.
func (e *Engine) uncertainOf(st *runState) []map[string]any {
	uncertain := []map[string]any{}
	for _, o := range orderedOps(st) {
		if o.Kind != "capability" || o.State != steps.StateUnknown || o.Capability == ReportCapability || o.Capability == ProgressCapability ||
			o.Capability == steps.CapSay {
			continue
		}
		what := o.Capability
		if def, ok := e.capDef(o.Capability); ok && def.Description != "" {
			what = def.Description
		}
		uncertain = append(uncertain, map[string]any{"what": what})
	}
	return append(uncertain, e.openRequests(st)...)
}

// unreadableOf lists the effects that may have been done and cannot be known (issue #46): the
// Operations the provider reported done whose result could not be read. A plain UNKNOWN (a timeout,
// a broken connection) is not listed.
func (e *Engine) unreadableOf(st *runState) []map[string]any {
	uncertain := []map[string]any{}
	for _, o := range orderedOps(st) {
		if o.Kind != "capability" || o.State != steps.StateUnknown || o.OutcomeCode != codeResultUnreadable {
			continue
		}
		what := o.Capability
		if def, ok := e.capDef(o.Capability); ok && def.Description != "" {
			what = def.Description
		}
		uncertain = append(uncertain, map[string]any{"what": what})
	}
	return uncertain
}

// reportInput builds the input of a conversation.post Operation from the person's words and one
// fact. The event id comes from the key, so posting twice appends one message.
func (e *Engine) reportInput(st *runState, key, said, kind string, data map[string]any) (json.RawMessage, error) {
	return e.reportWith(st, key, said, kind, data, nil)
}

// reportWith is reportInput with the widgets that are shown beside the words.
func (e *Engine) reportWith(st *runState, key, said, kind string, data map[string]any, surfaces []map[string]any) (json.RawMessage, error) {
	post := map[string]any{
		"conversation_id": st.Conversation, "agent_id": st.Request.AgentID,
		"event_id": reportEventID(st.ID, key),
		"facts": []map[string]any{
			{"id": "f1", "kind": "user.message", "data": map[string]any{"text": said}},
			{"id": "f2", "kind": kind, "data": st.Affected.addTo(data)},
		},
	}
	if len(surfaces) > 0 {
		post["surfaces"] = surfaces
	}
	in, err := json.Marshal(post)
	if err != nil {
		return nil, fmt.Errorf("engine: encode the report: %w", err)
	}
	return in, nil
}

// reportEventID is the event id of the message that the report Operation key of the run posts.
func reportEventID(runID, key string) string {
	sum := sha256.Sum256([]byte(runID + "/" + key))
	return "evt_" + hex.EncodeToString(sum[:12])
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// loadAbandon reads the command of the run that is not finished with, if any.
func (e *Engine) loadAbandon(ctx context.Context, runID string) (*abandonCmd, error) {
	var c abandonCmd
	err := e.cfg.DB.QueryRowContext(ctx, `
		SELECT command_id, reason, status, coalesce((payload::jsonb ->> 'was_paused')::boolean, false), coalesce(payload::jsonb ->> 'undone', '')
		  FROM robotelos_engine_commands
		 WHERE run_id = $1 AND kind = 'ABANDON' AND status IN ('PENDING', 'APPLIED')
		 ORDER BY created_at LIMIT 1`, runID).Scan(&c.ID, &c.Reason, &c.Status, &c.WasPaused, &c.Undone)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("engine: read the command of %s: %w", runID, err)
	}
	return &c, nil
}

// endOnStop returns a context that ends when the person has asked to stop the run, and a function
// that stops the watching. The call in flight sees its context end, returns, and its outcome is
// settled as for any call whose result did not come back: by evidence. The command itself is
// applied by the next step, not here.
func (e *Engine) endOnStop(ctx context.Context, runID string) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	every := e.cfg.AbandonPoll
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-t.C:
				var asked bool
				err := e.cfg.DB.QueryRowContext(ctx, `
					SELECT EXISTS (SELECT 1 FROM robotelos_engine_commands WHERE run_id = $1 AND kind = 'ABANDON' AND status = 'PENDING')`, runID).Scan(&asked)
				if err == nil && asked {
					cancel()
					return
				}
			}
		}
	}()
	return ctx, func() { close(done); cancel() }
}

// readOnly says whether a capability only reads: it changes nothing in the world, so ending it
// leaves nothing to settle.
func (e *Engine) readOnly(capability string) bool {
	def, ok := e.capDef(capability)
	return ok && def.Kind == taskplanner.KindQuery
}
