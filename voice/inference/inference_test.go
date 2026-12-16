// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package inference_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/inference"
	"github.com/robotelos/robotelos/voice/inference/inferencetest"
)

func ctx(tb testing.TB) context.Context {
	tb.Helper()
	c, cancel := context.WithTimeout(tb.Context(), 20*time.Second)
	tb.Cleanup(cancel)
	return c
}

func TestSynthesisStreamsAudioInOrder(t *testing.T) {
	fake := inferencetest.New(t, "secret")
	c := inference.Client{BaseURL: fake.URL, Key: "devkey", Secret: "secret"}
	var chunks, samples int
	err := c.Synthesize(ctx(t), "Hello there my friend", voice.TTSOptions{Model: "cartesia/sonic-2"}, func(pcm []int16) error {
		chunks++
		samples += len(pcm)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Four words at 120 ms each, in several chunks.
	if samples != 24000*120/1000*4 || chunks < 2 {
		t.Errorf("%d samples in %d chunks", samples, chunks)
	}
	if got := fake.Spoken(); len(got) != 1 || got[0] != "Hello there my friend" {
		t.Errorf("the gateway was asked to speak %q", got)
	}
}

func TestSynthesisStopsWhenTheConsumerFails(t *testing.T) {
	fake := inferencetest.New(t, "secret")
	c := inference.Client{BaseURL: fake.URL, Key: "devkey", Secret: "secret"}
	stop := context.Canceled
	err := c.Synthesize(ctx(t), "one two three", voice.TTSOptions{}, func([]int16) error { return stop })
	if !errors.Is(err, stop) {
		t.Fatalf("%v", err)
	}
}

func TestRecognitionHearsAPhraseAfterSilence(t *testing.T) {
	fake := inferencetest.New(t, "secret", "Book a table for two")
	c := inference.Client{BaseURL: fake.URL, Key: "devkey", Secret: "secret"}
	s, err := c.Open(ctx(t), voice.STTOptions{Model: "deepgram/nova-3", Language: "en"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	// Odd sized writes: the client cuts frames itself.
	audio := append(inferencetest.Tone(700), inferencetest.Silence(600)...)
	for off := 0; off < len(audio); off += 777 {
		if err := s.Write(audio[off:min(off+777, len(audio))]); err != nil {
			t.Fatal(err)
		}
	}
	var interim, final voice.Transcript
	for tr := range s.Transcripts() {
		if tr.Final {
			final = tr
			break
		}
		interim = tr
	}
	if final.Text != "Book a table for two" || !final.Final || interim.Text != "Book" || interim.Final {
		t.Fatalf("interim %+v, final %+v", interim, final)
	}
}

func TestClosingFinalizesTheLastPhrase(t *testing.T) {
	fake := inferencetest.New(t, "secret", "Goodbye")
	c := inference.Client{BaseURL: fake.URL, Key: "devkey", Secret: "secret"}
	s, err := c.Open(ctx(t), voice.STTOptions{})
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Write(inferencetest.Tone(500)) // speech with no silence after it
	_ = s.Close()
	var got []string
	for tr := range s.Transcripts() {
		if tr.Final {
			got = append(got, tr.Text)
		}
	}
	if len(got) != 1 || got[0] != "Goodbye" {
		t.Fatalf("%q", got)
	}
	if err := s.Write(inferencetest.Tone(20)); err == nil {
		t.Error("a closed session accepted audio")
	}
}

func TestAWronglySignedTokenIsRefused(t *testing.T) {
	fake := inferencetest.New(t, "secret")
	bad := inference.Client{BaseURL: fake.URL, Key: "devkey", Secret: "other"}
	if err := bad.Synthesize(ctx(t), "x", voice.TTSOptions{}, func([]int16) error { return nil }); err == nil {
		t.Error("a token signed with another secret was accepted")
	}
	if _, err := bad.Open(ctx(t), voice.STTOptions{}); err == nil {
		t.Error("a recognition session opened with a bad token")
	}
}

// TestLive runs against the real gateway. It needs a LiveKit Cloud project: LIVEKIT_API_KEY
// and LIVEKIT_API_SECRET in the environment (nothing is ever written to a file).
func TestLive(t *testing.T) {
	key, secret := os.Getenv("LIVEKIT_API_KEY"), os.Getenv("LIVEKIT_API_SECRET")
	if key == "" || secret == "" {
		t.Skip("LIVEKIT_API_KEY and LIVEKIT_API_SECRET are not set")
	}
	c := inference.Client{BaseURL: os.Getenv("ROBOTELOS_VOICE_LIVEKIT_INFERENCE_URL"), Key: key, Secret: secret}
	var pcm []int16
	err := c.Synthesize(ctx(t), "Hallo, das ist ein Test mit zwei Personen im Raum.", voice.TTSOptions{Model: "cartesia/sonic-2", Language: "de"},
		func(p []int16) error { pcm = append(pcm, p...); return nil })
	if err != nil || len(pcm) < voice.TTSRate {
		t.Fatalf("%d samples, %v", len(pcm), err)
	}
	// 24 kHz to 16 kHz by linear interpolation: good enough for a test.
	var in []int16
	for j := 0; float64(j)*1.5 < float64(len(pcm)-1); j++ {
		p := float64(j) * 1.5
		i := int(p)
		f := p - float64(i)
		in = append(in, int16(float64(pcm[i])*(1-f)+float64(pcm[i+1])*f))
	}
	s, err := c.Open(ctx(t), voice.STTOptions{Model: "deepgram/nova-3", Language: "de"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Write(in); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	var text []string
	for tr := range s.Transcripts() {
		if tr.Final {
			text = append(text, tr.Text)
		}
	}
	if got := strings.ToLower(strings.Join(text, " ")); !strings.Contains(got, "test") {
		t.Errorf("transcript %q", got)
	}
}
