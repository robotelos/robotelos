// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"testing"
	"time"
)

// BenchmarkGuardedAudio is what the guard costs for one frame in each direction. The transport does nothing.
func BenchmarkGuardedAudio(b *testing.B) {
	scope := binding()
	s, err := New(b.Context(), scope, newMemory(b), "lab", time.Hour, 1)
	if err != nil {
		b.Fatal(err)
	}
	req := Request{ID: "assistant", Scope: scope, Grant: "grant", ConsentRevision: allowBoth(b, s, scope)}
	a, _, err := s.Reserve(scope.Owner, req)
	if err != nil {
		b.Fatal(err)
	}
	if err := a.ConfirmAnnouncement(); err != nil {
		b.Fatal(err)
	}
	if _, err := openMedia(a); err != nil {
		b.Fatal(err)
	}
	transport := &testAudio{}
	audio := a.GuardAudio(transport)
	received := 0
	audio.SetAudioHandler(func([]int16) { received++ })
	frame := make([]int16, 480)
	b.Run("play", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := audio.Play(frame); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("receive", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			transport.handler(frame)
		}
	})
	if received == 0 || transport.played == 0 {
		b.Fatal("the guard let no frame pass")
	}
}
