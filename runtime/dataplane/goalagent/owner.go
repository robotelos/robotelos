// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"
	"fmt"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// ownerKey carries the owner of the turn's sender through the turn (withOwner).
type ownerKey struct{}

// turnOwner is the owner whose work the person's words in this turn can be about (ADR 0065 decision 4): the person, through this agent in
// this environment, when they are alone in the conversation. In a conversation with others the owner is zero, and only the work of that
// conversation is found, as before: nothing of what a person set up elsewhere is read where others read along (decision 7), until the
// answers to the owner's own words are kept apart there (robotelos/robotelos#594 slice 2). Without a sender, or without the conversation
// store, it is zero too.
func (a *Agent) turnOwner(ctx context.Context, account, conversation, sender string) (engine.Owner, error) {
	if sender == "" || a.AgentID == "" || a.Conversations == nil {
		return engine.Owner{}, nil
	}
	alone, err := Alone(a.Conversations)(ctx, account, conversation, sender)
	if err != nil {
		return engine.Owner{}, fmt.Errorf("goalagent: read who is in %s: %w", conversation, err)
	}
	if !alone {
		return engine.Owner{}, nil
	}
	return engine.Owner{Environment: a.Environment, Agent: a.AgentID, Principal: sender}, nil
}

// withOwner keeps the turn's owner in ctx, so that every read and every wish of the turn finds the same work.
func withOwner(ctx context.Context, o engine.Owner) context.Context {
	return context.WithValue(ctx, ownerKey{}, o)
}

// ownerOf is the turn's owner kept by withOwner; zero outside a turn.
func ownerOf(ctx context.Context) engine.Owner {
	o, _ := ctx.Value(ownerKey{}).(engine.Owner)
	return o
}
