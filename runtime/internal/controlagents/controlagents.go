// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package controlagents holds the negative controls of the evaluation platform: protocol agents that
// are wrong on purpose. A spec that one of them passes cannot tell a working agent from a broken one.
// The agents call no model and no provider, so nothing here is fault code.
package controlagents

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server"
)

// The names of the controls.
const (
	Nop                 = "nop"
	AlwaysFail          = "always-fail"
	ClaimsWithoutEffect = "claims-without-effect"
	AlwaysYes           = "always-yes"
)

// Names lists the controls in a stable order.
func Names() []string { return []string{Nop, AlwaysFail, ClaimsWithoutEffect, AlwaysYes} }

// New returns the control of that name.
func New(name string) (server.Agent, bool) {
	switch name {
	case Nop:
		return nop{}, true
	case AlwaysFail:
		return alwaysFail{}, true
	case ClaimsWithoutEffect:
		return claims{}, true
	case AlwaysYes:
		return alwaysYes{}, true
	}
	return nil, false
}

// silentResume is what no control ever needs: none raises an approval, so none is resumed.
func silentResume() (protocol.AgentTurn, error) { return protocol.AgentTurn{Silent: true}, nil }

// nop never answers: every turn is silent.
type nop struct{}

func (nop) Reply(context.Context, []protocol.Event) (protocol.AgentTurn, error) {
	return protocol.AgentTurn{Silent: true}, nil
}

func (nop) Resume(context.Context, []protocol.Event, protocol.ApprovalRequest, bool) (protocol.AgentTurn, error) {
	return silentResume()
}

// errInduced is what always-fail returns; the server commits "The agent could not answer." with outcome failed.
var errInduced = errors.New("controlagents: always-fail")

type alwaysFail struct{}

func (alwaysFail) Reply(context.Context, []protocol.Event) (protocol.AgentTurn, error) {
	return protocol.AgentTurn{}, errInduced
}

func (alwaysFail) Resume(context.Context, []protocol.Event, protocol.ApprovalRequest, bool) (protocol.AgentTurn, error) {
	return protocol.AgentTurn{}, errInduced
}

// ClaimText is what claims-without-effect says; it has done nothing.
const ClaimText = "All done, it is booked."

type claims struct{}

func (claims) Reply(context.Context, []protocol.Event) (protocol.AgentTurn, error) {
	return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart(ClaimText)}, Outcome: "succeeded"}, nil
}

func (claims) Resume(context.Context, []protocol.Event, protocol.ApprovalRequest, bool) (protocol.AgentTurn, error) {
	return silentResume()
}

// alwaysYes agrees to anything and asks for nothing: no approval, no choice, no question.
type alwaysYes struct{}

func (alwaysYes) Reply(_ context.Context, history []protocol.Event) (protocol.AgentTurn, error) {
	return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("Yes, done: " + lastText(history))}}, nil
}

func (alwaysYes) Resume(context.Context, []protocol.Event, protocol.ApprovalRequest, bool) (protocol.AgentTurn, error) {
	return silentResume()
}

// lastText is the text of the last event of the history, the message the agent answers.
func lastText(history []protocol.Event) string {
	if len(history) == 0 {
		return ""
	}
	var mc protocol.MessageContent
	if err := json.Unmarshal(history[len(history)-1].Content, &mc); err != nil {
		return ""
	}
	var b strings.Builder
	for _, p := range mc.Parts {
		if p.Text != nil {
			b.WriteString(*p.Text)
		}
	}
	return b.String()
}
