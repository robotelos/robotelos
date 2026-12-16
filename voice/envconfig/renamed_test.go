// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package envconfig_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/voice/envconfig"
)

// The names agreed with the owner for issue #483 (ADR 0047, decision 5): fourteen settings of the voice gateway, eight
// of them the speech provider's, which the voice caller reads as well.
var (
	wantProvider = []envconfig.Rename{
		{Old: "VOICE_PROVIDER", New: "ROBOTELOS_VOICE_PROVIDER"},
		{Old: "STT_MODEL", New: "ROBOTELOS_VOICE_STT_MODEL"},
		{Old: "STT_LANGUAGE", New: "ROBOTELOS_VOICE_STT_LANGUAGE"},
		{Old: "TTS_MODEL", New: "ROBOTELOS_VOICE_TTS_MODEL"},
		{Old: "TTS_VOICE", New: "ROBOTELOS_VOICE_TTS_VOICE"},
		{Old: "SPEACHES_URL", New: "ROBOTELOS_VOICE_SPEACHES_URL"},
		{Old: "SPEACHES_API_KEY", New: "ROBOTELOS_VOICE_SPEACHES_API_KEY"},
		{Old: "LIVEKIT_INFERENCE_URL", New: "ROBOTELOS_VOICE_LIVEKIT_INFERENCE_URL"},
	}
	wantGatewayOnly = []envconfig.Rename{
		{Old: "GATEWAY_TOKEN", New: "ROBOTELOS_VOICE_GATEWAY_TOKEN"},
		{Old: "GATEWAY_INSECURE", New: "ROBOTELOS_VOICE_GATEWAY_INSECURE"},
		{Old: "LISTEN", New: "ROBOTELOS_VOICE_LISTEN"},
		{Old: "QUIET_MS", New: "ROBOTELOS_VOICE_QUIET_MS"},
		{Old: "BARGE_IN", New: "ROBOTELOS_VOICE_BARGE_IN"},
		{Old: "LIVEKIT_PUBLIC_URL", New: "ROBOTELOS_VOICE_LIVEKIT_PUBLIC_URL"},
	}
)

func TestTheRenameTablesHoldTheAgreedNames(t *testing.T) {
	if got := envconfig.ProviderRenames(); !slices.Equal(got, wantProvider) {
		t.Errorf("provider renames = %v, want %v", got, wantProvider)
	}
	gw := envconfig.GatewayRenames()
	if len(gw) != 14 {
		t.Fatalf("the gateway has %d renamed settings, want 14: %v", len(gw), gw)
	}
	for _, r := range slices.Concat(wantGatewayOnly, wantProvider) {
		if !slices.Contains(gw, r) {
			t.Errorf("the gateway table misses %v", r)
		}
	}
	for _, r := range gw {
		if !strings.HasPrefix(r.New, "ROBOTELOS_VOICE_") {
			t.Errorf("%s: the new name %s lacks the prefix", r.Old, r.New)
		}
	}
	// The tables are copies: a caller that changes one does not change the check.
	envconfig.GatewayRenames()[0].New = "X"
	envconfig.ProviderRenames()[0].New = "X"
	if envconfig.GatewayRenames()[0].New == "X" || envconfig.ProviderRenames()[0].New == "X" {
		t.Error("a returned table shares its array with the package")
	}
}

// An old name still set stops the start with exit status 2 and names the old and the new variable, never the value; it
// is refused even when the new name is set too. Empty or only spaces is unset.
func TestRefuseRenamed(t *testing.T) {
	const secret = "sentinel-s3cret-value"
	for _, r := range envconfig.GatewayRenames() {
		for name, vars := range map[string]map[string]string{
			"old alone":    {r.Old: secret},
			"old with new": {r.Old: secret, r.New: secret},
			"old padded":   {r.Old: "  " + secret + "\t"},
		} {
			err := envconfig.RefuseRenamed(env(vars), envconfig.GatewayRenames())
			if err == nil {
				t.Errorf("%s, %s: not refused", r.Old, name)
				continue
			}
			msg := err.Error()
			if !strings.Contains(msg, r.Old) || !strings.Contains(msg, r.New) || strings.Contains(msg, secret) {
				t.Errorf("%s, %s: %q; want the old and the new name and no value", r.Old, name, msg)
			}
			if envconfig.ExitStatus(err) != 2 {
				t.Errorf("%s, %s: exit status %d, want 2", r.Old, name, envconfig.ExitStatus(err))
			}
		}
		for _, v := range []string{"", " ", "\t\n"} {
			if err := envconfig.RefuseRenamed(env(map[string]string{r.Old: v}), envconfig.GatewayRenames()); err != nil {
				t.Errorf("%s=%q (unset): %v", r.Old, v, err)
			}
		}
		if err := envconfig.RefuseRenamed(env(map[string]string{r.New: secret}), envconfig.GatewayRenames()); err != nil {
			t.Errorf("only %s set: %v", r.New, err)
		}
	}
	// Names owned by others or already prefixed stay and are never refused.
	kept := map[string]string{}
	for _, n := range []string{"LIVEKIT_URL", "LIVEKIT_API_KEY", "LIVEKIT_API_SECRET", "ROBOTELOS_URL", "ROBOTELOS_TRANSPORT", "ROBOTELOS_ALLOWED_URLS"} {
		kept[n] = secret
	}
	if err := envconfig.RefuseRenamed(env(kept), envconfig.GatewayRenames()); err != nil {
		t.Errorf("a kept name was refused: %v", err)
	}
	// Every old name still set is named, so that one start tells the whole change.
	err := envconfig.RefuseRenamed(env(map[string]string{"LISTEN": "x", "BARGE_IN": "on"}), envconfig.GatewayRenames())
	if err == nil || !strings.Contains(err.Error(), "ROBOTELOS_VOICE_LISTEN") || !strings.Contains(err.Error(), "ROBOTELOS_VOICE_BARGE_IN") {
		t.Errorf("two old names: %v; want both new names", err)
	}
	// The caller checks only the provider's names: its own LISTEN and GATEWAY_TOKEN keep their names.
	if err := envconfig.RefuseRenamed(env(map[string]string{"LISTEN": "x", "GATEWAY_TOKEN": secret}), envconfig.ProviderRenames()); err != nil {
		t.Errorf("the provider table refused a caller name: %v", err)
	}
}
