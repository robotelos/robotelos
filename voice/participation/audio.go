// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"fmt"
	"time"

	"github.com/robotelos/robotelos/voice"
)

// GuardAudio gates a native audio adapter at the voice boundary. Use the
// AttachMedia context as the session owner so cancellation also reaches the
// transport and discards queued playout. Packets already sent are out of scope.
func (a *Activation) GuardAudio(transport voice.Transport) voice.Transport {
	return &guardedAudio{Transport: transport, activation: a}
}

type guardedAudio struct {
	voice.Transport
	activation *Activation
}

func (g *guardedAudio) SetAudioHandler(handler func([]int16)) {
	if handler == nil {
		g.Transport.SetAudioHandler(nil)
		return
	}
	g.Transport.SetAudioHandler(func(samples []int16) {
		_ = g.activation.withAudio(func() error {
			handler(samples)
			return nil
		})
	})
}

func (g *guardedAudio) Play(samples []int16) error {
	return g.activation.withAudio(func() error {
		if err := g.Transport.Play(samples); err != nil {
			return fmt.Errorf("participation: playout: %w", err)
		}
		return nil
	})
}

// Native audio is not a caption or UI delivery channel.
func (*guardedAudio) SendCaption(voice.Caption) error { return nil }

// withAudio lets one frame pass. The first frame after the end of the permission, or
// one that the record does not allow, closes the audio for good.
func (a *Activation) withAudio(use func() error) error {
	s := a.session
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if s.current != a || a.state != Active || !a.permitted(now) {
		return ErrStale
	}
	if !s.record.AudioAllowed(now) {
		a.cancel()
		return ErrStale
	}
	return use()
}
