// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"testing"

	"github.com/robotelos/robotelos/protocol/server/store"
)

// fakeLineage is a set of conversation segments and the roots stored on their runs.
type fakeLineage struct {
	account     map[string]string // conversation -> home account
	predecessor map[string]string
	roots       map[string]string // conversation -> root of its runs, in its account
	segErr      map[string]error
	rootErr     map[string]error
	reads       []string
}

func (f *fakeLineage) segment(_ context.Context, conversation string) (string, string, error) {
	f.reads = append(f.reads, conversation)
	if err := f.segErr[conversation]; err != nil {
		return "", "", err
	}
	acct, ok := f.account[conversation]
	if !ok {
		return "", "", store.ErrNotFound
	}
	return acct, f.predecessor[conversation], nil
}

func (f *fakeLineage) runRoot(_ context.Context, account, conversation string) (string, bool, error) {
	if err := f.rootErr[conversation]; err != nil {
		return "", false, err
	}
	if f.account[conversation] != account {
		return "", false, nil
	}
	root, ok := f.roots[conversation]
	return root, ok, nil
}

// chain makes the segments c0 <- c1 <- ... <- c(n-1) of acct_1, each the successor of the one before.
func chain(n int) *fakeLineage {
	f := &fakeLineage{account: map[string]string{}, predecessor: map[string]string{}, roots: map[string]string{}}
	for i := range n {
		id := fmt.Sprintf("c%d", i)
		f.account[id] = "acct_1"
		if i > 0 {
			f.predecessor[id] = fmt.Sprintf("c%d", i-1)
		}
	}
	return f
}

func root(t *testing.T, f *fakeLineage, conversation string) string {
	t.Helper()
	got, err := lineageRoot(context.Background(), f, slog.New(slog.DiscardHandler), "acct_1", conversation, f.predecessor[conversation])
	if err != nil {
		t.Fatalf("lineageRoot: %v", err)
	}
	return got
}

func TestWithoutAPredecessorTheRootIsNotLookedFor(t *testing.T) {
	f := chain(1)
	if got := root(t, f, "c0"); got != "" {
		t.Errorf("root %q, want empty: the engine takes the conversation id", got)
	}
	if len(f.reads) != 0 {
		t.Errorf("read %v, want nothing", f.reads)
	}
}

func TestTheNearestAncestorWithRunsGivesTheRoot(t *testing.T) {
	f := chain(4)
	f.roots["c2"] = "c1"
	f.roots["c0"] = "c0"
	if got := root(t, f, "c3"); got != "c1" {
		t.Errorf("root %q, want c1 (the root of the nearest ancestor with runs, c2)", got)
	}
	for _, r := range f.reads {
		if r == "c0" || r == "c1" {
			t.Errorf("read %s beyond the nearest ancestor with runs", r)
		}
	}
}

func TestWithoutRunsInTheChainTheFirstSegmentIsTheRoot(t *testing.T) {
	f := chain(3)
	if got := root(t, f, "c2"); got != "c0" {
		t.Errorf("root %q, want c0", got)
	}
}

func TestAConversationWithRunsKeepsItsRootWithoutAWalk(t *testing.T) {
	f := chain(100) // longer than the depth cap
	f.roots["c99"] = "c5"
	if got := root(t, f, "c99"); got != "c5" {
		t.Errorf("root %q, want c5: a lineage that exists is never split", got)
	}
	if len(f.reads) != 0 {
		t.Errorf("walked %d segments, want none", len(f.reads))
	}
}

func TestACycleFallsBackToTheOwnConversation(t *testing.T) {
	f := chain(3)
	f.predecessor["c0"] = "c2"
	if got := root(t, f, "c2"); got != "c2" {
		t.Errorf("root %q, want c2", got)
	}
}

func TestTheDepthCapFallsBackToTheOwnConversation(t *testing.T) {
	f := chain(maxLineageDepth + 2)
	last := fmt.Sprintf("c%d", maxLineageDepth+1)
	if got := root(t, f, last); got != last {
		t.Errorf("root %q, want %s", got, last)
	}
	if len(f.reads) > maxLineageDepth {
		t.Errorf("read %d segments, want at most %d", len(f.reads), maxLineageDepth)
	}
}

func TestAnAncestorOfAnotherAccountFallsBackToTheOwnConversation(t *testing.T) {
	f := chain(4)
	f.account["c1"] = "acct_2"
	f.roots["c0"] = "c0"
	if got := root(t, f, "c3"); got != "c3" {
		t.Errorf("root %q, want c3: an ancestor of another account ends the walk", got)
	}
}

func TestAMissingAncestorFallsBackToTheOwnConversation(t *testing.T) {
	f := chain(3)
	delete(f.account, "c1")
	if got := root(t, f, "c2"); got != "c2" {
		t.Errorf("root %q, want c2", got)
	}
}

func TestATransientErrorFailsTheTurn(t *testing.T) {
	boom := errors.New("connection reset")
	for name, f := range map[string]*fakeLineage{
		"segment": func() *fakeLineage { f := chain(3); f.segErr = map[string]error{"c1": boom}; return f }(),
		"runs":    func() *fakeLineage { f := chain(3); f.rootErr = map[string]error{"c0": boom}; return f }(),
		"own":     func() *fakeLineage { f := chain(3); f.rootErr = map[string]error{"c2": boom}; return f }(),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := lineageRoot(context.Background(), f, slog.New(slog.DiscardHandler), "acct_1", "c2", "c1")
			if !errors.Is(err, boom) {
				t.Errorf("err = %v, want the transient error", err)
			}
		})
	}
}
