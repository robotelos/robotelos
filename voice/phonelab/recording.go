// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package phonelab

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/robotelos/robotelos/voice/caller"
)

// maxRecording is the length after which nothing more is kept.
const maxRecording = 10 * time.Minute

// joinWithin is how late a frame may be and still follow the one before without a hole. Packets arrive a little early or late, and
// each such hole would be heard as a crackle.
const joinWithin = 60 * time.Millisecond

// The tracks of a recording: what each phone sent and received.
const (
	userSaid = iota
	userHeard
	otherSaid
	otherHeard
	trackCount
)

// recording keeps the audio of both phones on one clock, 8 kHz.
type recording struct {
	zero time.Time

	mu        sync.Mutex
	tracks    [trackCount][]int16
	truncated bool
}

func newRecording(zero time.Time) *recording { return &recording{zero: zero} }

// add puts a frame where it belongs by its time of arrival.
func (r *recording) add(track int, at time.Time, pcm []int16) {
	r.mu.Lock()
	defer r.mu.Unlock()
	samples := r.tracks[track]
	if at.Sub(r.zero) >= maxRecording {
		r.truncated = true
		return
	}
	const joined = int(joinWithin / time.Millisecond * phoneRate / 1000)
	if gap := int(at.Sub(r.zero).Milliseconds())*phoneRate/1000 - len(samples); gap > joined || (gap > 0 && len(samples) == 0) {
		samples = append(samples, make([]int16, gap)...)
	}
	samples = append(samples, pcm...)
	if limit := int(maxRecording/time.Second) * phoneRate; len(samples) > limit {
		samples, r.truncated = samples[:limit], true
	}
	r.tracks[track] = samples
}

// mix adds two tracks.
func mix(a, b []int16) []int16 {
	out := make([]int16, max(len(a), len(b)))
	for i := range out {
		sum := 0
		if i < len(a) {
			sum += int(a[i])
		}
		if i < len(b) {
			sum += int(b[i])
		}
		out[i] = int16(min(max(sum, -32768), 32767))
	}
	return out
}

// stereo puts two tracks side by side.
func stereo(left, right []int16) []int16 {
	out := make([]int16, 2*max(len(left), len(right)))
	for i, v := range left {
		out[2*i] = v
	}
	for i, v := range right {
		out[2*i+1] = v
	}
	return out
}

// step is one event of a call, in milliseconds from the start of the recording.
type step struct {
	Step string `json:"step"`
	AtMS int64  `json:"at_ms"`
}

// callReport is call.json. It holds no token, no password and no words of the people.
type callReport struct {
	ID             string            `json:"id"`
	ConversationID string            `json:"conversation_id"`
	StartedAt      time.Time         `json:"started_at"`
	Steps          []step            `json:"steps"`
	SIPCallIDs     map[string]string `json:"sip_call_ids"`
	Voices         map[string]string `json:"voices"`
	Models         map[string]string `json:"models"`
	SampleRate     int               `json:"sample_rate"`
	Files          []string          `json:"files"`
	Truncated      bool              `json:"truncated"`
	Error          string            `json:"error,omitempty"`
}

// save writes the files of a call that is over. call.json comes last and by rename, so that its presence means that the others are complete.
//
// call.wav is what the phone of the other person received and sent together. In alice.wav (the user) and bob.wav (the other person) the
// left side is what the phone sent and the right side what it received.
func (r *recording) save(dir string, report callReport) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("phonelab: create the directory of the recording: %w", err)
	}
	write := func(name string, data []byte) error {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			return fmt.Errorf("phonelab: write the recording: %w", err)
		}
		return nil
	}
	report.StartedAt, report.SampleRate, report.Truncated, report.Files = r.zero, phoneRate, r.truncated, nil
	for _, f := range []struct {
		name     string
		samples  []int16
		channels int
	}{
		{"call.wav", mix(r.tracks[otherHeard], r.tracks[otherSaid]), 1},
		{"alice.wav", stereo(r.tracks[userSaid], r.tracks[userHeard]), 2},
		{"bob.wav", stereo(r.tracks[otherSaid], r.tracks[otherHeard]), 2},
	} {
		if err := write(f.name, caller.EncodeWAV(f.samples, phoneRate, f.channels)); err != nil {
			return err
		}
		report.Files = append(report.Files, f.name)
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return fmt.Errorf("phonelab: encode the report: %w", err)
	}
	if err := write("call.json.part", data); err != nil {
		return err
	}
	if err := os.Rename(filepath.Join(dir, "call.json.part"), filepath.Join(dir, "call.json")); err != nil {
		return fmt.Errorf("phonelab: complete the recording: %w", err)
	}
	return nil
}
