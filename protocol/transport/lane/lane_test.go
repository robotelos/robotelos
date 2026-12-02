// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lane_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/transport"
	"github.com/robotelos/robotelos/protocol/transport/lane"
	"github.com/robotelos/robotelos/protocol/transport/lane/lanetest"
)

func pair(t *testing.T, maxPacket int) (a, b transport.Conn, la *lanetest.Lane) {
	t.Helper()
	la, lb := lanetest.Pair(maxPacket)
	a, b = lane.New(la, lane.Options{}), lane.New(lb, lane.Options{})
	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
	return a, b, la
}

func recv(t *testing.T, c transport.Conn) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	m, err := c.Recv(ctx)
	if err != nil {
		t.Fatalf("Recv: %v", err)
	}
	return m
}

func TestMessagesOfEverySizeArriveWholeAndInOrder(t *testing.T) {
	a, b, la := pair(t, 64)
	var want [][]byte
	for _, n := range []int{0, 1, 58, 59, 60, 61, 64, 200, 5000} { // around the payload of one packet
		want = append(want, bytes.Repeat([]byte{byte(n)}, n))
	}
	for _, m := range want {
		if err := a.Send(t.Context(), m); err != nil {
			t.Fatalf("Send(%d bytes): %v", len(m), err)
		}
	}
	for i, m := range want {
		if got := recv(t, b); !bytes.Equal(got, m) {
			t.Fatalf("message %d: got %d bytes, want %d", i, len(got), len(m))
		}
	}
	if sent := la.Sent(); sent <= len(want) {
		t.Errorf("only %d packets for %d messages: nothing was split", sent, len(want))
	}
	if la.Largest() > 64 {
		t.Errorf("a packet of %d bytes exceeds the lane's limit of 64", la.Largest())
	}
}

func TestAMessageIsSplitIntoAsFewPacketsAsPossible(t *testing.T) {
	a, b, la := pair(t, 100)
	payload := 100 - lane.HeaderSize
	if err := a.Send(t.Context(), make([]byte, 3*payload)); err != nil {
		t.Fatal(err)
	}
	recv(t, b)
	if got := la.Sent(); got != 3 {
		t.Errorf("%d packets for a message of three full payloads", got)
	}
}

func TestMessagesOfSeveralSendersNeverInterleave(t *testing.T) {
	a, b, _ := pair(t, 48)
	const senders, each = 8, 20
	var wg sync.WaitGroup
	for s := range senders {
		wg.Go(func() {
			for i := range each {
				msg := bytes.Repeat([]byte{byte('a' + s)}, 100+i*7)
				if err := a.Send(t.Context(), msg); err != nil {
					t.Errorf("sender %d: %v", s, err)
					return
				}
			}
		})
	}
	counts := map[byte]int{}
	for range senders * each {
		m := recv(t, b)
		for _, c := range m {
			if c != m[0] {
				t.Fatalf("a message mixes the bytes of two senders: %q", m[:20])
			}
		}
		counts[m[0]]++
	}
	wg.Wait()
	for s := range senders {
		if counts[byte('a'+s)] != each {
			t.Errorf("sender %d: %d messages arrived, want %d", s, counts[byte('a'+s)], each)
		}
	}
}

func TestALostPacketBreaksTheConnectionSoThatTheClientResumes(t *testing.T) {
	a, b, la := pair(t, 64)
	la.DropSent(2) // the third packet never arrives
	for i := range 4 {
		if err := a.Send(t.Context(), []byte(fmt.Sprintf("message %d", i))); err != nil {
			t.Fatalf("Send %d: %v", i, err)
		}
	}
	if got := string(recv(t, b)); got != "message 0" {
		t.Fatalf("first message %q", got)
	}
	if got := string(recv(t, b)); got != "message 1" {
		t.Fatalf("second message %q", got)
	}
	_, err := b.Recv(t.Context())
	if !errors.Is(err, transport.ErrClosed) || !errors.Is(err, lane.ErrGap) {
		t.Fatalf("after a gap Recv = %v, want ErrClosed and ErrGap", err)
	}
	// The break is visible to the sender too: it must not go on talking into a connection
	// the other side has given up.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if err := a.Send(t.Context(), []byte("more")); errors.Is(err, transport.ErrClosed) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Error("the sender kept sending into a broken connection")
}

func TestAReorderedPacketIsAGapAndADuplicateIsIgnored(t *testing.T) {
	t.Run("duplicate", func(t *testing.T) {
		a, b, la := pair(t, 64)
		la.DuplicateSent(1)
		for i := range 3 {
			if err := a.Send(t.Context(), []byte(fmt.Sprintf("m%d", i))); err != nil {
				t.Fatal(err)
			}
		}
		for i := range 3 {
			if got := string(recv(t, b)); got != fmt.Sprintf("m%d", i) {
				t.Fatalf("message %d = %q", i, got)
			}
		}
	})
	t.Run("reorder", func(t *testing.T) {
		a, b, la := pair(t, 64)
		la.SwapSent(1) // the second and third packets change places
		for i := range 4 {
			if err := a.Send(t.Context(), []byte(fmt.Sprintf("m%d", i))); err != nil {
				t.Fatal(err)
			}
		}
		recv(t, b)
		if _, err := b.Recv(t.Context()); !errors.Is(err, lane.ErrGap) {
			t.Errorf("a reordered packet: %v, want ErrGap", err)
		}
	})
}

func TestWhatCannotBeAMessageBreaksTheConnectionOrIsRefused(t *testing.T) {
	t.Run("a message above the limit is refused by the sender", func(t *testing.T) {
		la, _ := lanetest.Pair(64)
		a := lane.New(la, lane.Options{MaxMessage: 1000})
		t.Cleanup(func() { _ = a.Close() })
		if err := a.Send(t.Context(), make([]byte, 1001)); !errors.Is(err, lane.ErrTooLarge) {
			t.Errorf("Send = %v, want ErrTooLarge", err)
		}
		if err := a.Send(t.Context(), make([]byte, 1000)); err != nil {
			t.Errorf("a message at the limit: %v", err)
		}
	})
	t.Run("a message above the limit breaks the receiver", func(t *testing.T) {
		la, lb := lanetest.Pair(64)
		a, b := lane.New(la, lane.Options{}), lane.New(lb, lane.Options{MaxMessage: 500})
		t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
		if err := a.Send(t.Context(), make([]byte, 2000)); err != nil {
			t.Fatal(err)
		}
		if _, err := b.Recv(t.Context()); !errors.Is(err, lane.ErrTooLarge) {
			t.Errorf("Recv = %v, want ErrTooLarge", err)
		}
	})
	t.Run("garbage breaks the receiver", func(t *testing.T) {
		for name, pkt := range map[string][]byte{"empty": {}, "short": {1, 2}, "unknown version": {9, 0, 0, 0, 0, 3}, "no first chunk": {1, 0, 0, 0, 0, 2, 'x'}} {
			la, lb := lanetest.Pair(64)
			b := lane.New(lb, lane.Options{})
			_ = la.SendRaw(pkt)
			if _, err := b.Recv(t.Context()); !errors.Is(err, lane.ErrProtocol) {
				t.Errorf("%s: Recv = %v, want ErrProtocol", name, err)
			}
			_ = b.Close()
		}
	})
}

func TestCloseEndsThePeerAfterTheQueuedMessagesAndIsIdempotent(t *testing.T) {
	a, b, _ := pair(t, 64)
	if err := a.Send(t.Context(), []byte("last words")); err != nil {
		t.Fatal(err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	if err := a.Close(); err != nil {
		t.Errorf("a second Close: %v", err)
	}
	if got := string(recv(t, b)); got != "last words" {
		t.Errorf("queued message %q", got)
	}
	if _, err := b.Recv(t.Context()); !errors.Is(err, transport.ErrClosed) {
		t.Errorf("Recv after the peer closed = %v", err)
	}
	if err := a.Send(t.Context(), []byte("x")); !errors.Is(err, transport.ErrClosed) {
		t.Errorf("Send after Close = %v", err)
	}
}

func TestRecvReturnsWhenItsContextEnds(t *testing.T) {
	_, b, _ := pair(t, 64)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := b.Recv(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Recv = %v", err)
	}
}

// A lane that loses the last packet of a burst shows no gap: no later packet reveals it. A
// connection that is meant to notice sends keepalive packets that carry a sequence number, so the
// loss shows within one interval, and an idle, healthy connection is not disturbed by them.
func TestAKeepaliveRevealsAPacketLostAtTheEnd(t *testing.T) {
	la, lb := lanetest.Pair(64)
	a := lane.New(la, lane.Options{KeepAlive: 20 * time.Millisecond})
	b := lane.New(lb, lane.Options{KeepAlive: 20 * time.Millisecond})
	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
	la.DropSent(0) // the one and only message is lost
	if err := a.Send(t.Context(), []byte("the last words")); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	started := time.Now()
	if _, err := b.Recv(ctx); !errors.Is(err, lane.ErrGap) {
		t.Fatalf("Recv = %v, want ErrGap", err)
	}
	if took := time.Since(started); took > time.Second {
		t.Errorf("the loss was noticed after %v", took)
	}
}

func TestKeepalivesDoNotDisturbAnIdleConnectionOrShowUpAsMessages(t *testing.T) {
	la, lb := lanetest.Pair(64)
	a := lane.New(la, lane.Options{KeepAlive: 10 * time.Millisecond})
	b := lane.New(lb, lane.Options{KeepAlive: 10 * time.Millisecond})
	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
	if err := a.Send(t.Context(), []byte("hello")); err != nil {
		t.Fatal(err)
	}
	if got := string(recv(t, b)); got != "hello" {
		t.Fatalf("hello = %q", got)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	if m, err := b.Recv(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("on an idle connection Recv = %q, %v: keepalives must not surface", m, err)
	}
	if la.Sent() < 5 {
		t.Errorf("only %d packets in 300 ms: no keepalive was sent", la.Sent())
	}
	// And after all that quiet, real messages still arrive in order.
	for i := range 3 {
		if err := a.Send(t.Context(), []byte(fmt.Sprintf("m%d", i))); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 3 {
		if got := string(recv(t, b)); got != fmt.Sprintf("m%d", i) {
			t.Errorf("message %d = %q", i, got)
		}
	}
}

func TestKeepalivesStopWhenTheConnectionEnds(t *testing.T) {
	la, lb := lanetest.Pair(64)
	a := lane.New(la, lane.Options{KeepAlive: 5 * time.Millisecond})
	b := lane.New(lb, lane.Options{})
	t.Cleanup(func() { _ = b.Close() })
	if err := a.Send(t.Context(), []byte("hello")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	_ = a.Close()
	sent := la.Sent()
	time.Sleep(50 * time.Millisecond)
	if after := la.Sent(); after != sent {
		t.Errorf("keepalives went on after Close: %d then %d packets", sent, after)
	}
}

// A lane that does not tell a peer that the other end left needs the connection to say it itself:
// Close sends a last packet, and the peer's Recv ends after the messages that came before it.
func TestCloseTellsThePeerEvenOnALaneThatDoesNotSignalTheEnd(t *testing.T) {
	la, lb := lanetest.PairSilent(64)
	a, b := lane.New(la, lane.Options{}), lane.New(lb, lane.Options{})
	t.Cleanup(func() { _ = b.Close() })
	if err := a.Send(t.Context(), []byte("before the end")); err != nil {
		t.Fatal(err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	if got := string(recv(t, b)); got != "before the end" {
		t.Fatalf("queued message %q", got)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if _, err := b.Recv(ctx); !errors.Is(err, transport.ErrClosed) || errors.Is(err, lane.ErrGap) {
		t.Errorf("Recv after the peer's close = %v, want a clean end", err)
	}
	// Having been told, b does not go on sending to a peer that is gone.
	if err := b.Send(t.Context(), []byte("hello?")); !errors.Is(err, transport.ErrClosed) {
		t.Errorf("Send after the peer's close = %v", err)
	}
}

func TestAPeerThatVanishesWithoutAClosePacketIsNoticedByTheIdleTimeout(t *testing.T) {
	la, lb := lanetest.PairSilent(64)
	b := lane.New(lb, lane.Options{IdleTimeout: 80 * time.Millisecond})
	t.Cleanup(func() { _ = b.Close() })
	_ = la.Close() // a crashed peer: it says nothing
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	started := time.Now()
	if _, err := b.Recv(ctx); !errors.Is(err, lane.ErrIdle) || !errors.Is(err, transport.ErrClosed) {
		t.Fatalf("Recv = %v, want ErrIdle and ErrClosed", err)
	}
	if took := time.Since(started); took > time.Second {
		t.Errorf("the silence was noticed after %v", took)
	}
}

func TestKeepalivesKeepAnIdleConnectionFromTimingOut(t *testing.T) {
	la, lb := lanetest.Pair(64)
	a := lane.New(la, lane.Options{KeepAlive: 10 * time.Millisecond})
	b := lane.New(lb, lane.Options{IdleTimeout: 100 * time.Millisecond})
	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
	if err := a.Send(t.Context(), []byte("hello")); err != nil {
		t.Fatal(err)
	}
	recv(t, b)
	ctx, cancel := context.WithTimeout(t.Context(), 400*time.Millisecond)
	defer cancel()
	if _, err := b.Recv(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Recv = %v: a healthy idle connection must stay up", err)
	}
}

// A connection says nothing, not even a keepalive, before it has anything to do with the peer. The
// peer may not be in the room yet, and packets that were sent into the void would show up as a gap
// to a peer who arrives later.
func TestNoKeepaliveIsSentBeforeThereHasBeenAnyTraffic(t *testing.T) {
	la, lb := lanetest.Pair(64)
	a := lane.New(la, lane.Options{KeepAlive: 10 * time.Millisecond})
	b := lane.New(lb, lane.Options{KeepAlive: 10 * time.Millisecond})
	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
	time.Sleep(150 * time.Millisecond)
	if la.Sent() != 0 || lb.Sent() != 0 {
		t.Fatalf("keepalives before any traffic: %d and %d packets", la.Sent(), lb.Sent())
	}
	// Once the peer has spoken, the connection that heard it keeps the line up as well.
	if err := a.Send(t.Context(), []byte("hello")); err != nil {
		t.Fatal(err)
	}
	recv(t, b)
	time.Sleep(150 * time.Millisecond)
	if lb.Sent() < 3 {
		t.Errorf("the receiver sent %d packets in 150 ms after hearing the peer: it must keep the line up too", lb.Sent())
	}
}
