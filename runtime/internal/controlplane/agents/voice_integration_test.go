//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package agents_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

func voiceSettings(model, voice string) map[string]any {
	profile := map[string]any{"ttsVoice": voice}
	if model != "" {
		profile["ttsModel"] = model
	}
	return map[string]any{"languages": map[string]any{"de": profile}}
}

// Voice settings are judged when a draft is saved, against the voices the platform approved. A catalog that was never
// synced accepts everything, so a fresh installation can still save.
func TestADraftSavesOnlyVoicesTheCatalogApproves(t *testing.T) {
	f := newFixture(t)
	_, draft := f.create(t, "talker")
	save := func(settings map[string]any) error {
		spec := draft.Spec
		spec.VoiceSettings = settings
		_, err := f.svc.UpdateDraft(f.env.Ctx(), f.actor, draft.AgentID, draft.Revision, spec, agents.Force())
		return err
	}

	if err := save(voiceSettings("elevenlabs/m1", "anything")); err != nil {
		t.Fatalf("an empty catalog refused a save: %v", err)
	}

	f.env.Exec(`INSERT INTO voice_catalog (provider, provider_voice_id, display_name, is_curated) VALUES
		('elevenlabs', 'approved', 'Approved', true),
		('elevenlabs', 'pending', 'Pending', false),
		('elevenlabs', 'gone', 'Gone', true)`)
	f.env.Exec(`UPDATE voice_catalog SET is_available = false WHERE provider_voice_id = 'gone'`)

	if err := save(voiceSettings("elevenlabs/m1", "approved")); err != nil {
		t.Fatalf("an approved voice was refused: %v", err)
	}
	for _, c := range []struct{ model, voice, reason string }{
		{"elevenlabs/m1", "pending", "not an approved, available voice"},
		{"elevenlabs/m1", "gone", "not an approved, available voice"},
		{"cartesia/sonic", "approved", "voice belongs to elevenlabs but the model is cartesia"},
	} {
		err := save(voiceSettings(c.model, c.voice))
		if !errors.Is(err, core.ErrInvalid) || !strings.Contains(err.Error(), c.reason) || !strings.Contains(err.Error(), "de") {
			t.Errorf("voice %q with model %q: error = %v, want invalid naming the language and %q", c.voice, c.model, err, c.reason)
		}
	}
	if err := save(nil); err != nil {
		t.Fatalf("settings without voices were refused: %v", err)
	}
}
