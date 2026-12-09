// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestCommitPayloadRoundTrip(t *testing.T) {
	for _, id := range []string{"conv_a", "conv:with:colons", "c"} {
		got, head, ok := parseCommitPayload(commitPayload(id, 42))
		if !ok || got != id || head != 42 {
			t.Fatalf("%q: got %q %d %v", id, got, head, ok)
		}
	}
	for _, bad := range []string{"", "nohead", ":5", "conv:x", "conv:-1"} {
		if _, _, ok := parseCommitPayload(bad); ok {
			t.Fatalf("%q was accepted", bad)
		}
	}
}

func TestCommitChannelsSpreadOverShards(t *testing.T) {
	s := New(nil)
	seen := map[string]int{}
	for i := range 640 {
		seen[s.commitChannel("conv_"+string(rune('a'+i%26))+string(rune('a'+i/26%26))+string(rune('0'+i%10)))]++
	}
	if len(seen) < DefaultCommitShards/2 {
		t.Fatalf("640 conversations used only %d of %d channels", len(seen), DefaultCommitShards)
	}
	one := New(nil, WithCommitShards(1))
	if one.commitChannel("a") != one.commitChannel("b") {
		t.Fatal("one shard must be one channel")
	}
	if New(nil, WithNotifyPrefix("x")).commitChannel("a")[:4] != "x_c_" {
		t.Fatal("the prefix is not used")
	}
}

func TestPollIsLongWhileTheListenerIsConnected(t *testing.T) {
	l := NewListener("")
	defer l.Close()
	s := New(nil, WithListener(l))
	defer func() { _ = s.Close() }()
	if got := s.pollNow("example"); got != 2*time.Second {
		t.Fatalf("not connected: poll %v, want 2s", got)
	}
	l.mu.Lock()
	l.connected = true
	l.active = map[string]bool{"example": true}
	l.mu.Unlock()
	if got := s.pollNow("example"); got != 30*time.Second {
		t.Fatalf("connected: poll %v, want 30s", got)
	}
	fixed := New(nil, WithListener(l), WithPollInterval(time.Second))
	defer func() { _ = fixed.Close() }()
	if got := fixed.pollNow("example"); got != time.Second {
		t.Fatalf("an explicit interval must win, got %v", got)
	}
	plain := New(nil)
	if got := plain.pollNow("example"); got != 100*time.Millisecond {
		t.Fatalf("without notifications: poll %v, want 100ms", got)
	}
}

// A batch of notifications that could not be sent is kept for the next flush: the longer poll
// leans on notifications arriving.
func TestFailedNotifyBatchIsKept(t *testing.T) {
	db, err := sql.Open("pgx", "postgres://nobody@127.0.0.1:1/none?connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	l := NewListener("")
	defer l.Close()
	s := New(db, WithListener(l))
	defer func() { _ = s.Close() }()
	s.queueCommit("conv_k", 7)
	s.queueTurn()
	time.Sleep(150 * time.Millisecond) // several flushes, all failing
	// A flush may be in flight at any instant, with the batch taken: look often, and require it back in
	// the queue most of the time. A dropped batch would be there at none of them.
	kept := 0
	for range 20 {
		s.outMu.Lock()
		if s.outbox["conv_k"] == 7 && s.outTurn {
			kept++
		}
		s.outMu.Unlock()
		time.Sleep(5 * time.Millisecond)
	}
	if kept < 10 {
		t.Fatalf("the failed batch was dropped: it was queued at %d of 20 looks", kept)
	}
}

func TestCanceledJournalWaitsDoNotKeepIdleEntries(t *testing.T) {
	db, err := sql.Open("pgx", "postgres://nobody@127.0.0.1:1/none")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	s := New(db)
	defer func() { _ = s.Close() }()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for i := range 500 {
		if err := s.Wait(ctx, fmt.Sprintf("conv_%d", i), 0); !errors.Is(err, context.Canceled) {
			t.Fatalf("Wait = %v, want cancellation", err)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if n := len(s.wake); n != 0 {
		t.Fatalf("canceled waits left %d registry entries", n)
	}
}

func TestWaiterReleaseDoesNotRemoveAnotherWaiterOrGeneration(t *testing.T) {
	s := New(nil)
	defer func() { _ = s.Close() }()
	const id = "conv_shared"
	first := s.waiterFor(id)
	second := s.waiterFor(id)
	if first != second {
		t.Fatal("two concurrent waiters did not share the same wake-up")
	}
	s.releaseWaiter(id, first)
	s.signal(id, 17)
	select {
	case <-second.ch:
		if second.head != 17 {
			t.Fatalf("signal head = %d, want 17", second.head)
		}
	default:
		t.Fatal("first release removed the second waiter's wake-up")
	}
	next := s.waiterFor(id)
	s.releaseWaiter(id, second)
	s.signal(id, 19)
	select {
	case <-next.ch:
		if next.head != 19 {
			t.Fatalf("signal head = %d, want 19", next.head)
		}
	default:
		t.Fatal("old waiter cleanup removed the next generation")
	}
	s.releaseWaiter(id, next)
}
