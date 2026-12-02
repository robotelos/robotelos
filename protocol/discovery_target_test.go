// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package protocol

import (
	"encoding/json"
	"testing"
)

// The validators accept exactly the declared values; empty means "not stated" and is not valid.
func TestEnvironmentAndEffectsModeValidators(t *testing.T) {
	for _, v := range []string{EnvironmentLocal, EnvironmentDev, EnvironmentStg, EnvironmentProd} {
		if !ValidEnvironment(v) {
			t.Errorf("ValidEnvironment(%q) = false", v)
		}
	}
	for _, v := range []string{"", "production", "PROD", " dev"} {
		if ValidEnvironment(v) {
			t.Errorf("ValidEnvironment(%q) = true", v)
		}
	}
	for _, v := range []string{EffectsSandbox, EffectsReal} {
		if !ValidEffectsMode(v) {
			t.Errorf("ValidEffectsMode(%q) = false", v)
		}
	}
	for _, v := range []string{"", "fake", "Real"} {
		if ValidEffectsMode(v) {
			t.Errorf("ValidEffectsMode(%q) = true", v)
		}
	}
}

// Unset fields stay out of the document, so it is the same as before they existed.
func TestDiscoveryTargetFieldsAreOptionalOnTheWire(t *testing.T) {
	b, err := json.Marshal(Discovery{ProtocolVersions: []string{"1"}, Transports: []DiscoveredTransport{}})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), `{"protocol_versions":["1"],"transports":[]}`; got != want {
		t.Errorf("got %s, want %s", b, want)
	}
	b, _ = json.Marshal(Discovery{Environment: "stg", EffectsMode: "sandbox"})
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	if m["environment"] != "stg" || m["effects_mode"] != "sandbox" {
		t.Errorf("fields missing: %s", b)
	}
}
