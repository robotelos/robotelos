// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/netip"
	"time"

	packet "github.com/pion/rtp"
)

// maxCatchUp is how many late frames the sender makes up for; a longer stall is a gap.
const maxCatchUp = 10

// Write queues one frame of live audio (FrameSamples samples at 8 kHz) and returns at once. The queue holds 200 ms; when it is full,
// Write returns ErrBufferFull and drops the frame. Frames of Write wait while Play or SendDTMF is sending, and go out after them.
// After the end of the call it returns ErrEnded.
func (c *Call) Write(frame []int16) error {
	if len(frame) != FrameSamples {
		return fmt.Errorf("softphone: a frame has %d samples, not %d", FrameSamples, len(frame))
	}
	select {
	case <-c.over:
		return ErrEnded
	default:
	}
	select {
	case c.live <- c.audioCodec().encodeFrame(frame):
		return nil
	default:
		return ErrBufferFull
	}
}

// Play sends pcm (8 kHz) in real time, without gaps, and returns when the last of it was sent; the last frame is filled with
// silence. One Play runs at a time; another waits for it. Key presses of SendDTMF go first. When ctx ends, what is still queued is
// dropped and Play returns the error of ctx. After the end of the call it returns an error that wraps ErrEnded.
func (c *Call) Play(ctx context.Context, pcm []int16) error {
	select {
	case c.playing <- struct{}{}:
	case <-c.over:
		return fmt.Errorf("softphone: playing: %w", ErrEnded)
	case <-ctx.Done():
		return fmt.Errorf("softphone: playing: %w", ctx.Err())
	}
	defer func() { <-c.playing }()
	if len(pcm) == 0 {
		return nil
	}
	played := make(chan struct{})
	c.mu.Lock()
	c.queue, c.played = encodeFrames(c.codec, pcm), played
	c.mu.Unlock()
	var err error
	select {
	case <-played:
		return nil
	case <-c.over:
		err = fmt.Errorf("softphone: playing: %w", ErrEnded)
	case <-ctx.Done():
		err = fmt.Errorf("softphone: playing: %w", ctx.Err())
	}
	c.mu.Lock()
	c.queue, c.played = nil, nil
	c.mu.Unlock()
	return err
}

// SendDTMF presses the keys of digits (0-9, *, #, A-D) one after the other as RFC 4733 telephone-events in the audio stream, and
// returns when the last was sent. Play and Write wait meanwhile. Each press is held 100 ms and its end is sent three times. It fails
// with ErrNoTelephoneEvent when the answer of the far end has no telephone-event, and with an error that wraps ErrEnded after the
// end of the call. When ctx ends, the keys not yet begun are dropped.
func (c *Call) SendDTMF(ctx context.Context, digits string) error {
	codes := make([]byte, 0, len(digits))
	for _, r := range digits {
		code, ok := dtmfCodes[r]
		if !ok {
			return fmt.Errorf("softphone: sending DTMF: %q is not a key", r)
		}
		codes = append(codes, code)
	}
	c.mu.Lock()
	events := c.events
	c.mu.Unlock()
	if events < 0 {
		return fmt.Errorf("softphone: sending DTMF: %w", ErrNoTelephoneEvent)
	}
	select {
	case c.keying <- struct{}{}:
	case <-c.over:
		return fmt.Errorf("softphone: sending DTMF: %w", ErrEnded)
	case <-ctx.Done():
		return fmt.Errorf("softphone: sending DTMF: %w", ctx.Err())
	}
	defer func() { <-c.keying }()
	if len(codes) == 0 {
		return nil
	}
	keyed := make(chan struct{})
	c.mu.Lock()
	c.keys, c.keyed = codes, keyed
	c.mu.Unlock()
	var err error
	select {
	case <-keyed:
		return nil
	case <-c.over:
		err = fmt.Errorf("softphone: sending DTMF: %w", ErrEnded)
	case <-ctx.Done():
		err = fmt.Errorf("softphone: sending DTMF: %w", ctx.Err())
	}
	c.mu.Lock()
	c.keys, c.keyed = nil, nil // a press that has begun still ends
	c.mu.Unlock()
	return err
}

// nextFrame returns the frame to send now: of Play, else of Write, else silence. done is closed when it has been sent, if it is the
// last of a Play.
func (c *Call) nextFrame(silence []byte) (frame []byte, done chan struct{}) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.queue) > 0 {
		frame, c.queue = c.queue[0], c.queue[1:]
		if len(c.queue) == 0 {
			done, c.played = c.played, nil
		}
		return frame, done
	}
	select {
	case frame = <-c.live:
		return frame, nil
	default:
		return silence, nil
	}
}

// nextKey returns the key to press from start on, nil when none waits.
func (c *Call) nextKey(start uint32) *keyPress {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.keys) == 0 {
		return nil
	}
	k := &keyPress{code: c.keys[0], start: start}
	if c.keys = c.keys[1:]; len(c.keys) == 0 {
		k.done, c.keyed = c.keyed, nil
	}
	return k
}

// sendAudio sends one packet every 20 ms for as long as the call lasts: a key press when one is sent, otherwise audio. Key presses
// use payload type events and share sequence numbers, clock and SSRC with the audio.
func (c *Call) sendAudio(peer netip.AddrPort, events int, audio codec) {
	silence := audio.encodeFrame(make([]int16, FrameSamples))
	header := packet.Header{
		Version: 2, PayloadType: audio.payloadType, Marker: true,
		SequenceNumber: uint16(rand.Uint32()), Timestamp: rand.Uint32(), SSRC: c.ssrc,
	}
	ticker := time.NewTicker(FrameDuration)
	defer ticker.Stop()
	next := time.Now()
	var key *keyPress
	for {
		select {
		case <-c.over:
			return
		case <-ticker.C:
		}
		if late := time.Since(next) / FrameDuration; late > maxCatchUp {
			next = next.Add(late * FrameDuration)
			header.Timestamp += uint32(late) * FrameSamples
		}
		for ; !time.Now().Before(next); next = next.Add(FrameDuration) {
			if key == nil {
				key = c.nextKey(header.Timestamp)
			}
			if key != nil {
				payload, first, last := key.next()
				h := header
				h.PayloadType, h.Timestamp, h.Marker = uint8(events), key.start, first
				c.write(peer, &packet.Packet{Header: h, Payload: payload}, header.Timestamp)
				if last {
					if key.done != nil {
						close(key.done)
					}
					key = nil
				}
			} else {
				frame, done := c.nextFrame(silence)
				c.write(peer, &packet.Packet{Header: header, Payload: frame}, header.Timestamp)
				c.cfg.Listener.Sent(time.Now(), audio.decodeFrame(frame))
				if done != nil {
					close(done)
				}
			}
			header.SequenceNumber++
			header.Timestamp += FrameSamples
			header.Marker = false
		}
	}
}

// write sends pkt and counts it at the time clock of the stream, which a packet of a key press does not carry itself.
func (c *Call) write(peer netip.AddrPort, pkt *packet.Packet, clock uint32) {
	data, err := pkt.Marshal()
	if err == nil {
		_, err = c.media.WriteToUDPAddrPort(data, peer)
	}
	if err != nil {
		c.cfg.Log.Debug("phone: dropped a packet", "call_id", c.id, "error", err)
		return
	}
	c.stats.Sent(len(pkt.Payload), clock, time.Now())
}

// receiveAudio reads the socket until it is closed and is its only reader. It takes RTP only from the peer, and RTCP also from the
// RTCP address of the far end. Every RTP packet is counted, whatever it holds: a key press must not look like loss. Key presses go to
// the Listener at once. Audio goes through a jitter buffer and is played by a goroutine of the call, one frame per 20 ms, in
// sequence order; late and repeated packets are dropped. Each accepted packet tells the media watchdog that the far end is alive.
func (c *Call) receiveAudio(peer, control netip.AddrPort, events int, audio codec) {
	play, err := newPlayout(c, audio)
	if err != nil {
		c.finish(err)
		return
	}
	c.running.Go(play.run)
	buf := make([]byte, 64<<10)
	var lastKey packet.Header // the last accepted key packet
	var press packet.Header   // the first packet of the last key press
	seenKey, pressed := false, false
	for {
		n, from, err := c.media.ReadFromUDPAddrPort(buf)
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			continue
		}
		arrival, from := time.Now(), unmapped(from)
		if isRTCP(buf[:n]) {
			if from == peer || from == control {
				c.heardRTCP(buf[:n], arrival)
			}
			continue
		}
		if from != peer {
			continue
		}
		var pkt packet.Packet
		if pkt.Unmarshal(buf[:n]) != nil || pkt.Version != 2 {
			continue
		}
		c.stats.Update(pkt.SequenceNumber, pkt.SSRC, pkt.Timestamp, arrival)
		if len(pkt.Payload) == 0 {
			continue
		}
		// The far end sends to us with the payload types of our offer (RFC 3264, 5.1), so keys come on offeredEvents even when its
		// answer named another number. Some ends send with the number of their answer anyway; both are accepted. Without
		// telephone-event in the answer it was not agreed, and neither is taken.
		isKey := events >= 0 && (int(pkt.PayloadType) == events || pkt.PayloadType == offeredEvents)
		digit, ok := "", pkt.PayloadType == audio.payloadType
		if isKey {
			digit, ok = decodeDTMF(pkt.Payload)
		}
		if !ok {
			continue
		}
		select {
		case <-c.over:
			continue // nothing is handed on after the end
		default:
		}
		if !isKey {
			// pion keeps the payload (and the header lists) in buf, which the next read overwrites: the buffer gets a copy.
			if play.push(pkt.Clone()) {
				c.signalAlive()
			}
			continue
		}
		// Keys bypass the buffer. A late or repeated key packet neither counts as a sign of life nor is it handed on.
		if seenKey && pkt.SSRC == lastKey.SSRC && int16(pkt.SequenceNumber-lastKey.SequenceNumber) <= 0 {
			continue
		}
		lastKey, seenKey = pkt.Header, true
		c.signalAlive()
		if pressed && pkt.SSRC == press.SSRC && pkt.Timestamp == press.Timestamp {
			continue // the same press: an update or a repeated end
		}
		press, pressed = pkt.Header, true
		play.digit(time.Now(), digit)
	}
}

// signalAlive tells the media watchdog that the far end sent a packet that counts.
func (c *Call) signalAlive() {
	select {
	case c.alive <- struct{}{}:
	default:
	}
}

// watch ends the call when no packet of the far end was accepted for limit.
func (c *Call) watch(limit time.Duration) {
	timer := time.NewTimer(limit)
	defer timer.Stop()
	for {
		select {
		case <-c.over:
			return
		case <-c.alive:
			timer.Reset(limit)
		case <-timer.C:
			if c.finish(fmt.Errorf("%w for %v", ErrMediaInactive, limit)) {
				c.cfg.Log.Error("phone: no media from the far end, hanging up", "call_id", c.id, "limit", limit)
			}
			return
		}
	}
}

// encodeFrames cuts 8 kHz audio into frames of codec k of 20 ms; the last one is filled with silence.
func encodeFrames(k codec, pcm []int16) [][]byte {
	var out [][]byte
	for len(pcm) > 0 {
		var frame [FrameSamples]int16
		n := copy(frame[:], pcm)
		pcm = pcm[n:]
		out = append(out, k.encodeFrame(frame[:]))
	}
	return out
}

// audioCodec returns the codec of the call: PCMU until the answer has chosen.
func (c *Call) audioCodec() codec {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.codec
}
