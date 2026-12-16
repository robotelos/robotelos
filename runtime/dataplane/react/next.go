// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package react holds the pure decisions of the ReAct strategy: no I/O, no clock.
package react

import (
	"encoding/json"

	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// Spec is what a ReAct run reads from its pinned release.
type Spec struct {
	AgentID       string `json:"agent_id"`
	ReleaseDigest string `json:"release_digest"`
	// EffectiveRevision is the revision of the conversation's pin (ADR 0049). The engine sets it from the pin on every
	// pass; it is never encoded or decoded with the spec. Empty means no MCP call may be sent.
	EffectiveRevision string `json:"-"`
	Tools             []Tool `json:"tools"`
	// MaxSteps is the number of model steps that may offer tools; the caller sets it, there is no default here.
	MaxSteps int `json:"max_steps"`
}

// Tool holds the frozen pins of one tool of the release.
type Tool struct {
	ServerID        string `json:"server_id"`
	ServerVersionID string `json:"server_version_id"`
	Server          string `json:"server"`
	Name            string `json:"name"`
	ToolVersionID   string `json:"tool_version_id"`
	ReadOnly        bool   `json:"read_only"`
	TimeoutMS       int64  `json:"timeout_ms"`
	// NeedsApproval says whether a call needs the person's approval. Omitted means it does, so a release that
	// does not say is never sent. ForwardsUserToken says whether a call carries the user's token. A call that
	// needs either is settled and never sent: neither exists for ReAct yet.
	NeedsApproval     *bool `json:"needs_approval,omitempty"`
	ForwardsUserToken bool  `json:"forwards_user_token,omitempty"`
	// InputSchema and Description are what the model is offered. The release does not carry them
	// yet: task 11 fills them.
	InputSchema json.RawMessage `json:"input_schema,omitempty"`
	Description string          `json:"description,omitempty"`
}

// Why codes of a stop.
const (
	whyModelFailed     = "model_step_failed"
	whyModelUnreadable = "model_step_unreadable"
	whyAnswerFailed    = "answer_failed"
	whyKeyConflict     = "operation_key_conflict"
)

// modelResult is the result of a model step: tool requests or the answer.
type modelResult struct {
	Text     string    `json:"text"`
	Requests []request `json:"requests"`
}

type request struct {
	CallID string          `json:"call_id"`
	Name   string          `json:"name"`
	Input  json.RawMessage `json:"input"`
}

// Next decides what happens next from committed state only. The first rule that
// applies wins.
func Next(view steps.Ledger, spec Spec) steps.Request {
	exists := make(map[string]steps.Op, len(view.Ops))
	for _, op := range view.Ops {
		switch op.State {
		case steps.StateAuthorized, steps.StateDispatching, steps.StateUnknown:
			return steps.Advance{Key: op.Key}
		}
		exists[op.Key] = op
	}

	var latest steps.Op
	k := 0
	for _, op := range view.Ops {
		// The planner also writes m<n> keys, so the capability decides (ADR 0024).
		if op.Capability != steps.CapModelStep {
			continue
		}
		n, ok := steps.ParseModelKey(op.Key)
		if !ok {
			return stop(whyModelUnreadable)
		}
		if n > k {
			k, latest = n, op
		}
	}
	if k == 0 {
		return nextModelStep(1, exists, spec)
	}
	if latest.State != steps.StateSucceeded {
		return stop(whyModelFailed)
	}
	var res modelResult
	if err := json.Unmarshal(latest.Result, &res); err != nil {
		return stop(whyModelUnreadable)
	}

	// The final step offers no tools: its text is the answer, and requests without text end the run.
	// The flag is the frozen one, so a limit changed after the step was asked for decides nothing.
	if latest.Final && len(res.Requests) > 0 {
		if res.Text == "" {
			// Each request leaves a settled call, so the model and the record show it was never run.
			for i, r := range res.Requests {
				call, settled := exists[steps.ToolKey(k, i)]
				if !settled {
					return settledCall(steps.ToolKey(k, i), r, spec, steps.ReasonNoToolsInFinalStep)
				}
				if call.Capability != steps.ToolKindMCP {
					return stop(whyKeyConflict)
				}
			}
			return stop(whyMaxSteps)
		}
		res.Requests = nil
	}
	if len(res.Requests) > 0 {
		for i, r := range res.Requests {
			// Unfinished Operations were handled above: one that exists is settled.
			call, settled := exists[steps.ToolKey(k, i)]
			if !settled {
				return toolCall(steps.ToolKey(k, i), r, spec)
			}
			// The key is idempotent, so issuing it again would loop.
			if call.Capability != steps.ToolKindMCP {
				return stop(whyKeyConflict)
			}
		}
		return nextModelStep(k+1, exists, spec)
	}
	if res.Text == "" {
		return stop(whyModelUnreadable)
	}
	say, said := exists[steps.SayKey(k)]
	switch {
	case !said:
		return steps.Emit{Key: steps.SayKey(k), Text: res.Text}
	case say.Capability != steps.CapSay:
		return stop(whyKeyConflict)
	case say.State == steps.StateSucceeded:
		return steps.Done{}
	default:
		return stop(whyAnswerFailed)
	}
}

func stop(why string) steps.Stop { return steps.Stop{Code: steps.StopInternal, Why: why} }

// settledCall builds a call the engine records as failed without sending it. The input holds what was
// asked for, the agent and the release it was asked for, and no pin, so the settled Operation can show
// the request and nothing can send it.
func settledCall(key string, r request, spec Spec, reason string) steps.Invoke {
	input, _ := json.Marshal(steps.ToolInput{
		Tool: steps.ToolPin{Name: r.Name}, Arguments: r.Input, CallID: r.CallID,
		AgentID: spec.AgentID, ReleaseDigest: spec.ReleaseDigest,
	})
	return steps.Invoke{
		Key: key, Tool: steps.ToolKindMCP, Input: input,
		Local: &steps.Settled{State: steps.StateFailed, Reason: reason},
	}
}

// toolCall builds the call of one request. A name that is not exactly one tool of
// the release is settled here and carries no pin, so it cannot be sent.
func toolCall(key string, r request, spec Spec) steps.Invoke {
	var tool Tool
	found := 0
	for _, t := range spec.Tools {
		if t.Name == r.Name {
			tool = t
			found++
		}
	}
	if found != 1 {
		return settledCall(key, r, spec, steps.ReasonNotLinked)
	}
	// Without the revision of the pin the connections the call may reach are not known (ADR 0049).
	if spec.EffectiveRevision == "" {
		return settledCall(key, r, spec, steps.ReasonNoRevision)
	}
	// The arguments come out of a decoded document, so encoding cannot fail.
	in := steps.ToolInput{
		Tool: steps.ToolPin{
			Kind: steps.ToolKindMCP, ServerID: tool.ServerID, ServerVersionID: tool.ServerVersionID,
			Server: tool.Server, Name: tool.Name, ToolVersionID: tool.ToolVersionID,
		},
		ReadOnly: tool.ReadOnly, TimeoutMS: tool.TimeoutMS,
		AgentID: spec.AgentID, ReleaseDigest: spec.ReleaseDigest,
		Arguments: r.Input, CallID: r.CallID, EffectiveRevision: spec.EffectiveRevision,
		NeedsApproval: tool.NeedsApproval, ForwardsUserToken: tool.ForwardsUserToken,
	}
	// A call the send flags refuse is settled here already; the engine checks the stored flags again when it sends.
	if reason := in.MaySend(); reason != "" {
		return settledCall(key, r, spec, reason)
	}
	input, _ := json.Marshal(in)
	return steps.Invoke{Key: key, Tool: steps.ToolKindMCP, Input: input, ReadOnly: tool.ReadOnly}
}
