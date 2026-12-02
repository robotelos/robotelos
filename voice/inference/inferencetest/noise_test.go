// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package inferencetest_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/inference"
	"github.com/robotelos/robotelos/voice/inference/inferencetest"
)

func script(t *testing.T, fake *inferencetest.Server, body string) int {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, strings.TrimSuffix(fake.URL, "/v1")+"/_script", strings.NewReader(body))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

// A one-word "stop" must be longer than the speech onset of barge-in (200 ms).
func TestSynthesizedAudioLastsAtLeast360ms(t *testing.T) {
	fake := inferencetest.New(t, "secret")
	c := inference.Client{BaseURL: fake.URL, Key: "devkey", Secret: "secret"}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for text, ms := range map[string]int{"stop": 360, "stop now": 360, "stop right now": 360, "stop right now please": 480} {
		var samples int
		if err := c.Synthesize(ctx, text, voice.TTSOptions{}, func(pcm []int16) error { samples += len(pcm); return nil }); err != nil {
			t.Fatal(err)
		}
		if want := 24000 * ms / 1000; samples != want {
			t.Errorf("%q: %d samples, want %d", text, samples, want)
		}
	}
}

func TestNoiseIsRecognizedAsAnEmptyFinalTranscriptOnly(t *testing.T) {
	fake := inferencetest.New(t, "secret")
	for name, body := range map[string]string{"neither": `{}`, "noise off": `{"noise":false}`, "both": `{"text":"x","noise":true}`} {
		if code := script(t, fake, body); code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", name, code)
		}
	}
	if code := script(t, fake, `{"noise":true}`); code != http.StatusNoContent || fake.Pending() != 1 {
		t.Fatalf("noise: status %d, pending %d", code, fake.Pending())
	}
	c := inference.Client{BaseURL: fake.URL, Key: "devkey", Secret: "secret"}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	s, err := c.Open(ctx, voice.STTOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if err := s.Write(append(inferencetest.Tone(700), inferencetest.Silence(600)...)); err != nil {
		t.Fatal(err)
	}
	select {
	case tr := <-s.Transcripts():
		if !tr.Final || tr.Text != "" {
			t.Errorf("first transcript %+v, want an empty final one", tr)
		}
	case <-ctx.Done():
		t.Fatal("no transcript")
	}
	if got := fake.NextLine(); got != "hello" {
		t.Errorf("after the noise: %q, want the fallback", got)
	}
}
