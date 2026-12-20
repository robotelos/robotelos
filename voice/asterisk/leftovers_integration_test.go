//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package asterisk

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	prng "math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/participation"
	"github.com/robotelos/robotelos/voice/mediatest"
)

// liveOnly is a database that knows one live assistant. The tests of runtime/participation ask PostgreSQL; this one asks Asterisk.
type liveOnly string

func (l liveOnly) InUse(_ context.Context, names []string) (map[string]struct{}, error) {
	used := map[string]struct{}{}
	if slices.Contains(names, string(l)) {
		used[string(l)] = struct{}{}
	}
	return used, nil
}

// TestTheSearchRemovesALeftoverOnTheMixer: List names only the channels of this installation, the search removes the one that no
// activation knows, and the live one and the people go on. The installation ID is random: no lab with a record in memory shares it.
func TestTheSearchRemovesALeftoverOnTheMixer(t *testing.T) {
	lab := startMixerLab(t)
	a, b := lab.addHumans(t)
	installation := fmt.Sprintf("s%010d", prng.Uint32())
	prefix := "rbt-" + installation + "-"
	live, old := prefix+"live", prefix+"old"
	addMarker(t, lab.ctx, lab.client, lab.bridge, live, lab.host, 850, 3)
	list := func(want ...string) {
		t.Helper()
		got, err := lab.client.List(lab.ctx, prefix)
		slices.Sort(got)
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("listed %q, want %q: %v", got, want, err)
		}
	}
	list(live)
	_, destination, err := openLeg(t, lab.client, old, lab.host)
	if err != nil {
		t.Fatal(err)
	}
	if err := lab.client.Create(lab.ctx, old, destination); err != nil {
		t.Fatal(err)
	}
	list(live, old)

	search, err := participation.NewLeftovers(participation.LeftoversConfig{
		Finder: liveOnly(live), Media: lab.client, Installation: installation, Every: time.Second, Settle: 500 * time.Millisecond,
		Parallel: 2, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(lab.ctx)
	ran := make(chan error, 1)
	go func() { ran <- search.Run(ctx) }()
	select {
	case <-search.Searched():
	case <-time.After(20 * time.Second):
		t.Fatal("the search did not look twice")
	}
	cancel()
	if err := <-ran; err != nil {
		t.Fatal(err)
	}
	waitChannelGone(t, lab.ctx, lab.client, old)
	list(live)
	drain(t, a, b)
	a.hears(t, []int{mediatest.ToneB, 850}, []int{mediatest.ToneA})
	b.hears(t, []int{mediatest.ToneA, 850}, []int{mediatest.ToneB})
}
