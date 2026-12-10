// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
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

// blockingRevoker is a database that does not answer: every write waits until its context ends.
type blockingRevoker struct{ calls atomic.Int64 }

func (b *blockingRevoker) Revoke(ctx context.Context, _ fleet.SecretRevocation) error {
	b.calls.Add(1)
	<-ctx.Done()
	return ctx.Err()
}

func budgetOptions(rv fleet.SecretRevoker, budget time.Duration) fleet.Options {
	return fleet.Options{
		MinBackoff: time.Millisecond, MaxBackoff: 5 * time.Millisecond, WaitTimeout: 5 * time.Millisecond, ResyncEvery: time.Hour,
		RevokeMinBackoff: 20 * time.Millisecond, RevokeMaxBackoff: 40 * time.Millisecond, RevokePassBudget: budget,
		SecretRevoker: rv, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

// One pass over the pending writes has one time budget: a database that hangs costs it once, not once per entry, and
// the pass stops at the first timeout.
func TestAPassOverPendingWritesEndsWithinItsBudget(t *testing.T) {
	rs := append(revocations(), fleet.SecretRevocation{AccountID: "acc-1", Environment: "stg", SecretRef: "secret://models/m-3", VersionID: "sv_03"})
	c := &scriptedControl{snapshots: []fleet.Snapshot{withRevocations(snap(1, release(1, `{"v":1}`)), rs...)}}
	rv := &blockingRevoker{}
	rt := newRecordingRuntime()
	a, err := fleet.New(c, rt, nil, nil, budgetOptions(rv, 50*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := a.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("a reconcile with a hanging revoker took %v, want about the budget of 50ms", d)
	}
	if n := rv.calls.Load(); n != 1 {
		t.Fatalf("writes in the pass = %d, want 1: the pass stops at the first timeout", n)
	}
	for _, r := range rs {
		if got := stateOf(a, r); got != fleet.SecretUnresolved {
			t.Fatalf("state = %q, want %q", got, fleet.SecretUnresolved)
		}
	}
	rt.mu.Lock()
	loaded := len(rt.loaded)
	rt.mu.Unlock()
	if loaded != 1 {
		t.Fatal("the release was not activated after the bounded pass")
	}
}

// While the database hangs, the loop goes on: it says it is alive and keeps trying the writes on their backoff.
func TestAHangingRevokerDoesNotStopTheLoop(t *testing.T) {
	rs := revocations()
	c := newWatched(&scriptedControl{snapshots: []fleet.Snapshot{withRevocations(snap(1), rs...)}})
	rv := &blockingRevoker{}
	o := budgetOptions(rv, 30*time.Millisecond)
	o.HeartbeatEvery, o.WaitTimeout = 20*time.Millisecond, 20*time.Millisecond
	a, err := fleet.New(c, newRecordingRuntime(), nil, nil, o)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	run(t, a)
	eventually(t, "heartbeats while the revoker hangs", func() bool { _, _, _, _, hb := c.session(0).snapshot(); return hb >= 3 })
	eventually(t, "the writes to be tried again", func() bool { return rv.calls.Load() >= 3 })
	for _, r := range rs {
		if got := stateOf(a, r); got != fleet.SecretUnresolved {
			t.Fatalf("state = %q, want %q", got, fleet.SecretUnresolved)
		}
	}
}

// aliveProbe is a revoker that records, when a write starts, the last message the agent sent on its observation stream
// ("" while it has no stream). With block set, every write waits until its budget ends, as a slow database does.
type aliveProbe struct {
	c     *watchedControl
	block bool
	mu    sync.Mutex
	seen  []string
}

func (p *aliveProbe) Revoke(ctx context.Context, _ fleet.SecretRevocation) error {
	last := ""
	if s := p.c.session(0); s != nil {
		if msgs, _, _, _, _ := s.snapshot(); len(msgs) > 0 {
			last = msgs[len(msgs)-1]
		}
	}
	p.mu.Lock()
	p.seen = append(p.seen, last)
	p.mu.Unlock()
	if p.block {
		<-ctx.Done()
		return ctx.Err()
	}
	return nil
}

func (p *aliveProbe) starts() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.seen...)
}

// aliveOptions: a heartbeat interval (4 s) far longer than the revocation backoff (1.2 s), so the rate limited heartbeat
// of the loop does not fire before the retry; the floor of the heartbeat before a write is a tenth of the interval
// (400 ms), well below the backoff, so a busy machine does not hold the retry back. The floor itself is pinned without
// timing by TestTheHeartbeatBeforeADueWriteKeepsItsFloor.
func aliveOptions(rv fleet.SecretRevoker) fleet.Options {
	return fleet.Options{
		HeartbeatEvery: 4 * time.Second, RevokeMinBackoff: 1200 * time.Millisecond, RevokeMaxBackoff: 5 * time.Second,
		RevokePassBudget: 50 * time.Millisecond, SecretRevoker: rv,
	}
}

func heartbeatsOf(c *watchedControl) int {
	s := c.session(0)
	if s == nil {
		return 0
	}
	_, _, _, _, hb := s.snapshot()
	return hb
}

// A retry of a pending revocation in the loop starts only after the agent said it is alive, so a database that uses the
// whole pass budget does not make the control plane hear nothing for longer than a heartbeat interval.
func TestTheLoopSaysItIsAliveBeforeItRetriesAPendingRevocation(t *testing.T) {
	rs := revocations()
	c := newWatched(&scriptedControl{snapshots: []fleet.Snapshot{snap(1), withRevocations(snap(2), rs[0])}, revision: 2})
	rv := &aliveProbe{c: c, block: true}
	a := streamAgent(t, c, newRecordingRuntime(), nil, aliveOptions(rv))
	// The first reconcile opens the stream; the second writes the revocation, which fails, so it is due again in the loop
	// after the backoff (1.2 s), well after the agent's last send plus the floor (400 ms).
	for range 2 {
		if err := a.Reconcile(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	run(t, a)
	eventually(t, "the pending revocation to be tried again in the loop", func() bool { return len(rv.starts()) >= 2 })
	if got := rv.starts(); got[1] != "heartbeat" {
		t.Fatalf("the retry in the loop started with %q as the last message on the stream, want a heartbeat", got[1])
	}
}

// Without a write that is due, the loop sends no heartbeat beyond the ones it sent before.
func TestWithoutADueRevocationTheLoopSendsNoExtraHeartbeat(t *testing.T) {
	for name, rs := range map[string][]fleet.SecretRevocation{"no revocation": nil, "every revocation applied": revocations()} {
		t.Run(name, func(t *testing.T) {
			c := newWatched(&scriptedControl{snapshots: []fleet.Snapshot{withRevocations(snap(1), rs...)}, revision: 1})
			rv := &fakeRevoker{}
			a := streamAgent(t, c, newRecordingRuntime(), nil, aliveOptions(rv))
			if err := a.Reconcile(context.Background()); err != nil {
				t.Fatal(err)
			}
			run(t, a)
			eventually(t, "the loop to run", func() bool { return c.watchOpens.Load() >= 1 })
			time.Sleep(1500 * time.Millisecond) // longer than the floor and the backoff, shorter than the interval
			if hb := heartbeatsOf(c); hb != 0 {
				t.Fatalf("heartbeats = %d within less than half the interval and with no write due, want 0", hb)
			}
		})
	}
}

// Writes that fail at once and come due again and again do not flood the stream: a heartbeat before a write needs a
// tenth of the heartbeat interval since the agent last sent anything.
func TestHeartbeatsBeforeFastFailingWritesAreBounded(t *testing.T) {
	var rs []fleet.SecretRevocation
	for i := range 20 {
		rs = append(rs, fleet.SecretRevocation{AccountID: "acc-1", Environment: "dev", SecretRef: "secret://models/m", VersionID: "sv_" + string(rune('a'+i))})
	}
	c := newWatched(&scriptedControl{snapshots: []fleet.Snapshot{withRevocations(snap(1), rs...)}, revision: 1})
	rv := &fakeRevoker{always: errors.New("down")}
	const every = 200 * time.Millisecond
	o := fleet.Options{HeartbeatEvery: every, RevokeMinBackoff: time.Millisecond, RevokeMaxBackoff: 2 * time.Millisecond, SecretRevoker: rv}
	a := streamAgent(t, c, newRecordingRuntime(), nil, o)
	start := time.Now()
	if err := a.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = a.Run(ctx) }()
	const passes = 40
	eventually(t, "many passes of failing writes", func() bool { return rv.total() >= passes*len(rs) })
	cancel()
	<-done
	elapsed := time.Since(start)
	hb := heartbeatsOf(c)
	if bound := int(elapsed/(every/10)) + 1; hb > bound {
		t.Fatalf("%d heartbeats in %v over at least %d passes, want at most %d (one per tenth of the interval)", hb, elapsed, passes, bound)
	}
	if hb == 0 {
		t.Fatal("no heartbeat was sent while writes kept failing")
	}
}

// A reconcile that brings a new revocation says the agent is alive before it writes it, once the agent has a stream.
// The first reconcile has none yet, so it sends no heartbeat.
func TestAReconcileSaysItIsAliveBeforeItWritesANewRevocation(t *testing.T) {
	rs := revocations()
	c := newWatched(&scriptedControl{snapshots: []fleet.Snapshot{withRevocations(snap(1), rs[0]), withRevocations(snap(2), rs...)}})
	rv := &aliveProbe{c: c}
	a := streamAgent(t, c, newRecordingRuntime(), nil, aliveOptions(rv))
	if err := a.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if hb := heartbeatsOf(c); hb != 0 {
		t.Fatalf("the first reconcile sent %d heartbeats, want none: it has no stream when it writes", hb)
	}
	time.Sleep(800 * time.Millisecond) // more than the floor (400 ms), less than the interval (4 s)
	if err := a.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := rv.starts()
	if len(got) != 2 {
		t.Fatalf("writes = %d, want 2 (one per reconcile, each for a new revocation)", len(got))
	}
	if got[0] != "" {
		t.Fatalf("the first write started with %q as the last message, want no stream yet", got[0])
	}
	if got[1] != "heartbeat" {
		t.Fatalf("the write of the second reconcile started with %q as the last message on the stream, want a heartbeat", got[1])
	}
}
