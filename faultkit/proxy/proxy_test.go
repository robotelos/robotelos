// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package proxy_test

import (
	"errors"
	"fmt"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/goleak"

	"github.com/robotelos/robotelos/faultkit/proxy"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

// counter is a server that counts the bytes it receives and answers each chunk
// with "ok".
func counter(t *testing.T) (addr string, received *atomic.Int64) {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	received = &atomic.Int64{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
				buf := make([]byte, 64)
				for {
					n, err := c.Read(buf)
					if n > 0 {
						received.Add(int64(n))
						_, _ = c.Write([]byte("ok"))
					}
					if err != nil {
						return
					}
				}
			}()
		}
	}()
	t.Cleanup(func() { _ = ln.Close(); <-done })
	return ln.Addr().String(), received
}

func dial(t *testing.T, addr string) net.Conn {
	t.Helper()
	c, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func readOK(c net.Conn, within time.Duration) error {
	_ = c.SetReadDeadline(time.Now().Add(within))
	buf := make([]byte, 2)
	if _, err := io.ReadFull(c, buf); err != nil {
		return fmt.Errorf("read reply: %w", err)
	}
	return nil
}

func TestForwards(t *testing.T) {
	addr, _ := counter(t)
	p := proxy.New(t, addr)
	c := dial(t, p.Addr())
	if _, err := c.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := readOK(c, 2*time.Second); err != nil {
		t.Fatalf("no reply through the proxy: %v", err)
	}
}

func TestCutDropsConnectionsAndRecovers(t *testing.T) {
	addr, _ := counter(t)
	p := proxy.New(t, addr)
	c := dial(t, p.Addr())
	p.Cut(150 * time.Millisecond)
	if err := readOK(c, 2*time.Second); err == nil {
		t.Fatal("the cut connection still answered")
	}
	time.Sleep(250 * time.Millisecond)
	c2 := dial(t, p.Addr())
	if _, err := c2.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := readOK(c2, 2*time.Second); err != nil {
		t.Fatalf("no reply after the cut ended: %v", err)
	}
}

// The ambiguous case: the request reaches the server, the answer does not.
func TestDropRepliesAppliesTheRequestAndLosesTheAnswer(t *testing.T) {
	addr, received := counter(t)
	p := proxy.New(t, addr)
	c := dial(t, p.Addr())
	p.DropReplies(true)
	if _, err := c.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := readOK(c, 300*time.Millisecond); err == nil {
		t.Fatal("a reply arrived while replies are dropped")
	}
	if received.Load() != 1 {
		t.Fatalf("the server received %d bytes, want 1: the request must still be applied", received.Load())
	}
	p.DropReplies(false)
	if _, err := c.Write([]byte("y")); err != nil {
		t.Fatal(err)
	}
	if err := readOK(c, 2*time.Second); err != nil {
		t.Fatalf("no reply after replies were allowed again: %v", err)
	}
}

func TestLatencyDelaysTheExchange(t *testing.T) {
	addr, _ := counter(t)
	p := proxy.New(t, addr)
	p.SetLatency(100 * time.Millisecond)
	c := dial(t, p.Addr())
	start := time.Now()
	if _, err := c.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := readOK(c, 2*time.Second); err != nil {
		t.Fatal(err)
	}
	if got := time.Since(start); got < 190*time.Millisecond {
		t.Fatalf("round trip took %v, want at least two delayed chunks", got)
	}
}

func TestCutAfterClientBytesAppliesTheRequestThenBreaksTheConnection(t *testing.T) {
	addr, received := counter(t)
	p := proxy.New(t, addr)
	p.CutAfterClientBytes("COMMIT", 50*time.Millisecond)
	c := dial(t, p.Addr())
	if _, err := c.Write([]byte("begin")); err != nil {
		t.Fatal(err)
	}
	if err := readOK(c, 2*time.Second); err != nil {
		t.Fatalf("a statement without the trigger must be answered: %v", err)
	}
	if _, err := c.Write([]byte("commit")); err != nil {
		t.Fatal(err)
	}
	if err := readOK(c, 2*time.Second); err == nil {
		t.Fatal("the reply to the triggering statement arrived")
	}
	if p.Triggered() != 1 || received.Load() != int64(len("begin")+len("commit")) {
		t.Fatalf("triggered %d times, server received %d bytes: the commit must reach the server", p.Triggered(), received.Load())
	}
	time.Sleep(100 * time.Millisecond)
	c2 := dial(t, p.Addr())
	if _, err := c2.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := readOK(c2, 2*time.Second); err != nil {
		t.Fatalf("a new connection after the cut must work: %v", err)
	}
}

func TestActiveShowsFaultsUntilTheyAreRecovered(t *testing.T) {
	addr, _ := counter(t)
	p := proxy.New(t, addr)
	if p.Active() {
		t.Fatal("a new proxy has no fault")
	}
	p.DropRepliesFor(100 * time.Millisecond)
	if !p.Active() {
		t.Fatal("dropping replies must show as active")
	}
	time.Sleep(250 * time.Millisecond)
	if p.Active() {
		t.Fatal("the timed fault must end by itself")
	}
	p.CutAfterClientBytes("commit", 0)
	if !p.Active() {
		t.Fatal("an armed trigger that has not fired must show as active")
	}
	p.SetLatency(time.Millisecond)
	p.SetLatency(0)
	p.Cut(50 * time.Millisecond)
	time.Sleep(150 * time.Millisecond)
	p.CutAfterClientBytes("commit", 0) // re-arm, then disarm by firing
	c := dial(t, p.Addr())
	if _, err := c.Write([]byte("commit")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for p.Active() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if p.Active() {
		t.Fatal("the fault must be recovered after the trigger fired and the cut ended")
	}
}

func TestCutAfterClientBytesMatchesAWordSplitAcrossTwoReads(t *testing.T) {
	addr, received := counter(t)
	p := proxy.New(t, addr)
	p.CutAfterClientBytes("COMMIT", 50*time.Millisecond)
	c := dial(t, p.Addr())
	if _, err := c.Write([]byte("com")); err != nil {
		t.Fatal(err)
	}
	if err := readOK(c, 2*time.Second); err != nil {
		t.Fatalf("a piece of the trigger must still be answered: %v", err)
	}
	if _, err := c.Write([]byte("mit")); err != nil {
		t.Fatal(err)
	}
	if err := readOK(c, 2*time.Second); err == nil {
		t.Fatal("the reply to the statement that completed the trigger arrived")
	}
	if p.Triggered() != 1 || received.Load() != int64(len("commit")) {
		t.Fatalf("triggered %d times, server received %d bytes", p.Triggered(), received.Load())
	}
}

// With other work going on at the same time, only the connection that named the key loses its answer.
func TestCutAfterClientBytesFollowingLeavesOtherConnectionsAlone(t *testing.T) {
	addr, _ := counter(t)
	p := proxy.New(t, addr)
	other, marked := dial(t, p.Addr()), dial(t, p.Addr())
	send := func(c net.Conn, text string) error {
		if _, err := c.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
		return readOK(c, 2*time.Second)
	}
	if err := send(marked, "key-1"); err != nil { // before the fault is armed it says nothing
		t.Fatal(err)
	}
	p.CutAfterClientBytesFollowing("KEY-1", "commit", 50*time.Millisecond)
	for _, step := range []struct {
		conn net.Conn
		text string
	}{{other, "commit"}, {marked, "commit"}, {marked, "commit ke"}, {marked, "y-1"}, {other, "commit"}} {
		if err := send(step.conn, step.text); err != nil {
			t.Fatalf("%q must be answered: %v", step.text, err)
		}
	}
	if p.Triggered() != 0 {
		t.Fatal("the fault fired on another commit")
	}
	if err := send(marked, "commit"); err == nil || p.Triggered() != 1 {
		t.Fatalf("the commit after the key: %v, fired %d times", err, p.Triggered())
	}
}

// The connections of the moment go silent in both directions and stay open; a new connection works.
func TestStallSilencesOnlyTheConnectionsOfTheMoment(t *testing.T) {
	addr, received := counter(t)
	p := proxy.New(t, addr)
	c := dial(t, p.Addr())
	if _, err := c.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := readOK(c, 2*time.Second); err != nil {
		t.Fatal(err)
	}
	p.Stall()
	if _, err := c.Write([]byte("lost")); err != nil {
		t.Fatal(err)
	}
	err := readOK(c, 300*time.Millisecond)
	if ne, ok := errors.AsType[net.Error](err); !ok || !ne.Timeout() {
		t.Fatalf("the stalled connection must stay open and silent, got %v", err)
	}
	if n := received.Load(); n != 1 {
		t.Fatalf("the server received %d bytes, want 1: a stall loses the request too", n)
	}
	c2 := dial(t, p.Addr())
	if _, err := c2.Write([]byte("y")); err != nil {
		t.Fatal(err)
	}
	if err := readOK(c2, 2*time.Second); err != nil {
		t.Fatalf("a new connection must work during the stall: %v", err)
	}
}

// When the server gives up on a stalled connection, the client must not learn of it.
func TestStallHidesTheEndOfTheServerSide(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	p := proxy.New(t, ln.Addr().String())
	c := dial(t, p.Addr())
	upstream, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := upstream.Write([]byte("ok")); err != nil {
		t.Fatal(err)
	}
	if err := readOK(c, 2*time.Second); err != nil {
		t.Fatal(err)
	}
	p.Stall()
	_ = upstream.Close()
	err = readOK(c, 300*time.Millisecond)
	if ne, ok := errors.AsType[net.Error](err); !ok || !ne.Timeout() {
		t.Fatalf("the client saw the server's close through a stalled path: %v", err)
	}
}
