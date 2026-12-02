// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voicecatalog

import (
	"strings"
	"testing"
)

func TestProviderFromModelNamesTheProviderOfAModelString(t *testing.T) {
	for model, want := range map[string]string{
		"elevenlabs/eleven_turbo_v2_5": "elevenlabs",
		"ElevenLabs/x":                 "elevenlabs",
		"cartesia/sonic":               "cartesia",
		"":                             "",
		"/x":                           "",
	} {
		if got := ProviderFromModel(model); got != want {
			t.Errorf("ProviderFromModel(%q) = %q, want %q", model, got, want)
		}
	}
}

// An empty language list is a wildcard (a multilingual voice), and a region matches on its base language.
func TestAVoiceMatchesALanguageByItsBaseLanguage(t *testing.T) {
	for _, c := range []struct {
		voice    []string
		language string
		want     bool
	}{
		{nil, "de", true},
		{[]string{}, "pl-PL", true},
		{[]string{"de"}, "", true},
		{[]string{"sr"}, "sr-ME", true},
		{[]string{"sr-ME"}, "sr", true},
		{[]string{"de", "pl"}, "hu", false},
		{[]string{"DE"}, "de-AT", true},
	} {
		if got := MatchesLanguage(c.voice, c.language); got != c.want {
			t.Errorf("MatchesLanguage(%v, %q) = %v, want %v", c.voice, c.language, got, c.want)
		}
	}
}

// The profile of a language takes the default language first, then the base language, then the exact tag; the most
// specific one wins per field, as at call time.
func TestTheEffectivePairCascadesPerField(t *testing.T) {
	profiles := map[string]VoicePair{
		"de":    {Model: "elevenlabs/m1", Voice: "v-de"},
		"de-AT": {Voice: "v-at"},
		"pl":    {Model: "cartesia/sonic"},
		"EN":    {Voice: "v-en"},
	}
	for _, c := range []struct {
		language, fallback string
		want               VoicePair
	}{
		{"de-AT", "", VoicePair{Model: "elevenlabs/m1", Voice: "v-at"}},
		{"de", "", VoicePair{Model: "elevenlabs/m1", Voice: "v-de"}},
		{"pl", "de", VoicePair{Model: "cartesia/sonic", Voice: "v-de"}},
		{"en", "", VoicePair{Voice: "v-en"}},
		{"hu", "", VoicePair{}},
	} {
		if got := EffectivePair(profiles, c.language, c.fallback); got != c.want {
			t.Errorf("EffectivePair(%q, default %q) = %+v, want %+v", c.language, c.fallback, got, c.want)
		}
	}
}

func selectable(voices ...SelectableVoice) []SelectableVoice { return voices }

func TestValidationJudgesTheEffectivePairOfEachLanguage(t *testing.T) {
	catalog := selectable(
		SelectableVoice{Provider: "elevenlabs", ProviderVoiceID: "v-de"},
		SelectableVoice{Provider: "cartesia", ProviderVoiceID: "v-c"},
	)
	settings := map[string]any{
		"defaultLanguage": "de",
		"languages": map[string]any{
			"de": map[string]any{"ttsModel": "elevenlabs/m1", "ttsVoice": "v-de"},
			// pins only a model: the voice cascades in from de, and belongs to another provider
			"pl": map[string]any{"ttsModel": "cartesia/sonic"},
			"hu": map[string]any{"ttsVoice": "not-approved"},
			"sk": map[string]any{"ttsModel": "cartesia/sonic", "ttsVoice": "v-de"},
		},
	}
	got := map[string]string{}
	for _, p := range ValidateProfiles(settings, catalog) {
		got[p.Language] = p.Reason
	}
	want := map[string]string{
		"pl": "voice belongs to elevenlabs but the model is cartesia",
		"hu": "not an approved, available voice",
		"sk": "voice belongs to elevenlabs but the model is cartesia",
	}
	if len(got) != len(want) {
		t.Fatalf("problems = %v, want %v", got, want)
	}
	for language, reason := range want {
		if got[language] != reason {
			t.Errorf("%s: %q, want %q", language, got[language], reason)
		}
	}
}

// A model with no voice anywhere falls back to the platform voice, whose provider is unknown here.
func TestAModelWithoutAnyVoiceIsReported(t *testing.T) {
	catalog := selectable(SelectableVoice{Provider: "elevenlabs", ProviderVoiceID: "v"})
	problems := ValidateProfiles(map[string]any{"languages": map[string]any{
		"de": map[string]any{"ttsModel": "elevenlabs/m1"},
	}}, catalog)
	if len(problems) != 1 || !strings.Contains(problems[0].Reason, "platform default voice may belong to another provider") {
		t.Fatalf("problems = %+v", problems)
	}
}

// An unsynced catalog and settings without voices never stop a save.
func TestValidationAcceptsAnEmptyCatalogAndEmptySettings(t *testing.T) {
	withVoice := map[string]any{"languages": map[string]any{"de": map[string]any{"ttsVoice": "x"}}}
	if p := ValidateProfiles(withVoice, nil); len(p) != 0 {
		t.Fatalf("an empty catalog blocked a save: %+v", p)
	}
	for _, settings := range []map[string]any{nil, {}, {"languages": map[string]any{}}, {"languages": "garbage"}} {
		if p := ValidateProfiles(settings, selectable(SelectableVoice{Provider: "e", ProviderVoiceID: "v"})); len(p) != 0 {
			t.Fatalf("settings %v gave problems %+v", settings, p)
		}
	}
}
