// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package lanetest is an in-memory lane for tests of the lane binding and of everything above it,
// with the faults a real lane has: a packet that is lost, delivered twice or out of order.
package lanetest

import (
	"context"
	"errors"
	"sync"

	"github.com/robotelos/robotelos/protocol/transport"
)

// Lane is one end of an in-memory lane. It implements lane.Lane.
type Lane struct {
	maxPacket int
	in        chan []byte
	peer      *Lane
	done      chan struct{}
	once      sync.Once

	mu       sync.Mutex
	sent     int
	largest  int
	drop     map[int]bool
	dup      map[int]bool
	swap     map[int]bool
	held     []byte // a packet kept back until the next is sent (swap)
	heldFlag bool
	silent   bool // Close is not seen by the peer
}

// Pair returns the two ends of a lane that carries packets of at most maxPacket bytes.
func Pair(maxPacket int) (*Lane, *Lane) {
	a := &Lane{maxPacket: maxPacket, in: make(chan []byte, 8192), done: make(chan struct{}), drop: map[int]bool{}, dup: map[int]bool{}, swap: map[int]bool{}}
	b := &Lane{maxPacket: maxPacket, in: make(chan []byte, 8192), done: make(chan struct{}), drop: map[int]bool{}, dup: map[int]bool{}, swap: map[int]bool{}}
	a.peer, b.peer = b, a
	return a, b
}

// PairSilent is a Pair whose Close is not seen by the other end, as on a lane that has no signal
// for the end of a peer (the data channel of a room): the peer finds out only from a packet that
// says so.
func PairSilent(maxPacket int) (*Lane, *Lane) {
	a, b := Pair(maxPacket)
	a.silent, b.silent = true, true
	return a, b
}

// MaxPacket implements lane.Lane.
func (l *Lane) MaxPacket() int { return l.maxPacket }

// DropSent loses the packet with this index (counted from 0 over what this end sends).
func (l *Lane) DropSent(n int) { l.mu.Lock(); l.drop[n] = true; l.mu.Unlock() }

// DuplicateSent delivers the packet with this index twice.
func (l *Lane) DuplicateSent(n int) { l.mu.Lock(); l.dup[n] = true; l.mu.Unlock() }

// SwapSent delivers the packet with this index after the one that follows it.
func (l *Lane) SwapSent(n int) { l.mu.Lock(); l.swap[n] = true; l.mu.Unlock() }

// Sent is how many packets this end was asked to send.
func (l *Lane) Sent() int { l.mu.Lock(); defer l.mu.Unlock(); return l.sent }

// Largest is the size of the largest packet this end was asked to send.
func (l *Lane) Largest() int { l.mu.Lock(); defer l.mu.Unlock(); return l.largest }

// SendRaw sends a packet of any size and content, as a faulty or hostile peer would.
func (l *Lane) SendRaw(p []byte) error { return l.deliver(append([]byte(nil), p...)) }

func (l *Lane) deliver(p []byte) error {
	select {
	case <-l.done:
		return transport.ErrClosed
	case <-l.peer.done:
		if l.silent {
			return nil // the packet goes nowhere, and the sender is not told
		}
		return transport.ErrClosed
	default:
	}
	select {
	case l.peer.in <- p:
		return nil
	case <-l.done:
		return transport.ErrClosed
	case <-l.peer.done:
		if l.silent {
			return nil
		}
		return transport.ErrClosed
	}
}

// Send implements lane.Lane.
func (l *Lane) Send(ctx context.Context, packet []byte) error {
	if len(packet) > l.maxPacket {
		return errors.New("lanetest: the packet is larger than the lane carries")
	}
	if err := ctx.Err(); err != nil {
		return err //nolint:wrapcheck // the context's own error
	}
	l.mu.Lock()
	n := l.sent
	l.sent++
	l.largest = max(l.largest, len(packet))
	drop, dup, swap := l.drop[n], l.dup[n], l.swap[n]
	held, hadHeld := l.held, l.heldFlag
	l.held, l.heldFlag = nil, false
	if swap {
		l.held, l.heldFlag = append([]byte(nil), packet...), true
	}
	l.mu.Unlock()

	cp := append([]byte(nil), packet...)
	if drop {
		return nil
	}
	if swap {
		return nil // kept back; delivered after the next packet
	}
	if err := l.deliver(cp); err != nil {
		return err
	}
	if dup {
		if err := l.deliver(append([]byte(nil), packet...)); err != nil {
			return err
		}
	}
	if hadHeld {
		return l.deliver(held)
	}
	return nil
}

// Recv implements lane.Lane.
func (l *Lane) Recv(ctx context.Context) ([]byte, error) {
	select {
	case p := <-l.in:
		return p, nil
	default:
	}
	select {
	case p := <-l.in:
		return p, nil
	case <-l.done:
		return nil, transport.ErrClosed
	case <-l.peer.done:
		if l.silent {
			select {
			case p := <-l.in:
				return p, nil
			case <-l.done:
				return nil, transport.ErrClosed
			case <-ctx.Done():
				return nil, ctx.Err() //nolint:wrapcheck // the context's own error
			}
		}
		select {
		case p := <-l.in:
			return p, nil
		default:
			return nil, transport.ErrClosed
		}
	case <-ctx.Done():
		return nil, ctx.Err() //nolint:wrapcheck // the context's own error
	}
}

// Close implements lane.Lane.
func (l *Lane) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}
