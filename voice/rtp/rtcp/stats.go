// SPDX-FileCopyrightText: 2026 x-phone
// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: MIT
//
// Adapted from internal/rtcp/rtcp.go of github.com/x-phone/xphone-go v0.7.0. The notice of that project:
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

package rtcp

import (
	"errors"
	"sync"
	"time"
)

// RFC 3550 A.1 limits.
const (
	maxDropout    = 3000
	maxMisorder   = 100
	minSequential = 2
	seqMod        = 1 << 16
	// ntpEpochOffset is the number of seconds from 1900-01-01 to 1970-01-01.
	ntpEpochOffset = 2_208_988_800
)

// StatsConfig configures Stats.
type StatsConfig struct {
	// ClockRate is the RTP clock rate of the received stream in Hz, for example 8000 for G.711.
	ClockRate uint32
	// SkipProbation makes a new source count from its first packet on, instead of after MIN_SEQUENTIAL packets in sequence. It is
	// for a source that is known already, for example because its address was negotiated.
	SkipProbation bool
}

// Stats keeps the receiver statistics of one RTP source (RFC 3550 A.1, A.3 and A.8) and the
// sender counts of our own stream. It is safe for concurrent use. It reads no clock: every
// time is passed in.
type Stats struct {
	clockRate     uint32
	skipProbation bool

	mu sync.Mutex

	// receiver side
	ssrc          uint32
	seen          bool   // a packet of ssrc arrived
	valid         bool   // the source passed probation
	probation     int    // sequential packets still needed before the source is valid
	maxSeq        uint16 // highest sequence number seen
	cycles        uint32 // shifted count of sequence number wraps
	baseSeq       uint32
	badSeq        uint32 // last bad sequence number plus one
	received      uint32
	expectedPrior uint32
	receivedPrior uint32
	base          time.Time // arrival of the first packet, origin of the arrival clock
	transit       uint32
	haveTransit   bool
	jitter        uint32 // scaled by 16, as in RFC 3550 A.8

	// the last SR of the source
	lastSR        uint32
	lastSRArrival time.Time
	haveSR        bool

	// sender side
	packetsSent uint32
	octetsSent  uint32
	lastRTPTime uint32
	lastSent    time.Time
	haveSent    bool
}

// NewStats returns empty statistics for a stream with the given clock rate.
func NewStats(cfg StatsConfig) (*Stats, error) {
	if cfg.ClockRate == 0 {
		return nil, errors.New("rtcp: clock rate must be above zero")
	}
	return &Stats{clockRate: cfg.ClockRate, skipProbation: cfg.SkipProbation}, nil
}

// Update records one received RTP packet. A packet of another SSRC than the current source
// starts the statistics again for that SSRC. A new source must send MIN_SEQUENTIAL (2)
// packets in sequence before it counts, unless SkipProbation is set. A jump beyond MAX_DROPOUT or MAX_MISORDER counts
// only when the next packet follows it, and then restarts the sequence state (RFC 3550 A.1).
func (s *Stats) Update(seq uint16, ssrc uint32, rtpTimestamp uint32, arrival time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.seen || ssrc != s.ssrc {
		s.newSource(seq, ssrc, arrival)
	}
	if !s.updateSeq(seq) {
		return
	}
	s.valid = true
	s.updateJitter(rtpTimestamp, arrival)
}

// newSource forgets the previous source and puts the new one on probation (RFC 3550 A.1), unless that is skipped.
// The sender counts of our own stream stay.
func (s *Stats) newSource(seq uint16, ssrc uint32, arrival time.Time) {
	s.ssrc, s.seen, s.valid, s.base = ssrc, true, false, arrival
	s.lastSR, s.lastSRArrival, s.haveSR = 0, time.Time{}, false
	s.initSeq(seq)
	if s.skipProbation {
		s.probation = 0
		return // maxSeq stays seq: one below a first packet 0 would count as a wrap
	}
	s.maxSeq = seq - 1
	s.probation = minSequential
}

// initSeq is init_seq of RFC 3550 A.1. It also starts the jitter estimate again, because a
// restarted stream has a new timestamp origin.
func (s *Stats) initSeq(seq uint16) {
	s.baseSeq = uint32(seq)
	s.maxSeq = seq
	s.badSeq = seqMod + 1 // so seq == badSeq is false
	s.cycles = 0
	s.received = 0
	s.receivedPrior = 0
	s.expectedPrior = 0
	s.haveTransit = false
	s.jitter = 0
}

// updateSeq is update_seq of RFC 3550 A.1. It reports whether the packet counts.
func (s *Stats) updateSeq(seq uint16) bool {
	udelta := seq - s.maxSeq
	switch {
	case s.probation > 0:
		if seq != s.maxSeq+1 {
			s.probation = minSequential - 1
			s.maxSeq = seq
			return false
		}
		s.probation--
		s.maxSeq = seq
		if s.probation > 0 {
			return false
		}
		s.initSeq(seq)
	case udelta < maxDropout:
		if seq < s.maxSeq {
			s.cycles += seqMod // the sequence number wrapped
		}
		s.maxSeq = seq
	case int(udelta) <= seqMod-maxMisorder:
		if uint32(seq) != s.badSeq {
			s.badSeq = (uint32(seq) + 1) & (seqMod - 1)
			return false
		}
		// Two sequential packets after a large jump: the source restarted.
		s.initSeq(seq)
	default:
		// A duplicate or a reordered packet: it counts as received.
	}
	s.received++
	return true
}

// updateJitter is RFC 3550 A.8 in integer arithmetic. The transit times and their difference
// are taken modulo 2^32, so a wrap of the RTP timestamp or of the arrival clock does not jump.
func (s *Stats) updateJitter(rtpTimestamp uint32, arrival time.Time) {
	transit := s.rtpUnits(arrival.Sub(s.base)) - rtpTimestamp
	if s.haveTransit {
		d := int32(transit - s.transit)
		if d < 0 {
			d = -d
		}
		s.jitter += uint32(d) - (s.jitter+8)>>4
	}
	s.transit, s.haveTransit = transit, true
}

// rtpUnits converts a duration to RTP timestamp units, modulo 2^32.
func (s *Stats) rtpUnits(d time.Duration) uint32 {
	ns := int64(d)
	sec, rest := ns/int64(time.Second), ns%int64(time.Second)
	return uint32(sec*int64(s.clockRate) + rest*int64(s.clockRate)/int64(time.Second))
}

// ReceivedSR records the NTP time of a sender report of the source, for LSR and DLSR.
func (s *Stats) ReceivedSR(ntpTime uint64, arrival time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastSR = uint32(ntpTime >> 16)
	s.lastSRArrival, s.haveSR = arrival, true
}

// Report returns the report block of the source at now and starts a new interval for the
// fraction lost (RFC 3550 A.3). It returns false, and changes nothing, before the source is
// valid. Each call advances the interval exactly once.
func (s *Stats) Report(now time.Time) (ReportBlock, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.valid {
		return ReportBlock{}, false
	}
	extendedMax, expected, lost := s.totals()

	expectedInterval := expected - s.expectedPrior
	receivedInterval := s.received - s.receivedPrior
	s.expectedPrior, s.receivedPrior = expected, s.received
	var fraction uint8
	if lostInterval := int64(expectedInterval) - int64(receivedInterval); expectedInterval != 0 && lostInterval > 0 {
		fraction = uint8(min(lostInterval<<8/int64(expectedInterval), 255))
	}

	block := ReportBlock{
		SSRC:           s.ssrc,
		FractionLost:   fraction,
		CumulativeLost: lost,
		HighestSeq:     extendedMax,
		Jitter:         s.jitter >> 4,
	}
	if s.haveSR {
		block.LastSR = s.lastSR
		block.DelaySinceSR = delayUnits(now.Sub(s.lastSRArrival))
	}
	return block, true
}

// Snapshot is the state of the statistics over the whole stream of the current source.
type Snapshot struct {
	Valid       bool   // a source counts; the receive figures are zero without one
	SSRC        uint32 // the current source
	Received    uint32 // duplicates included
	Expected    uint32 // from the first to the highest sequence number
	Lost        int32  // Expected less Received, negative when duplicates exceed the loss, bounded like CumulativeLost
	Jitter      uint32 // interarrival jitter in RTP timestamp units
	PacketsSent uint32 // packets of our own stream
}

// Snapshot returns the figures so far. Unlike Report it changes nothing, so the interval of the next report stays whole.
func (s *Stats) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.valid {
		return Snapshot{PacketsSent: s.packetsSent}
	}
	_, expected, lost := s.totals()
	return Snapshot{
		Valid: true, SSRC: s.ssrc, Received: s.received, Expected: expected, Lost: lost,
		Jitter: s.jitter >> 4, PacketsSent: s.packetsSent,
	}
}

// totals returns the extended highest sequence number, how many packets were expected, and the cumulative loss within 24 bits.
func (s *Stats) totals() (extendedMax, expected uint32, lost int32) {
	extendedMax = s.cycles + uint32(s.maxSeq)
	expected = extendedMax - s.baseSeq + 1
	return extendedMax, expected, int32(min(max(int64(expected)-int64(s.received), minLost), maxLost))
}

// delayUnits converts a delay to units of 1/65536 seconds. A negative delay is 0; a delay that
// does not fit in 32 bits is the largest value.
func delayUnits(d time.Duration) uint32 {
	if d <= 0 {
		return 0
	}
	sec, rest := int64(d/time.Second), int64(d%time.Second)
	if sec >= 1<<16 {
		return 1<<32 - 1
	}
	return uint32(sec<<16 + rest<<16/int64(time.Second))
}

// Sent records one RTP packet of our own stream: its payload size, its RTP timestamp and
// the time it was sent.
func (s *Stats) Sent(payloadLen int, rtpTimestamp uint32, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.packetsSent++
	s.octetsSent += uint32(payloadLen)
	s.lastRTPTime, s.lastSent, s.haveSent = rtpTimestamp, at, true
}

// SenderInfo is the sender part of an SR.
type SenderInfo struct {
	NTPTime     uint64
	RTPTime     uint32
	PacketCount uint32
	OctetCount  uint32
}

// SenderInfo returns the sender part of an SR at now. The RTP time is the timestamp of the
// last sent packet moved on by the time since it was sent, so that it matches the NTP time.
func (s *Stats) SenderInfo(now time.Time) SenderInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	info := SenderInfo{NTPTime: NTPTime(now), RTPTime: s.lastRTPTime, PacketCount: s.packetsSent, OctetCount: s.octetsSent}
	if s.haveSent {
		info.RTPTime += s.rtpUnits(now.Sub(s.lastSent))
	}
	return info
}

// NTPTime returns t as a 64-bit NTP timestamp: seconds since 1900 and a binary fraction.
func NTPTime(t time.Time) uint64 {
	sec := uint64(t.Unix() + ntpEpochOffset)
	frac := uint64(t.Nanosecond()) << 32 / uint64(time.Second)
	return sec<<32 | frac
}
