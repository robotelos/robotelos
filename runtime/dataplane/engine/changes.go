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
	"strings"

	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// The person's change of values of a plan that has not started, without an answer (DESIGN-TASK-CONTRACT.md). It is a command like the
// answer: the application records it, the engine decides whether the steps it names have started and whether the values pass the
// capability's contract. A question that is open stays open.

// ChangeRequest is a change of values: "step.field" and the value, as the person said it.
type ChangeRequest struct {
	AccountID, ConversationID, TriggerEventID string
	Changes                                   map[string]json.RawMessage
	// By is the principal that said it: only the one that started the run may change what it does (ErrNotYourWork). RunID names the work the
	// change is about; empty is the only piece of work there is, and with several it is ErrAmbiguous.
	By, RunID string
	// Owner is the owner of the principal that said it (ADR 0065): the wish can be about the owner's work in any conversation. Zero: the
	// work of the conversation only.
	Owner Owner
}

// ChangeReceipt says which command records the change.
type ChangeReceipt struct {
	CommandID, RunID string
	Created          bool
}

// ChangeValues records the change. It does not change the run. A message that is delivered twice names the same command. Without a
// running plan there is nothing to change (ErrNothingToAnswer).
func ChangeValues(ctx context.Context, db *sql.DB, r ChangeRequest) (ChangeReceipt, error) {
	if r.AccountID == "" || r.ConversationID == "" || r.TriggerEventID == "" || len(r.Changes) == 0 {
		return ChangeReceipt{}, errors.New("engine: a change needs account, conversation, message and values")
	}
	for name := range r.Changes {
		if step, field, ok := strings.Cut(name, "."); !ok || step == "" || field == "" || strings.Contains(field, ".") {
			return ChangeReceipt{}, fmt.Errorf("%w: %q is not a step and a field", ErrChangeRefused, name)
		}
	}
	sum := sha256.Sum256([]byte("change\x1f" + r.AccountID + "\x1f" + r.ConversationID + "\x1f" + r.TriggerEventID))
	id := "cmd_" + hex.EncodeToString(sum[:12])
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return ChangeReceipt{}, fmt.Errorf("engine: begin the change: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, r.AccountID); err != nil {
		return ChangeReceipt{}, fmt.Errorf("engine: set account: %w", err)
	}
	rec := ChangeReceipt{CommandID: id}
	err = tx.QueryRowContext(ctx, `SELECT run_id FROM robotelos_engine_commands WHERE command_id = $1`, id).Scan(&rec.RunID)
	switch {
	case err == nil:
		return rec, nil // recorded before
	case !errors.Is(err, sql.ErrNoRows):
		return ChangeReceipt{}, fmt.Errorf("engine: look for the command %s: %w", id, err)
	}
	item, err := resolveWork(ctx, tx, scope{r.AccountID, r.ConversationID, r.Owner}, r.RunID, replannable)
	switch {
	case errors.Is(err, sql.ErrNoRows), errors.Is(err, ErrNoSuchWork):
		return ChangeReceipt{}, ErrNothingToAnswer
	case err != nil:
		return ChangeReceipt{}, err
	}
	rec.RunID = item.RunID
	if err := requireStarterOf(ctx, tx, rec.RunID, r.By); err != nil {
		return ChangeReceipt{}, err
	}
	body, err := json.Marshal(map[string]any{"changes": r.Changes})
	if err != nil {
		return ChangeReceipt{}, fmt.Errorf("engine: encode the change: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, payload)
		VALUES ($1, $2, $3, $4, 'CHANGE', $5)`, id, r.AccountID, r.ConversationID, rec.RunID, string(body)); err != nil {
		return ChangeReceipt{}, fmt.Errorf("engine: record the command %s: %w", id, err)
	}
	if err := tx.Commit(); err != nil {
		return ChangeReceipt{}, fmt.Errorf("engine: commit the change: %w", err)
	}
	rec.Created = true
	return rec, nil
}

// ---- the engine's side -----------------------------------------------------------

// changeCmd is a person's change that the engine has not decided on yet.
type changeCmd struct {
	ID      string
	Payload []byte
}

func (e *Engine) loadChangeCommands(ctx context.Context, st *runState) error {
	rows, err := e.cfg.DB.QueryContext(ctx, `
		SELECT command_id, payload::text FROM robotelos_engine_commands
		 WHERE run_id = $1 AND kind = 'CHANGE' AND status = 'PENDING' ORDER BY created_at, command_id`, st.ID)
	if err != nil {
		return fmt.Errorf("engine: load changes of %s: %w", st.ID, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var c changeCmd
		var payload string
		if err := rows.Scan(&c.ID, &payload); err != nil {
			return fmt.Errorf("engine: scan a change: %w", err)
		}
		c.Payload = []byte(payload)
		st.ChangeCmds = append(st.ChangeCmds, c)
	}
	return rows.Err()
}

// applyChangeCommand makes the change in one decision: the plan gets a revision with the changed input and nothing else moves; the
// person is told that the work was changed. A change that cannot be made (the step has started, the value fails the contract, the name is
// not one of the plan) changes nothing but the command, which records why, and the person is asked again what they are still asked.
func (e *Engine) applyChangeCommand(ctx context.Context, st *runState, cmd changeCmd) error {
	var body struct {
		Changes map[string]json.RawMessage `json:"changes"`
	}
	refuse := func(outcome string) error {
		err := e.decide(ctx, st, func(tx *sql.Tx) error {
			if err := e.finishCommand(ctx, tx, cmd.ID, "REJECTED", outcome); err != nil {
				return err
			}
			return e.askOpenAgain(ctx, tx, st, cmd.ID)
		})
		if err == nil {
			e.tel.command(ctx, "change", "rejected")
			event(ctx, "robotelos.command.applied", obs.KeyKind.String("change"), obs.KeyOutcome.String("REJECTED"))
		}
		return err
	}
	if err := json.Unmarshal(cmd.Payload, &body); err != nil || st.Plan == nil || len(body.Changes) == 0 {
		return refuse("ANSWER_REFUSED")
	}
	revised, err := e.withAnswer(st, "", nil, body.Changes)
	if err != nil {
		return refuse(answerOutcome(err))
	}
	planJSON, err := json.Marshal(revised)
	if err != nil {
		return fmt.Errorf("engine: encode the changed plan: %w", err)
	}
	err = e.decide(ctx, st, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO robotelos_engine_plan_revisions (run_id, revision, account_id, plan, reason) VALUES ($1, $2, $3, $4, 'change')`,
			st.ID, st.PlanRevision+1, st.Account, string(planJSON)); err != nil {
			return fmt.Errorf("engine: record the changed plan: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE robotelos_engine_runs SET plan = $2, plan_revision = $3, wake_at = now() WHERE run_id = $1`,
			st.ID, string(planJSON), st.PlanRevision+1); err != nil {
			return fmt.Errorf("engine: follow the changed plan: %w", err)
		}
		return e.finishCommand(ctx, tx, cmd.ID, "APPLIED", "CHANGED")
	})
	if err == nil {
		e.tel.command(ctx, "change", "applied")
		event(ctx, "robotelos.command.applied", obs.KeyKind.String("change"), obs.KeyOutcome.String("APPLIED"))
	}
	return err
}

// askOpenAgain puts the questions of the run that are open to the person again, in the decision that refused their change.
func (e *Engine) askOpenAgain(ctx context.Context, tx *sql.Tx, st *runState, cmdID string) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT wait_id, task_key, version, payload::text, array_to_string(responders, ','), expires_at, status
		  FROM robotelos_engine_waits WHERE run_id = $1 AND kind = 'INPUT' AND task_key <> '' AND status = 'OPEN' ORDER BY wait_id`, st.ID)
	if err != nil {
		return fmt.Errorf("engine: read the open questions of %s: %w", st.ID, err)
	}
	var open []Obligation
	for rows.Next() {
		o, err := scanObligation(rows)
		if err != nil {
			_ = rows.Close()
			return err
		}
		open = append(open, o)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()
	for i := range open {
		if err := e.askAgain(ctx, tx, st, cmdID+"/"+open[i].ID, "ANSWER_CHANGE_REFUSED", false, &open[i], nil); err != nil {
			return err
		}
	}
	return nil
}
