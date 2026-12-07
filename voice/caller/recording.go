// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package caller

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"
)

// RecordingRetention is how long the caller keeps the files of a finished recording on its own disk. ADR 0040 sets 7 days for CI
// artifacts; the same number for these local files is this package's own choice. Files are removed on the next access after that, and
// all of them when the Caller is closed.
const RecordingRetention = 7 * 24 * time.Hour

// ErrRecordingNotAllowed is returned by Start for a request with Record set when the caller process does not allow recording
// (Caller.RecordingAllowed, set from CALLER_RECORDING=on). Nothing was started.
var ErrRecordingNotAllowed = errors.New("caller: recording is not allowed: start voice-caller with CALLER_RECORDING=on to record a call")

// AgentAudioSink is implemented by a Person that can hand over the agent's audio. Without it a call is still recorded, with the
// person's track only.
type AgentAudioSink interface {
	// SetAgentAudioSink sets f, which the person calls with each chunk of the agent's audio (voice.STTRate, mono) and the time it
	// arrived. The caller sets it once, after Join and before the first Speak, and it must not be called after Leave returns.
	SetAgentAudioSink(f func(at time.Time, pcm []int16))
}

// ParseRecordingSwitch parses CALLER_RECORDING: "on" allows recording, "off" and the empty string do not. Anything else is an error,
// so that a typo cannot silently switch recording off or on.
func ParseRecordingSwitch(v string) (bool, error) {
	switch v {
	case "on":
		return true, nil
	case "off", "":
		return false, nil
	}
	return false, fmt.Errorf("caller: CALLER_RECORDING must be \"on\" or \"off\", got %q", v)
}

// recordingFiles are the only names a recording route serves, with their content types.
var recordingFiles = map[string]string{
	"person.wav":    "audio/wav",
	"agent.wav":     "audio/wav",
	"mix.wav":       "audio/wav",
	"timeline.json": "application/json",
}

type recordingTrack struct {
	Name string `json:"name"`
}

// recordingInfo is the answer of GET /v1/calls/{id}/recording.
type recordingInfo struct {
	Tracks     []recordingTrack `json:"tracks"`
	Truncated  bool             `json:"truncated"`
	DurationMS int64            `json:"duration_ms"`
	// Agent says that the agent's track was recorded.
	Agent bool `json:"agent"`
	// Error says why the recording could not be saved; then there are no tracks.
	Error string `json:"error,omitempty"`
}

// savedRecording is a finished recording in the registry. dir is the caller's own path, never built from a request.
type savedRecording struct {
	dir  string
	at   time.Time
	info recordingInfo
}

func (c *Caller) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// recordingRoot returns the directory of this process's recordings and makes it on first use: one temporary directory per Caller, mode
// 0700, removed by Close.
func (c *Caller) recordingRoot() (string, error) {
	c.recMu.Lock()
	defer c.recMu.Unlock()
	return c.rootLocked()
}

func (c *Caller) rootLocked() (string, error) {
	if c.recRoot == "" {
		dir, err := os.MkdirTemp("", "voice-caller-recording-")
		if err != nil {
			return "", fmt.Errorf("caller: create the recording directory: %w", err)
		}
		c.recRoot = dir
	}
	return c.recRoot, nil
}

// sweepLocked removes the recordings older than RecordingRetention. The caller holds c.recMu.
func (c *Caller) sweepLocked(now time.Time) {
	for id, e := range c.recs {
		if now.Sub(e.at) >= RecordingRetention {
			if e.dir != "" {
				_ = os.RemoveAll(e.dir)
			}
			delete(c.recs, id)
		}
	}
}

// finishRecording saves the recording of a call that has left the room and registers it. It holds c.recMu while it writes, so that no
// sweep and no Close removes files under it. A failure is not returned: it is logged and kept in the entry, with no files, because a
// recording that cannot be saved must not fail a hang-up.
func (c *Caller) finishRecording(k *Call, snap Timeline) {
	c.recMu.Lock()
	defer c.recMu.Unlock()
	now := c.now()
	c.sweepLocked(now)
	e := &savedRecording{at: now, info: recordingInfo{Tracks: []recordingTrack{}, Agent: k.agentSink}}
	if c.recs == nil {
		c.recs = map[string]*savedRecording{}
	}
	c.recs[k.ID] = e
	var err error
	if c.recClosed {
		err = errors.New("the caller was closed")
	} else {
		err = c.saveLocked(k, snap, e)
	}
	if err != nil {
		if e.dir != "" {
			_ = os.RemoveAll(e.dir)
		}
		e.dir = ""
		e.info = recordingInfo{Tracks: []recordingTrack{}, Agent: k.agentSink, Error: Redact(err.Error())}
		slog.Warn("voice caller: a recording was not saved", "call", k.ID, "error", e.info.Error)
	}
}

func (c *Caller) saveLocked(k *Call, snap Timeline, e *savedRecording) error {
	root, err := c.rootLocked()
	if err != nil {
		return err
	}
	dir := filepath.Join(root, k.ID)
	// The directory is made here, with 0700: Recorder.SaveTo would make it with 0750.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("caller: create the directory of the recording: %w", err)
	}
	e.dir = dir
	var res Result
	names := []string{"person.wav"}
	if k.agentSink {
		res, err = k.rec.SaveTo(dir)
		names = append(names, "agent.wav", "mix.wav")
	} else {
		res, err = k.rec.SavePersonTo(dir)
	}
	if err != nil {
		return err
	}
	b, err := json.Marshal(snap)
	if err != nil {
		return fmt.Errorf("caller: encode the timeline: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "timeline.json"), b, 0o600); err != nil {
		return fmt.Errorf("caller: write the timeline: %w", err)
	}
	names = append(names, "timeline.json")
	e.info.Truncated, e.info.DurationMS = res.Truncated, res.Duration.Milliseconds()
	for _, n := range names {
		e.info.Tracks = append(e.info.Tracks, recordingTrack{Name: n})
	}
	return nil
}

// recordingInfo returns the description of a finished recording. A call that is still going, was not recorded or has expired has none.
func (c *Caller) recordingInfo(id string) (recordingInfo, bool) {
	c.recMu.Lock()
	defer c.recMu.Unlock()
	c.sweepLocked(c.now())
	e, ok := c.recs[id]
	if !ok {
		return recordingInfo{}, false
	}
	return e.info, true
}

// recordingFile returns one file of a finished recording. The name must be one of recordingFiles and in the recording.
func (c *Caller) recordingFile(id, name string) ([]byte, string, bool) {
	contentType, ok := recordingFiles[name]
	if !ok {
		return nil, "", false
	}
	c.recMu.Lock()
	defer c.recMu.Unlock()
	c.sweepLocked(c.now())
	e, ok := c.recs[id]
	if !ok || e.dir == "" {
		return nil, "", false
	}
	for _, t := range e.info.Tracks {
		if t.Name == name {
			b, err := os.ReadFile(filepath.Join(e.dir, name))
			return b, contentType, err == nil
		}
	}
	return nil, "", false
}

// closeRecordings removes every recording and the directory of this process.
func (c *Caller) closeRecordings() {
	c.recMu.Lock()
	defer c.recMu.Unlock()
	c.recClosed = true
	if c.recRoot != "" {
		_ = os.RemoveAll(c.recRoot)
		c.recRoot = ""
	}
	c.recs = nil
}
