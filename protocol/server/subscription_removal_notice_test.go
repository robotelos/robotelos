// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/transport"
)

// startLiveIdle runs a live subscription with an empty queue and returns once its sending
// goroutine is parked in drain's wait, so a later state change cannot be seen before the wait.
func startLiveIdle(t *testing.T, ctx context.Context) (*subscription, transport.Conn, chan struct{}) {
	t.Helper()
	r := newFeedRig(t, nil)
	peer, conn := transport.Pipe()
	t.Cleanup(func() { _ = peer.Close() })
	se := &session{s: r.srv, p: Principal{ID: "par_a", Account: "acct", Via: ViaDirect}, conn: conn, ctx: context.Background(), transport: "test"}
	sub := newSubscription(se, "conv_x", 0, true)
	sub.live, sub.atHead = true, true
	done := make(chan struct{})
	go func() {
		defer close(done)
		sub.run(ctx)
	}()
	waitDrainParked(t)
	return sub, peer, done
}

// waitDrainParked waits until a goroutine is blocked in the select of subscription.drain.
func waitDrainParked(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	buf := make([]byte, 1<<20)
	for time.Now().Before(deadline) {
		n := runtime.Stack(buf, true)
		for g := range strings.SplitSeq(string(buf[:n]), "\n\n") {
			if strings.Contains(g, "[select") && strings.Contains(g, "(*subscription).drain") {
				return
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("the subscription never waited in drain")
}

// applyRemovalWithoutWake sets the state remove sets, but does not wake the sender: only the
// cancellation of the send context can end its wait.
func applyRemovalWithoutWake(sub *subscription) {
	sub.mu.Lock()
	sub.cancelSend()
	sub.removed, sub.live, sub.queue, sub.queueBytes = true, false, nil, 0
	sub.mu.Unlock()
}

func waitRunDone(t *testing.T, done chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("run did not return")
	}
}

func recvPush(t *testing.T, peer transport.Conn, wait time.Duration) (protocol.Push, bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	msg, err := peer.Recv(ctx)
	if err != nil {
		return protocol.Push{}, false
	}
	var got protocol.Push
	if err := json.Unmarshal(msg, &got); err != nil {
		t.Fatal(err)
	}
	return got, true
}

func TestRemovalWonByCanceledSendStillSendsResnapshot(t *testing.T) {
	sub, peer, done := startLiveIdle(t, context.Background())
	applyRemovalWithoutWake(sub)
	waitRunDone(t, done)
	got, ok := recvPush(t, peer, time.Second)
	if !ok {
		t.Fatal("the removed participant was not told: no resnapshot after the canceled send ended run")
	}
	if got.Push != protocol.PushResnapshot {
		t.Fatalf("first push after removal was %q; want %q", got.Push, protocol.PushResnapshot)
	}
	if extra, ok := recvPush(t, peer, 20*time.Millisecond); ok {
		t.Fatalf("unexpected push after the resnapshot: %q", extra.Push)
	}
}

func TestSubscriptionEndedWithoutRemovalSendsNoResnapshot(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	_, peer, done := startLiveIdle(t, ctx)
	cancel() // the connection or the unsubscribe ends the stream; the member was not removed
	waitRunDone(t, done)
	if got, ok := recvPush(t, peer, 50*time.Millisecond); ok {
		t.Fatalf("a member that was not removed got push %q; want none", got.Push)
	}
}

func TestEventWrittenAfterRemovalDoesNotReachRemovedParticipant(t *testing.T) {
	sub, peer, done := startLiveIdle(t, context.Background())
	applyRemovalWithoutWake(sub)
	after := []store.StoredEvent{{Seq: 1, Event: protocol.Event{Type: protocol.TypeMessage, Content: json.RawMessage(`"after removal"`)}}}
	if sub.offer(after, true) {
		t.Fatal("the removed subscription accepted an event written after the removal")
	}
	waitRunDone(t, done)
	got, ok := recvPush(t, peer, time.Second)
	if !ok || got.Push != protocol.PushResnapshot {
		t.Fatalf("first push after removal was %q (received %v); want only %q", got.Push, ok, protocol.PushResnapshot)
	}
	if extra, ok := recvPush(t, peer, 20*time.Millisecond); ok {
		t.Fatalf("the removed participant received %q after the resnapshot", extra.Push)
	}
}
