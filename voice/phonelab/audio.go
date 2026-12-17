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

// sendAudio sends one frame every 20 ms for as long as the call lasts, silence when nobody speaks.
func (p *Phone) sendAudio(peer netip.AddrPort) {
	silence := pcmuFrames(make([]int16, 1))[0]
	header := packet.Header{
		Version: 2, PayloadType: packet.PayloadTypePCMU, Marker: true,
		SequenceNumber: uint16(rand.Uint32()), Timestamp: rand.Uint32(), SSRC: rand.Uint32(),
	}
	ticker := time.NewTicker(frameTime)
	defer ticker.Stop()
	next := time.Now()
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
			frame, done := p.nextFrame(silence)
			data, err := (&packet.Packet{Header: header, Payload: frame}).Marshal()
			if err == nil {
				_, err = p.media.WriteToUDPAddrPort(data, peer)
			}
			if err != nil {
				p.cfg.Log.Debug("phone: dropped a frame", "call_id", p.callID, "error", err)
			}
			if p.cfg.Sent != nil {
				p.cfg.Sent(time.Now(), decodeFrame(frame))
			}
			if done != nil {
				close(done)
			}
			header.SequenceNumber++
			header.Timestamp += frameSamples
			header.Marker = false
		}
	}
}

// receiveAudio hands on the frames of the peer until the socket is closed. Late and repeated packets are dropped.
func (p *Phone) receiveAudio(peer netip.AddrPort) {
	buf := make([]byte, 64<<10)
	var last packet.Header
	seen := false
	for {
		n, from, err := p.media.ReadFromUDPAddrPort(buf)
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil || unmapped(from) != peer {
			continue
		}
		var pkt packet.Packet
		if pkt.Unmarshal(buf[:n]) != nil || pkt.Version != 2 || pkt.PayloadType != packet.PayloadTypePCMU || len(pkt.Payload) == 0 {
			continue
		}
		if seen && pkt.SSRC == last.SSRC && int16(pkt.SequenceNumber-last.SequenceNumber) <= 0 {
			continue
		}
		last, seen = pkt.Header, true
		if p.cfg.Heard != nil {
			p.cfg.Heard(time.Now(), decodeFrame(pkt.Payload))
		}
	}
}
