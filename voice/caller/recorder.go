// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package caller

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/robotelos/robotelos/voice"
)

// MaxRecording is the longest recording kept per call and per side.
const MaxRecording = 120 * time.Second

// Result describes what SaveTo wrote.
type Result struct {
	// Truncated is set when audio beyond the cap was dropped.
	Truncated bool
	// Duration is the length of the longer side, after the cap.
	Duration time.Duration
}

// Recorder collects timestamped audio of both sides of a call on one clock and writes it as
// WAV files. It is safe for concurrent use.
type Recorder struct {
	start time.Time
	max   time.Duration

	mu        sync.Mutex
	person    []int16 // voice.TTSRate
	agent     []int16 // voice.STTRate
	truncated bool
}

// NewRecorder returns a recorder whose zero point is start. A limit of zero or less, or above
// MaxRecording, means MaxRecording (ADR 0040: the cap bounds memory).
func NewRecorder(start time.Time, limit time.Duration) *Recorder {
	if limit <= 0 || limit > MaxRecording {
		limit = MaxRecording
	}
	return &Recorder{start: start, max: limit}
}

// AddPerson adds audio the person spoke (voice.TTSRate) that arrived at the given time.
func (r *Recorder) AddPerson(at time.Time, pcm []int16) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.person = r.place(r.person, voice.TTSRate, at, pcm)
}

// AddAgent adds audio the agent spoke (voice.STTRate) that arrived at the given time.
func (r *Recorder) AddAgent(at time.Time, pcm []int16) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.agent = r.place(r.agent, voice.STTRate, at, pcm)
}

// place puts pcm at its arrival offset in track. Audio that would overlap what the track
// already holds is appended instead, so arrival order is kept. Gaps are zero samples. The
// caller holds r.mu.
func (r *Recorder) place(track []int16, rate int, at time.Time, pcm []int16) []int16 {
	if len(pcm) == 0 {
		return track
	}
	limit := r.capSamples(rate)
	off := 0
	if d := at.Sub(r.start); d > 0 {
		off = min(durationSamples(d, rate), limit)
	}
	off = max(off, len(track))
	if off >= limit {
		r.truncated = true
		return track
	}
	if len(pcm) > limit-off {
		pcm = pcm[:limit-off]
		r.truncated = true
	}
	if off > len(track) {
		track = append(track, make([]int16, off-len(track))...)
	}
	return append(track, pcm...)
}

func (r *Recorder) capSamples(rate int) int {
	return durationSamples(r.max, rate)
}

// durationSamples converts whole seconds first, so a large duration cannot overflow.
func durationSamples(d time.Duration, rate int) int {
	whole := int64(d / time.Second)
	rest := int64(d % time.Second)
	return int(whole*int64(rate) + rest*int64(rate)/int64(time.Second))
}

// SaveTo writes person.wav (mono, voice.TTSRate), agent.wav (mono, voice.STTRate) and mix.wav
// (stereo, voice.STTRate, person left, agent right) into dir, which it creates if needed.
func (r *Recorder) SaveTo(dir string) (Result, error) {
	r.mu.Lock()
	person := append([]int16(nil), r.person...)
	agent := append([]int16(nil), r.agent...)
	res := Result{Truncated: r.truncated}
	r.mu.Unlock()

	res.Duration = max(samplesDuration(len(person), voice.TTSRate), samplesDuration(len(agent), voice.STTRate))

	if err := os.MkdirAll(dir, 0o750); err != nil {
		return res, fmt.Errorf("caller: create recording directory: %w", err)
	}
	if err := writeWAV(filepath.Join(dir, "person.wav"), person, voice.TTSRate, 1); err != nil {
		return res, err
	}
	if err := writeWAV(filepath.Join(dir, "agent.wav"), agent, voice.STTRate, 1); err != nil {
		return res, err
	}
	if err := writeWAV(filepath.Join(dir, "mix.wav"), mixStereo(person, agent), voice.STTRate, 2); err != nil {
		return res, err
	}
	return res, nil
}

func samplesDuration(n, rate int) time.Duration {
	return time.Duration(n) * time.Second / time.Duration(rate)
}

// mixStereo resamples the whole aligned person track from voice.TTSRate to voice.STTRate once
// and interleaves it (left) with the agent track (right).
func mixStereo(person, agent []int16) []int16 {
	left := resampleLinear(person, voice.TTSRate, voice.STTRate)
	n := max(len(left), len(agent))
	out := make([]int16, 2*n)
	for i := range n {
		if i < len(left) {
			out[2*i] = left[i]
		}
		if i < len(agent) {
			out[2*i+1] = agent[i]
		}
	}
	return out
}

// resampleLinear converts a whole track between two rates by linear interpolation.
func resampleLinear(in []int16, from, to int) []int16 {
	if len(in) == 0 {
		return nil
	}
	n := len(in) * to / from
	out := make([]int16, n)
	for i := range out {
		pos := int64(i) * int64(from)
		idx := int(pos / int64(to))
		frac := pos % int64(to)
		a := int64(in[idx])
		b := a
		if idx+1 < len(in) {
			b = int64(in[idx+1])
		}
		out[i] = int16(a + (b-a)*frac/int64(to))
	}
	return out
}

// SavePersonTo writes person.wav only, for a call whose agent side was not recorded: no empty agent.wav and no mix.wav. It creates
// dir if needed.
func (r *Recorder) SavePersonTo(dir string) (Result, error) {
	r.mu.Lock()
	person := append([]int16(nil), r.person...)
	res := Result{Truncated: r.truncated}
	r.mu.Unlock()

	res.Duration = samplesDuration(len(person), voice.TTSRate)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return res, fmt.Errorf("caller: create recording directory: %w", err)
	}
	if err := writeWAV(filepath.Join(dir, "person.wav"), person, voice.TTSRate, 1); err != nil {
		return res, err
	}
	return res, nil
}
