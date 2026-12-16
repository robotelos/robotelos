// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package envconfig

import (
	"slices"
	"strings"
)

// Rename is a setting renamed by ADR 0047, decision 5 (issue #483): Old is the name before, New the name now. There is
// no alias: an old name still set stops the start (RefuseRenamed).
type Rename struct{ Old, New string }

// The speech provider's settings (package voice/provider), read by the voice gateway and the voice caller.
var providerRenames = []Rename{
	{"VOICE_PROVIDER", "ROBOTELOS_VOICE_PROVIDER"},
	{"STT_MODEL", "ROBOTELOS_VOICE_STT_MODEL"},
	{"STT_LANGUAGE", "ROBOTELOS_VOICE_STT_LANGUAGE"},
	{"TTS_MODEL", "ROBOTELOS_VOICE_TTS_MODEL"},
	{"TTS_VOICE", "ROBOTELOS_VOICE_TTS_VOICE"},
	{"SPEACHES_URL", "ROBOTELOS_VOICE_SPEACHES_URL"},
	{"SPEACHES_API_KEY", "ROBOTELOS_VOICE_SPEACHES_API_KEY"},
	{"LIVEKIT_INFERENCE_URL", "ROBOTELOS_VOICE_LIVEKIT_INFERENCE_URL"},
}

// The voice gateway's own settings besides the provider's. The voice caller keeps its LISTEN and GATEWAY_TOKEN.
var gatewayOnlyRenames = []Rename{
	{"GATEWAY_TOKEN", "ROBOTELOS_VOICE_GATEWAY_TOKEN"},
	{"GATEWAY_INSECURE", "ROBOTELOS_VOICE_GATEWAY_INSECURE"},
	{"LISTEN", "ROBOTELOS_VOICE_LISTEN"},
	{"QUIET_MS", "ROBOTELOS_VOICE_QUIET_MS"},
	{"BARGE_IN", "ROBOTELOS_VOICE_BARGE_IN"},
	{"LIVEKIT_PUBLIC_URL", "ROBOTELOS_VOICE_LIVEKIT_PUBLIC_URL"},
}

// ProviderRenames returns the eight renamed settings of the speech provider, the ones the voice caller refuses.
func ProviderRenames() []Rename { return slices.Clone(providerRenames) }

// GatewayRenames returns all fourteen renamed settings of the voice gateway, the provider's included.
func GatewayRenames() []Rename { return slices.Concat(gatewayOnlyRenames, providerRenames) }

// RefuseRenamed returns a configuration error (exit status 2) when an old name of renames is still set: a value that is
// not empty after surrounding spaces are trimmed. It refuses even when the new name is set too, and names every old name
// still set with its new one. It never repeats a value: some of them are secrets (GATEWAY_TOKEN, SPEACHES_API_KEY).
func RefuseRenamed(getenv func(string) string, renames []Rename) error {
	var problems []string
	for _, r := range renames {
		if strings.TrimSpace(getenv(r.Old)) != "" {
			problems = append(problems, r.Old+" was renamed to "+r.New+"; set "+r.New+" and remove "+r.Old)
		}
	}
	if len(problems) == 0 {
		return nil
	}
	return Errorf("%s (ADR 0047, decision 5)", strings.Join(problems, "; "))
}
