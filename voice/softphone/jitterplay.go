// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	packet "github.com/pion/rtp"

	"github.com/robotelos/robotelos/voice/rtp/jitter"
)

const (
	// playoutDepth is how many packets the jitter buffer holds before it releases the first one of a talk spurt: 3 packets, so
	// received audio comes out about 60 ms later than it arrived at the start of a talk spurt. The tail of a talk spurt is
	// released after playoutIdleTicks quiet ticks, one frame per tick, so a spurt is not cut short.
	playoutDepth = 3
	// playoutCapacity is the most the buffer holds. After an underrun and a burst from the network at most this many frames
	// (320 ms) of delay remain, and the oldest are dropped beyond it.
	playoutCapacity = 16
	// playoutBurst is how many frames one tick releases at most, to catch up after a late tick.
	playoutBurst = 4
	// playoutIdleTicks is how many ticks without a push and without a release pass before the held tail is drained.
	playoutIdleTicks = 3
)

// playoutTicks returns the source of the playout ticks and the function that stops it. The playout calls it in its own goroutine.
// Tests replace it to drive the ticks themselves.
var playoutTicks = func(*playout) (<-chan time.Time, func()) {
	t := time.NewTicker(FrameDuration)
	return t.C, t.Stop
}

// playout plays the audio of the far end out of a jitter buffer, one frame of 20 ms per tick. receiveAudio is the only reader of
// the socket and pushes into the buffer; the goroutine of run pops. Audio and Digit of the Listener are called under deliver, so
// they never run at the same time, and nothing is called after the call has ended.
type playout struct {
	call    *Call
	codec   codec // the audio format of the stream
	buf     *jitter.Buffer
	deliver sync.Mutex // held around every Listener.Audio and Listener.Digit, with the check of over inside
	ticks   atomic.Int64

	mu      sync.Mutex // guards the fields below
	ssrc    uint32
	started bool      // ssrc is the one of the stream
	clocked bool      // next is set
	next    time.Time // the time of the next slot of 20 ms
	owed    int       // frames that are due and not yet released
	flowing bool      // the buffer was primed and not empty after the last tick
	pushed  bool      // a packet was accepted since the last tick
	idle    int       // ticks with held packets, no release and no push
}

func newPlayout(c *Call, audio codec) (*playout, error) {
	buf, err := jitter.New(jitter.Config{Depth: playoutDepth, Capacity: playoutCapacity})
	if err != nil {
		return nil, fmt.Errorf("softphone: the jitter buffer: %w", err)
	}
	return &playout{call: c, codec: audio, buf: buf}, nil
}

// push gives the buffer a packet of the audio stream and reports whether it was inserted. pkt must not alias the read buffer.
// A new SSRC is a new stream: the buffer and the state of the playout start again before the packet goes in, so that the
// sequence numbers of the old stream do not decide about the new one.
func (p *playout) push(pkt *packet.Packet) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.started && pkt.SSRC != p.ssrc {
		p.buf.Reset()
		p.owed, p.idle, p.flowing = 0, 0, false
	}
	p.ssrc, p.started = pkt.SSRC, true
	ok := p.buf.Push(pkt)
	if ok {
		p.pushed = true
	}
	return ok
}

// tick moves the clock to now and returns the packets that are due, oldest first.
//
// next is the time of the next slot of 20 ms. It is seeded half a period before the first tick: timer ticks carry some jitter, and
// a seed on the phase of the ticks would turn it into periods that flip between 0 and 2. Each tick owes the slots that have begun
// since the last one; a late tick therefore releases up to playoutBurst frames to catch up, and the rest stays owed for the next
// tick as long as frames are held. When the buffer was not primed or was empty before the tick, at most one frame is owed, so a
// late priming tick does not release a burst.
func (p *playout) tick(now time.Time) []*packet.Packet {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.clocked {
		p.next, p.clocked = now.Add(-FrameDuration/2), true
	}
	if d := now.Sub(p.next); d >= 0 {
		periods := int(d/FrameDuration) + 1
		p.next = p.next.Add(time.Duration(periods) * FrameDuration)
		p.owed += periods
	}
	if !p.flowing {
		p.owed = min(p.owed, 1)
	}
	p.owed = min(p.owed, playoutCapacity)
	var out []*packet.Packet
	for range playoutBurst {
		if p.owed == 0 {
			break
		}
		pkt, ok := p.buf.Pop()
		if !ok {
			p.owed, p.flowing = 0, false
			break
		}
		out = append(out, pkt)
		p.owed--
	}
	held := p.buf.Len()
	switch {
	case held == 0:
		p.flowing = false
	case len(out) > 0:
		p.flowing = true
	}
	if held > 0 && len(out) == 0 && !p.pushed {
		p.idle++
		if p.idle >= playoutIdleTicks {
			p.buf.Drain() // the tail of a talk spurt: one frame per tick from the next tick on
			p.idle = 0
		}
	} else {
		p.idle = 0
	}
	p.pushed = false
	return out
}

// run plays until the call has ended. It is started with the call's WaitGroup, so teardown waits for it.
func (p *playout) run() {
	ticks, stop := playoutTicks(p)
	defer stop()
	for {
		select {
		case <-p.call.over:
			return
		case now := <-ticks:
			for _, pkt := range p.tick(now) {
				p.audio(now, p.codec.decodeFrame(pkt.Payload))
			}
			p.ticks.Add(1)
		}
	}
}

// audio hands one frame to the Listener, unless the call has ended. at is the time of the tick that released it.
func (p *playout) audio(at time.Time, pcm []int16) {
	p.deliver.Lock()
	defer p.deliver.Unlock()
	select {
	case <-p.call.over:
		return
	default:
	}
	p.call.cfg.Listener.Audio(at, pcm)
}

// digit hands one key press to the Listener, unless the call has ended. Key presses do not wait for the buffer.
func (p *playout) digit(at time.Time, digit string) {
	p.deliver.Lock()
	defer p.deliver.Unlock()
	select {
	case <-p.call.over:
		return
	default:
	}
	p.call.cfg.Listener.Digit(at, digit)
}
