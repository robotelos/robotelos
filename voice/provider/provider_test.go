// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package provider_test

import (
	"strings"
	"testing"

	"github.com/robotelos/robotelos/voice/inference"
	"github.com/robotelos/robotelos/voice/provider"
	"github.com/robotelos/robotelos/voice/speaches"
)

func lookup(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestDefaultProviderIsLiveKitInference(t *testing.T) {
	sp, err := provider.FromEnv(lookup(nil), "k", "s")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := sp.STT.(inference.Client); !ok {
		t.Errorf("stt is %T", sp.STT)
	}
	if sp.STTOptions.Model != "deepgram/nova-3" || sp.TTSOptions.Model != "cartesia/sonic-2" {
		t.Errorf("%+v %+v", sp.STTOptions, sp.TTSOptions)
	}
}

func TestSpeachesProviderUsesLocalDefaults(t *testing.T) {
	sp, err := provider.FromEnv(lookup(map[string]string{"ROBOTELOS_VOICE_PROVIDER": "speaches"}), "k", "s")
	if err != nil {
		t.Fatal(err)
	}
	c, ok := sp.TTS.(speaches.Client)
	if !ok || c.BaseURL != "http://localhost:8000/v1" {
		t.Fatalf("%T %+v", sp.TTS, sp.TTS)
	}
	if sp.STTOptions.Model != speaches.DefaultSTTModel || sp.TTSOptions.Model != speaches.DefaultTTSModel || sp.TTSOptions.Voice != speaches.DefaultTTSVoice {
		t.Errorf("%+v %+v", sp.STTOptions, sp.TTSOptions)
	}
}

func TestSpeachesProviderTakesItsSettingsFromTheEnvironment(t *testing.T) {
	sp, err := provider.FromEnv(lookup(map[string]string{
		"ROBOTELOS_VOICE_PROVIDER": "speaches", "ROBOTELOS_VOICE_SPEACHES_URL": "http://host.docker.internal:8000/v1", "ROBOTELOS_VOICE_SPEACHES_API_KEY": "x",
		"ROBOTELOS_VOICE_STT_MODEL": "m1", "ROBOTELOS_VOICE_TTS_MODEL": "m2", "ROBOTELOS_VOICE_TTS_VOICE": "v", "ROBOTELOS_VOICE_STT_LANGUAGE": "de",
	}), "k", "s")
	if err != nil {
		t.Fatal(err)
	}
	c := sp.STT.(speaches.Client)
	if c.BaseURL != "http://host.docker.internal:8000/v1" || c.APIKey != "x" ||
		sp.STTOptions.Model != "m1" || sp.STTOptions.Language != "de" || sp.TTSOptions.Model != "m2" || sp.TTSOptions.Voice != "v" {
		t.Errorf("%+v %+v %+v", c, sp.STTOptions, sp.TTSOptions)
	}
}

func TestUnknownProviderIsRefused(t *testing.T) {
	_, err := provider.FromEnv(lookup(map[string]string{"ROBOTELOS_VOICE_PROVIDER": "nope"}), "k", "s")
	if err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("%v", err)
	}
}

func TestSpeachesSpeaksGermanWithPiperByDefault(t *testing.T) {
	sp, err := provider.FromEnv(lookup(map[string]string{"ROBOTELOS_VOICE_PROVIDER": "speaches"}), "k", "s")
	if err != nil {
		t.Fatal(err)
	}
	c := sp.TTS.(speaches.Client)
	if v := c.Voices["de"]; v.Model != "speaches-ai/piper-de_DE-thorsten-medium" || v.Voice == "" {
		t.Errorf("German voice %+v", v)
	}
}

func TestLiveKitInferenceTakesItsSettingsFromTheEnvironment(t *testing.T) {
	sp, err := provider.FromEnv(lookup(map[string]string{
		"ROBOTELOS_VOICE_LIVEKIT_INFERENCE_URL": "https://inference.example/v1",
		"ROBOTELOS_VOICE_STT_MODEL":             "m1", "ROBOTELOS_VOICE_STT_LANGUAGE": "de",
		"ROBOTELOS_VOICE_TTS_MODEL": "m2", "ROBOTELOS_VOICE_TTS_VOICE": "v",
	}), "k", "s")
	if err != nil {
		t.Fatal(err)
	}
	c := sp.STT.(inference.Client)
	if c.BaseURL != "https://inference.example/v1" || sp.STTOptions.Model != "m1" || sp.STTOptions.Language != "de" ||
		sp.TTSOptions.Model != "m2" || sp.TTSOptions.Voice != "v" {
		t.Errorf("%+v %+v %+v", c, sp.STTOptions, sp.TTSOptions)
	}
}

// The unknown value is refused under the setting's new name (issue #483).
func TestUnknownProviderNamesTheSetting(t *testing.T) {
	_, err := provider.FromEnv(lookup(map[string]string{"ROBOTELOS_VOICE_PROVIDER": "nope"}), "k", "s")
	if err == nil || !strings.Contains(err.Error(), "ROBOTELOS_VOICE_PROVIDER") {
		t.Fatalf("%v", err)
	}
}
