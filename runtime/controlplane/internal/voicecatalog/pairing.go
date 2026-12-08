// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voicecatalog

import (
	"fmt"
	"sort"
	"strings"
)

// VoicePair is the text-to-speech model and voice a language uses.
type VoicePair struct{ Model, Voice string }

// SelectableVoice is a voice a workspace may pick: approved and still offered.
type SelectableVoice struct{ Provider, ProviderVoiceID string }

// Problem is one language whose voice settings cannot be saved.
type Problem struct{ Language, Voice, Reason string }

// ProviderFromModel names the provider a model string implies: "elevenlabs/eleven_turbo_v2_5" is "elevenlabs". The
// provider is never stored next to a voice, because the model already carries it.
func ProviderFromModel(model string) string {
	provider, _, _ := strings.Cut(strings.TrimSpace(model), "/")
	return strings.ToLower(provider)
}

func baseLanguage(tag string) string {
	base, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(tag)), "-")
	return base
}

// MatchesLanguage reports whether a voice that offers languages can serve language. No languages is a wildcard (a voice
// of a multilingual model is not bound to one), and a region matches on its base language: the provider only ever
// receives a bare language code.
func MatchesLanguage(languages []string, language string) bool {
	wanted := baseLanguage(language)
	if len(languages) == 0 || wanted == "" {
		return true
	}
	for _, tag := range languages {
		if baseLanguage(tag) == wanted {
			return true
		}
	}
	return false
}

// EffectivePair is the model and voice a language ends up with at call time: the profile of the default language, then
// the one of the base language, then the one of the exact tag, the most specific winning for each field on its own.
func EffectivePair(profiles map[string]VoicePair, language, defaultLanguage string) VoicePair {
	index := make(map[string]VoicePair, len(profiles))
	for key, pair := range profiles {
		if key = strings.ToLower(strings.TrimSpace(key)); key != "" {
			index[key] = pair
		}
	}
	wanted := strings.ToLower(strings.TrimSpace(language))
	layers := []string{strings.ToLower(strings.TrimSpace(defaultLanguage))}
	if base := baseLanguage(wanted); base != wanted {
		layers = append(layers, base)
	}
	layers = append(layers, wanted)
	var effective VoicePair
	for _, key := range layers {
		pair, ok := index[key]
		if !ok || key == "" {
			continue
		}
		if pair.Model != "" {
			effective.Model = pair.Model
		}
		if pair.Voice != "" {
			effective.Voice = pair.Voice
		}
	}
	return effective
}

// ValidateProfiles judges the voice settings of an agent version (languages: tag to ttsModel and ttsVoice, and
// defaultLanguage) against the voices a workspace may pick. It judges the effective pair of each language, not the row
// as written: a row that pins only a model still ends up with a voice from another layer, and that pairing is what can be
// wrong. One problem is returned per offending language, in the order of the tags. An empty catalog accepts everything:
// a catalog that was never synced must not stop an author from saving.
func ValidateProfiles(settings map[string]any, selectable []SelectableVoice) []Problem {
	raw, _ := settings["languages"].(map[string]any)
	if len(raw) == 0 || len(selectable) == 0 {
		return nil
	}
	profiles := make(map[string]VoicePair, len(raw))
	for tag, value := range raw {
		profile, _ := value.(map[string]any)
		model, _ := profile["ttsModel"].(string)
		voice, _ := profile["ttsVoice"].(string)
		profiles[tag] = VoicePair{Model: strings.TrimSpace(model), Voice: strings.TrimSpace(voice)}
	}
	defaultLanguage, _ := settings["defaultLanguage"].(string)
	byID := make(map[string]SelectableVoice, len(selectable))
	for _, v := range selectable {
		byID[v.ProviderVoiceID] = v
	}
	tags := make([]string, 0, len(profiles))
	for tag := range profiles {
		tags = append(tags, tag)
	}
	sort.Strings(tags)

	var problems []Problem
	for _, tag := range tags {
		pair := EffectivePair(profiles, tag, defaultLanguage)
		pinned := ProviderFromModel(pair.Model)
		if pair.Voice == "" {
			if pinned != "" {
				problems = append(problems, Problem{
					Language: tag, Voice: "(platform default)",
					Reason: fmt.Sprintf("a %s model is set but no voice: the platform default voice may belong to another provider", pinned),
				})
			}
			continue
		}
		voice, ok := byID[pair.Voice]
		switch {
		case !ok:
			problems = append(problems, Problem{Language: tag, Voice: pair.Voice, Reason: "not an approved, available voice"})
		case pinned != "" && pinned != voice.Provider:
			problems = append(problems, Problem{
				Language: tag, Voice: pair.Voice,
				Reason: fmt.Sprintf("voice belongs to %s but the model is %s", voice.Provider, pinned),
			})
		}
	}
	return problems
}
