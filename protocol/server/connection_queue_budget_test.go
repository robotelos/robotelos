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
	se := &session{s: srv, p: Principal{ID: "par_a", Account: "acct", Via: ViaDirect}}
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
	if got := se.deliveryQueue().Used(); got != int64(budget) {
		t.Fatalf("charged bytes after over-budget fallback = %d, want %d", got, budget)
	}
	first.remove()
	if got := se.deliveryQueue().Used(); got != 0 {
		t.Fatalf("charged bytes after the queued subscription is removed = %d, want 0", got)
	}
}

func TestSessionsShareOneProcessQueueBudget(t *testing.T) {
	event := store.StoredEvent{Seq: 1, Event: protocol.Event{Type: protocol.TypeMessage, Content: json.RawMessage(`{"text":"x"}`)}}
	budget := eventSize(event)
	srv, err := New(limitCfg(func(c *Config) {
		c.ConnectionQueueBytes = budget
		c.ProcessQueueBytes = budget
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	firstSession := &session{s: srv, p: Principal{ID: "par_first", Account: "acct", Via: ViaDirect}}
	secondSession := &session{s: srv, p: Principal{ID: "par_second", Account: "acct", Via: ViaDirect}}
	first := newSubscription(firstSession, "conv_one", 0, true)
	second := newSubscription(secondSession, "conv_two", 0, true)
	first.live, second.live = true, true
	if !first.offer([]store.StoredEvent{event}, true) {
		t.Fatal("first connection could not reserve its individual budget")
	}
	if second.offer([]store.StoredEvent{event}, true) {
		t.Fatal("individually valid subscriptions exceeded the shared process budget")
	}
	if got := srv.processQueue.Used(); got != int64(budget) {
		t.Fatalf("process queue usage = %d, want %d", got, budget)
	}
	if second.isLive() {
		t.Fatal("process-budget overflow must make subscription fall back to journal pulling")
	}
	first.remove()
	third := newSubscription(&session{s: srv, p: Principal{ID: "par_third", Account: "acct", Via: ViaDirect}}, "conv_three", 0, true)
	third.live = true
	if !third.offer([]store.StoredEvent{event}, true) {
		t.Fatal("process budget was not available after the first subscription released its charge")
	}
	third.remove()
	if got := srv.processQueue.Used(); got != 0 {
		t.Fatalf("process queue usage after release = %d, want 0", got)
	}
}

func TestDefaultProcessQueueBudgetSaturatesLargeLimits(t *testing.T) {
	maxInt := int(^uint(0) >> 1)
	for _, tc := range []struct {
		name string
		set  func(*Config)
	}{
		{name: "connection limit product", set: func(c *Config) { c.ConnectionQueueBytes = maxInt }},
		{name: "message limit product", set: func(c *Config) { c.Limits = protocol.Limits{MaxMessageBytes: maxInt} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, err := New(limitCfg(tc.set))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(srv.Close)
			se := &session{s: srv, p: Principal{ID: "par_large", Account: "acct", Via: ViaDirect}}
			if !se.deliveryQueue().Reserve(maxInt) {
				t.Fatal("default process budget overflowed below the positive per-connection cap")
			}
			if got := srv.processQueue.Used(); got != int64(maxInt) {
				t.Fatalf("saturated default process budget usage = %d, want %d", got, maxInt)
			}
		})
	}
}

func TestConnectionQueueBudgetIncludesInFlightSend(t *testing.T) {
	event := store.StoredEvent{Seq: 1, Event: protocol.Event{Type: protocol.TypeMessage, Content: json.RawMessage(`{"text":"x"}`)}}
	queuedEvent := event
	queuedEvent.Seq = 2
	budget := 2 * eventSize(event)
	rig := newFeedRig(t, func(c *Config) {
		c.FeedQueueBytes, c.ConnectionQueueBytes = budget, budget
	})
	creator := rig.dial(Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
	convID := rig.conversation(creator)
	f, err := rig.srv.acquireFeed(t.Context(), convID)
	if err != nil {
		t.Fatal(err)
	}
	defer rig.srv.releaseFeed(f)
	waitFor(t, time.Second, "the conversation feed to load its member projection", func() bool {
		return f.isMember("par_a")
	})
	f.mu.Lock()
	feedPos := f.pos
	f.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	conn := &blockedQueueConn{entered: make(chan struct{})}
	se := &session{s: rig.srv, conn: conn, p: Principal{ID: "par_a", Account: "acct", Via: ViaDirect}, ctx: ctx}
	sub := newSubscription(se, convID, feedPos, true)
	sub.sentUpToDate = true
	done := make(chan struct{})
	go func() {
		sub.run(ctx)
		close(done)
	}()
	waitFor(t, time.Second, "the subscription to join its live feed", func() bool { return sub.isLive() })
	event.Seq = feedPos + 1
	queuedEvent.Seq = feedPos + 2
	f.distribute([]store.StoredEvent{event}, true)
	select {
	case <-conn.entered:
	case <-time.After(time.Second):
		t.Fatal("subscription did not enter the blocked send")
	}
	f.distribute([]store.StoredEvent{queuedEvent}, true)
	if got := se.deliveryQueue().Used(); got != int64(budget) {
		t.Fatalf("charged bytes while a batch is queued and one is in-flight = %d, want %d", got, budget)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("subscription run did not stop after session cancellation")
	}
	if got := se.deliveryQueue().Used(); got != 0 {
		t.Fatalf("charged bytes after subscription run cleanup = %d, want 0", got)
	}
}
