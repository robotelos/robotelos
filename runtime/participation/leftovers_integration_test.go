//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/robotelos/robotelos/faultkit/wait"
	"github.com/robotelos/robotelos/voice/participation"
)

// A restore of the database to a moment before the call was claimed, while its assistant is live: the owner closes the audio at its
// next renewal, the search removes the resource that no row knows, and a new invitation comes in. The new assistant has its row, so the
// search leaves it.
func TestTheSearchRemovesAnAssistantThatTheDatabaseForgot(t *testing.T) {
	t.Parallel()
	b := newBase(t)
	store, key, media := b.open(b.url), newKey(), newProvider()
	media.join("bridge", "person")
	media.set("rbt-test2-other", true)
	invite := func(p *process, id string) (*participation.Activation, context.Context) {
		a, fresh, err := newVisit(p).request(id)
		if err != nil || !fresh {
			t.Fatalf("reserve %s: fresh %t, %v", id, fresh, err)
		}
		p.ok("announce", a.ConfirmAnnouncement())
		p.ok("create", a.AllocateResource(t.Context(), media, media.create))
		mediaCtx, err := a.AttachMedia(t.Context(), "bridge", media)
		p.ok("attach", err)
		return a, mediaCtx
	}
	first := started(t, store, key, media)
	live, liveMedia := invite(first, "one")
	liveAudio := live.GuardAudio(&speaker{})
	for _, table := range []string{"robotelos_participations", "robotelos_participation_calls"} {
		if _, err := b.admin.ExecContext(t.Context(), `DELETE FROM `+table+` WHERE account_id = $1`, key.Account); err != nil {
			t.Fatal(err)
		}
	}
	l := &logs{}
	search, err := NewLeftovers(LeftoversConfig{
		Finder: b.finder(), Media: media, Installation: "test", Every: time.Second, Settle: 500 * time.Millisecond, Parallel: 2, Metrics: &metricsRecorder{},
		Log: slog.New(slog.NewTextHandler(l, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	ran := make(chan error, 1)
	go func() { ran <- search.Run(ctx) }()
	defer func() {
		cancel()
		if err := <-ran; err != nil {
			t.Error(err)
		}
		noSecret(t, "the log", l.String())
	}()

	wait.Eventually(t, "the end of the live audio and of its resource", time.Minute, func() bool {
		return liveAudio.Play(nil) != nil && liveMedia.Err() != nil && !media.has(live.ResourceID())
	})
	select {
	case <-search.Searched():
	case <-time.After(time.Minute):
		t.Fatalf("the search did not look twice; the log: %s", l)
	}
	second := started(t, store, newKey(), media) // the first owner keeps its call; the bridge is the same, and the look before the attach would refuse
	later, laterMedia := invite(second, "two")
	time.Sleep(3 * time.Second) // three looks
	if err := later.GuardAudio(&speaker{}).Play(nil); err != nil || laterMedia.Err() != nil || !media.has(later.ResourceID()) {
		t.Fatalf("the new assistant: %v, %v, there: %t; the log: %s", err, laterMedia.Err(), media.has(later.ResourceID()), l)
	}
	for _, c := range media.asked("remove") {
		if c.id != live.ResourceID() {
			t.Errorf("removed %s", c.id)
		}
	}
	if !media.has("person") || !media.has("rbt-test2-other") {
		t.Error("a person or an assistant of another installation is gone")
	}
}
