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

// On a call of two the user's end hears the other person and the agent. Only the participant of kind agent (the gateway joins as one)
// is the agent's speech; the other person, a plain participant, is only counted, as the proof that its line reached the call.
func TestOnlyTheAgentIsTheAgentsSpeechAndTheOtherPersonIsCounted(t *testing.T) {
	url, key, secret := e2eEnv(t)
	const room = "robotelos-two-people-test"
	mint := livekit.PersonToken(key, secret)
	join := func(identity string) *livekit.Person {
		t.Helper()
		tok, err := mint(room, identity)
		if err != nil {
			t.Fatal(err)
		}
		p := livekit.NewPerson()
		p.Settle = 500 * time.Millisecond
		if err := p.Join(t.Context(), url, tok); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = p.Leave() })
		return p
	}
	alice, bob := join("alice"), join("other-test")
	time.Sleep(time.Second) // until each has subscribed to the other
	if err := bob.Speak(t.Context(), personSound(800*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(3 * time.Second); alice.OthersLoudFrames() < 5 && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
	}
	if n := alice.OthersLoudFrames(); n < 5 {
		t.Errorf("alice heard %d loud frames of the other person", n)
	}
	time.Sleep(time.Second) // the detector's hangover
	if s := alice.AgentStretches(); len(s) != 0 {
		t.Errorf("the other person was taken for the agent: %v", s)
	}

	agent := livekit.New(livekit.Config{URL: url, APIKey: key, APISecret: secret, Room: room, Identity: "agent-test"})
	if err := agent.Join(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = agent.Close() })
	time.Sleep(time.Second)
	before := alice.OthersLoudFrames()
	sound := personSound(800 * time.Millisecond)
	for off := 0; off < len(sound); off += voice.TTSRate / 50 {
		if err := agent.Play(sound[off:min(off+voice.TTSRate/50, len(sound))]); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok, err := alice.AwaitAgentSpeaking(t.Context(), 5*time.Second); err != nil || !ok {
		t.Errorf("alice did not hear the agent: %v %v", ok, err)
	}
	time.Sleep(time.Second)
	if n := alice.OthersLoudFrames() - before; n != 0 {
		t.Errorf("the agent's audio was counted as %d loud frames of the other person", n)
	}
}
