// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package speaches_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/inference/inferencetest"
	"github.com/robotelos/robotelos/voice/speaches"
)

// TestLive speaks a sentence with a real Speaches server and has it recognized again. It
// skips itself without ROBOTELOS_VOICE_SPEACHES_URL (for example http://localhost:8000/v1) and needs the
// default models downloaded. It logs how long each step took.
func TestLive(t *testing.T) {
	url := os.Getenv("ROBOTELOS_VOICE_SPEACHES_URL")
	if url == "" {
		t.Skip("ROBOTELOS_VOICE_SPEACHES_URL is not set")
	}
	c := speaches.Client{BaseURL: url}
	var audio []int16
	start := time.Now()
	var first time.Duration
	err := c.Synthesize(ctx(t), "Hello, this is a local voice test.", voice.TTSOptions{Model: speaches.DefaultTTSModel, Voice: speaches.DefaultTTSVoice}, func(pcm []int16) error {
		if first == 0 {
			first = time.Since(start)
		}
		audio = append(audio, pcm...)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("speech: first audio after %v, all %v for %v of audio", first, time.Since(start), time.Duration(len(audio))*time.Second/voice.TTSRate)

	// 24 kHz to 16 kHz by linear interpolation.
	in := make([]int16, 0, len(audio)*2/3)
	for i := 0; ; i++ {
		pos := float64(i) * 1.5
		j := int(pos)
		if j+1 >= len(audio) {
			break
		}
		f := pos - float64(j)
		in = append(in, int16(float64(audio[j])*(1-f)+float64(audio[j+1])*f))
	}
	s, err := c.Open(ctx(t), voice.STTOptions{Model: speaches.DefaultSTTModel, Language: "en"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	heard := time.Now()
	_ = s.Write(in)
	_ = s.Write(inferencetest.Silence(800))
	var got voice.Transcript
	select {
	case got = <-s.Transcripts():
	case <-time.After(60 * time.Second):
		t.Fatal("no transcript")
	}
	t.Logf("recognition: %q, %v after the end of speech", got.Text, time.Since(heard))
	if !strings.Contains(strings.ToLower(got.Text), "voice test") {
		t.Errorf("heard %q", got.Text)
	}
}
