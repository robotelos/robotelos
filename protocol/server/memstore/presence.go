// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package memstore

import (
	"context"
	"sync"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// Presence is the in-memory store.Presence. Servers that share one Presence in a test
// see each other's listeners, as servers sharing a database do.
type Presence struct {
	now func() time.Time

	mu   sync.Mutex
	rows map[presenceKey]store.Listener
}

type presenceKey struct{ conversation, connection string }

var _ store.Presence = (*Presence)(nil)

// NewPresence returns an empty Presence. now defaults to time.Now.
func NewPresence(now func() time.Time) *Presence {
	if now == nil {
		now = time.Now
	}
	return &Presence{now: now, rows: map[presenceKey]store.Listener{}}
}

// Touch implements store.Presence.
func (p *Presence) Touch(_ context.Context, l store.Listener, lease time.Duration) error {
	l.LeaseUntil = p.now().Add(lease)
	p.mu.Lock()
	p.rows[presenceKey{l.ConversationID, l.ConnectionID}] = l
	p.mu.Unlock()
	return nil
}

// Leave implements store.Presence.
func (p *Presence) Leave(_ context.Context, accountID, conversationID, connectionID string) error {
	p.mu.Lock()
	k := presenceKey{conversationID, connectionID}
	if l, ok := p.rows[k]; ok && l.AccountID == accountID {
		delete(p.rows, k)
	}
	p.mu.Unlock()
	return nil
}

// Listeners implements store.Presence.
func (p *Presence) Listeners(_ context.Context, accountID, conversationID string) ([]store.Listener, error) {
	now := p.now()
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []store.Listener
	for k, l := range p.rows {
		switch {
		case !l.LeaseUntil.After(now):
			delete(p.rows, k) // expired: nobody believes it, so it can go
		case l.ConversationID == conversationID && l.AccountID == accountID:
			out = append(out, l)
		}
	}
	return out, nil
}

// Bus is the in-memory store.EphemeralBus. Servers that share one Bus in a test deliver
// to each other's clients, as servers sharing a database notification channel do.
type Bus struct {
	mu   sync.Mutex
	subs map[*busSub]struct{}
}

type busSub struct{ queue chan busMsg }

type busMsg struct {
	origin string
	frame  protocol.EphemeralFrame
}

var _ store.EphemeralBus = (*Bus)(nil)

// NewBus returns a bus with no subscribers.
func NewBus() *Bus { return &Bus{subs: map[*busSub]struct{}{}} }

// busQueue bounds what a slow subscriber can hold. Beyond it frames are dropped: an
// ephemeral frame is never worth blocking a producer for.
const busQueue = 1024

// Subscribers is how many are subscribed now. A server subscribes in the background after it is made, and a frame
// published before that reaches nobody, so a test that publishes once waits for this first.
func (b *Bus) Subscribers() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.subs)
}

// Publish implements store.EphemeralBus.
func (b *Bus) Publish(_ context.Context, origin string, f protocol.EphemeralFrame) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for s := range b.subs {
		select {
		case s.queue <- busMsg{origin, f}:
		default: // full: dropped
		}
	}
	return nil
}

// Subscribe implements store.EphemeralBus.
func (b *Bus) Subscribe(ctx context.Context, deliver func(origin string, f protocol.EphemeralFrame)) error {
	s := &busSub{queue: make(chan busMsg, busQueue)}
	b.mu.Lock()
	b.subs[s] = struct{}{}
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.subs, s)
		b.mu.Unlock()
	}()
	for {
		select {
		case m := <-s.queue:
			deliver(m.origin, m.frame)
		case <-ctx.Done():
			return nil
		}
	}
}

// TouchBatch implements store.Presence.
func (p *Presence) TouchBatch(ctx context.Context, ls []store.Listener, lease time.Duration) error {
	for _, l := range ls {
		if err := p.Touch(ctx, l, lease); err != nil {
			return err
		}
	}
	return nil
}

// Node returns a view of the bus for one server process. It implements
// store.InterestBus: its subscriber receives only the conversations the process
// watches, as a server on a real bus would.
func (b *Bus) Node() *BusNode { return &BusNode{bus: b, watched: map[string]int{}} }

// BusNode is one process's interest in a shared Bus.
type BusNode struct {
	bus *Bus

	mu      sync.Mutex
	watched map[string]int
}

var _ store.InterestBus = (*BusNode)(nil)

// Publish implements store.EphemeralBus.
func (n *BusNode) Publish(ctx context.Context, origin string, f protocol.EphemeralFrame) error {
	return n.bus.Publish(ctx, origin, f)
}

// Subscribe implements store.EphemeralBus: only watched conversations are delivered.
func (n *BusNode) Subscribe(ctx context.Context, deliver func(origin string, f protocol.EphemeralFrame)) error {
	return n.bus.Subscribe(ctx, func(origin string, f protocol.EphemeralFrame) {
		n.mu.Lock()
		interested := n.watched[f.ConversationID] > 0
		n.mu.Unlock()
		if interested {
			deliver(origin, f)
		}
	})
}

// Watch implements store.InterestBus.
func (n *BusNode) Watch(_ context.Context, conversationID string) (func(), error) {
	n.mu.Lock()
	n.watched[conversationID]++
	n.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			n.mu.Lock()
			n.watched[conversationID]--
			if n.watched[conversationID] <= 0 {
				delete(n.watched, conversationID)
			}
			n.mu.Unlock()
		})
	}, nil
}
