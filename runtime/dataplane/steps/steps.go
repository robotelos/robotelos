// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package steps holds the message set a strategy answers with and the view of
// the Operation ledger it decides from (ADR 0021, ADR 0024). It does no I/O.
package steps

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// StrategyReact names the ReAct strategy of a run.
const StrategyReact = "react"

// Capabilities of the Operations of a ReAct run.
const (
	CapModelStep = "model.step"
	CapSay       = "conversation.say"
)

// ToolKindMCP is the kind of a pinned MCP tool: it says which tool provider runs a call.
const ToolKindMCP = "mcp"

// OpState is the state of an operation in the ledger.
type OpState string

// Operation states the message set refers to.
const (
	StateAuthorized  OpState = "AUTHORIZED"
	StateDispatching OpState = "DISPATCHING"
	StateUnknown     OpState = "UNKNOWN"
	StateSucceeded   OpState = "SUCCEEDED"
	StateFailed      OpState = "FAILED"
	StateCancelled   OpState = "CANCELLED"
)

// Codes of a settled call and of a stop.
const (
	ReasonNotLinked = "not_linked"
	// ReasonNotAllowed is a call the account may not make. ReasonInvalidArguments is a call whose
	// arguments do not fit the input schema of the tool. The engine settles both; react does not.
	ReasonNotAllowed       = "not_allowed"
	ReasonInvalidArguments = "invalid_arguments"
	// ReasonNoToolsInFinalStep is a tool request of the final model step, which offers no tools.
	// React settles it itself, so it is never sent.
	ReasonNoToolsInFinalStep = "no_tools_in_final_step"
	// ReasonNoRevision is an MCP tool call of a conversation pinned without an effective revision (ADR 0049): the
	// connections it may reach are not known, so react settles it itself and it is never sent.
	ReasonNoRevision = "no_revision"
	// ReasonNeedsApproval is a call of a tool that needs an approval or does not say that it needs none.
	// ReasonUserToken is a call of a tool that forwards the user's token. Neither is sent: there is no
	// approval flow and no token forwarding for ReAct yet.
	ReasonNeedsApproval = "needs_approval"
	ReasonUserToken     = "user_token"
	// ReasonReleaseInactive is a call whose release is not active, or cannot be confirmed active, when it
	// would be sent. ReasonNotSent is a call that failed before its tools/call was sent: the connection was
	// not found or could not be opened. The engine settles these; a call is never sent again.
	ReasonReleaseInactive = "release_inactive"
	ReasonNotSent         = "not_sent"
	// ReasonReleaseCheckUnavailable is a call whose release could not be checked: the checker failed on every try
	// within the step. Nothing was sent.
	ReasonReleaseCheckUnavailable = "release_check_unavailable"
	StopInternal                  = "INTERNAL"
)

// Request is what a strategy wants to happen next.
type Request interface{ isRequest() }

// Model asks the model for step number Step. A final step offers no tools.
type Model struct {
	Key   string
	Step  int
	Final bool
}

// Invoke runs a tool. Tool is the tool kind. A call with Local set never leaves
// the process: it is recorded already settled.
type Invoke struct {
	Key      string
	Tool     string
	Input    json.RawMessage
	ReadOnly bool
	Local    *Settled
}

// Settled is the outcome of a call that is not sent.
type Settled struct {
	State  OpState
	Reason string
}

// Emit posts the final answer.
type Emit struct {
	Key  string
	Text string
}

// Advance takes an unfinished Operation further.
type Advance struct{ Key string }

// Stop ends the run with a report.
type Stop struct {
	Code string
	Why  string
}

// Done completes the run.
type Done struct{}

func (Model) isRequest()   {}
func (Invoke) isRequest()  {}
func (Emit) isRequest()    {}
func (Advance) isRequest() {}
func (Stop) isRequest()    {}
func (Done) isRequest()    {}

// Ledger is the view of a run's Operations a strategy decides from.
type Ledger struct{ Ops []Op }

// Op is one Operation of the ledger.
type Op struct {
	Key        string
	Capability string
	State      OpState
	Attempt    int
	Result     json.RawMessage
	// Final is the frozen flag of a model step: it was asked for without tools.
	Final bool
}

// ToolPin is the frozen identity of the tool a call runs.
type ToolPin struct {
	Kind            string `json:"kind"`
	ServerID        string `json:"server_id"`
	ServerVersionID string `json:"server_version_id"`
	Server          string `json:"server"`
	Name            string `json:"name"`
	ToolVersionID   string `json:"tool_version_id"`
}

// ToolInput is the input of a tool Operation.
type ToolInput struct {
	Tool          ToolPin         `json:"tool"`
	ReadOnly      bool            `json:"read_only"`
	TimeoutMS     int64           `json:"timeout_ms"`
	AgentID       string          `json:"agent_id"`
	ReleaseDigest string          `json:"release_digest"`
	Arguments     json.RawMessage `json:"arguments"`
	CallID        string          `json:"call_id"`
	// EffectiveRevision is the revision of the release and its connections the call was made under (ADR 0049). It is
	// read when present and written only for an MCP tool call once the data plane stores revisions; empty is omitted.
	EffectiveRevision string `json:"effective_revision,omitempty"`
	// NeedsApproval and ForwardsUserToken are the send flags of the tool, frozen when the call is decided and
	// checked again by the engine when it would send. NeedsApproval is a tri-state: absent or null means that the
	// call needs an approval, so a row written without it is never sent.
	NeedsApproval     *bool `json:"needs_approval,omitempty"`
	ForwardsUserToken bool  `json:"forwards_user_token,omitempty"`
}

// MaySend says why a call may not be sent by its stored flags, or "" when they allow it.
func (in ToolInput) MaySend() string {
	switch {
	case in.NeedsApproval == nil || *in.NeedsApproval:
		return ReasonNeedsApproval
	case in.ForwardsUserToken:
		return ReasonUserToken
	}
	return ""
}

// DecodeToolInput reads the input of a tool Operation and refuses any other field.
func DecodeToolInput(raw []byte) (ToolInput, error) {
	var in ToolInput
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return ToolInput{}, fmt.Errorf("steps: decode tool input: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return ToolInput{}, errors.New("steps: decode tool input: data after the object")
	}
	return in, nil
}

// ModelKey is the key of model step k.
func ModelKey(k int) string { return "m" + strconv.Itoa(k) }

// ToolKey is the key of tool call i of model step k.
func ToolKey(k, i int) string { return ModelKey(k) + "/t" + strconv.Itoa(i) }

// SayKey is the key of the answer of model step k.
func SayKey(k int) string { return "r/say/" + ModelKey(k) }

// ParseModelKey returns the step number of a model step key. Steps are ordered
// by this number: as strings, m10 sorts before m9.
func ParseModelKey(key string) (int, bool) {
	k, err := strconv.Atoi(strings.TrimPrefix(key, "m"))
	if err != nil || k < 1 || key != ModelKey(k) {
		return 0, false
	}
	return k, true
}

// ToolOutput is the result of a tool Operation: {"text":...}, or {"is_error":true,"text":...} when the
// tool answered with an error. That is a result and not a failure of the call.
type ToolOutput struct {
	IsError bool   `json:"is_error,omitempty"`
	Text    string `json:"text"`
	// Capped says that the tool's result was larger than the platform keeps: Text is then a fixed marker and
	// holds no part of the result.
	Capped bool `json:"capped,omitempty"`
}

// ParseToolKey returns the model step number k and the call number i of a tool key m<k>/t<i>. Calls are
// ordered by these numbers: as strings, m10/t0 sorts before m2/t0.
func ParseToolKey(key string) (k, i int, ok bool) {
	model, call, found := strings.Cut(key, "/t")
	if !found {
		return 0, 0, false
	}
	k, ok = ParseModelKey(model)
	if !ok {
		return 0, 0, false
	}
	i, err := strconv.Atoi(call)
	if err != nil || i < 0 || key != ToolKey(k, i) {
		return 0, 0, false
	}
	return k, i, true
}
