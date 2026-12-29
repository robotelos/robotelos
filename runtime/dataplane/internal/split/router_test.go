// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package split_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/split"
)

// memPins is a pin store in memory: insert once, the first writer wins, as the database's.
type memPins struct {
	mu   sync.Mutex
	pins map[string]split.Choice
	puts int
	// before, when set, runs inside Put before the insert: another node getting there first.
	before func()
}

func (m *memPins) key(a, g uuid.UUID, env, conv string) string {
	return a.String() + "/" + g.String() + "/" + env + "/" + conv
}

func (m *memPins) Get(_ context.Context, a, g uuid.UUID, env, conv string) (split.Choice, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.pins[m.key(a, g, env, conv)]
	return c, ok, nil
}

func (m *memPins) Put(_ context.Context, a, g uuid.UUID, env, conv string, c split.Choice, _ int64) (split.Choice, error) {
	if m.before != nil {
		m.before()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.puts++
	if m.pins == nil {
		m.pins = map[string]split.Choice{}
	}
	k := m.key(a, g, env, conv)
	if won, ok := m.pins[k]; ok {
		return won, nil
	}
	m.pins[k] = c
	return c, nil
}

type fixedPointer struct {
	active releasestore.Active
	err    error
	reads  int
}

func (f *fixedPointer) AdmitSplit(context.Context, string, string, string) (releasestore.Active, error) {
	f.reads++
	return f.active, f.err
}

var (
	acct  = uuid.NewString()
	agent = uuid.NewString()
)

func router(t *testing.T, p *fixedPointer, pins split.Pins, log *slog.Logger) *split.Router {
	t.Helper()
	r, err := split.NewRouterWithPins(p, pins)
	if err != nil {
		t.Fatal(err)
	}
	r.Logger = log
	return r
}

func TestARouterIsBuiltFromAReaderAndAPinStore(t *testing.T) {
	if _, err := split.NewRouterWithPins(nil, &memPins{}); err == nil {
		t.Error("a router without a reader was built")
	}
	if _, err := split.NewRouterWithPins(&fixedPointer{}, nil); err == nil {
		t.Error("a router without a pin store was built")
	}
	if _, err := split.NewRouter(nil, nil); err == nil {
		t.Error("a router over nothing was built")
	}
}

func TestANewConversationIsChosenOnceAndPinnedAndALaterOneReadsThePin(t *testing.T) {
	pointer := &fixedPointer{active: active(100, "")}
	pins := &memPins{}
	r := router(t, pointer, pins, nil)
	first, err := r.Route(context.Background(), acct, agent, "dev", conv("c1"))
	if err != nil || first.Variant != split.Candidate || pins.puts != 1 {
		t.Fatalf("first = %+v, %v, puts %d", first, err, pins.puts)
	}
	// The pointer moves; the conversation keeps its release, and the pointer is not even read.
	pointer.active = active(-1, "")
	reads := pointer.reads
	again, err := r.Route(context.Background(), acct, agent, "dev", conv("c1"))
	if err != nil || again.Variant != split.Candidate || again.Release.ReleaseID != "cand" || pointer.reads != reads {
		t.Fatalf("again = %+v, %v, reads %d -> %d", again, err, reads, pointer.reads)
	}
}

func TestWhenAnotherNodeStartsTheSameConversationFirstItsPinWins(t *testing.T) {
	pointer := &fixedPointer{active: active(100, "")}
	pins := &memPins{}
	pins.before = func() { // the other node pinned the stable release a moment earlier
		pins.pins = map[string]split.Choice{pins.key(uuid.MustParse(acct), uuid.MustParse(agent), "dev", "c1"): {Variant: split.Stable, Release: releasestore.Release{ReleaseID: "stable"}}}
	}
	got, err := router(t, pointer, pins, nil).Route(context.Background(), acct, agent, "dev", conv("c1"))
	if err != nil || got.Variant != split.Stable || got.Release.ReleaseID != "stable" {
		t.Fatalf("got %+v, %v, want the pin of the node that was first", got, err)
	}
}

func TestAnAgentThatIsNotActiveAndBadInputsPinNothing(t *testing.T) {
	pins := &memPins{}
	pointer := &fixedPointer{err: releasestore.ErrNotActive}
	r := router(t, pointer, pins, nil)
	if _, err := r.Route(context.Background(), acct, agent, "dev", conv("c1")); !errors.Is(err, releasestore.ErrNotActive) {
		t.Fatalf("err = %v, want ErrNotActive", err)
	}
	for name, call := range map[string]func() error{
		"no conversation id": func() error { _, err := r.Route(context.Background(), acct, agent, "dev", conv("")); return err },
		"a bad account":      func() error { _, err := r.Route(context.Background(), "x", agent, "dev", conv("c")); return err },
		"a bad agent":        func() error { _, err := r.Route(context.Background(), acct, "x", "dev", conv("c")); return err },
		"no environment":     func() error { _, err := r.Route(context.Background(), acct, agent, "", conv("c")); return err },
	} {
		if err := call(); err == nil {
			t.Errorf("%s was routed", name)
		}
	}
	if pins.puts != 0 {
		t.Fatalf("%d pins were written for conversations that could not be routed", pins.puts)
	}
}

func TestACandidateThatCannotBeUsedServesTheStableReleaseAndIsLogged(t *testing.T) {
	for name, active := range map[string]releasestore.Active{
		"a match that cannot be read": active(100, "((("),
		"a candidate that does not verify": func() releasestore.Active {
			a := active(-1, "")
			a.CandidateError = releasestore.ErrDigestMismatch
			return a
		}(),
	} {
		var logged bytes.Buffer
		r := router(t, &fixedPointer{active: active}, &memPins{}, slog.New(slog.NewTextHandler(&logged, nil)))
		got, err := r.Route(context.Background(), acct, agent, "dev", conv("c1"))
		if err != nil || got.Variant != split.Stable {
			t.Errorf("%s: got %+v, %v, want the stable release", name, got, err)
		}
		if !strings.Contains(logged.String(), "serving the stable release") {
			t.Errorf("%s: nothing was logged: %q", name, logged.String())
		}
	}
}

// A conversation of a personal agent follows the eligible release (ADR 0063 decision 1): it is pinned once, as a record,
// and every later call chooses again, so a new stable release or a rollback reaches it. Whether it follows is the pin's:
// a later call that does not say so still follows, and an ordinary pin does not start to follow because a call says so.
func TestAConversationThatFollowsGetsTheEligibleReleaseAtEveryCall(t *testing.T) {
	pointer := &fixedPointer{active: active(-1, "")}
	pins := &memPins{}
	r := router(t, pointer, pins, nil)
	follows := split.Conversation{ID: "assistant", Attributes: split.Attributes{Follows: true}}
	first, err := r.Route(context.Background(), acct, agent, "dev", follows)
	if err != nil || first.Release.ReleaseID != "stable" || !first.Follows || pins.puts != 1 {
		t.Fatalf("first = %+v, %v, puts %d", first, err, pins.puts)
	}
	pointer.active = active(100, "") // a candidate takes every conversation
	again, err := r.Route(context.Background(), acct, agent, "dev", conv("assistant"))
	if err != nil || again.Release.ReleaseID != "cand" || !again.Follows || pins.puts != 1 {
		t.Fatalf("after the rollout = %+v, %v, puts %d; want the candidate, and the pin left alone", again, err, pins.puts)
	}
	pointer.active = active(-1, "") // rolled back
	if back, err := r.Route(context.Background(), acct, agent, "dev", follows); err != nil || back.Release.ReleaseID != "stable" {
		t.Fatalf("after the rollback = %+v, %v", back, err)
	}
	pointer.err = releasestore.ErrNotActive // revoked: nothing is eligible, and the conversation does not fall back to its pin
	if _, err := r.Route(context.Background(), acct, agent, "dev", follows); !errors.Is(err, releasestore.ErrNotActive) {
		t.Fatalf("with no eligible release err = %v, want ErrNotActive", err)
	}

	pointer.err, pointer.active = nil, active(-1, "")
	if _, err := r.Route(context.Background(), acct, agent, "dev", conv("ordinary")); err != nil {
		t.Fatal(err)
	}
	pointer.active = active(100, "")
	ordinary, err := r.Route(context.Background(), acct, agent, "dev", split.Conversation{ID: "ordinary", Attributes: split.Attributes{Follows: true}})
	if err != nil || ordinary.Release.ReleaseID != "stable" || ordinary.Follows {
		t.Fatalf("an ordinary conversation = %+v, %v; want its first pin", ordinary, err)
	}
}

// When another node pins the conversation first, the pin that won says whether it follows: a node that asked to follow
// gets an ordinary pin back when the other node wrote one, and the other way round.
func TestTheFirstPinDecidesWhetherAConversationFollows(t *testing.T) {
	for _, tc := range []struct{ asked, won bool }{{true, false}, {false, true}} {
		pointer := &fixedPointer{active: active(-1, "")}
		pins := &memPins{}
		r := router(t, pointer, pins, nil)
		pins.before = func() {
			pins.before = nil
			if _, err := r.Route(context.Background(), acct, agent, "dev", split.Conversation{ID: "c", Attributes: split.Attributes{Follows: tc.won}}); err != nil {
				t.Error(err)
			}
		}
		got, err := r.Route(context.Background(), acct, agent, "dev", split.Conversation{ID: "c", Attributes: split.Attributes{Follows: tc.asked}})
		if err != nil || got.Follows != tc.won {
			t.Fatalf("asked to follow %v, the other node %v: got %+v, %v", tc.asked, tc.won, got, err)
		}
	}
}

// Follow chooses the eligible release without reading or writing a pin, and refuses what Route refuses.
func TestFollowChoosesWithoutAPin(t *testing.T) {
	pointer := &fixedPointer{active: active(100, "")}
	pins := &memPins{}
	r := router(t, pointer, pins, nil)
	got, err := r.Follow(context.Background(), acct, agent, "dev", conv("assistant"))
	if err != nil || got.Release.ReleaseID != "cand" || !got.Follows || pins.puts != 0 {
		t.Fatalf("Follow = %+v, %v, puts %d", got, err, pins.puts)
	}
	if _, err := r.Follow(context.Background(), acct, agent, "dev", split.Conversation{}); !errors.Is(err, split.ErrInvalidConversation) {
		t.Fatalf("an empty conversation: %v", err)
	}
	if _, err := r.Follow(context.Background(), acct, "not-a-uuid", "dev", conv("assistant")); err == nil {
		t.Fatal("a bad agent id was routed")
	}
	pointer.err = releasestore.ErrNotActive
	if _, err := r.Follow(context.Background(), acct, agent, "dev", conv("assistant")); !errors.Is(err, releasestore.ErrNotActive) {
		t.Fatalf("with no eligible release: %v", err)
	}
}
