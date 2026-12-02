// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package lane binds the message layer to a lane: a channel of small packets between two peers
// that is ordered while it holds and promises nothing across a break. The data channel of a WebRTC
// room (LiveKit data packets) is such a lane: a reliable packet is limited to about 15 KiB, is
// delivered in order, and is gone if the receiver was not connected (proposal section 12.3).
//
// A transport must carry whole messages in order and reliably (section 12.4). A lane does not,
// so this binding makes the missing part explicit: every packet carries a sequence number, a message
// larger than a packet is split, and a gap (a packet lost or out of order) breaks the connection.
// A broken connection is an ordinary disconnect: the client reconnects and resumes from its
// checkpoint, which is what the protocol's cursors are for. Nothing is repaired in the lane.
//
// Packet layout, big endian: version (1 byte, 1), sequence of the packet (4 bytes), flags (1 byte,
// 1 starts a message, 2 ends it, 4 is a keepalive without a message), payload.
package lane

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/robotelos/robotelos/protocol/transport"
)

// Lane is a channel of packets. Send hands one packet of at most MaxPacket bytes to the peer;
// Recv returns the next packet and transport.ErrClosed when the lane has ended and none is queued.
type Lane interface {
	Send(ctx context.Context, packet []byte) error
	Recv(ctx context.Context) ([]byte, error)
	Close() error
	// MaxPacket is the largest packet the lane carries.
	MaxPacket() int
}

// Errors of a lane connection. A connection that fails with one of them returns an error that is
// also transport.ErrClosed: it is over, and the client may open a new one.
var (
	// ErrGap: a packet was lost or arrived out of order.
	ErrGap = errors.New("lane: a packet is missing or out of order")
	// ErrProtocol: a packet is not one of this binding.
	ErrProtocol = errors.New("lane: not a packet of this binding")
	// ErrIdle: nothing arrived for longer than Options.IdleTimeout (not even a keepalive).
	ErrIdle = errors.New("lane: the peer has gone quiet")
	// ErrTooLarge: a message is above the limit.
	ErrTooLarge = errors.New("lane: message too large")
)

// Layout of a packet.
const (
	// HeaderSize is the part of every packet that is not payload.
	HeaderSize = 6
	version    = 1
	flagFirst  = 1
	flagLast   = 2
	// flagKeepAlive marks a packet that carries a sequence number and nothing else. A loss of the
	// last packet of a burst shows no gap; the next keepalive does.
	flagKeepAlive = 4
	// flagClose marks the last packet of a connection that ends normally. A lane that cannot tell
	// when a peer has left (a data channel) learns it from this.
	flagClose = 8
)

// DefaultMaxMessage bounds a message when Options say nothing.
const DefaultMaxMessage = 1 << 20

// Options configure a connection.
type Options struct {
	// MaxMessage is the largest message in either direction; zero selects DefaultMaxMessage.
	MaxMessage int
	// KeepAlive is how often an idle connection sends a keepalive packet; zero sends none. Without
	// it a packet lost at the end of a burst is noticed only when something else is sent. A lane
	// that can lose packets (a WebRTC data channel) needs it.
	KeepAlive time.Duration
	// IdleTimeout ends a connection from which nothing arrived for this long; zero never. Set it
	// with a KeepAlive on the other side that is well below it: a peer that crashed says nothing, and
	// this is how it is found out. Keepalives keep a healthy idle connection up.
	IdleTimeout time.Duration
}

type conn struct {
	l    Lane
	max  int
	idle time.Duration
	stop chan struct{} // closed when the connection ends: the keepalives stop
	live atomic.Bool   // something was sent or received: the peer is there
	once sync.Once

	sendMu  sync.Mutex
	sendSeq uint32

	recvSeq uint32 // the sequence number expected next
	buf     []byte
	inMsg   bool

	mu     sync.Mutex
	broken error
	closed bool
}

// New returns a transport.Conn over the lane.
func New(l Lane, o Options) transport.Conn {
	limit := o.MaxMessage
	if limit <= 0 {
		limit = DefaultMaxMessage
	}
	c := &conn{l: l, max: limit, idle: o.IdleTimeout, stop: make(chan struct{})}
	if o.KeepAlive > 0 {
		go c.keepAlive(o.KeepAlive)
	}
	return c
}

// tryLock takes the send lock, waiting a short while for a sender that holds it.
func (c *conn) tryLock(wait time.Duration) bool {
	deadline := time.Now().Add(wait)
	for !c.sendMu.TryLock() {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(time.Millisecond)
	}
	return true
}

func (c *conn) end() { c.once.Do(func() { close(c.stop) }) }

// keepAlive sends a keepalive packet whenever the connection has sent nothing for an interval.
func (c *conn) keepAlive(every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	last := uint32(0)
	for {
		select {
		case <-c.stop:
			return
		case <-t.C:
		}
		c.sendMu.Lock()
		select {
		case <-c.stop: // the connection ended while this tick waited for the lock
			c.sendMu.Unlock()
			return
		default:
		}
		if !c.live.Load() { // nobody has been heard or spoken to yet
			c.sendMu.Unlock()
			continue
		}
		if c.sendSeq != last { // something was sent since the last tick: the peer has seen a packet
			last = c.sendSeq
			c.sendMu.Unlock()
			continue
		}
		pkt := make([]byte, HeaderSize)
		pkt[0] = version
		binary.BigEndian.PutUint32(pkt[1:5], c.sendSeq)
		pkt[5] = flagKeepAlive
		ctx, cancel := context.WithTimeout(context.Background(), every)
		err := c.l.Send(ctx, pkt)
		cancel()
		if err == nil {
			c.sendSeq++
			last = c.sendSeq
		}
		c.sendMu.Unlock()
		if err != nil && errors.Is(err, transport.ErrClosed) {
			return
		}
	}
}

func (c *conn) brokenErr() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.broken
}

// fail ends the connection for a reason, tells the peer by closing the lane, and returns the error
// a caller sees.
func (c *conn) fail(reason error) error {
	err := fmt.Errorf("%w: %w", transport.ErrClosed, reason)
	c.mu.Lock()
	if c.broken == nil {
		c.broken = err
	}
	err = c.broken
	c.mu.Unlock()
	c.end()
	_ = c.l.Close()
	return err
}

func (c *conn) Send(ctx context.Context, msg []byte) error {
	if len(msg) > c.max {
		return fmt.Errorf("%w: %d bytes, the limit is %d", ErrTooLarge, len(msg), c.max)
	}
	if err := c.brokenErr(); err != nil {
		return err
	}
	payload := c.l.MaxPacket() - HeaderSize
	if payload <= 0 {
		return fmt.Errorf("lane: a packet of %d bytes cannot hold the %d byte header", c.l.MaxPacket(), HeaderSize)
	}
	c.sendMu.Lock()
	defer c.sendMu.Unlock()
	for off, first := 0, true; first || off < len(msg); first = false {
		end := min(off+payload, len(msg))
		flags := byte(0)
		if first {
			flags |= flagFirst
		}
		if end == len(msg) {
			flags |= flagLast
		}
		pkt := make([]byte, HeaderSize+end-off)
		pkt[0] = version
		binary.BigEndian.PutUint32(pkt[1:5], c.sendSeq)
		pkt[5] = flags
		copy(pkt[HeaderSize:], msg[off:end])
		if err := c.l.Send(ctx, pkt); err != nil {
			if errors.Is(err, transport.ErrClosed) {
				return transport.ErrClosed
			}
			return fmt.Errorf("lane: send a packet: %w", err)
		}
		c.sendSeq++
		off = end
	}
	c.live.Store(true)
	return nil
}

func (c *conn) Recv(ctx context.Context) ([]byte, error) {
	for {
		if err := c.brokenErr(); err != nil {
			return nil, err
		}
		rctx, cancel := ctx, context.CancelFunc(func() {})
		if c.idle > 0 {
			rctx, cancel = context.WithTimeout(ctx, c.idle)
		}
		pkt, err := c.l.Recv(rctx)
		cancel()
		if err != nil {
			if c.idle > 0 && ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
				return nil, c.fail(fmt.Errorf("%w: nothing for %v", ErrIdle, c.idle))
			}
			if errors.Is(err, transport.ErrClosed) {
				if b := c.brokenErr(); b != nil {
					return nil, b
				}
				return nil, transport.ErrClosed
			}
			return nil, err
		}
		if len(pkt) < HeaderSize || pkt[0] != version {
			return nil, c.fail(fmt.Errorf("%w: %d bytes", ErrProtocol, len(pkt)))
		}
		c.live.Store(true)
		seq := binary.BigEndian.Uint32(pkt[1:5])
		switch {
		case seq < c.recvSeq: // a packet that arrived twice
			continue
		case seq > c.recvSeq:
			return nil, c.fail(fmt.Errorf("%w: expected %d, got %d", ErrGap, c.recvSeq, seq))
		}
		c.recvSeq++
		flags := pkt[5]
		if flags&flagKeepAlive != 0 {
			continue
		}
		if flags&flagClose != 0 { // the peer ended the connection normally
			c.mu.Lock()
			c.closed = true
			c.mu.Unlock()
			c.end()
			_ = c.l.Close()
			c.mu.Lock()
			if c.broken == nil {
				c.broken = transport.ErrClosed
			}
			c.mu.Unlock()
			return nil, transport.ErrClosed
		}
		if flags&flagFirst != 0 {
			c.buf, c.inMsg = c.buf[:0], true
		} else if !c.inMsg {
			return nil, c.fail(fmt.Errorf("%w: a chunk without a start", ErrProtocol))
		}
		if len(c.buf)+len(pkt)-HeaderSize > c.max {
			return nil, c.fail(fmt.Errorf("%w: more than %d bytes", ErrTooLarge, c.max))
		}
		c.buf = append(c.buf, pkt[HeaderSize:]...)
		if flags&flagLast != 0 {
			c.inMsg = false
			return append([]byte(nil), c.buf...), nil
		}
	}
}

func (c *conn) Close() error {
	c.mu.Lock()
	already := c.closed
	c.closed = true
	c.mu.Unlock()
	if already {
		return nil
	}
	c.end()
	if c.brokenErr() == nil && c.tryLock(100*time.Millisecond) { // best effort: tell the peer that this is the end
		pkt := make([]byte, HeaderSize)
		pkt[0] = version
		binary.BigEndian.PutUint32(pkt[1:5], c.sendSeq)
		pkt[5] = flagClose
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		_ = c.l.Send(ctx, pkt)
		cancel()
		c.sendMu.Unlock()
	}
	if err := c.l.Close(); err != nil && !errors.Is(err, transport.ErrClosed) {
		return fmt.Errorf("lane: close: %w", err)
	}
	return nil
}
