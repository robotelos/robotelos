// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"errors"
	"fmt"
)

// Pin is what a release freezes about the tool that carries a capability of the product catalog out (ADR 0058 decision 1): the
// server and the tool, what its owner declared and its server said about reading, and how the fields of the contract map to the
// fields of the tool. Nothing of it is read from the server at run time.
type Pin struct {
	Capability      string
	ContractVersion string
	ServerID        string
	Tool            string
	// Access is what the owner of the release declared the tool does; ReadOnlyHint is what the server said when the pin was made.
	Access       string
	ReadOnlyHint bool
	Input        map[string]string
	Output       map[string]string
}

// Carried is the release a call of a tool-carried capability acts for, and the pin of the capability in it. The engine reads it
// from the release the conversation of the run is admitted to; a provider never chooses a release, a server or a tool.
type Carried struct {
	AgentID           string
	ReleaseDigest     string
	EffectiveRevision string
	Pin               Pin
}

// errNotPinned means that the release of the run does not pin the capability, or that the run has no release.
var errNotPinned = errors.New("engine: the release of the run does not pin the capability")

// carriedFor is the pin of a tool-carried capability in the release the run's conversation is admitted to. It returns
// errNotPinned when the run names no agent, no release is admitted here, or the release has no pin of the capability.
func (e *Engine) carriedFor(ctx context.Context, st *runState, capability string) (*Carried, error) {
	if e.cfg.Agents == nil || st.Request.AgentID == "" {
		return nil, errNotPinned
	}
	agent, err := e.cfg.Agents.Admit(ctx, st.Account, st.Request.AgentID, st.Conversation, st.Request.Origin)
	if errors.Is(err, ErrRefused) {
		// The agent is not available to this conversation: an answer, and no release pins anything for it.
		return nil, errNotPinned
	}
	if err != nil {
		return nil, fmt.Errorf("admit the agent: %w", err)
	}
	if agent.Digest == "" || agent.EffectiveRevision == "" {
		// A pin made without an effective revision names no connection (ADR 0049), so it reaches no server.
		return nil, errNotPinned
	}
	for _, p := range agent.Capabilities {
		if p.Capability == capability {
			return &Carried{AgentID: st.Request.AgentID, ReleaseDigest: agent.Digest, EffectiveRevision: agent.EffectiveRevision, Pin: p}, nil
		}
	}
	return nil, errNotPinned
}
