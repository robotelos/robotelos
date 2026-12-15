// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/transport"
)

type firstSendGate struct {
	transport.Conn
	entered       chan struct{}
	release       chan struct{}
	calls         atomic.Int32
	ignoreContext bool
}

func (c *firstSendGate) Send(ctx context.Context, msg []byte) error {
	if c.calls.Add(1) == 1 {
		close(c.entered)
		if c.ignoreContext {
			<-c.release
			return c.Conn.Send(context.Background(), msg)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		select {
		case <-c.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return c.Conn.Send(ctx, msg)
}

// SendGeneration marks the gate as a binding that can cancel a write it has not completed.
func (c *firstSendGate) SendGeneration(ctx context.Context, msg []byte, _ bool) error {
	return c.Send(ctx, msg)
}

func TestRevocationStopsBatchAfterNonCancellableWrite(t *testing.T) {
	r := newFeedRig(t, func(c *Config) {
		limits := protocol.DefaultLimits()
		limits.MaxMessageBytes = 1024
		c.Limits = limits
	})
	peer, conn := transport.Pipe()
	gate := &firstSendGate{Conn: conn, entered: make(chan struct{}), release: make(chan struct{}), ignoreContext: true}
	se := &session{s: r.srv, p: Principal{ID: "par_a"}, conn: gate, ctx: context.Background(), transport: "test"}
	sub := newSubscription(se, "conv_x", 0, true)
	content := json.RawMessage(`"` + strings.Repeat("x", 100) + `"`)
	batch := []store.StoredEvent{
		{Seq: 1, Event: protocol.Event{Type: protocol.TypeMessage, Content: content}},
		{Seq: 2, Event: protocol.Event{Type: protocol.TypeMessage, Content: content}},
	}
	sub.live, sub.queue, sub.queueBytes, sub.atHead = true, batch, 2*eventSize(batch[0]), true
	f := &feed{live: map[*subscription]struct{}{sub: {}}, members: map[string]bool{"par_a": true}}
	done := make(chan bool, 1)
	go func() { done <- sub.drain(context.Background()) }()
	<-gate.entered
	participant := "par_a"
	f.distribute([]store.StoredEvent{{
		Seq: 3,
		Event: protocol.Event{
			Type: protocol.TypeParticipant, StateKey: &participant,
			Content: json.RawMessage(`{"membership":"leave"}`),
		},
	}}, true)
	close(gate.release)
	if <-done {
		t.Fatal("drain kept the subscription alive after revocation")
	}
	if calls := gate.calls.Load(); calls != 2 {
		t.Fatalf("transport Send was called %d times; want the in-flight frame plus a resnapshot notice", calls)
	}
	for i, want := range []string{protocol.PushFrames, protocol.PushResnapshot} {
		msg, err := peer.Recv(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		var got protocol.Push
		if err := json.Unmarshal(msg, &got); err != nil {
			t.Fatal(err)
		}
		if got.Push != want {
			t.Fatalf("push %d was %q; want %q", i, got.Push, want)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if msg, err := peer.Recv(ctx); err == nil {
		t.Fatalf("unexpected extra post-revocation message %s", msg)
	}
	_ = peer.Close()
}

func TestRevocationDropsUnsentFramesFromBlockedBatch(t *testing.T) {
	r := newFeedRig(t, func(c *Config) {
		limits := protocol.DefaultLimits()
		limits.MaxMessageBytes = 1024
		c.Limits = limits
	})
	peer, conn := transport.Pipe()
	gate := &firstSendGate{Conn: conn, entered: make(chan struct{}), release: make(chan struct{})}
	se := &session{s: r.srv, p: Principal{ID: "par_a"}, conn: gate, ctx: context.Background(), transport: "test"}
	sub := newSubscription(se, "conv_x", 0, true)
	content := json.RawMessage(`"` + strings.Repeat("x", 100) + `"`)
	batch := []store.StoredEvent{
		{Seq: 1, Event: protocol.Event{Type: protocol.TypeMessage, Content: content}},
		{Seq: 2, Event: protocol.Event{Type: protocol.TypeMessage, Content: content}},
	}
	sub.live, sub.queue, sub.queueBytes, sub.atHead = true, batch, 2*eventSize(batch[0]), true
	f := &feed{
		live:    map[*subscription]struct{}{sub: {}},
		members: map[string]bool{"par_a": true},
	}
	done := make(chan bool, 1)
	go func() { done <- sub.drain(context.Background()) }()
	<-gate.entered // the first frame is in flight; the second has not been sent
	participant := "par_a"
	f.distribute([]store.StoredEvent{{
		Seq: 3,
		Event: protocol.Event{
			Type: protocol.TypeParticipant, StateKey: &participant,
			Content: json.RawMessage(`{"membership":"leave"}`),
		},
	}}, true)
	close(gate.release)
	if <-done {
		t.Fatal("drain kept the subscription alive after revocation")
	}
	if calls := gate.calls.Load(); calls != 2 {
		t.Fatalf("transport Send was called %d times; want the canceled frame plus a resnapshot notice", calls)
	}
	msg, err := peer.Recv(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got protocol.Push
	if err := json.Unmarshal(msg, &got); err != nil {
		t.Fatal(err)
	}
	if got.Push != protocol.PushResnapshot {
		t.Fatalf("first transmitted push after the blocked write was %q; want revocation resnapshot", got.Push)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if msg, err := peer.Recv(ctx); err == nil {
		t.Fatalf("unexpected extra post-revocation message %s", msg)
	}
	_ = peer.Close()
}
