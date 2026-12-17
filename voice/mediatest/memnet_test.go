// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mediatest

import (
	"errors"
	"net"
	"net/netip"
	"os"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// memQueue is how many packets a socket of memNet holds: about 5 s of one stream, so only a reader that is gone loses some.
const memQueue = 256

// memNet is a datagram network in memory. Its sockets block on channels and timers only, so they also work in virtual
// time, where a wait on a real socket would stop the clock.
type memNet struct {
	mu    sync.Mutex
	last  uint16 // port of the newest socket
	conns map[netip.AddrPort]*memConn
}

// memConn is one socket of a memNet. It behaves like a *net.UDPConn.
type memConn struct {
	network *memNet
	address netip.AddrPort
	queue   chan []byte
	closed  chan struct{}

	mu       sync.Mutex
	deadline time.Time
	changed  chan struct{} // closed when the deadline changes
}

func (n *memNet) listen() (socket, netip.AddrPort, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.conns == nil {
		n.conns = map[netip.AddrPort]*memConn{}
	}
	n.last++
	c := &memConn{
		network: n, address: netip.AddrPortFrom(netip.AddrFrom4([4]byte{127, 0, 0, 1}), n.last),
		queue: make(chan []byte, memQueue), closed: make(chan struct{}), changed: make(chan struct{}),
	}
	n.conns[c.address] = c
	return c, c.address, nil
}

// WriteToUDPAddrPort drops the packet when nobody listens or the queue is full.
func (c *memConn) WriteToUDPAddrPort(packet []byte, to netip.AddrPort) (int, error) {
	c.network.mu.Lock()
	defer c.network.mu.Unlock()
	if c.network.conns[c.address] != c {
		return 0, net.ErrClosed
	}
	if peer := c.network.conns[to]; peer != nil {
		select {
		case peer.queue <- slices.Clone(packet):
		default:
		}
	}
	return len(packet), nil
}

func (c *memConn) Read(packet []byte) (int, error) {
	for {
		c.mu.Lock()
		deadline, changed := c.deadline, c.changed
		c.mu.Unlock()
		select {
		case <-c.closed:
			return 0, net.ErrClosed
		default:
		}
		var expired <-chan time.Time
		if !deadline.IsZero() {
			left := time.Until(deadline)
			if left <= 0 {
				return 0, os.ErrDeadlineExceeded
			}
			expired = time.After(left)
		}
		select {
		case <-c.closed:
		case <-changed:
		case <-expired:
		case next := <-c.queue:
			return copy(packet, next), nil
		}
	}
}

// SetReadDeadline also counts for a Read that is already waiting. The zero time is no deadline.
func (c *memConn) SetReadDeadline(at time.Time) error {
	select {
	case <-c.closed:
		return net.ErrClosed
	default:
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.deadline = at
	close(c.changed)
	c.changed = make(chan struct{})
	return nil
}

func (c *memConn) Close() error {
	c.network.mu.Lock()
	defer c.network.mu.Unlock()
	if c.network.conns[c.address] != c {
		return net.ErrClosed
	}
	delete(c.network.conns, c.address)
	close(c.closed)
	return nil
}

// twoSockets returns two sockets of one network, and the address of the second.
func twoSockets(t *testing.T) (from, to socket, address netip.AddrPort) {
	t.Helper()
	network := &memNet{}
	from, _, err := network.listen()
	if err != nil {
		t.Fatal(err)
	}
	to, address, err = network.listen()
	if err != nil {
		t.Fatal(err)
	}
	return from, to, address
}

func send(t *testing.T, from socket, to netip.AddrPort, texts ...string) {
	t.Helper()
	for _, text := range texts {
		if n, err := from.WriteToUDPAddrPort([]byte(text), to); n != len(text) || err != nil {
			t.Fatalf("write %q = %d, %v", text, n, err)
		}
	}
}

func wantPacket(t *testing.T, c socket, want string) {
	t.Helper()
	var packet [1500]byte
	n, err := c.Read(packet[:])
	if got := string(packet[:n]); got != want || err != nil {
		t.Fatalf("read %q, %v, want %q", got, err, want)
	}
}

func wantTimeout(t *testing.T, c socket) {
	t.Helper()
	if n, err := c.Read(make([]byte, 1500)); n != 0 || !isTimeout(err) {
		t.Fatalf("read %d bytes, %v, want a timeout", n, err)
	}
}

// setDeadline sets the read deadline that long from now.
func setDeadline(t *testing.T, c packetConn, wait time.Duration) {
	t.Helper()
	if err := c.SetReadDeadline(time.Now().Add(wait)); err != nil {
		t.Fatal(err)
	}
}

func TestMemNetKeepsTheOrderAndTheContent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		from, to, address := twoSockets(t)
		reused := []byte("one")
		if _, err := from.WriteToUDPAddrPort(reused, address); err != nil {
			t.Fatal(err)
		}
		copy(reused, "two")
		if _, err := from.WriteToUDPAddrPort(reused, address); err != nil {
			t.Fatal(err)
		}
		wantPacket(t, to, "one")
		wantPacket(t, to, "two")
	})
}

func TestMemNetGivesEachSocketItsOwnPackets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		from, to, address := twoSockets(t)
		send(t, from, address, "for the other")
		setDeadline(t, from, time.Second)
		wantTimeout(t, from)
		wantPacket(t, to, "for the other")
	})
}

func TestMemNetDropsWhatAFullQueueCannotHold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		from, to, address := twoSockets(t)
		for range memQueue {
			send(t, from, address, "kept")
		}
		send(t, from, address, "dropped")
		for range memQueue {
			wantPacket(t, to, "kept")
		}
		send(t, from, address, "next")
		wantPacket(t, to, "next")
	})
}

func TestMemNetReadEndsAtItsDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, to, _ := twoSockets(t)
		start := time.Now()
		setDeadline(t, to, time.Second)
		wantTimeout(t, to)
		if took := time.Since(start); took != time.Second {
			t.Errorf("the read took %v, want 1s", took)
		}
	})
}

func TestMemNetANewDeadlineWakesABlockedRead(t *testing.T) {
	for name, first := range map[string]time.Duration{"no deadline before": 0, "a later deadline before": time.Hour} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, to, _ := twoSockets(t)
				if first != 0 {
					setDeadline(t, to, first)
				}
				start, done := time.Now(), make(chan error, 1)
				go func() {
					_, err := to.Read(make([]byte, 1500))
					done <- err
				}()
				time.Sleep(time.Second)
				setDeadline(t, to, 0)
				if err := <-done; !isTimeout(err) {
					t.Errorf("the blocked read ended with %v, want a timeout", err)
				}
				if took := time.Since(start); took != time.Second {
					t.Errorf("the read took %v, want 1s", took)
				}
			})
		})
	}
}

func TestMemNetTheZeroTimeClearsTheDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		from, to, address := twoSockets(t)
		setDeadline(t, to, time.Second)
		wantTimeout(t, to)
		if err := to.SetReadDeadline(time.Time{}); err != nil {
			t.Fatal(err)
		}
		time.AfterFunc(time.Minute, func() { _, _ = from.WriteToUDPAddrPort([]byte("late"), address) })
		wantPacket(t, to, "late")
	})
}

func TestMemNetAnExpiredDeadlineWinsOverQueuedPackets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		from, to, address := twoSockets(t)
		send(t, from, address, "queued")
		setDeadline(t, to, 0)
		wantTimeout(t, to)
		setDeadline(t, to, time.Second)
		wantPacket(t, to, "queued")
	})
}

func TestMemNetCloseEndsAReadAndEveryLaterCall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		from, to, address := twoSockets(t)
		done := make(chan error, 1)
		go func() {
			_, err := to.Read(make([]byte, 1500))
			done <- err
		}()
		synctest.Wait()
		if err := to.Close(); err != nil {
			t.Fatal(err)
		}
		_, readErr := to.Read(make([]byte, 1500))
		_, writeErr := to.WriteToUDPAddrPort([]byte("x"), address)
		for name, err := range map[string]error{
			"the blocked read": <-done, "a read": readErr, "a write": writeErr,
			"a deadline": to.SetReadDeadline(time.Time{}), "a second close": to.Close(),
		} {
			if !errors.Is(err, net.ErrClosed) {
				t.Errorf("%s gave %v, want net.ErrClosed", name, err)
			}
		}
		send(t, from, address, "nobody listens") // UDP does not tell the sender
	})
}

func TestMemNetCloseWinsOverQueuedPackets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		from, to, address := twoSockets(t)
		send(t, from, address, "queued")
		if err := to.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := to.Read(make([]byte, 1500)); !errors.Is(err, net.ErrClosed) {
			t.Errorf("read gave %v, want net.ErrClosed", err)
		}
	})
}
