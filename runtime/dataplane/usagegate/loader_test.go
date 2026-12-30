// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package usagegate

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/usagestore"
)

type fakeSource struct {
	mu    sync.Mutex
	state Limits
	at    time.Time
	found bool
	err   error
	calls int
}

func (f *fakeSource) Snapshot(context.Context) (Limits, time.Time, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return f.state, f.at, f.found, f.err
}

func (f *fakeSource) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

// The state is as old as the control plane's computation, not as old as the copy: a feed that stopped must age.
func TestTheStateAgesFromTheTimeTheControlPlaneComputedIt(t *testing.T) {
	tb, c := newTable(t, 10*time.Minute)
	tb.ReplaceAt(Limits{Accounts: map[string]AccountLimit{"a": {Reason: "suspended"}}}, c.t.Add(-11*time.Minute))
	if err := admit(tb, "a", ""); !errors.Is(err, ErrStale) {
		t.Fatalf("err = %v, want stale: the state was computed 11 minutes ago", err)
	}
	tb.ReplaceAt(Limits{Accounts: map[string]AccountLimit{"a": {Reason: "suspended"}}}, c.t.Add(-time.Minute))
	if reason(t, admit(tb, "a", "")) != "suspended" {
		t.Fatal("a fresh state must refuse")
	}
	if age, ok := tb.Age(); !ok || age != time.Minute {
		t.Fatalf("age %v %v, want one minute", age, ok)
	}
}

func TestOnceInstallsWhatTheSourceHoldsAndSaysNothingWhenThereIsNone(t *testing.T) {
	tb, c := newTable(t, time.Hour)
	src := &fakeSource{}
	l := &Loader{Source: src, Table: tb}
	if err := l.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := admit(tb, "a", ""); !errors.Is(err, ErrNoState) {
		t.Fatalf("err = %v, want no state: nothing arrived", err)
	}
	src.found, src.at, src.state = true, c.t, Limits{Accounts: map[string]AccountLimit{"a": {BlockedMembers: []string{"u"}}}}
	if err := l.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if reason(t, admit(tb, "a", "u")) == "" || admit(tb, "a", "other") != nil {
		t.Fatal("the member must be refused and others admitted")
	}
}

func TestASourceThatFailsKeepsTheStateItHad(t *testing.T) {
	tb, c := newTable(t, time.Hour)
	src := &fakeSource{found: true, at: c.t, state: Limits{Accounts: map[string]AccountLimit{"a": {Reason: "suspended"}}}}
	l := &Loader{Source: src, Table: tb}
	if err := l.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	src.err = errors.New("database down")
	if err := l.Once(context.Background()); err == nil {
		t.Fatal("a failing source must be an error")
	}
	if reason(t, admit(tb, "a", "")) != "suspended" {
		t.Fatal("the state it had must stay in force")
	}
}

func TestAnIncompleteLoaderIsRefusedAndRunStopsWithItsContext(t *testing.T) {
	if err := (&Loader{Table: New(0)}).Once(context.Background()); err == nil {
		t.Fatal("no source accepted")
	}
	if err := (&Loader{Source: &fakeSource{}}).Once(context.Background()); err == nil {
		t.Fatal("no table accepted")
	}
	src := &fakeSource{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- (&Loader{Source: src, Table: New(0), Interval: time.Millisecond}).Run(ctx) }()
	deadline := time.After(5 * time.Second)
	for src.callCount() < 3 {
		select {
		case <-deadline:
			t.Fatal("the loader did not poll repeatedly")
		case <-time.After(time.Millisecond):
		}
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("Run returned %v", err)
	}
}

type fakeReader struct {
	state usagestore.LimitState
	found bool
	err   error
}

func (f fakeReader) Snapshot(context.Context) (usagestore.LimitState, bool, error) {
	return f.state, f.found, f.err
}

func TestTheStoreSourceMapsTheStoredStateAndPassesOnNothingOrAnError(t *testing.T) {
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	got, gotAt, found, err := FromStore(fakeReader{found: true, state: usagestore.LimitState{ComputedAt: at, Limits: []usagestore.Limit{
		{AccountID: "a", Reason: "suspended"}, {AccountID: "b", BlockedMembers: []string{"u"}},
	}}}).Snapshot(context.Background())
	if err != nil || !found || !gotAt.Equal(at) || got.Accounts["a"].Reason != "suspended" || got.Accounts["b"].BlockedMembers[0] != "u" {
		t.Fatalf("%+v %v %v %v", got, gotAt, found, err)
	}
	if _, _, found, err := FromStore(fakeReader{}).Snapshot(context.Background()); found || err != nil {
		t.Fatalf("no state: found %v err %v", found, err)
	}
	if _, _, _, err := FromStore(fakeReader{err: errors.New("down")}).Snapshot(context.Background()); err == nil {
		t.Fatal("an error must pass on")
	}
}

func TestStartKeepsATableCurrentUntilItIsStopped(t *testing.T) {
	at := time.Now()
	tb, stop := Start(fakeReader{found: true, state: usagestore.LimitState{ComputedAt: at, Limits: []usagestore.Limit{{AccountID: "a", Reason: "suspended"}}}}, time.Hour, nil)
	defer stop()
	deadline := time.After(5 * time.Second)
	for {
		if err := admit(tb, "a", ""); err != nil && !errors.Is(err, ErrNoState) {
			if reason(t, err) != "suspended" {
				t.Fatalf("err %v", err)
			}
			break
		}
		select {
		case <-deadline:
			t.Fatal("the state never arrived")
		case <-time.After(time.Millisecond):
		}
	}
	stop() // a second stop must not hang or panic
}
