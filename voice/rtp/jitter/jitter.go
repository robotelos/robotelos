// SPDX-FileCopyrightText: 2026 x-phone
// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: MIT
//
// Adapted from internal/media/jitterbuffer.go of github.com/x-phone/xphone-go v0.7.0. The notice of that project:
//
// MIT License
//
// Copyright (c) 2026 x-phone
//
// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to deal
// in the Software without restriction, including without limitation the rights
// to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
// copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:
//
// The above copyright notice and this permission notice shall be included in all
// copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
// OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
// SOFTWARE.

// Package jitter holds RTP packets of one stream and releases them in sequence order.
//
// A Buffer serves one SSRC. The caller demultiplexes the streams; a new SSRC is the
// caller's reason to call Reset. The buffer counts packets, not time: it releases
// nothing until Depth packets are held, and it never holds more than Capacity.
// The softphone of voice/softphone plays its received audio through a Buffer; the Transport of
// voice/rtp does not use it.
package jitter

import (
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/pion/rtp"
)

const (
	// DefaultMaxDropout is the forward window of RFC 3550 A.1 when Config.MaxDropout is zero.
	DefaultMaxDropout = 3000
	// DefaultMaxMisorder is the backward window of RFC 3550 A.1 when Config.MaxMisorder is zero.
	DefaultMaxMisorder = 100
	// halfRange is the distance at which RFC 1982 serial order has no answer.
	halfRange = 0x8000
)

// Config sets the size and the sequence windows of a Buffer.
type Config struct {
	// Depth is how many packets are held before the first release, at least 1.
	Depth int
	// Capacity is the hard limit of held packets, at least Depth. A push beyond it drops the oldest.
	Capacity int
	// MaxDropout is how far ahead of the last released packet a sequence number is still accepted.
	// Zero means DefaultMaxDropout.
	MaxDropout int
	// MaxMisorder is how far behind the last released packet a sequence number counts as late
	// rather than as a jump. Zero means DefaultMaxMisorder; a negative value is an error.
	MaxMisorder int
}

// Stats are the counters of a Buffer since it was made. Reset does not clear them.
type Stats struct {
	Pushed             uint64 // packets passed to Push
	Popped             uint64 // packets returned by Pop
	LateOrDuplicate    uint64 // dropped: already released, already held, or behind the last release
	Outliers           uint64 // dropped: too far from the last release in either direction
	Restarts           uint64 // two consecutive outliers that started a new epoch
	DiscardedOnRestart uint64 // held packets thrown away by a restart
	Overflowed         uint64 // oldest packets dropped because the buffer was at capacity
}

// Buffer reorders the RTP packets of one stream. It is safe for concurrent use.
//
// Each sequence number is classified against a reference: the last released (or overflowed)
// sequence number, or before the first release of an epoch the virtual reference
// first - (MaxMisorder+1), so that up to MaxMisorder packets older than the first may still
// be put before it. With fwd = seq - ref and back = ref - seq (modulo 2^16):
//   - fwd in 1..MaxDropout: accepted and put in serial order; gaps are allowed;
//   - fwd == 0, back in 1..MaxMisorder, or a sequence number already held: dropped as late or duplicate;
//   - anything else, including the half-range tie 0x8000: an outlier, dropped. When the next
//     pushed packet is the outlier's successor, the stream has restarted: the held packets
//     are discarded and the two packets start a new epoch.
//
// The buffer stores the pushed pointers; the caller must not change a packet after Push.
type Buffer struct {
	depth, capacity, maxDropout, maxMisorder int

	mu       sync.Mutex
	held     []*rtp.Packet // in serial order, at most capacity
	ref      uint16
	started  bool // the epoch has its first packet and ref is set
	primed   bool // Depth was reached; Pop releases until the buffer is empty
	draining bool // Drain was called; Pop releases until the buffer is empty
	outlier  *rtp.Packet
	stats    Stats
}

// New checks the configuration and returns an empty Buffer.
func New(cfg Config) (*Buffer, error) {
	if cfg.MaxDropout == 0 {
		cfg.MaxDropout = DefaultMaxDropout
	}
	if cfg.MaxMisorder == 0 {
		cfg.MaxMisorder = DefaultMaxMisorder
	}
	switch {
	case cfg.Depth < 1:
		return nil, fmt.Errorf("jitter: depth %d is below 1", cfg.Depth)
	case cfg.Capacity < cfg.Depth:
		return nil, fmt.Errorf("jitter: capacity %d is below depth %d", cfg.Capacity, cfg.Depth)
	case cfg.MaxDropout < 1:
		return nil, fmt.Errorf("jitter: max dropout %d is below 1", cfg.MaxDropout)
	case cfg.MaxMisorder < 0:
		return nil, fmt.Errorf("jitter: max misorder %d is negative", cfg.MaxMisorder)
	case cfg.MaxDropout+cfg.MaxMisorder >= halfRange:
		return nil, errors.New("jitter: max dropout and max misorder together must stay below 0x8000")
	case cfg.MaxDropout < cfg.MaxMisorder+cfg.Capacity:
		// Otherwise an in-order stream could become an outlier before its first release.
		return nil, fmt.Errorf("jitter: max dropout %d is below max misorder %d plus capacity %d",
			cfg.MaxDropout, cfg.MaxMisorder, cfg.Capacity)
	}
	return &Buffer{
		depth: cfg.Depth, capacity: cfg.Capacity, maxDropout: cfg.MaxDropout, maxMisorder: cfg.MaxMisorder,
		held: make([]*rtp.Packet, 0, cfg.Capacity),
	}, nil
}

// seqLess reports whether a comes before b in RFC 1982 serial order. It has no answer at the
// half-range distance 0x8000; the buffer never holds two packets that far apart, because every
// held packet lies within MaxDropout after ref and MaxDropout is below 0x8000.
func seqLess(a, b uint16) bool {
	diff := b - a
	return diff > 0 && diff < halfRange
}

// Push classifies a packet and holds it if it is accepted. A nil packet is ignored.
//
// It returns true when the packet was inserted: also when the oldest held packet had to be dropped
// for capacity, and for the second consecutive outlier, which restarts the epoch. It returns false
// for a late or duplicate packet, for the first stray outlier, and when the new packet itself is
// the oldest and is dropped by a capacity overflow.
func (b *Buffer) Push(p *rtp.Packet) (accepted bool) {
	if p == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stats.Pushed++
	// An outlier is a restart candidate only for the very next push.
	candidate := b.outlier
	b.outlier = nil
	seq := p.SequenceNumber
	if !b.started {
		b.startEpoch(p)
		return true
	}
	fwd, back := int(seq-b.ref), int(b.ref-seq)
	switch {
	case fwd >= 1 && fwd <= b.maxDropout:
		return b.insert(p)
	case fwd == 0 || back >= 1 && back <= b.maxMisorder:
		b.stats.LateOrDuplicate++
		return false
	default:
		b.stats.Outliers++
		if candidate == nil || seq != candidate.SequenceNumber+1 {
			b.outlier = p
			return false
		}
		b.stats.Restarts++
		b.stats.DiscardedOnRestart += uint64(len(b.held))
		b.resetEpoch()
		b.startEpoch(candidate)
		return b.insert(p)
	}
}

// startEpoch makes p the first packet of a new epoch.
func (b *Buffer) startEpoch(p *rtp.Packet) {
	b.started = true
	b.ref = p.SequenceNumber - uint16(b.maxMisorder+1)
	b.held = append(b.held, p)
}

// insert puts an accepted packet in serial order, walking from the tail where in-order and
// slightly late packets land, and drops the oldest held packet when the buffer is over capacity.
// It reports whether p is held afterwards.
func (b *Buffer) insert(p *rtp.Packet) bool {
	seq := p.SequenceNumber
	at := len(b.held)
	for at > 0 && seqLess(seq, b.held[at-1].SequenceNumber) {
		at--
	}
	if at > 0 && b.held[at-1].SequenceNumber == seq {
		b.stats.LateOrDuplicate++
		return false
	}
	b.held = slices.Insert(b.held, at, p)
	if len(b.held) > b.capacity {
		b.stats.Overflowed++
		b.ref = b.held[0].SequenceNumber
		victim := b.held[0]
		b.held = slices.Delete(b.held, 0, 1)
		return victim != p
	}
	return true
}

// Pop returns the oldest held packet once the buffer is primed or draining. It returns false
// while fewer than Depth packets are held after a start or after the buffer ran empty.
func (b *Buffer) Pop() (*rtp.Packet, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.primed && !b.draining {
		if len(b.held) < b.depth {
			return nil, false
		}
		b.primed = true
	}
	if len(b.held) == 0 {
		b.primed, b.draining = false, false
		return nil, false
	}
	p := b.held[0]
	b.held = slices.Delete(b.held, 0, 1)
	b.ref = p.SequenceNumber
	b.stats.Popped++
	if len(b.held) == 0 {
		b.primed, b.draining = false, false
	}
	return p, true
}

// Drain lets Pop release the held packets one per call without waiting for Depth, until the
// buffer is empty. Then the buffer primes again.
func (b *Buffer) Drain() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.draining = len(b.held) > 0
}

// Reset drops the held packets and starts a new epoch with the next push. The counters stay.
func (b *Buffer) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.resetEpoch()
}

func (b *Buffer) resetEpoch() {
	clear(b.held)
	b.held = b.held[:0]
	b.started, b.primed, b.draining = false, false, false
	b.outlier = nil
}

// Len returns how many packets are held.
func (b *Buffer) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.held)
}

// Stats returns a copy of the counters.
func (b *Buffer) Stats() Stats {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.stats
}
