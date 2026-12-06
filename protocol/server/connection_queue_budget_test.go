// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/transport"
)

type blockedQueueConn struct {
	entered chan struct{}
	once    sync.Once
}

func (c *blockedQueueConn) Send(ctx context.Context, _ []byte) error {
	c.once.Do(func() { close(c.entered) })
	<-ctx.Done()
	return ctx.Err()
}

func (*blockedQueueConn) Recv(context.Context) ([]byte, error) { return nil, transport.ErrClosed }
func (*blockedQueueConn) Close() error                         { return nil }

func TestSubscriptionsShareOneConnectionQueueBudget(t *testing.T) {
	one := store.StoredEvent{Seq: 1, Event: protocol.Event{Type: protocol.TypeMessage, Content: json.RawMessage(`{"text":"x"}`)}}
	two := one
	two.Seq = 2
	budget := 2 * eventSize(one)
	srv, err := New(limitCfg(func(c *Config) {
		c.FeedQueueBytes, c.ConnectionQueueBytes = budget, budget
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	se := &session{s: srv, p: Principal{ID: "par_a", Account: "acct"}}
	first := newSubscription(se, "conv_one", 0, true)
	second := newSubscription(se, "conv_two", 0, true)
	first.live, first.qtail = true, 0
	second.live, second.qtail = true, 0

	if !first.offer([]store.StoredEvent{one, two}, true) {
		t.Fatal("the first subscription should consume the shared budget")
	}
	if second.offer([]store.StoredEvent{one}, true) {
		t.Fatal("the second subscription exceeded the aggregate connection budget")
	}
	first.mu.Lock()
	queued := first.queueBytes
	first.mu.Unlock()
	second.mu.Lock()
	queued += second.queueBytes
	secondLive := second.live
	second.mu.Unlock()
	if queued > budget {
		t.Fatalf("aggregate queued bytes = %d, budget = %d", queued, budget)
	}
	if secondLive {
		t.Fatal("the over-budget subscription must fall back to journal pulling")
	}
	if got := se.deliveryQueueBytes.Load(); got != int64(budget) {
		t.Fatalf("charged bytes after over-budget fallback = %d, want %d", got, budget)
	}
	first.remove()
	if got := se.deliveryQueueBytes.Load(); got != 0 {
		t.Fatalf("charged bytes after the queued subscription is removed = %d, want 0", got)
	}
}

func TestConnectionQueueBudgetIncludesInFlightSend(t *testing.T) {
	event := store.StoredEvent{Seq: 1, Event: protocol.Event{Type: protocol.TypeMessage, Content: json.RawMessage(`{"text":"x"}`)}}
	queuedEvent := event
	queuedEvent.Seq = 2
	budget := 2 * eventSize(event)
	srv, err := New(limitCfg(func(c *Config) {
		c.FeedQueueBytes, c.ConnectionQueueBytes = budget, budget
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	conn := &blockedQueueConn{entered: make(chan struct{})}
	se := &session{s: srv, conn: conn, p: Principal{ID: "par_a", Account: "acct"}, ctx: ctx}
	sub := newSubscription(se, "conv_one", 0, true)
	sub.live, sub.qtail = true, 0
	if !sub.offer([]store.StoredEvent{event}, true) {
		t.Fatal("event was refused before reaching the connection budget")
	}
	done := make(chan bool, 1)
	go func() { done <- sub.drain(ctx) }()
	select {
	case <-conn.entered:
	case <-time.After(time.Second):
		t.Fatal("subscription did not enter the blocked send")
	}
	if !sub.offer([]store.StoredEvent{queuedEvent}, true) {
		t.Fatal("a second event did not queue behind the in-flight send")
	}
	if got := se.deliveryQueueBytes.Load(); got != int64(budget) {
		t.Fatalf("charged bytes while a batch is queued and one is in-flight = %d, want %d", got, budget)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("blocked send did not stop after session cancellation")
	}
	if got := se.deliveryQueueBytes.Load(); got != int64(eventSize(queuedEvent)) {
		t.Fatalf("charged bytes after failed send = %d, want the queued batch charge %d", got, eventSize(queuedEvent))
	}
	sub.discardQueued()
	if got := se.deliveryQueueBytes.Load(); got != 0 {
		t.Fatalf("charged bytes after subscription cleanup = %d, want 0", got)
	}
}
