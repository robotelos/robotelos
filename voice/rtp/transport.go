// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package rtp implements the fixed PCMU RTP profile for an isolated conference lab.
package rtp

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/netip"
	"sync"
	"time"

	packet "github.com/pion/rtp"

	"github.com/robotelos/robotelos/voice"
)

const (
	frameTime          = 20 * time.Millisecond
	mediaRate          = 8000
	mediaFrame         = mediaRate / 50
	playFrame          = voice.TTSRate / 50
	audioFrame         = voice.STTRate / 50
	queueFrames        = 12
	maxConcealedFrames = 3
)

var _ voice.Transport = (*Transport)(nil)

// Transport exchanges 20 ms, mono PCMU RTP packets with one configured peer.
// Use it only on an isolated network. Source filtering is a routing check.
// The call controller owns media admission and closes this leg on revocation.
type Transport struct {
	conn      *net.UDPConn
	peer      netip.AddrPort
	done      chan struct{}
	closeOnce sync.Once
	closeErr  error

	mu           sync.Mutex
	joined       bool
	handler      func([]int16)
	out          [queueFrames][mediaFrame]byte
	front, count int
}

// New takes ownership of an unconnected UDP socket on success. Bind the socket
// before requesting an external media leg, then pass the provider's RTP peer.
func New(conn *net.UDPConn, peer netip.AddrPort) (*Transport, error) {
	if conn == nil || conn.LocalAddr() == nil || conn.RemoteAddr() != nil {
		return nil, errors.New("rtp: an unconnected bound UDP socket is required")
	}
	if !peer.IsValid() || peer.Port() == 0 || !peer.Addr().IsGlobalUnicast() && !peer.Addr().IsLoopback() {
		return nil, errors.New("rtp: a unicast media peer with a nonzero port is required")
	}
	return &Transport{conn: conn, peer: normalize(peer), done: make(chan struct{})}, nil
}

func normalize(addr netip.AddrPort) netip.AddrPort {
	return netip.AddrPortFrom(addr.Addr().Unmap(), addr.Port())
}

func (t *Transport) Join(ctx context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case <-t.done:
		return net.ErrClosed
	default:
	}
	if t.joined {
		return errors.New("rtp: transport has already joined")
	}
	t.joined = true
	go t.receive()
	go t.send(ctx)
	return nil
}

func (t *Transport) SetAudioHandler(handler func([]int16)) {
	t.mu.Lock()
	t.handler = handler
	t.mu.Unlock()
}

// Play takes one 20 ms frame, including the voice playout's padded final frame.
func (t *Transport) Play(pcm []int16) error {
	if len(pcm) != playFrame {
		return fmt.Errorf("rtp: playout frame has %d samples, want %d", len(pcm), playFrame)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	select {
	case <-t.done:
		return net.ErrClosed
	default:
	}
	if !t.joined {
		return errors.New("rtp: join before playout")
	}
	if t.count == len(t.out) {
		return errors.New("rtp: playout queue is full")
	}
	dst := &t.out[(t.front+t.count)%len(t.out)]
	for i := range dst {
		j := i * 3
		// Average three 24 kHz samples for each sample of the 8 kHz lab leg.
		dst[i] = encode(int16((int(pcm[j]) + int(pcm[j+1]) + int(pcm[j+2])) / 3))
	}
	t.count++
	return nil
}

// Interrupt drops all frames still in the local queue.
func (t *Transport) Interrupt() {
	t.mu.Lock()
	t.count = 0
	t.mu.Unlock()
}

func (*Transport) SendCaption(voice.Caption) error { return nil }
func (t *Transport) Done() <-chan struct{}         { return t.done }

func (t *Transport) Close() error {
	t.closeOnce.Do(func() {
		t.closeErr = t.conn.Close()
		close(t.done)
	})
	return t.closeErr
}

func (t *Transport) send(ctx context.Context) {
	defer func() { _ = t.Close() }()
	started := time.Now()
	ticker := time.NewTicker(frameTime)
	defer ticker.Stop()
	seq, timestamp, ssrc := uint16(rand.Uint32()), rand.Uint32(), rand.Uint32()
	talking := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.done:
			return
		case tick := <-ticker.C:
			clock := uint32(tick.Sub(started)/frameTime) * mediaFrame
			err := t.sendFrame(ctx, packet.Header{
				Version: 2, PayloadType: packet.PayloadTypePCMU, SequenceNumber: seq,
				Timestamp: timestamp + clock, SSRC: ssrc, Marker: !talking,
			}, &talking)
			if err != nil {
				return
			}
			if talking {
				seq++
			}
		}
	}
}

func (t *Transport) sendFrame(ctx context.Context, header packet.Header, talking *bool) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	*talking = t.count > 0
	if !*talking {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	p := packet.Packet{Header: header, Payload: t.out[t.front][:]}
	buf, err := p.Marshal()
	if err != nil {
		return fmt.Errorf("rtp: encode packet: %w", err)
	}
	if err := t.conn.SetWriteDeadline(time.Now().Add(frameTime)); err != nil {
		return fmt.Errorf("rtp: set write deadline: %w", err)
	}
	if _, err := t.conn.WriteToUDPAddrPort(buf, t.peer); err != nil {
		return fmt.Errorf("rtp: send packet: %w", err)
	}
	t.front = (t.front + 1) % len(t.out)
	t.count--
	return nil
}

type stream struct {
	seen      bool
	ssrc      uint32
	seq       uint16
	timestamp uint32
}

// accept discards late/duplicate packets. A small gap with continuous RTP
// timestamps is replaced by silence. A larger gap begins a new audio segment.
func (s *stream) accept(p packet.Packet) (int, bool) {
	gap := 0
	if s.seen {
		delta := int(int16(p.SequenceNumber - s.seq))
		if s.ssrc != p.SSRC || delta <= 0 {
			return 0, false
		}
		if delta <= maxConcealedFrames+1 && p.Timestamp-s.timestamp == uint32(delta*mediaFrame) {
			gap = delta - 1
		}
	}
	s.seen, s.ssrc, s.seq, s.timestamp = true, p.SSRC, p.SequenceNumber, p.Timestamp
	return gap, true
}

func (t *Transport) receive() {
	defer func() { _ = t.Close() }()
	var buf [2048]byte
	var incoming stream
	for {
		n, from, err := t.conn.ReadFromUDPAddrPort(buf[:])
		if err != nil {
			return
		}
		if normalize(from) != t.peer {
			continue
		}
		var p packet.Packet
		if err := p.Unmarshal(buf[:n]); err != nil ||
			p.Version != 2 || p.PayloadType != packet.PayloadTypePCMU || len(p.Payload) != mediaFrame {
			continue
		}
		gap, ok := incoming.accept(p)
		if !ok {
			continue
		}
		t.mu.Lock()
		handler := t.handler
		t.mu.Unlock()
		if handler == nil {
			continue
		}
		pcm := make([]int16, (gap+1)*audioFrame)
		offset := gap * audioFrame
		for i, value := range p.Payload {
			sample := decode(value)
			pcm[offset+i*2], pcm[offset+i*2+1] = sample, sample
		}
		handler(pcm)
	}
}
