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
	"net/netip"
	"os"
	"slices"
	"strings"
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
		Parallel: 2, Metrics: unheard{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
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

// TestListNamesOnlyOurAssistantNextToSIPPeople: two people who came in over SIP are in the bridge with a live assistant. List returns
// the name of the assistant and nothing of the people, who have names that Asterisk made.
func TestListNamesOnlyOurAssistantNextToSIPPeople(t *testing.T) {
	address := os.Getenv("ROBOTELOS_TEST_ASTERISK_SIP")
	if address == "" {
		t.Skip("set ROBOTELOS_TEST_ASTERISK_SIP to the isolated SIP lab listener")
	}
	sip, err := netip.ParseAddrPort(address)
	if err != nil || !sip.Addr().Unmap().IsLoopback() || sip.Port() == 0 {
		t.Fatal("ROBOTELOS_TEST_ASTERISK_SIP must be a loopback address and port")
	}
	lab := startMixerLab(t)
	a := dialLab(t, lab.ctx, sip, lab.extension, "a", 350, 1)
	lab.attachHuman(t)
	b := dialLab(t, lab.ctx, sip, lab.extension, "b", 550, 2)
	lab.attachHuman(t)
	prefix := fmt.Sprintf("rbt-s%010d-", prng.Uint32())
	live := prefix + "live"
	addMarker(t, lab.ctx, lab.client, lab.bridge, live, lab.host, 850, 3)
	members, err := lab.client.Members(lab.ctx, lab.bridge)
	if err != nil || len(members) != 3 || !slices.Contains(members, live) {
		t.Fatalf("in the bridge are %q, want two people and %s: %v", members, live, err)
	}
	for _, name := range members {
		if name != live && strings.HasPrefix(name, "rbt-") {
			t.Fatalf("a person is named %q", name)
		}
	}
	got, err := lab.client.List(lab.ctx, prefix)
	if err != nil || !slices.Equal(got, []string{live}) {
		t.Fatalf("listed %q, want only %q: %v", got, live, err)
	}
	drain(t, a, b)
	a.hears(t, []int{550, 850}, []int{350})
	b.hears(t, []int{350, 850}, []int{550})
}

// unheard is a search metrics that nobody reads.
type unheard struct{}

func (unheard) Looked(bool)  {}
func (unheard) Removed(bool) {}
