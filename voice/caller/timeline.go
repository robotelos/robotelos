// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package caller

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/robotelos/robotelos/voice"
)

// DefaultTimelineTimeout is Caller.TimelineTimeout when it is zero.
const DefaultTimelineTimeout = 30 * time.Second

// noiseAmplitude is the largest sample of the noise a person makes: well above the loudness that counts as sound.
const noiseAmplitude = 8000

// noiseScripter is a synthesizer that tells a fake recognizer that noise comes next (see ScriptedTTS).
type noiseScripter interface {
	ScriptNoise(ctx context.Context) error
}

// Noise makes the person produce broadband noise for d instead of speaking: the text of the Say is not used, nothing is synthesized
// and, as noise has no answer, nothing is listened for. The noise is the same every time.
func Noise(d time.Duration) SayOption {
	return func(o *sayOptions) { o.noise = d }
}

// noisePCM returns d of pseudo-random samples at voice.TTSRate from a fixed seed.
func noisePCM(d time.Duration) []int16 {
	r := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // reproducible test noise, nothing secret
	out := make([]int16, int(d*voice.TTSRate/time.Second))
	for i := range out {
		out[i] = int16(r.IntN(2*noiseAmplitude+1) - noiseAmplitude) //nolint:gosec // within int16
	}
	return out
}

// Timeline is what was heard and said on a call, in milliseconds since the call joined.
type Timeline struct {
	// Settled is false when the quiet asked for did not come in time.
	Settled bool `json:"settled"`
	// Agent are the stretches of agent speech, each ending at its last loud audio.
	Agent []Stretch `json:"agent"`
	// Sounds are the person's own sounds, speech and noise, that have ended.
	Sounds []Sound `json:"sounds"`
	// Markers say where the agent paused and resumed. They are always derived (see deriveMarkers) and the list is never null.
	Markers []Marker `json:"markers"`
}

// Marker kinds.
const (
	MarkerPause  = "pause"
	MarkerResume = "resume"
)

// Marker is a moment of a Timeline at which the agent paused or resumed.
type Marker struct {
	// Kind is MarkerPause or MarkerResume.
	Kind string `json:"kind"`
	AtMS int64  `json:"at_ms"`
	// Derived is always true: the caller cannot see a pause, it infers it from the stretches and sounds.
	Derived bool `json:"derived"`
}

// deriveMarkers infers where the agent paused and resumed. A stretch of agent speech that ends within a sound of the person
// (start_ms <= end <= end_ms, both edges count) and is followed by a later stretch gives a pause at its end and a resume at the start
// of the next stretch. A stretch that ends with no own sound gives none, and neither does the last stretch: with no later stretch there
// is no resume, and a pause nobody resumed is the agent having finished. A typed mark (Typed, no length) counts as an own sound:
// it is what the person did while the agent spoke (see Call.Mark). It works on a sorted copy of agent and does not change it.
func deriveMarkers(agent []Stretch, sounds []Sound) []Marker {
	markers := []Marker{}
	sorted := slices.Clone(agent)
	slices.SortStableFunc(sorted, func(a, b Stretch) int {
		switch {
		case a.StartMS < b.StartMS:
			return -1
		case a.StartMS > b.StartMS:
			return 1
		}
		return 0
	})
	for i := 0; i+1 < len(sorted); i++ {
		end := sorted[i].EndMS
		if slices.ContainsFunc(sounds, func(s Sound) bool { return s.StartMS <= end && end <= s.EndMS }) {
			markers = append(markers,
				Marker{Kind: MarkerPause, AtMS: end, Derived: true},
				Marker{Kind: MarkerResume, AtMS: sorted[i+1].StartMS, Derived: true})
		}
	}
	return markers
}

// Stretch is a span of time of a Timeline.
type Stretch struct {
	StartMS int64 `json:"start_ms"`
	EndMS   int64 `json:"end_ms"`
}

// Sound is one sound of the person.
type Sound struct {
	Stretch
	// Over says that the person was asked to talk over the agent.
	Over bool `json:"over"`
	// Typed says that this is a mark of text the person typed (see Call.Mark): it has no length and no audio.
	Typed bool `json:"typed"`
}

type ownSound struct {
	start, end time.Time
	over       bool
	typed      bool
}

// play speaks pcm into the room and records when, also for a sound that failed.
func (k *Call) play(ctx context.Context, pcm []int16, over bool) error {
	k.mu.Lock()
	k.sounding = true
	k.mu.Unlock()
	start := time.Now()
	err := k.person.Speak(ctx, pcm)
	end := time.Now()
	k.mu.Lock()
	defer k.mu.Unlock()
	k.sounding = false
	k.sounds = append(k.sounds, ownSound{start: start, end: end, over: over})
	if err != nil {
		return fmt.Errorf("caller: speak into the room: %w", err)
	}
	// Only a speech that was played is recorded, timed by its end. A Speak that failed may have played part of it: that part is not recorded.
	if k.rec != nil {
		k.rec.AddPerson(end.Add(-time.Duration(len(pcm))*time.Second/voice.TTSRate), pcm)
	}
	return nil
}

// Mark notes that the person typed something while the agent speaks: it waits as a Say with TalkOver(after) does (see awaitTalkOver,
// also for its errors), without synthesizing or publishing anything, and records a sound of no length that is over and typed. It
// returns when that was, in milliseconds since the call joined. It runs one at a time with Say and ends with ErrHungUp when the call
// ends.
func (k *Call) Mark(ctx context.Context, after time.Duration) (int64, error) {
	k.say.Lock()
	defer k.say.Unlock()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-k.ended:
			cancel()
		case <-ctx.Done():
		}
	}()
	var err error
	if !k.gone() {
		_, err = k.awaitTalkOver(ctx, after)
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.hungUp {
		return 0, ErrHungUp
	}
	if err == nil && ctx.Err() != nil {
		err = fmt.Errorf("caller: mark the typed text: %w", ctx.Err())
	}
	if err != nil {
		return 0, err
	}
	now := time.Now()
	k.sounds = append(k.sounds, ownSound{start: now, end: now, over: true, typed: true})
	return now.Sub(k.joined).Milliseconds(), nil
}

func (k *Call) gone() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.hungUp
}

// Timeline returns the timeline of the call once no sound of the person is in progress and settle has passed since both the last loud
// audio of the agent and the end of the person's last sound. When that has not happened within Caller.TimelineTimeout it returns the
// timeline as it is, with Settled false. It ends with ErrHungUp when the call ends.
func (k *Call) Timeline(ctx context.Context, settle time.Duration) (Timeline, error) {
	timeout := k.c.TimelineTimeout
	if timeout <= 0 {
		timeout = DefaultTimelineTimeout
	}
	bound := time.NewTimer(timeout)
	defer bound.Stop()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-k.ended:
			return Timeline{}, ErrHungUp
		default:
		}
		t := k.timeline(settle)
		if t.Settled {
			return t, nil
		}
		select {
		case <-ctx.Done():
			return Timeline{}, fmt.Errorf("caller: wait for the call to settle: %w", ctx.Err())
		case <-k.ended:
			return Timeline{}, ErrHungUp
		case <-bound.C:
			return t, nil
		case <-tick.C:
		}
	}
}

// timeline is the timeline now.
func (k *Call) timeline(settle time.Duration) Timeline {
	since := func(start, end time.Time) Stretch {
		return Stretch{StartMS: start.Sub(k.joined).Milliseconds(), EndMS: end.Sub(k.joined).Milliseconds()}
	}
	t := Timeline{Agent: []Stretch{}, Sounds: []Sound{}, Markers: []Marker{}}
	var last time.Time // the latest end of anything heard or said
	k.mu.Lock()
	sounding := k.sounding
	for _, s := range k.sounds {
		t.Sounds = append(t.Sounds, Sound{Stretch: since(s.start, s.end), Over: s.over, Typed: s.typed})
		if s.end.After(last) {
			last = s.end
		}
	}
	k.mu.Unlock()
	for _, s := range k.person.AgentStretches() {
		t.Agent = append(t.Agent, since(s.Start, s.End))
		if s.End.After(last) {
			last = s.End
		}
	}
	t.Markers = deriveMarkers(t.Agent, t.Sounds)
	t.Settled = !sounding && (last.IsZero() || time.Since(last) >= settle)
	return t
}
