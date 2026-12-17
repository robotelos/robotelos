// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package phonelab

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/netip"
	"time"

	packet "github.com/pion/rtp"

	"github.com/robotelos/robotelos/voice/rtp"
)

const (
	phoneRate    = 8000 // Hz, of PCMU and of the recordings
	frameTime    = 20 * time.Millisecond
	frameSamples = phoneRate / 50
	// maxCatchUp is how many late frames the sender makes up for; a longer stall is a gap.
	maxCatchUp = 10
)

// pcmuFrames converts 24 kHz speech into frames of 20 ms, as voice/rtp does. The last one is filled with silence.
func pcmuFrames(pcm []int16) [][]byte {
	var out [][]byte
	for len(pcm) > 0 {
		n := min(len(pcm), 3*frameSamples)
		var in [3 * frameSamples]int16
		copy(in[:], pcm[:n])
		pcm = pcm[n:]
		frame := make([]byte, frameSamples)
		for i := range frame {
			frame[i] = rtp.EncodePCMU(int16((int(in[3*i]) + int(in[3*i+1]) + int(in[3*i+2])) / 3))
		}
		out = append(out, frame)
	}
	return out
}

func decodeFrame(payload []byte) []int16 {
	pcm := make([]int16, len(payload))
	for i, v := range payload {
		pcm[i] = rtp.DecodePCMU(v)
	}
	return pcm
}

// doubled makes the 8 kHz audio of a phone into the 16 kHz of the detector and of the recorder.
func doubled(pcm []int16) []int16 {
	out := make([]int16, 2*len(pcm))
	for i, v := range pcm {
		out[2*i], out[2*i+1] = v, v
	}
	return out
}

// Speak says 24 kHz speech in real time and returns when the last of it was sent.
func (p *Phone) Speak(ctx context.Context, pcm []int16) error {
	p.speaking.Lock()
	defer p.speaking.Unlock()
	if len(pcm) == 0 {
		return nil
	}
	spoken := make(chan struct{})
	p.mu.Lock()
	p.queue, p.spoken = pcmuFrames(pcm), spoken
	p.mu.Unlock()
	var err error
	select {
	case <-spoken:
		return nil
	case <-p.over:
		err = errors.New("phonelab: speaking: the call has ended")
	case <-ctx.Done():
		err = fmt.Errorf("phonelab: speaking: %w", ctx.Err())
	}
	p.mu.Lock()
	p.queue, p.spoken = nil, nil
	p.mu.Unlock()
	return err
}

// nextFrame returns the frame to send now. done is closed when it has been sent, if it is the last of a speech.
func (p *Phone) nextFrame(silence []byte) (frame []byte, done chan struct{}) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.queue) == 0 {
		return silence, nil
	}
	frame, p.queue = p.queue[0], p.queue[1:]
	if len(p.queue) == 0 {
		done, p.spoken = p.spoken, nil
	}
	return frame, done
}

// ErrNoTelephoneEvent is wrapped by the error of SendDTMF when the answer of the far end has no telephone-event (RFC 4733).
var ErrNoTelephoneEvent = errors.New("phonelab: the far end accepts no telephone-event")

// SendDTMF presses the keys of digits (0-9, *, #, A-D) one after the other as RFC 4733 telephone-events in the audio stream, and
// returns when the last was sent. Speech waits meanwhile. Each press is held 100 ms and its end is sent three times. It fails before
// the call was answered and when the answer has no telephone-event (ErrNoTelephoneEvent).
func (p *Phone) SendDTMF(ctx context.Context, digits string) error {
	codes := make([]byte, 0, len(digits))
	for _, r := range digits {
		code, ok := dtmfCodes[r]
		if !ok {
			return fmt.Errorf("phonelab: sending DTMF: %q is not a key", r)
		}
		codes = append(codes, code)
	}
	p.keying.Lock()
	defer p.keying.Unlock()
	p.mu.Lock()
	answered, events := p.dialog != nil, p.events
	p.mu.Unlock()
	switch {
	case !answered:
		return errors.New("phonelab: sending DTMF: the call has not been answered")
	case events < 0:
		return fmt.Errorf("phonelab: sending DTMF: %w", ErrNoTelephoneEvent)
	case len(codes) == 0:
		return nil
	}
	keyed := make(chan struct{})
	p.mu.Lock()
	p.keys, p.keyed = codes, keyed
	p.mu.Unlock()
	var err error
	select {
	case <-keyed:
		return nil
	case <-p.over:
		err = errors.New("phonelab: sending DTMF: the call has ended")
	case <-ctx.Done():
		err = fmt.Errorf("phonelab: sending DTMF: %w", ctx.Err())
	}
	p.mu.Lock()
	p.keys, p.keyed = nil, nil // a press that has begun still ends
	p.mu.Unlock()
	return err
}

// nextKey returns the key to press from start on, nil when none waits.
func (p *Phone) nextKey(start uint32) *keyPress {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.keys) == 0 {
		return nil
	}
	k := &keyPress{code: p.keys[0], start: start}
	if p.keys = p.keys[1:]; len(p.keys) == 0 {
		k.done, p.keyed = p.keyed, nil
	}
	return k
}

// sendAudio sends one packet every 20 ms for as long as the call lasts: a key press when one is sent, otherwise audio, silence when
// nobody speaks. Key presses use payload type events and share sequence numbers, clock and SSRC with the audio.
func (p *Phone) sendAudio(peer netip.AddrPort, events int) {
	silence := pcmuFrames(make([]int16, 1))[0]
	header := packet.Header{
		Version: 2, PayloadType: packet.PayloadTypePCMU, Marker: true,
		SequenceNumber: uint16(rand.Uint32()), Timestamp: rand.Uint32(), SSRC: rand.Uint32(),
	}
	ticker := time.NewTicker(frameTime)
	defer ticker.Stop()
	next := time.Now()
	var key *keyPress
	for {
		select {
		case <-p.over:
			return
		case <-ticker.C:
		}
		if late := time.Since(next) / frameTime; late > maxCatchUp {
			next = next.Add(late * frameTime)
			header.Timestamp += uint32(late) * frameSamples
		}
		for ; !time.Now().Before(next); next = next.Add(frameTime) {
			if key == nil {
				key = p.nextKey(header.Timestamp)
			}
			if key != nil {
				payload, first, last := key.next()
				h := header
				h.PayloadType, h.Timestamp, h.Marker = uint8(events), key.start, first
				p.write(peer, &packet.Packet{Header: h, Payload: payload})
				if last {
					if key.done != nil {
						close(key.done)
					}
					key = nil
				}
			} else {
				frame, done := p.nextFrame(silence)
				p.write(peer, &packet.Packet{Header: header, Payload: frame})
				if p.cfg.Sent != nil {
					p.cfg.Sent(time.Now(), decodeFrame(frame))
				}
				if done != nil {
					close(done)
				}
			}
			header.SequenceNumber++
			header.Timestamp += frameSamples
			header.Marker = false
		}
	}
}

func (p *Phone) write(peer netip.AddrPort, pkt *packet.Packet) {
	data, err := pkt.Marshal()
	if err == nil {
		_, err = p.media.WriteToUDPAddrPort(data, peer)
	}
	if err != nil {
		p.cfg.Log.Debug("phone: dropped a packet", "call_id", p.callID, "error", err)
	}
}

// receiveAudio hands on the frames and key presses of the peer until the socket is closed. Late and repeated packets are dropped.
// Each accepted packet tells the media watchdog that the far end is alive.
func (p *Phone) receiveAudio(peer netip.AddrPort, events int) {
	buf := make([]byte, 64<<10)
	var last packet.Header
	var press packet.Header // the first packet of the last key press
	seen, pressed := false, false
	for {
		n, from, err := p.media.ReadFromUDPAddrPort(buf)
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil || unmapped(from) != peer {
			continue
		}
		var pkt packet.Packet
		if pkt.Unmarshal(buf[:n]) != nil || pkt.Version != 2 || len(pkt.Payload) == 0 {
			continue
		}
		// The far end sends to us with the payload types of our offer (RFC 3264, 5.1), so keys come on offeredEvents even when its
		// answer named another number. Some ends send with the number of their answer anyway; both are accepted. Without
		// telephone-event in the answer it was not agreed, and neither is taken.
		isKey := events >= 0 && (int(pkt.PayloadType) == events || pkt.PayloadType == offeredEvents)
		digit, ok := "", pkt.PayloadType == packet.PayloadTypePCMU
		if isKey {
			digit, ok = decodeDTMF(pkt.Payload)
		}
		if !ok {
			continue
		}
		if seen && pkt.SSRC == last.SSRC && int16(pkt.SequenceNumber-last.SequenceNumber) <= 0 {
			continue
		}
		last, seen = pkt.Header, true
		select {
		case p.alive <- struct{}{}:
		default:
		}
		switch {
		case isKey:
			if pressed && pkt.SSRC == press.SSRC && pkt.Timestamp == press.Timestamp {
				continue // the same press: an update or a repeated end
			}
			press, pressed = pkt.Header, true
			if p.cfg.Pressed != nil {
				p.cfg.Pressed(time.Now(), digit)
			}
		case p.cfg.Heard != nil:
			p.cfg.Heard(time.Now(), decodeFrame(pkt.Payload))
		}
	}
}
