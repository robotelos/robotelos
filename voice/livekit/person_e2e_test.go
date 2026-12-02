// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build voice_native

package livekit_test

import (
	"math"
	"testing"
	"time"

	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/livekit"
)

// Speak says when the speech has been played, which a caller uses to tell when the person's onset was. The trailing silence of the
// utterance before is still queued in the microphone track, so a following Speak must not return as if it were not.
func TestASecondUtteranceReturnsOnlyWhenItHasBeenPlayed(t *testing.T) {
	url, key, secret := e2eEnv(t)
	p := livekit.NewPerson()
	p.Settle = 500 * time.Millisecond
	if err := p.Join(t.Context(), url, mintToken(t, key, secret, "robotelos-person-test", "person")); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Leave() }()
	sound := personSound(200 * time.Millisecond)
	if err := p.Speak(t.Context(), sound); err != nil {
		t.Fatal(err)
	}
	first := time.Now()
	if err := p.Speak(t.Context(), sound); err != nil {
		t.Fatal(err)
	}
	took := time.Since(first)
	t.Logf("the second utterance returned %v after the first", took.Round(time.Millisecond))
	if took < 1300*time.Millisecond { // 1.2 s of trailing silence and 200 ms of speech
		t.Errorf("returned after %v, before its audio can have been played", took)
	}
}

// personSound is a tone of the person in the rate of the microphone track.
func personSound(d time.Duration) []int16 {
	out := make([]int16, int(d.Seconds()*voice.TTSRate))
	for i := range out {
		out[i] = int16(8000 * math.Sin(2*math.Pi*300*float64(i)/voice.TTSRate))
	}
	return out
}
