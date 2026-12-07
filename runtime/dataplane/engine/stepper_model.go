// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/robotelos/robotelos/protocol/usage"
)

// dispatchStep asks the step model for an AUTHORIZED model step, as dispatch sends a capability:
// the attempt is counted in a commit fenced by the epoch before the call, and the answer is
// recorded after it. The request is rebuilt from committed state, so every attempt asks the same.
// A failed call is UNKNOWN, and advanceOp asks again up to maxModelAttempts.
func (e *Engine) dispatchStep(ctx context.Context, st *runState, o op, agent Agent) error {
	attempt, err := e.markDispatching(ctx, st, o)
	if err != nil {
		return err
	}
	var in stepInput
	if err := json.Unmarshal(o.Input, &in); err != nil {
		return e.record(ctx, st, o, attempt, nil, fmt.Errorf("decode the model step: %w", err), true)
	}
	toolResults, err := toolResultsOf(st, in.After)
	if err != nil {
		return e.record(ctx, st, o, attempt, nil, fmt.Errorf("read the tool results: %w", err), true)
	}
	return e.sendMarked(ctx, st, o, attempt, func(callCtx context.Context) (json.RawMessage, bool, error) {
		modelCtx, cancelModel := context.WithTimeout(callCtx, e.cfg.ModelTimeout)
		defer cancelModel()
		res, err := e.cfg.StepModel.Step(modelCtx, StepRequest{AccountID: st.Account, Agent: agent, Text: st.Request.Text, History: st.Request.History, Step: in.Step, Final: in.Final, ToolResults: toolResults})
		err = e.modelError(ctx, callCtx, modelCtx, err)
		var result json.RawMessage
		if err == nil {
			result, err = json.Marshal(res)
			if err != nil {
				err = fmt.Errorf("encode the step result: %w", err)
			}
		}
		// A limit of the account or the member is an answer: asking again is refused again, so it is final.
		return result, errors.Is(err, usage.ErrLimitReached), err
	}, e.recordModelCall)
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
	// ToolResults are the settled tool calls the step follows, in the order of their keys. The text of
	// a result is untrusted: it is data for the model, never part of the system frame.
	ToolResults []ToolResult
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

// ToolResult is the settled result of one tool call, as the model asked for it.
type ToolResult struct {
	CallID string
	Name   string
	// Input are the arguments of the call, as the stored Operation holds them.
	Input json.RawMessage
	// Step and Index are the numbers of the key m<Step>/t<Index> of the call.
	Step, Index int
	IsError     bool
	// Refused marks a call that was never sent. The tool and the arguments are what the model asked
	// for: the tool may not exist, and the arguments may be anything.
	Refused bool
	Text    string
}
