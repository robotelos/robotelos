// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// ownerKey carries the owner of the turn's sender through the turn (withOwner).
type ownerKey struct{}

// turnOwner is the owner whose work the person's words in this turn can be about (ADR 0065 decision 4): the person, through this agent in
// this environment, when they are alone in the conversation. In a conversation with others the owner is zero, and only the work of that
// conversation is found, as before: nothing of what a person set up elsewhere is read where others read along (decision 7), until the
// answers to the owner's own words are kept apart there (robotelos/robotelos#594 slice 2). Without a sender, or without the conversation
// store, or when who is in the conversation cannot be read, it is zero too.
func (a *Agent) turnOwner(ctx context.Context, account, conversation, sender string) engine.Owner {
	if sender == "" || a.AgentID == "" || a.Conversations == nil {
		return engine.Owner{}
	}
	alone, err := Alone(a.Conversations)(ctx, account, conversation, sender)
	if err != nil {
		// Who reads along is not known: the turn finds the conversation's work only, which tells nobody else anything.
		a.log().Warn("goalagent: who is in the conversation cannot be read; only its own work is found", "conversation", conversation, "error", err)
		return engine.Owner{}
	}
	if !alone {
		return engine.Owner{}
	}
	return engine.Owner{Environment: a.Environment, Agent: a.AgentID, Principal: sender}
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

// workLimit is the fact that a new goal was not started because the person started as many as the rate allows within a minute: they may
// ask again in a moment. It names no number: the reason is enough to say what to do.
func workLimit(id string) narrator.Fact {
	return narrator.Fact{ID: id, Kind: narrator.KindWorkLimit, Data: map[string]any{"reason": "RATE"}}
}

// workNoOwner says that a request was not started because no verified person asked for it (ADR 0065 decision 2).
func workNoOwner(id string) narrator.Fact {
	return narrator.Fact{ID: id, Kind: narrator.KindWorkLimit, Data: map[string]any{"reason": "NOT_SIGNED_IN"}}
}
