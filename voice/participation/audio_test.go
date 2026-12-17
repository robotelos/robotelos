// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"errors"
	"testing"
	"time"

	"github.com/robotelos/robotelos/voice"
)

type testAudio struct {
	voice.Transport
	handler func([]int16)
	played  int
}

func (a *testAudio) SetAudioHandler(handler func([]int16)) { a.handler = handler }
func (a *testAudio) Play([]int16) error                    { a.played++; return nil }

func TestAudioGuardRejectsFramesOutsideActiveConsent(t *testing.T) {
	scope := binding()
	s, err := New(t.Context(), scope, newMemory(t), "lab", time.Minute, 2)
	if err != nil {
		t.Fatal(err)
	}
	req := Request{ID: "first", Scope: scope, Grant: "grant", ConsentRevision: allowBoth(t, s, scope)}
	a, _, err := s.Reserve(scope.Owner, req)
	if err != nil {
		t.Fatal(err)
	}
	transport := &testAudio{}
	audio := a.GuardAudio(transport)
	received := 0
	audio.SetAudioHandler(func([]int16) { received++ })
	transport.handler(nil)
	if err := audio.Play(nil); !errors.Is(err, ErrStale) {
		t.Fatalf("reserved playout: %v", err)
	}
	if err := a.ConfirmAnnouncement(); err != nil {
		t.Fatal(err)
	}
	if _, err := openMedia(a); err != nil {
		t.Fatal(err)
	}
	transport.handler(nil)
	if err := audio.Play(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Consent(scope.Other, false); err != nil {
		t.Fatal(err)
	}
	transport.handler(nil)
	if err := audio.Play(nil); !errors.Is(err, ErrStale) {
		t.Fatalf("revoked playout: %v", err)
	}
	if received != 1 || transport.played != 1 {
		t.Fatalf("received=%d played=%d, want one each", received, transport.played)
	}
}
