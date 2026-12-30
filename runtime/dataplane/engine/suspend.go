// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/goals"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// Waiting and going on (suspendGoal and resumeGoal of the predecessor). The person says "wait" or "go on"; the application records the wish
// as a command and the engine, which owns the progress of the run, applies it. A suspended goal does nothing new: the run keeps
// running, so that a resume or an abandonment can still be applied, but nothing that was never sent is sent, nothing is planned and
// no progress is reported. What may have been sent is settled as always, by evidence.

var (
	// ErrNothingToPause is returned when the conversation has no work that is active and could wait.
	ErrNothingToPause = errors.New("engine: no work is active that could wait")
	// ErrNothingToResume is returned when no goal of the conversation is waiting.
	ErrNothingToResume = errors.New("engine: no work is waiting")
)

// The kinds of command and the facts the person is told.
const (
	commandSuspend = "SUSPEND"
	commandResume  = "RESUME"
	// FactWorkPaused and FactWorkResumed are the kinds of the fact that the engine reports to the person.
	FactWorkPaused  = "work.paused"
	FactWorkResumed = "work.resumed"
)

// PauseRequest is the wish of a person to let the work wait, or to go on with it.
type PauseRequest struct {
	AccountID      string
	ConversationID string
	TriggerEventID string // the message that asked; it names the command
	Reason         string // the person's own words
	// By is the principal that said it. Only the principal that started the run is taken (ErrNotYourWork).
	By string
	// RunID names the work the wish is about. Empty: the only piece of work it can be about; with several, ErrAmbiguous and nothing is recorded.
	RunID string
	// Owner is the owner of the principal that said it (ADR 0065): the wish can be about the owner's work in any conversation. Zero: the
	// work of the conversation only.
	Owner Owner
}

// PauseReceipt says which command was recorded and for which run.
type PauseReceipt struct {
	CommandID string
	RunID     string
	Objective string
	// Created is false when the same message had been recorded before.
	Created bool
}

func pauseCommandID(kind string, r PauseRequest) string {
	sum := sha256.Sum256([]byte(strings.ToLower(kind) + "\x1f" + r.AccountID + "\x1f" + r.ConversationID + "\x1f" + r.TriggerEventID + runPart(r.RunID)))
	return "cmd_" + hex.EncodeToString(sum[:12])
}

// RequestSuspend records the wish to wait. It does not change the goal: the engine does.
func RequestSuspend(ctx context.Context, db *sql.DB, r PauseRequest) (PauseReceipt, error) {
	return requestPause(ctx, db, r, commandSuspend, string(goals.Active), ErrNothingToPause)
}

// RequestResume records the wish to go on with work that waits.
func RequestResume(ctx context.Context, db *sql.DB, r PauseRequest) (PauseReceipt, error) {
	return requestPause(ctx, db, r, commandResume, string(goals.Suspended), ErrNothingToResume)
}

func requestPause(ctx context.Context, db *sql.DB, r PauseRequest, kind, goalStatus string, none error) (PauseReceipt, error) {
	if r.AccountID == "" || r.ConversationID == "" || r.TriggerEventID == "" {
		return PauseReceipt{}, errors.New("engine: a pause needs account, conversation and trigger event")
	}
	id := pauseCommandID(kind, r)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return PauseReceipt{}, fmt.Errorf("engine: begin %s: %w", strings.ToLower(kind), err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, r.AccountID); err != nil {
		return PauseReceipt{}, fmt.Errorf("engine: set account: %w", err)
	}
	rec := PauseReceipt{CommandID: id}
	var request []byte
	err = tx.QueryRowContext(ctx, `
		SELECT c.run_id, r.request FROM robotelos_engine_commands c JOIN robotelos_engine_runs r USING (run_id) WHERE c.command_id = $1`, id).
		Scan(&rec.RunID, &request)
	switch {
	case err == nil:
		rec.Objective = objectiveOf(request)
		return rec, nil // asked before
	case !errors.Is(err, sql.ErrNoRows):
		return PauseReceipt{}, fmt.Errorf("engine: look for the command %s: %w", id, err)
	}
	// The work that is in the state the wish needs, and that nobody has asked to stop.
	item, err := resolveWork(ctx, tx, scope{r.AccountID, r.ConversationID, r.Owner}, r.RunID, withStatus(goalStatus))
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return PauseReceipt{}, none
	case err != nil:
		return PauseReceipt{}, err
	}
	rec.RunID = item.RunID
	var pending bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM robotelos_engine_commands WHERE run_id = $1 AND kind = $2 AND status = 'PENDING')`, rec.RunID, kind).Scan(&pending); err != nil {
		return PauseReceipt{}, fmt.Errorf("engine: look for a pending %s of %s: %w", strings.ToLower(kind), rec.RunID, err)
	}
	if pending {
		return PauseReceipt{}, none
	}
	if err := tx.QueryRowContext(ctx, `SELECT request FROM robotelos_engine_runs WHERE run_id = $1`, rec.RunID).Scan(&request); err != nil {
		return PauseReceipt{}, fmt.Errorf("engine: read the work of %s: %w", r.ConversationID, err)
	}
	if err := requireStarter(request, r.By); err != nil {
		return PauseReceipt{}, err
	}
	rec.Objective = objectiveOf(request)
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, reason)
		VALUES ($1, $2, $3, $4, $5, $6)`, id, r.AccountID, r.ConversationID, rec.RunID, kind, strings.TrimSpace(r.Reason)); err != nil {
		return PauseReceipt{}, fmt.Errorf("engine: record the command %s: %w", id, err)
	}
	if err := tx.Commit(); err != nil {
		return PauseReceipt{}, fmt.Errorf("engine: commit %s: %w", strings.ToLower(kind), err)
	}
	rec.Created = true
	return rec, nil
}

// pauseCmd is a wish to wait or to go on that the engine has not decided on yet.
type pauseCmd struct{ ID, Kind, Reason string }

func (e *Engine) loadPauseCommands(ctx context.Context, st *runState) error {
	rows, err := e.cfg.DB.QueryContext(ctx, `
		SELECT command_id, kind, reason FROM robotelos_engine_commands
		 WHERE run_id = $1 AND kind IN ('SUSPEND', 'RESUME') AND status = 'PENDING' ORDER BY created_at, command_id`, st.ID)
	if err != nil {
		return fmt.Errorf("engine: read the pauses of %s: %w", st.ID, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var c pauseCmd
		if err := rows.Scan(&c.ID, &c.Kind, &c.Reason); err != nil {
			return fmt.Errorf("engine: scan a pause: %w", err)
		}
		st.PauseCmds = append(st.PauseCmds, c)
	}
	return rows.Err()
}

// applyPauseCommand decides what a wish to wait or to go on means: the goal changes status when its status allows it, the person is
// told, and a goal that goes on wakes the run. A wish that the status does not allow any more (the goal was achieved meanwhile, or
// it waits already) is rejected without a report: the person has been told what there was to tell.
func (e *Engine) applyPauseCommand(ctx context.Context, st *runState, cmd pauseCmd) error {
	if st.GoalID == "" {
		return e.decide(ctx, st, func(tx *sql.Tx) error { return e.finishCommand(ctx, tx, cmd.ID, "REJECTED", "NO_GOAL") })
	}
	goal, err := goals.Load(ctx, e.cfg.DB, st.GoalID)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	var next goals.Goal
	var evs []goals.Event
	var outcome, fact string
	if cmd.Kind == commandSuspend {
		next, evs, err = goal.Suspend(cmd.Reason, now)
		outcome, fact = "SUSPENDED", FactWorkPaused
	} else {
		next, evs, err = goal.Resume(cmd.Reason, now)
		outcome, fact = "RESUMED", FactWorkResumed
	}
	if errors.Is(err, goals.ErrWrongStatus) {
		return e.decide(ctx, st, func(tx *sql.Tx) error { return e.finishCommand(ctx, tx, cmd.ID, "REJECTED", "NOT_ALLOWED") })
	}
	if err != nil {
		return fmt.Errorf("engine: %s the goal: %w", strings.ToLower(cmd.Kind), err)
	}
	err = e.decide(ctx, st, func(tx *sql.Tx) error {
		if err := goals.Save(ctx, tx, next, goal.Revision, evs); err != nil {
			return fmt.Errorf("engine: save the goal after %s: %w", strings.ToLower(cmd.Kind), err)
		}
		key := "r/pause/" + cmd.ID
		in, err := e.reportInput(st, key, cmd.Reason, fact, map[string]any{"objective": goal.Objective})
		if err != nil {
			return err
		}
		if err := e.insertOp(ctx, tx, st, op{Key: key, Kind: "capability", Capability: ReportCapability, Input: in}); err != nil {
			return err
		}
		if cmd.Kind == commandResume {
			if _, err := tx.ExecContext(ctx, `UPDATE robotelos_engine_runs SET wake_at = now() WHERE run_id = $1`, st.ID); err != nil {
				return fmt.Errorf("engine: wake the run %s: %w", st.ID, err)
			}
		}
		return e.finishCommand(ctx, tx, cmd.ID, "APPLIED", outcome)
	})
	if err == nil {
		e.tel.command(ctx, strings.ToLower(cmd.Kind), "applied")
		event(ctx, "robotelos.command.applied", obs.KeyKind.String(strings.ToLower(cmd.Kind)), obs.KeyOutcome.String(outcome))
	}
	return err
}

// whileSuspended is what a run does for a goal that waits: it settles what may have been sent and tells the person what they asked to
// be told, and sends nothing new. Reporting the pause itself comes first, as it is
// the answer to the person. A question or an approval that is open keeps its own time: if nobody answered before it lapsed, it lapses
// while the work waits, as it would otherwise (a question ends the run, an approval closes); a pause does not stop that clock.
func (e *Engine) whileSuspended(ctx context.Context, st *runState) (bool, error) {
	for _, o := range orderedOps(st) {
		switch o.State {
		case steps.StateDispatching, steps.StateUnknown:
			return true, e.advanceOp(ctx, st, o)
		case steps.StateAuthorized:
			if o.Capability == ReportCapability {
				return true, e.advanceOp(ctx, st, o)
			}
		}
	}
	if made, err := e.settleApprovals(ctx, st); made || err != nil {
		return made, err
	}
	if st.LapsedInputs > 0 {
		return e.stop(ctx, st, "input_expired", "a question was not answered in time", stopExpired)
	}
	for _, until := range st.InputUntil {
		if !until.After(time.Now()) {
			return e.lapseInputs(ctx, st)
		}
	}
	if hasTimer(st) {
		// A timer that falls due while the work waits is closed: left open, its time in the past would wake the run again and again. The
		// go-on wakes the run, which then parks anew.
		return false, e.resolveDueTimers(ctx, st)
	}
	return false, nil
}

// PausedWork returns the latest work that waits because the person asked it to, or nil: the run is going on, its goal is suspended and
// nobody has asked to stop it. The work is of the conversation or, for an owner, the owner's in any conversation (ADR 0065). It connects
// as the application role, bound to the account by row level security.
func PausedWork(ctx context.Context, db *sql.DB, account, conversation string, owner Owner) (*Work, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("engine: begin the read of the paused work: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, account); err != nil {
		return nil, fmt.Errorf("engine: set account: %w", err)
	}
	var w Work
	in, args := scope{account, conversation, owner}.runs("r", 1)
	err = tx.QueryRowContext(ctx, `
		SELECT r.run_id, g.objective FROM robotelos_engine_runs r JOIN robotelos_goals g ON g.goal_id = r.goal_id
		 WHERE `+in+` AND r.status = 'RUNNING' AND g.status = 'SUSPENDED'
		   AND NOT EXISTS (SELECT 1 FROM robotelos_engine_commands c WHERE c.run_id = r.run_id AND c.status = 'PENDING' AND c.kind IN ('ABANDON', 'RESUME'))
		 ORDER BY r.created_at DESC LIMIT 1`, args...).Scan(&w.RunID, &w.Objective)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("engine: read the paused work of %s: %w", conversation, err)
	}
	return &w, nil
}
