// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package a2abinding

import (
	"context"
	"encoding/json"
	"errors"
)

// ErrAgentNotFound is what a Directory returns for an agent that is unknown, belongs to another
// account or is not public. The binding answers all three the same way, so a caller cannot learn
// that an agent of another account exists.
var ErrAgentNotFound = errors.New("a2abinding: agent not found")

// Directory is the read side of the agents an account has made reachable through A2A. The gateway
// implements it over the released agents; the binding never sees how.
//
// PublicAgent returns the agent called name in account if it is public, and ErrAgentNotFound
// otherwise. The account is the caller's own, taken from the token, never from the request.
type Directory interface {
	PublicAgent(ctx context.Context, account, name string) (Agent, error)
}

// Agent is what the card shows of an agent. It has no field for the prompt template: the template
// is tenant content and never leaves through A2A.
type Agent struct {
	Name        string
	Description string
	Version     string
	Args        []Arg
	Output      Output
}

// Arg is one argument of the agent's prompt, shown to callers so that they can send it.
type Arg struct {
	Name        string
	Description string
	Required    bool
}

// OutputMode is the kind of answer the agent promises.
type OutputMode string

// The output modes of a prompt. The zero value is text.
const (
	OutputText   OutputMode = "text"
	OutputObject OutputMode = "object"
	OutputArray  OutputMode = "array"
	OutputEnum   OutputMode = "enum"
)

// Output is the output contract of the agent.
type Output struct {
	Mode       OutputMode
	Schema     json.RawMessage // JSON Schema for object and array
	EnumValues []string        // for enum
	Strict     bool
}

// structured reports whether the answer is JSON (every mode but text). Arrays and enums are
// wrapped in an object when they are produced.
func (o Output) structured() bool { return o.Mode != "" && o.Mode != OutputText }
