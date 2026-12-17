// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mediatest

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net"
	"net/netip"
	"slices"
	"sync/atomic"
	"time"
)

const (
	headerBytes = 12
	samples     = 160 // one frame of 8 kHz audio
	frameTime   = 20 * time.Millisecond
)

// Failure is an assertion about the backend that did not hold. Every other error is a fault of the fixture.
type Failure struct{ err error }

func (f *Failure) Error() string { return f.err.Error() }

// Unwrap keeps the cause visible to errors.Is.
func (f *Failure) Unwrap() error { return f.err }

func failf(format string, args ...any) error {
	return &Failure{err: fmt.Errorf(format, args...)}
}

// packetConn is what an endpoint needs of its sockets. *net.UDPConn has it.
type packetConn interface {
	Read(packet []byte) (int, error)
	SetReadDeadline(t time.Time) error
	WriteToUDPAddrPort(packet []byte, to netip.AddrPort) (int, error)
}

// Endpoint is one party of a call: it sends a marker tone and receives one or more streams. A person receives one mix of
// all others. The assistant receives one mix, or a separate copy of each person.
type Endpoint struct {
	streams []packetConn
	cancel  context.CancelFunc
	ended   chan struct{} // closed when the sender has ended
	sent    atomic.Int64
	sendErr atomic.Pointer[error]
}

// Start sends the tone from conn to peer until the context ends or Stop is called. The endpoint listens on the receive
// sockets, which the caller closes; for a party with one socket that is conn again.
func Start(ctx context.Context, conn packetConn, peer netip.AddrPort, hz int, ssrc uint32, receive ...packetConn) *Endpoint {
	ctx, cancel := context.WithCancel(ctx)
	e := &Endpoint{streams: receive, cancel: cancel, ended: make(chan struct{})}
	go func() {
		defer close(e.ended)
		e.sendMarker(ctx, conn, peer, hz, ssrc)
	}()
	return e
}

// Stop ends the tone and waits for the sender, so nothing is sent after it. The endpoint still receives.
func (e *Endpoint) Stop() {
	e.cancel()
	<-e.ended
}

func (e *Endpoint) sendMarker(ctx context.Context, c packetConn, peer netip.AddrPort, hz int, ssrc uint32) {
	var packet [headerBytes + samples]byte
	packet[0] = 0x80 // RTP version 2, static PCMU payload type
	binary.BigEndian.PutUint32(packet[8:], ssrc)
	for i := range samples {
		packet[12+i] = 0xcc
		if math.Sin(2*math.Pi*float64(hz*i)/8000) < 0 {
			packet[12+i] = 0x4c
		}
	}
	tick := time.NewTicker(frameTime)
	defer tick.Stop()
	for seq := uint32(0); ; seq++ {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			binary.BigEndian.PutUint16(packet[2:], uint16(seq))
			binary.BigEndian.PutUint32(packet[4:], seq*samples)
			e.sent.Add(1) // before the send, so no frame is heard that is not counted
			if _, err := c.WriteToUDPAddrPort(packet[:], peer); err != nil {
				e.sendErr.Store(&err)
				return
			}
		}
	}
}

// Drain discards audio queued before a bridge change, so the next phase
// check reads only what the mixer sends after it. The window also lets the
// mixer settle, and runs concurrently for every endpoint.
func Drain(endpoints ...*Endpoint) error {
	return drainFor(300*time.Millisecond, endpoints...)
}

// hearsDrain is the drain every Hears call runs first. It is short because
// Hears runs many times per lab context. It is safe only because every source
// that Hears looks for keeps sending while it is checked.
const hearsDrain = 150 * time.Millisecond

func drainFor(window time.Duration, endpoints ...*Endpoint) error {
	var conns []packetConn
	for _, e := range endpoints {
		conns = append(conns, e.streams...)
	}
	errs := make(chan error, len(conns))
	for _, conn := range conns {
		go func() {
			if err := conn.SetReadDeadline(time.Now().Add(window)); err != nil {
				errs <- fmt.Errorf("drain: set read deadline: %w", err)
				return
			}
			var packet [1500]byte
			for {
				if _, err := conn.Read(packet[:]); err != nil {
					if isTimeout(err) {
						errs <- nil
					} else {
						errs <- fmt.Errorf("drain: %w", err)
					}
					return
				}
			}
		}()
	}
	var failed error
	for range conns {
		failed = errors.Join(failed, <-errs)
	}
	return failed
}

func isTimeout(err error) bool {
	ne, ok := errors.AsType[net.Error](err)
	return ok && ne.Timeout()
}

const (
	// hearsLimit is how long a tone may take to arrive. It covers a slow attach in the backend and a busy machine; a
	// right backend needs a fraction of it.
	hearsLimit = 4 * time.Second
	// toneFrames is how many frames in a row must hold a tone. One frame could be a click at a bridge change.
	toneFrames = 3
)

// Hears passes when every present tone is in three consecutive frames of some stream while no absent tone is in any
// stream. Every stream must deliver frames. It drains first, so packets queued before the last bridge change never
// count as evidence for the current phase.
func (e *Endpoint) Hears(present, absent []int) error {
	if len(present) == 0 {
		// Silence, or no packets at all, would pass.
		return errors.New("hears: no present tone")
	}
	if err := drainFor(hearsDrain, e); err != nil {
		return err
	}
	matches := make([][]int, len(e.streams))
	for i := range matches {
		matches[i] = make([]int, len(present))
	}
	deadline := time.Now().Add(hearsLimit)
	for {
		clean := true
		for i, conn := range e.streams {
			frame, err := readFrame(conn, deadline)
			if isTimeout(err) {
				return failf("expected tones %v without %v: %w", present, absent, err)
			} else if err != nil {
				return err
			}
			clean = clean && tonesMatch(frame, nil, absent)
			for j, hz := range present {
				if tonesMatch(frame, []int{hz}, nil) {
					matches[i][j]++
				} else {
					matches[i][j] = 0
				}
			}
		}
		if !clean {
			for i := range matches {
				clear(matches[i])
			}
			continue
		}
		if allHeard(matches) {
			return nil
		}
	}
}

// allHeard reports whether each tone has enough frames in a row in some stream.
func allHeard(matches [][]int) bool {
	for j := range matches[0] {
		if !slices.ContainsFunc(matches, func(stream []int) bool { return stream[j] >= toneFrames }) {
			return false
		}
	}
	return true
}

// readFrame returns the audio of the next PCMU packet that arrives before the deadline.
func readFrame(conn packetConn, deadline time.Time) ([]byte, error) {
	if err := conn.SetReadDeadline(deadline); err != nil {
		return nil, fmt.Errorf("set read deadline: %w", err)
	}
	packet, err := nextPacket(conn)
	if err != nil {
		return nil, err
	}
	return packet[headerBytes:], nil
}

// nextPacket returns the next PCMU packet and skips everything else.
func nextPacket(conn packetConn) ([]byte, error) {
	var packet [1500]byte
	for {
		n, err := conn.Read(packet[:])
		if err != nil {
			return nil, fmt.Errorf("read audio: %w", err)
		}
		if n != headerBytes+samples || packet[0] != 0x80 || packet[1]&0x7f != 0 {
			continue
		}
		return packet[:n], nil
	}
}

// presentLevel is the level from which a frame holds a tone. A marker tone alone is at about 710, and the codec, the mix
// and the other tones leave far less of a tone that is not there.
const presentLevel = 200

// absentLevel is the level that a frame without a tone stays under. A frame between the two levels holds neither.
const absentLevel = 150

func tonesMatch(pcmu []byte, present, absent []int) bool {
	for _, hz := range present {
		if level(pcmu, hz) < presentLevel {
			return false
		}
	}
	for _, hz := range absent {
		if level(pcmu, hz) >= absentLevel {
			return false
		}
	}
	return true
}

func level(pcmu []byte, hz int) float64 {
	var re, im float64
	for i, value := range pcmu {
		sample := float64(decodePCMU(value))
		sin, cos := math.Sincos(2 * math.Pi * float64(hz*i) / 8000)
		re += sample * cos
		im += sample * sin
	}
	return math.Hypot(re, im) / float64(len(pcmu))
}

func decodePCMU(value byte) int {
	value = ^value
	sample := ((int(value&15)<<3)+132)<<((value>>4)&7) - 132
	if value&0x80 != 0 {
		sample = -sample
	}
	return sample
}
