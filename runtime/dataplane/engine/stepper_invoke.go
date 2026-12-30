// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/react"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// invokeTool carries out the decision to call a linked tool: it commits the intent as an Operation
// of the tool kind, which the next pass sends once the agent is admitted, through the provider
// registered under that kind. A call that react settled itself (an unknown tool) is recorded as FAILED
// without being sent, and the pass goes on: the model is told at its next step. A settlement whose
// reason has no text stops the run.
func (e *Engine) invokeTool(ctx context.Context, st *runState, req steps.Invoke, spec react.Spec) (bool, error) {
	if req.Tool != steps.ToolKindMCP {
		return e.stopReact(ctx, st, "tool_not_supported", "tool_not_supported", stopInternal)
	}
	if req.Local != nil {
		text, known := refusalText[req.Local.Reason]
		if !known || req.Local.State != steps.StateFailed {
			return e.stopReact(ctx, st, "tool_not_supported", "tool_not_supported", stopInternal)
		}
		return true, e.insertSettledOp(ctx, st, req.Key, req.Input, req.Local.Reason, text)
	}
	// The call is linked. Two checks come before it is sent, in this order: the account may use
	// tools at all, then the arguments are one JSON object within bounds (the MCP server judges them against the
	// schema of the tool).
	if _, err := e.cfg.Policy.Authorize(ctx, taskplanner.Question{Account: st.Account, Principal: st.Request.Origin.Principal, Capability: steps.ToolKindMCP}); err != nil {
		if !errors.Is(err, taskplanner.ErrNotAuthorized) {
			// Nothing is written, so the decision is made again. Asking again is harmless: the
			// policy is only read, and once the row exists its stored result wins.
			return false, fmt.Errorf("engine: ask the policy about %s for %s: %w", steps.ToolKindMCP, st.ID, err)
		}
		return true, e.insertSettledOp(ctx, st, req.Key, req.Input, steps.ReasonNotAllowed, refusalText[steps.ReasonNotAllowed])
	}
	in, err := steps.DecodeToolInput(req.Input)
	if err != nil {
		return e.stopReact(ctx, st, "tool_not_supported", "tool_not_supported", stopInternal)
	}
	var tool *react.Tool
	for i := range spec.Tools {
		if spec.Tools[i].Name == in.Tool.Name {
			tool = &spec.Tools[i]
			break
		}
	}
	if tool == nil {
		return e.stopReact(ctx, st, "tool_not_supported", "tool_not_supported", stopInternal)
	}
	text, err := argumentRefusal(tool.InputSchema, in.Arguments)
	switch {
	case err != nil:
		// A schema the engine cannot use, or none, is not the model's fault: nothing is sent.
		return e.stopReact(ctx, st, "tool_not_supported", "tool_not_supported", stopInternal)
	case text != "":
		return true, e.insertSettledOp(ctx, st, req.Key, req.Input, steps.ReasonInvalidArguments, text)
	}
	return true, e.createReactOp(ctx, st, op{Key: req.Key, Kind: "capability", Capability: steps.ToolKindMCP, Input: req.Input}, "tool_call")
}

// toolResultsOf reads the settled tool calls a model step follows. Their digests are covered by the
// step input already; the text is read from the stored results. They are returned in the numeric order of their keys. An Operation that is no tool call
// or has no readable result is left out: the model is never given what was not recorded.
func toolResultsOf(st *runState, after []settled) ([]ToolResult, error) {
	var out []ToolResult
	for _, s := range after {
		o, ok := st.Ops[s.OpKey]
		if !ok || o.Capability != steps.ToolKindMCP || (o.State != steps.StateSucceeded && !neverSent(o)) {
			continue
		}
		in, err := steps.DecodeToolInput(o.Input)
		if err != nil {
			return nil, fmt.Errorf("decode the input of %s: %w", o.Key, err)
		}
		var res steps.ToolOutput
		if err := json.Unmarshal(o.Result, &res); err != nil {
			return nil, fmt.Errorf("decode the result of %s: %w", o.Key, err)
		}
		k, i, ok := steps.ParseToolKey(o.Key)
		if !ok {
			return nil, fmt.Errorf("the key %s of a tool call is unreadable", o.Key)
		}
		out = append(out, ToolResult{CallID: in.CallID, Name: in.Tool.Name, Input: in.Arguments, Step: k, Index: i, IsError: res.IsError || neverSent(o), Refused: refusedCall(o), Text: res.Text})
	}
	// The keys are ordered by their numbers: as strings, m10 sorts before m2.
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].Step != out[b].Step {
			return out[a].Step < out[b].Step
		}
		return out[a].Index < out[b].Index
	})
	return out, nil
}
