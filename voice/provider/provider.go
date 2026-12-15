// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package provider chooses where the voice gateway gets speech recognition and synthesis:
// LiveKit Inference (the default, in the cloud) or Speaches (local). It is separate from the
// command so that the choice is tested without the native libraries of the call.
package provider

import (
	"fmt"

	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/inference"
	"github.com/robotelos/robotelos/voice/speaches"
)

// Speech is the chosen recognizer and synthesizer with their default options.
type Speech struct {
	STT        voice.STT
	TTS        voice.TTS
	STTOptions voice.STTOptions
	TTSOptions voice.TTSOptions
}

// FromEnv reads the choice from the environment through getenv. key and secret are the
// LiveKit project's, used by LiveKit Inference only.
//
//	ROBOTELOS_VOICE_PROVIDER               livekit-inference (default) or speaches
//	ROBOTELOS_VOICE_LIVEKIT_INFERENCE_URL  the inference gateway (livekit-inference)
//	ROBOTELOS_VOICE_SPEACHES_URL           default http://localhost:8000/v1; from a container use host.docker.internal
//	ROBOTELOS_VOICE_SPEACHES_API_KEY       optional bearer token
//	ROBOTELOS_VOICE_STT_MODEL, ROBOTELOS_VOICE_STT_LANGUAGE, ROBOTELOS_VOICE_TTS_MODEL, ROBOTELOS_VOICE_TTS_VOICE
//	                                       override the defaults of the provider
//
// The names before issue #483 (VOICE_PROVIDER, STT_MODEL and the others without the prefix) are not read. FromEnv does
// not refuse them: the programs that call it do so first, with envconfig.RefuseRenamed (ADR 0047, decision 5).
func FromEnv(getenv func(string) string, key, secret string) (Speech, error) {
	or := func(name, def string) string {
		if v := getenv(name); v != "" {
			return v
		}
		return def
	}
	switch p := getenv("ROBOTELOS_VOICE_PROVIDER"); p {
	case "", "livekit-inference":
		inf := inference.Client{BaseURL: getenv("ROBOTELOS_VOICE_LIVEKIT_INFERENCE_URL"), Key: key, Secret: secret}
		return Speech{
			STT: inf, TTS: inf,
			STTOptions: voice.STTOptions{Model: or("ROBOTELOS_VOICE_STT_MODEL", "deepgram/nova-3"), Language: getenv("ROBOTELOS_VOICE_STT_LANGUAGE")},
			TTSOptions: voice.TTSOptions{Model: or("ROBOTELOS_VOICE_TTS_MODEL", "cartesia/sonic-2"), Voice: getenv("ROBOTELOS_VOICE_TTS_VOICE")},
		}, nil
	case "speaches":
		c := speaches.Client{
			BaseURL: or("ROBOTELOS_VOICE_SPEACHES_URL", "http://localhost:8000/v1"), APIKey: getenv("ROBOTELOS_VOICE_SPEACHES_API_KEY"),
			// Kokoro has no German; Piper does (download speaches-ai/piper-de_DE-thorsten-medium).
			Voices: map[string]speaches.Voice{"de": {Model: "speaches-ai/piper-de_DE-thorsten-medium", Voice: "thorsten"}},
		}
		return Speech{
			STT: c, TTS: c,
			STTOptions: voice.STTOptions{Model: or("ROBOTELOS_VOICE_STT_MODEL", speaches.DefaultSTTModel), Language: getenv("ROBOTELOS_VOICE_STT_LANGUAGE")},
			TTSOptions: voice.TTSOptions{Model: or("ROBOTELOS_VOICE_TTS_MODEL", speaches.DefaultTTSModel), Voice: or("ROBOTELOS_VOICE_TTS_VOICE", speaches.DefaultTTSVoice)},
		}, nil
	default:
		return Speech{}, fmt.Errorf("provider: unknown ROBOTELOS_VOICE_PROVIDER %q (use livekit-inference or speaches)", p)
	}
}
