// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"log/slog"
	"time"
)

// meter summarizes the audio that arrives from a call, so a log shows whether a microphone
// delivers sound: nothing, silence or speech. It is used by one goroutine.
type meter struct {
	started time.Time
	seen    bool // any audio has arrived
	warned  bool // the no-audio warning was given
	frames  int
	samples int
	peak    int16
}

func newMeter(now time.Time) *meter { return &meter{started: now} }

// add counts one frame of audio.
func (m *meter) add(pcm []int16, log *slog.Logger) {
	if !m.seen {
		m.seen = true
		log.Info("voice: audio is arriving from the call", "samples", len(pcm))
	}
	m.frames++
	m.samples += len(pcm)
	for _, s := range pcm {
		if s < 0 {
			s = -s
		}
		if s > m.peak {
			m.peak = s
		}
	}
}

// report logs what arrived since the last report and resets the counters. The peak is a
// percentage of full scale: near 0 means the microphone delivers silence. When no audio has
// arrived five seconds after the start, it warns once.
func (m *meter) report(now time.Time, log *slog.Logger) {
	if m.frames > 0 {
		log.Info("voice: audio from the call", "frames", m.frames, "samples", m.samples, "peak_percent", int(m.peak)*100/32767)
		m.frames, m.samples, m.peak = 0, 0, 0
		return
	}
	if !m.seen && !m.warned && now.Sub(m.started) >= 5*time.Second {
		m.warned = true
		log.Warn("voice: no audio has arrived from the call after 5 seconds: the microphone track is missing, muted or not subscribed")
	}
}
