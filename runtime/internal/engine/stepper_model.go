// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// dispatchStep asks the step model for an AUTHORIZED model step, as dispatch sends a capability:
// the attempt is counted in a commit fenced by the epoch before the call, and the answer is
// recorded after it. The request is rebuilt from committed state, so every attempt asks the same.
// A failed call is UNKNOWN, and advanceOp asks again up to maxModelAttempts.
func (e *Engine) dispatchStep(ctx context.Context, st *runState, o op, agent Agent) error {
	attempt := o.Attempt + 1
	if err := e.fenceOnly(ctx, st, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			UPDATE robotelos_engine_operations
			SET state = 'DISPATCHING', attempt = $3, dispatch_epoch = $4, updated_at = now()
			WHERE run_id = $1 AND op_key = $2 AND state = 'AUTHORIZED'`, st.ID, o.Key, attempt, st.Epoch)
		if err != nil {
			return fmt.Errorf("mark the model step dispatching: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil {
			return fmt.Errorf("mark the model step dispatching: %w", err)
		} else if n == 0 {
			return errStale
		}
		return nil
	}); err != nil {
		return err
	}
	var in stepInput
	if err := json.Unmarshal(o.Input, &in); err != nil {
		return e.record(ctx, st, o, attempt, nil, fmt.Errorf("decode the model step: %w", err), true)
	}
	opCtx, endSpan := e.tel.startOperation(ctx, st.ID, o, attempt)
	callCtx, stopWatching := e.endOnStop(opCtx, st.ID)
	defer stopWatching()
	modelCtx, cancelModel := context.WithTimeout(callCtx, e.cfg.ModelTimeout)
	defer cancelModel()
	res, err := e.cfg.StepModel.Step(modelCtx, StepRequest{AccountID: st.Account, Agent: agent, Text: st.Request.Text, History: st.Request.History, Step: in.Step, Final: in.Final})
	err = e.modelError(ctx, callCtx, modelCtx, err)
	var result json.RawMessage
	if err == nil {
		result, err = json.Marshal(res)
	}
	refused := err != nil && errors.Is(err, ErrRefused)
	switch {
	case refused:
		endSpan("failed", err)
	case err != nil:
		endSpan("unknown", err)
	default:
		endSpan("succeeded", nil)
	}
	if h := e.cfg.Hooks.AfterDispatch; h != nil {
		if herr := h(o.Key); herr != nil {
			return herr
		}
	}
	return e.recordModelCall(ctx, st, o, attempt, result, err, refused)
}

// errModelStepToPlanner fails a model step that reached dispatch, which sends to the planner.
var errModelStepToPlanner = errors.New("engine: a model step is never sent to the planner")

// StepModel answers one model step of a ReAct run. Its answer is untrusted.
type StepModel interface {
	Step(ctx context.Context, req StepRequest) (StepResult, error)
}

// StepRequest is rebuilt from committed state on every attempt: the account, the admitted
// release, the person's words, the turns before them and the step.
type StepRequest struct {
	AccountID string
	Agent     Agent
	Text      string
	Step      int
	// History are the turns before Text, oldest first.
	History []HistoryItem
	// Final asks for an answer: a final step offers no tools.
	Final bool
}

// StepResult is the answer of a model step: the text of the answer, or tool requests.
type StepResult struct {
	Text     string        `json:"text,omitempty"`
	Requests []ToolRequest `json:"requests,omitempty"`
}

// ToolRequest is one tool call the model asks for.
type ToolRequest struct {
	CallID string          `json:"call_id"`
	Name   string          `json:"name"`
	Input  json.RawMessage `json:"input"`
}
