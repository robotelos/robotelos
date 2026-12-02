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
//	VOICE_PROVIDER      livekit-inference (default) or speaches
//	LIVEKIT_INFERENCE_URL                 the inference gateway (livekit-inference)
//	SPEACHES_URL        default http://localhost:8000/v1; from a container use host.docker.internal
//	SPEACHES_API_KEY    optional bearer token
//	STT_MODEL, STT_LANGUAGE, TTS_MODEL, TTS_VOICE   override the defaults of the provider
func FromEnv(getenv func(string) string, key, secret string) (Speech, error) {
	or := func(name, def string) string {
		if v := getenv(name); v != "" {
			return v
		}
		return def
	}
	switch p := getenv("VOICE_PROVIDER"); p {
	case "", "livekit-inference":
		inf := inference.Client{BaseURL: getenv("LIVEKIT_INFERENCE_URL"), Key: key, Secret: secret}
		return Speech{
			STT: inf, TTS: inf,
			STTOptions: voice.STTOptions{Model: or("STT_MODEL", "deepgram/nova-3"), Language: getenv("STT_LANGUAGE")},
			TTSOptions: voice.TTSOptions{Model: or("TTS_MODEL", "cartesia/sonic-2"), Voice: getenv("TTS_VOICE")},
		}, nil
	case "speaches":
		c := speaches.Client{
			BaseURL: or("SPEACHES_URL", "http://localhost:8000/v1"), APIKey: getenv("SPEACHES_API_KEY"),
			// Kokoro has no German; Piper does (download speaches-ai/piper-de_DE-thorsten-medium).
			Voices: map[string]speaches.Voice{"de": {Model: "speaches-ai/piper-de_DE-thorsten-medium", Voice: "thorsten"}},
		}
		return Speech{
			STT: c, TTS: c,
			STTOptions: voice.STTOptions{Model: or("STT_MODEL", speaches.DefaultSTTModel), Language: getenv("STT_LANGUAGE")},
			TTSOptions: voice.TTSOptions{Model: or("TTS_MODEL", speaches.DefaultTTSModel), Voice: or("TTS_VOICE", speaches.DefaultTTSVoice)},
		}, nil
	default:
		return Speech{}, fmt.Errorf("provider: unknown VOICE_PROVIDER %q (use livekit-inference or speaches)", p)
	}
}
