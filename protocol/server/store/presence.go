// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"time"

	"github.com/robotelos/robotelos/protocol"
)

// Listener is one live subscription of one client to one conversation, as other
// processes see it. It is what lets a producer ask "is anyone listening?" before it
// spends anything on a message nobody would read.
type Listener struct {
	// AccountID is the conversation's home account.
	AccountID      string
	ConversationID string
	// ConnectionID identifies the subscription's connection; it is unique per server session.
	ConnectionID string
	ClientKind   string
	// Ephemeral is true when the client can receive ephemeral frames.
	Ephemeral  bool
	LeaseUntil time.Time
}

// Presence is the shared record of who is listening. It is separate from Store: a server
// that runs alone needs none, and a store need not implement it. A row lives for the
// lease and is renewed by Touch; a row that is not renewed expires on its own, so a
// crashed server leaves nothing behind that readers believe.
type Presence interface {
	// Touch records a listener and extends its lease from now.
	Touch(ctx context.Context, l Listener, lease time.Duration) error
	// Leave removes a listener. Removing one that is gone is not an error.
	Leave(ctx context.Context, accountID, conversationID, connectionID string) error
	// TouchBatch is Touch for many listeners at once: a server renews all its live
	// subscriptions with one call per interval instead of one call each.
	TouchBatch(ctx context.Context, ls []Listener, lease time.Duration) error
	// Listeners returns the listeners of a conversation whose lease has not expired.
	Listeners(ctx context.Context, accountID, conversationID string) ([]Listener, error)
}

// EphemeralBus carries ephemeral frames between server processes. Delivery is best
// effort and at most once: a frame that cannot be carried is dropped, never retried and
// never stored, because an ephemeral frame is not a business fact.
type EphemeralBus interface {
	// Publish sends a frame to every subscriber of the bus, including those in this
	// process. origin names the publisher, so a server can skip frames it delivered itself.
	Publish(ctx context.Context, origin string, f protocol.EphemeralFrame) error
	// Subscribe delivers every frame published on the bus until ctx ends. It blocks, and
	// reconnects by itself where the bus has a connection to keep.
	Subscribe(ctx context.Context, deliver func(origin string, f protocol.EphemeralFrame)) error
}

// InterestBus is an EphemeralBus that delivers only the conversations a process has said
// it is interested in. A server calls Watch when its first client subscribes to a
// conversation and calls the release function when the last one leaves, so a process
// is not woken for frames of conversations it has no listener for. Subscribe delivers
// only watched conversations. A successful Watch means interest was active before
// it returned. Frames remain best effort, including across listener reconnects.
type InterestBus interface {
	EphemeralBus
	Watch(ctx context.Context, conversationID string) (release func(), err error)
}
