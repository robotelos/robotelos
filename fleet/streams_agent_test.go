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

// watchedControl is a control plane that can push revisions and take observations. A test makes a
// revision announced, breaks the streams, or turns a capability off.
type watchedControl struct {
	*scriptedControl

	mu          sync.Mutex
	noWatch     bool
	noObserve   bool
	watchErr    error
	events      chan fleet.WatchEvent
	watchOpens  atomic.Int64
	waits       atomic.Int64
	sessions    []*fakeSession
	observeErr  error
	observeOpen atomic.Int64
}

func newWatched(c *scriptedControl) *watchedControl {
	return &watchedControl{scriptedControl: c, events: make(chan fleet.WatchEvent, 16)}
}

func (w *watchedControl) WaitRevision(ctx context.Context, after int64, maxWait time.Duration) (int64, error) {
	w.waits.Add(1)
	return w.scriptedControl.WaitRevision(ctx, after, maxWait)
}

type fakeWatch struct {
	events chan fleet.WatchEvent
	done   chan struct{}
	once   sync.Once
}

func (f *fakeWatch) Next() (fleet.WatchEvent, error) {
	select {
	case ev := <-f.events:
		return ev, nil
	case <-f.done:
		return fleet.WatchEvent{}, io.EOF
	}
}
func (f *fakeWatch) Close() error { f.once.Do(func() { close(f.done) }); return nil }

func (w *watchedControl) Watch(_ context.Context, _ int64) (fleet.WatchStream, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.watchOpens.Add(1)
	if w.noWatch {
		return nil, fleet.ErrNoStream
	}
	if w.watchErr != nil {
		return nil, w.watchErr
	}
	return &fakeWatch{events: w.events, done: make(chan struct{})}, nil
}

// fakeSession records what the agent sends on an observation stream.
type fakeSession struct {
	mu         sync.Mutex
	epoch      string
	messages   []string
	states     [][]fleet.ObservedObject
	upserts    []fleet.ObservedObject
	deletes    []string
	seqs       []int64
	heartbeats int
	done       chan struct{}
	once       sync.Once
	acked      atomic.Int64
}

func (s *fakeSession) record(kind string, seq int64) {
	s.messages = append(s.messages, kind)
	if seq > 0 {
		s.seqs = append(s.seqs, seq)
		s.acked.Store(seq)
	}
}

func (s *fakeSession) SendState(seq int64, objs []fleet.ObservedObject) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.record("state", seq)
	s.states = append(s.states, append([]fleet.ObservedObject(nil), objs...))
	return nil
}

func (s *fakeSession) SendUpsert(seq int64, o fleet.ObservedObject) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.record("upsert", seq)
	s.upserts = append(s.upserts, o)
	return nil
}

func (s *fakeSession) SendDelete(seq int64, kind, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.record("delete", seq)
	s.deletes = append(s.deletes, kind+"/"+name)
	return nil
}

func (s *fakeSession) SendHeartbeat() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.messages = append(s.messages, "heartbeat")
	s.heartbeats++
	return nil
}
func (s *fakeSession) Acked() int64          { return s.acked.Load() }
func (s *fakeSession) Done() <-chan struct{} { return s.done }
func (s *fakeSession) Err() error            { return errors.New("the stream broke") }
func (s *fakeSession) Close() error          { s.once.Do(func() { close(s.done) }); return nil }
func (s *fakeSession) kill()                 { _ = s.Close() }

func (s *fakeSession) snapshot() (msgs []string, states [][]fleet.ObservedObject, upserts []fleet.ObservedObject, deletes []string, hb int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.messages...), s.states, append([]fleet.ObservedObject(nil), s.upserts...), append([]string(nil), s.deletes...), s.heartbeats
}

func (w *watchedControl) Observe(_ context.Context, epoch, _ string) (fleet.ObserveSession, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.observeOpen.Add(1)
	if w.noObserve {
		return nil, fleet.ErrNoStream
	}
	if w.observeErr != nil {
		return nil, w.observeErr
	}
	s := &fakeSession{epoch: epoch, done: make(chan struct{})}
	w.sessions = append(w.sessions, s)
	return s, nil
}

func (w *watchedControl) session(i int) *fakeSession {
	w.mu.Lock()
	defer w.mu.Unlock()
	if i >= len(w.sessions) {
		return nil
	}
	return w.sessions[i]
}

func streamAgent(t *testing.T, w *watchedControl, rt fleet.Runtime, infra fleet.Infra, o fleet.Options) *fleet.Agent {
	t.Helper()
	if o.MinBackoff == 0 {
		o.MinBackoff, o.MaxBackoff = time.Millisecond, 5*time.Millisecond
	}
	if o.WaitTimeout == 0 {
		o.WaitTimeout = 20 * time.Millisecond
	}
	if o.ResyncEvery == 0 {
		o.ResyncEvery = time.Hour
	}
	o.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	a, err := fleet.New(w, rt, infra, nil, o)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func run(t *testing.T, a *fleet.Agent) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = a.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestTheAgentFollowsTheRevisionStreamAndDoesNotPoll(t *testing.T) {
	it := release(1, `{"v":1}`)
	c := newWatched(&scriptedControl{snapshots: []fleet.Snapshot{snap(0), snap(1, it)}}) // the agent syncs once at start
	rt := newRecordingRuntime()
	run(t, streamAgent(t, c, rt, nil, fleet.Options{}))
	eventually(t, "the stream to open", func() bool { return c.watchOpens.Load() >= 1 })
	rt.mu.Lock()
	acted := len(rt.loaded)
	rt.mu.Unlock()
	if acted != 0 {
		t.Fatal("the agent acted before it was told of a change")
	}
	c.events <- fleet.WatchEvent{Revision: 1}
	eventually(t, "the change to be applied", func() bool { rt.mu.Lock(); defer rt.mu.Unlock(); return rt.loaded[it.Key()] == it.Digest })
	if c.waits.Load() != 0 {
		t.Fatalf("the agent long-polled %d times while a stream was available", c.waits.Load())
	}
}

func TestABookmarkIsNotAChangeUnlessItCarriesANewRevision(t *testing.T) {
	it := release(1, `{"v":1}`)
	sc := &scriptedControl{snapshots: []fleet.Snapshot{snap(0), snap(1, it)}}
	c := newWatched(sc)
	a := streamAgent(t, c, newRecordingRuntime(), nil, fleet.Options{})
	run(t, a)
	eventually(t, "the stream to open", func() bool { return c.watchOpens.Load() >= 1 })
	c.events <- fleet.WatchEvent{Revision: 0, Bookmark: true}
	time.Sleep(100 * time.Millisecond)
	if a.Accepted() != 0 {
		t.Fatal("a bookmark of the revision the agent has made it fetch a snapshot")
	}
	c.events <- fleet.WatchEvent{Revision: 1, Bookmark: true} // a bookmark that is ahead means a change was missed
	eventually(t, "a missed change to be found", func() bool { return a.Accepted() == 1 })
}

func TestTheAgentFallsBackToTheLongPollWhenTheTransportHasNoStream(t *testing.T) {
	it := release(1, `{"v":1}`)
	sc := &scriptedControl{snapshots: []fleet.Snapshot{snap(1, it)}, revision: 1}
	c := newWatched(sc)
	c.noWatch = true
	rt := newRecordingRuntime()
	run(t, streamAgent(t, c, rt, nil, fleet.Options{}))
	eventually(t, "the long poll to deliver the change", func() bool { rt.mu.Lock(); defer rt.mu.Unlock(); return rt.loaded[it.Key()] == it.Digest })
	if c.waits.Load() == 0 {
		t.Fatal("the agent did not long-poll when it had no stream")
	}
	opens := c.watchOpens.Load()
	time.Sleep(150 * time.Millisecond)
	if got := c.watchOpens.Load(); got > opens+2 {
		t.Fatalf("the agent asked for a stream %d times in 150 ms: a transport without streams must not be asked again at once", got-opens)
	}
}

func TestAStreamThatBreaksIsOpenedAgainWithBackoffAndTheAgentStillConverges(t *testing.T) {
	it := release(1, `{"v":1}`)
	sc := &scriptedControl{snapshots: []fleet.Snapshot{snap(1, it)}, revision: 1}
	c := newWatched(sc)
	c.watchErr = errors.New("unavailable")
	rt := newRecordingRuntime()
	run(t, streamAgent(t, c, rt, nil, fleet.Options{}))
	eventually(t, "the long poll to carry the agent while the stream is broken", func() bool { rt.mu.Lock(); defer rt.mu.Unlock(); return rt.loaded[it.Key()] == it.Digest })
	c.mu.Lock()
	c.watchErr = nil
	c.mu.Unlock()
	opens := c.watchOpens.Load()
	eventually(t, "the stream to be opened again", func() bool { return c.watchOpens.Load() > opens })
}

func unaryStatuses(c *watchedControl) int {
	c.scriptedControl.mu.Lock()
	defer c.scriptedControl.mu.Unlock()
	return len(c.statuses)
}

func unaryPools(c *watchedControl) int {
	c.scriptedControl.mu.Lock()
	defer c.scriptedControl.mu.Unlock()
	return len(c.pools)
}

func TestTheAgentReportsOnTheObserveStreamInsteadOfCallingTheUnaryReports(t *testing.T) {
	it := release(1, `{"v":1}`)
	c := newWatched(&scriptedControl{snapshots: []fleet.Snapshot{snap(1, it)}})
	a := streamAgent(t, c, newRecordingRuntime(), nil, fleet.Options{})
	if err := a.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := c.session(0)
	if s == nil {
		t.Fatal("the agent did not open an observation stream")
	}
	msgs, states, _, _, _ := s.snapshot()
	if len(msgs) != 1 || msgs[0] != "state" || len(states[0]) != 1 {
		t.Fatalf("messages = %v, states = %v, want the state of the world first", msgs, states)
	}
	o := states[0][0]
	if o.Kind != "release" || o.Name != it.Key() || o.Phase != "Ready" || o.Digest != it.Digest || o.Generation != it.Generation {
		t.Fatalf("observed = %+v, want the release the agent applied", o)
	}
	if unaryStatuses(c) != 0 {
		t.Fatal("the agent also sent a unary status report while it had a stream")
	}
}

func TestOnlyChangesAreSentAndEachHasAHigherSequence(t *testing.T) {
	v1, other := release(1, `{"v":1}`), release(1, `{"v":9}`)
	other.AgentID = "agent-2"
	c := newWatched(&scriptedControl{snapshots: []fleet.Snapshot{snap(1, v1), snap(1, v1), snap(2, v1, other)}})
	a := streamAgent(t, c, newRecordingRuntime(), nil, fleet.Options{})
	for range 3 {
		if err := a.Reconcile(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	msgs, _, upserts, _, _ := c.session(0).snapshot()
	if len(msgs) != 2 || msgs[0] != "state" || msgs[1] != "upsert" || len(upserts) != 1 || upserts[0].Name != other.Key() {
		t.Fatalf("messages = %v, upserts = %+v, want the state, then only the new release (a repeated snapshot sends nothing)", msgs, upserts)
	}
	s := c.session(0)
	s.mu.Lock()
	seqs := append([]int64(nil), s.seqs...)
	s.mu.Unlock()
	for i := 1; i < len(seqs); i++ {
		if seqs[i] <= seqs[i-1] {
			t.Fatalf("sequences = %v, want them to rise", seqs)
		}
	}
}

func TestAPoolThatBecomesReadyIsSentAsAChange(t *testing.T) {
	s := snap(1, release(1, `{"v":1}`))
	s.Pools = []fleet.Pool{{ID: "p1", Name: "shared", Generation: 1}}
	s.Digest = s.ComputeDigest()
	c := newWatched(&scriptedControl{snapshots: []fleet.Snapshot{s}})
	infra := &changingInfra{}
	a := streamAgent(t, c, newRecordingRuntime(), infra, fleet.Options{})
	if err := a.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	infra.setReady(2)
	if err := a.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, states, upserts, _, _ := c.session(0).snapshot()
	var pools []fleet.ObservedObject
	for _, st := range states {
		for _, o := range st {
			if o.Kind == "pool" {
				pools = append(pools, o)
			}
		}
	}
	for _, o := range upserts {
		if o.Kind == "pool" {
			pools = append(pools, o)
		}
	}
	if len(pools) != 2 || pools[0].ReadyReplicas != 0 || pools[1].ReadyReplicas != 2 || pools[1].Name != "p1" {
		t.Fatalf("pool observations = %+v, want not ready, then 2 ready", pools)
	}
	if unaryPools(c) != 0 {
		t.Fatal("pool status also went by the unary call")
	}
}

func TestABrokenObserveStreamIsReplacedByANewEpochThatCarriesEverything(t *testing.T) {
	v1, v2 := release(1, `{"v":1}`), release(1, `{"v":2}`)
	v2.AgentID = "agent-2"
	c := newWatched(&scriptedControl{snapshots: []fleet.Snapshot{snap(1, v1), snap(2, v1, v2)}})
	a := streamAgent(t, c, newRecordingRuntime(), nil, fleet.Options{})
	if err := a.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	c.session(0).kill()
	if err := a.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	s1 := c.session(1)
	if s1 == nil || s1.epoch == c.session(0).epoch {
		t.Fatalf("the replacement stream = %+v, want one with a new epoch", s1)
	}
	_, states, _, _, _ := s1.snapshot()
	if len(states) != 1 || len(states[0]) != 2 {
		t.Fatalf("the new stream started with %v, want the state of the world with both releases", states)
	}
}

func TestWithoutAnObserveStreamTheUnaryReportsCarryEverythingAndTheStreamIsNotAskedForAtOnceAgain(t *testing.T) {
	it := release(1, `{"v":1}`)
	c := newWatched(&scriptedControl{snapshots: []fleet.Snapshot{snap(1, it)}})
	c.noObserve = true
	a := streamAgent(t, c, newRecordingRuntime(), nil, fleet.Options{})
	for range 4 {
		if err := a.Reconcile(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if unaryStatuses(c) != 4 {
		t.Fatalf("unary status reports = %d, want one per reconcile", unaryStatuses(c))
	}
	if c.observeOpen.Load() > 2 {
		t.Fatalf("the agent asked for an observe stream %d times in four reconciles", c.observeOpen.Load())
	}
}

func TestAReleaseThatIsNoLongerServedIsDeletedFromTheObservation(t *testing.T) {
	v1, v2 := release(1, `{"v":1}`), release(1, `{"v":2}`)
	v2.AgentID = "agent-2"
	c := newWatched(&scriptedControl{snapshots: []fleet.Snapshot{snap(1, v1, v2), snap(2, v1)}})
	a := streamAgent(t, c, newRecordingRuntime(), nil, fleet.Options{})
	for range 2 {
		if err := a.Reconcile(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	_, _, _, deletes, _ := c.session(0).snapshot()
	if len(deletes) != 1 || deletes[0] != "release/"+v2.Key() {
		t.Fatalf("deletes = %v, want the release that is gone", deletes)
	}
}

func TestAnIdleAgentSaysItIsAlive(t *testing.T) {
	c := newWatched(&scriptedControl{snapshots: []fleet.Snapshot{snap(1)}})
	a := streamAgent(t, c, newRecordingRuntime(), nil, fleet.Options{HeartbeatEvery: 20 * time.Millisecond})
	if err := a.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	run(t, a)
	eventually(t, "a heartbeat", func() bool { _, _, _, _, hb := c.session(0).snapshot(); return hb >= 2 })
}

// How soon the control plane learns that a pool became ready. With unary reports the agent
// samples the pools every ObserveEvery; with an observation stream a sample is cheap (only a
// change is sent), so the agent samples faster.
func poolReadyLatency(t *testing.T, c *watchedControl, opts fleet.Options) time.Duration {
	t.Helper()
	s := snap(1, release(1, `{"v":1}`))
	s.Pools = []fleet.Pool{{ID: "p1", Name: "shared", Generation: 1}}
	s.Digest = s.ComputeDigest()
	c.snapshots = []fleet.Snapshot{s}
	infra := &changingInfra{}
	run(t, streamAgent(t, c, newRecordingRuntime(), infra, opts))
	time.Sleep(150 * time.Millisecond) // the agent has started and reported the pool not ready
	ready := time.Now()
	infra.setReady(2)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if sess := c.session(0); sess != nil {
			_, _, ups, _, _ := sess.snapshot()
			for _, o := range ups {
				if o.Kind == "pool" && o.ReadyReplicas == 2 {
					return time.Since(ready)
				}
			}
		}
		if c.poolReports(2) > 0 {
			return time.Since(ready)
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("the pool's readiness was never reported")
	return 0
}

func TestAnObservationStreamLetsTheAgentSampleItsPoolsFasterThanTheUnaryReportsDid(t *testing.T) {
	unary := newWatched(&scriptedControl{})
	unary.noObserve = true
	slow := poolReadyLatency(t, unary, fleet.Options{ObserveEvery: 600 * time.Millisecond, StreamObserveEvery: 40 * time.Millisecond})

	streamed := newWatched(&scriptedControl{})
	fast := poolReadyLatency(t, streamed, fleet.Options{ObserveEvery: 600 * time.Millisecond, StreamObserveEvery: 40 * time.Millisecond})

	t.Logf("a pool becomes ready: reported after %v with unary reports, after %v on the observation stream", slow.Round(time.Millisecond), fast.Round(time.Millisecond))
	if fast > slow/3 {
		t.Fatalf("on the stream %v, with unary reports %v: the stream must be much faster", fast, slow)
	}
}
