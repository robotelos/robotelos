// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package caller

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// Detector finds stretches of speech in the audio the agent plays into a room, by loudness: a
// stretch starts with the first sample above the threshold and ends when the audio has stayed
// below it for the hangover. It is how the simulated person can say when the agent started
// and stopped answering aloud, without a recognizer.
type Detector struct {
	threshold int16
	hangover  time.Duration

	mu       sync.Mutex
	segments []segment
	changed  chan struct{}
}

type segment struct{ start, lastLoud time.Time }

// NewDetector returns a detector. A sample whose absolute value exceeds threshold is loud.
func NewDetector(threshold int16, hangover time.Duration) *Detector {
	return &Detector{threshold: threshold, hangover: hangover, changed: make(chan struct{})}
}

// Feed adds audio that arrived at the given time.
func (d *Detector) Feed(pcm []int16, at time.Time) {
	isLoud := false
	for _, v := range pcm {
		if v > d.threshold || v < -d.threshold {
			isLoud = true
			break
		}
	}
	if !isLoud {
		return
	}
	d.mu.Lock()
	if n := len(d.segments); n > 0 && at.Sub(d.segments[n-1].lastLoud) < d.hangover {
		d.segments[n-1].lastLoud = at
	} else {
		d.segments = append(d.segments, segment{start: at, lastLoud: at})
	}
	old := d.changed
	d.changed = make(chan struct{})
	d.mu.Unlock()
	close(old)
}

// Wait returns the first stretch of speech that started at or after the given time, once it has
// ended. It reports false when no speech started within the window. A stretch that is still going
// when the window is over is returned as far as it went.
func (d *Detector) Wait(ctx context.Context, after time.Time, within time.Duration) (AgentSpeech, bool, error) {
	deadline := time.NewTimer(within)
	defer deadline.Stop()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		d.mu.Lock()
		var found *segment
		for i := range d.segments {
			if !d.segments[i].start.Before(after) {
				found = &d.segments[i]
				break
			}
		}
		var out AgentSpeech
		ended := false
		if found != nil {
			out = AgentSpeech{Start: found.start, End: found.lastLoud}
			ended = time.Since(found.lastLoud) >= d.hangover
		}
		d.mu.Unlock()
		if found != nil && ended {
			return out, true, nil
		}
		select {
		case <-ctx.Done():
			return AgentSpeech{}, false, fmt.Errorf("caller: waiting for the agent: %w", ctx.Err())
		case <-deadline.C:
			return out, found != nil, nil
		case <-tick.C:
		}
	}
}

// AwaitSpeaking returns when the stretch of speech going on now began or, when there is none, waits up to within for the next one to begin.
// A stretch goes on until its audio has stayed quiet for the hangover. It reports false when nobody spoke within the window.
func (d *Detector) AwaitSpeaking(ctx context.Context, within time.Duration) (time.Time, bool, error) {
	deadline := time.NewTimer(within)
	defer deadline.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return time.Time{}, false, fmt.Errorf("caller: waiting for the agent: %w", err)
		}
		d.mu.Lock()
		if n := len(d.segments); n > 0 && time.Since(d.segments[n-1].lastLoud) < d.hangover {
			start := d.segments[n-1].start
			d.mu.Unlock()
			return start, true, nil
		}
		changed := d.changed
		d.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-deadline.C:
			return time.Time{}, false, nil
		case <-changed:
		}
	}
}

// Stretches returns a copy of all stretches of speech so far, each ending at its last loud audio. The last one may still be going.
func (d *Detector) Stretches() []AgentSpeech {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]AgentSpeech, len(d.segments))
	for i, s := range d.segments {
		out[i] = AgentSpeech{Start: s.start, End: s.lastLoud}
	}
	return out
}
