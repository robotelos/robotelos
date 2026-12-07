// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/fleet"
)

// errOutcomeUnknown stands for secretrevoke.ErrOutcomeUnknown, which package fleet does not import: the commit's answer
// was lost, so the write may or may not be stored.
var errOutcomeUnknown = errors.New("the outcome of the secret write is unknown")

// fakeRevoker records every write and answers from a script per revocation: the next error, or success once the
// script is used up.
type fakeRevoker struct {
	mu     sync.Mutex
	calls  []fleet.SecretRevocation
	script map[fleet.SecretRevocation][]error
	always error // when set, every write fails with it
}

func (f *fakeRevoker) Revoke(_ context.Context, r fleet.SecretRevocation) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, r)
	if f.always != nil {
		return f.always
	}
	if errs := f.script[r]; len(errs) > 0 {
		f.script[r] = errs[1:]
		return errs[0]
	}
	return nil
}

func (f *fakeRevoker) count(r fleet.SecretRevocation) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c == r {
			n++
		}
	}
	return n
}

func (f *fakeRevoker) total() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func withRevocations(s fleet.Snapshot, rs ...fleet.SecretRevocation) fleet.Snapshot {
	s.SecretRevocations = rs
	s.Digest = s.ComputeDigest()
	return s
}

func revocationAgent(t *testing.T, c fleet.Control, cache fleet.Cache, rv fleet.SecretRevoker) *fleet.Agent {
	t.Helper()
	o := fleet.Options{
		MinBackoff: time.Millisecond, MaxBackoff: 5 * time.Millisecond, WaitTimeout: 5 * time.Millisecond, ResyncEvery: time.Hour,
		RevokeMinBackoff: time.Millisecond, RevokeMaxBackoff: 5 * time.Millisecond,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	if rv != nil { // a typed nil would not be a nil interface
		o.SecretRevoker = rv
	}
	a, err := fleet.New(c, newRecordingRuntime(), nil, cache, o)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func stateOf(a *fleet.Agent, r fleet.SecretRevocation) string { return a.SecretStates()[r] }

func TestARevocationIsWrittenOnceWhenTheWriteSucceeds(t *testing.T) {
	rs := revocations()
	s := withRevocations(snap(1), rs...)
	c := &scriptedControl{snapshots: []fleet.Snapshot{s}}
	rv := &fakeRevoker{}
	a := revocationAgent(t, c, nil, rv)
	for range 3 {
		if err := a.Reconcile(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range rs {
		if n := rv.count(r); n != 1 {
			t.Fatalf("a revocation was written %d times, want once", n)
		}
		if got := stateOf(a, r); got != fleet.SecretApplied {
			t.Fatalf("state = %q, want %q", got, fleet.SecretApplied)
		}
	}
}

func TestAFailedWriteIsRetriedUntilItIsConfirmed(t *testing.T) {
	for name, failure := range map[string]error{"an error": errors.New("connection refused"), "an unknown outcome": errOutcomeUnknown} {
		t.Run(name, func(t *testing.T) {
			rs := revocations()
			c := &scriptedControl{snapshots: []fleet.Snapshot{withRevocations(snap(1), rs...)}}
			rv := &fakeRevoker{script: map[fleet.SecretRevocation][]error{rs[0]: {failure, failure}}}
			a := revocationAgent(t, c, nil, rv)
			if err := a.Reconcile(context.Background()); err != nil {
				t.Fatal(err)
			}
			if got := stateOf(a, rs[0]); got != fleet.SecretUnresolved {
				t.Fatalf("after a failed write the state is %q, want %q: only a confirmed write is applied", got, fleet.SecretUnresolved)
			}
			if got := stateOf(a, rs[1]); got != fleet.SecretApplied {
				t.Fatalf("a write that succeeded is %q, want %q: one failure must not hold the others", got, fleet.SecretApplied)
			}
			run(t, a)
			eventually(t, "the failed write to be retried and confirmed", func() bool { return stateOf(a, rs[0]) == fleet.SecretApplied })
			if n := rv.count(rs[0]); n != 3 {
				t.Fatalf("the failed revocation was written %d times, want 3 (two failures, then the same call succeeds)", n)
			}
			if n := rv.count(rs[1]); n != 1 {
				t.Fatalf("the confirmed revocation was written %d times, want once", n)
			}
		})
	}
}

func TestTheRetryRunsWhileTheControlPlaneIsUnreachable(t *testing.T) {
	rs := revocations()
	c := &scriptedControl{snapshots: []fleet.Snapshot{withRevocations(snap(1), rs...)}}
	rv := &fakeRevoker{script: map[fleet.SecretRevocation][]error{rs[0]: {errors.New("down"), errors.New("down")}}}
	a := revocationAgent(t, c, nil, rv)
	if err := a.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	c.failNext = 1 << 30 // the control plane is gone for good
	c.mu.Unlock()
	run(t, a)
	eventually(t, "the revocation to be written without the control plane", func() bool { return stateOf(a, rs[0]) == fleet.SecretApplied })
}

func TestARestartedAgentWritesTheCachedRevocationsAgain(t *testing.T) {
	rs := revocations()
	cache := &memoryCache{}
	if err := cache.Store(withRevocations(snap(1), rs...)); err != nil {
		t.Fatal(err)
	}
	c := &scriptedControl{failNext: 1 << 30}
	rv := &fakeRevoker{}
	a := revocationAgent(t, c, cache, rv)
	if err := a.Restore(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, r := range rs {
		if rv.count(r) != 1 || stateOf(a, r) != fleet.SecretApplied {
			t.Fatalf("after a restart the cached revocation was written %d times and is %q, want once and %q", rv.count(r), stateOf(a, r), fleet.SecretApplied)
		}
	}
}

func TestCancellationStopsTheRetry(t *testing.T) {
	rs := revocations()
	c := &scriptedControl{snapshots: []fleet.Snapshot{withRevocations(snap(1), rs[0])}}
	rv := &fakeRevoker{always: errors.New("down")}
	a := revocationAgent(t, c, nil, rv)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = a.Run(ctx) }()
	eventually(t, "a few retries", func() bool { return rv.total() >= 3 })
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after its context ended")
	}
	n := rv.total()
	time.Sleep(50 * time.Millisecond)
	if rv.total() != n {
		t.Fatalf("writes went on after the agent stopped: %d, then %d", n, rv.total())
	}
	if got := stateOf(a, rs[0]); got != fleet.SecretUnresolved {
		t.Fatalf("state = %q, want %q", got, fleet.SecretUnresolved)
	}
}

func TestARevocationThatLeavesTheSnapshotIsNeitherUndoneNorDropped(t *testing.T) {
	rs := revocations()
	c := &scriptedControl{snapshots: []fleet.Snapshot{withRevocations(snap(1), rs...), snap(2)}}
	rv := &fakeRevoker{script: map[fleet.SecretRevocation][]error{rs[1]: {errors.New("down"), errors.New("down"), errors.New("down")}}}
	a := revocationAgent(t, c, nil, rv)
	for range 2 {
		if err := a.Reconcile(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if got := stateOf(a, rs[0]); got != fleet.SecretApplied {
		t.Fatalf("an applied revocation that left the snapshot is %q, want it to stay %q", got, fleet.SecretApplied)
	}
	if got := stateOf(a, rs[1]); got != fleet.SecretUnresolved {
		t.Fatalf("a pending revocation that left the snapshot is %q, want it kept as %q", got, fleet.SecretUnresolved)
	}
	run(t, a)
	eventually(t, "the pending revocation to be written although it left the snapshot", func() bool { return stateOf(a, rs[1]) == fleet.SecretApplied })
	if n := rv.count(rs[0]); n != 1 {
		t.Fatalf("the applied revocation was written %d times, want once", n)
	}
}

func TestWithoutARevokerEveryRevocationIsUnresolvedAndNeverApplied(t *testing.T) {
	rs := revocations()
	c := &scriptedControl{snapshots: []fleet.Snapshot{withRevocations(snap(1), rs...)}}
	a := revocationAgent(t, c, nil, nil)
	if err := a.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	run(t, a)
	time.Sleep(50 * time.Millisecond)
	states := a.SecretStates()
	if len(states) != len(rs) {
		t.Fatalf("states = %v, want one per revocation", states)
	}
	for _, r := range rs {
		if states[r] != fleet.SecretUnresolved {
			t.Fatalf("without a revoker a revocation is %q, want %q", states[r], fleet.SecretUnresolved)
		}
	}
}
