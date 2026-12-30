// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package phonelab

import (
	"context"
	"log/slog"
	"sync/atomic"

	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/gateway"
)

// Assistant runs the voice session of the assistant, as *gateway.Gateway does.
type Assistant interface {
	StartNative(ctx context.Context, session gateway.PreparedSession) (string, error)
	Stop(id string)
	Timings(id string) ([]voice.Stages, bool)
	// Busy reports whether a speech is being made, which nobody can hear yet.
	Busy() bool
}

type nativeAssistant struct {
	*gateway.Gateway
	speech *countedTTS
}

func (a nativeAssistant) Busy() bool { return a.speech.going.Load() > 0 }

// NewAssistant returns the assistant on the voice gateway of the product, with the quiet that ends a turn at its default and no barge-in.
func NewAssistant(stt voice.STT, tts voice.TTS, sttOptions voice.STTOptions, ttsOptions voice.TTSOptions, log *slog.Logger) Assistant {
	speech := &countedTTS{TTS: tts}
	return nativeAssistant{speech: speech, Gateway: gateway.New(gateway.Config{
		STT: stt, TTS: speech, STTOptions: sttOptions, TTSOptions: ttsOptions, Quiet: voice.DefaultQuiet, Log: log,
	})}
}

type countedTTS struct {
	voice.TTS
	going atomic.Int32
}

func (t *countedTTS) Synthesize(ctx context.Context, text string, o voice.TTSOptions, emit func(pcm []int16) error) error {
	t.going.Add(1)
	defer t.going.Add(-1)
	return t.TTS.Synthesize(ctx, text, o, emit) //nolint:wrapcheck // the session adds the context
}
