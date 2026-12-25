// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package caller

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/robotelos/robotelos/voice"
)

// ScriptedTTS is for a run against a fake recognizer (voice/inference/inferencetest): before the
// words are synthesized and spoken it tells the recognizer what it is about to hear, so that
// the words come back verbatim. The run then shows the pipeline without the noise of real
// speech recognition, and its outcome can be compared with a text run.
type ScriptedTTS struct {
	Inner voice.TTS
	// ScriptURL is the recognizer's script endpoint, for example http://fake:8092/_script.
	ScriptURL string
	Client    *http.Client
}

var _ voice.TTS = ScriptedTTS{}

// Synthesize implements voice.TTS.
func (s ScriptedTTS) Synthesize(ctx context.Context, text string, o voice.TTSOptions, emit func([]int16) error) error {
	if err := s.script(ctx, map[string]any{"text": text}); err != nil {
		return err
	}
	if err := s.Inner.Synthesize(ctx, text, o, emit); err != nil {
		return fmt.Errorf("caller: synthesize: %w", err)
	}
	return nil
}

// ScriptNoise tells the recognizer that noise without words comes next.
func (s ScriptedTTS) ScriptNoise(ctx context.Context) error {
	return s.script(ctx, map[string]any{"noise": true})
}

// ForgetUnheard tells the recognizer to drop the lines it was told of and has not heard yet. A call of two people sends it before
// each line and at hang-up (see Call.Say): a line of the other person that the gateway never transcribes must not become the
// transcript of the user's next phrase.
func (s ScriptedTTS) ForgetUnheard(ctx context.Context) error {
	return s.script(ctx, map[string]any{"forget": true})
}

// script queues one entry at the recognizer.
func (s ScriptedTTS) script(ctx context.Context, line map[string]any) error {
	body, err := json.Marshal(line)
	if err != nil {
		return fmt.Errorf("caller: encode the script line: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.ScriptURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("caller: build the script request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	client := s.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("caller: tell the recognizer what is about to be said: %w", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("caller: the recognizer refused the script line (%d)", resp.StatusCode)
	}
	return nil
}
