// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	fleetv1 "github.com/robotelos/robotelos/api/robotelos/fleet/v1"
	"github.com/robotelos/robotelos/fleet"
)

// scriptedControl serves snapshots from a list and records what the agent reports.
type scriptedControl struct {
	mu        sync.Mutex
	snapshots []fleet.Snapshot
	failNext  int
	statuses  [][]fleet.StatusReport
	pools     [][]fleet.PoolStatus
	revision  int64
}

func (c *scriptedControl) WaitRevision(_ context.Context, _ int64, _ time.Duration) (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.failNext > 0 {
		c.failNext--
		return 0, errors.New("unreachable")
	}
	return c.revision, nil
}

func (c *scriptedControl) Snapshot(context.Context) (fleet.Snapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.failNext > 0 {
		c.failNext--
		return fleet.Snapshot{}, errors.New("unreachable")
	}
	s := c.snapshots[0]
	if len(c.snapshots) > 1 {
		c.snapshots = c.snapshots[1:]
	}
	return s, nil
}

func (c *scriptedControl) ReportStatus(_ context.Context, r []fleet.StatusReport) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.statuses = append(c.statuses, r)
	return nil
}

func (c *scriptedControl) ReportPools(_ context.Context, r []fleet.PoolStatus) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pools = append(c.pools, r)
	return nil
}

func (c *scriptedControl) lastStatus(t *testing.T) fleet.StatusReport {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.statuses) == 0 || len(c.statuses[len(c.statuses)-1]) == 0 {
		t.Fatal("no status was reported")
	}
	last := c.statuses[len(c.statuses)-1]
	return last[len(last)-1]
}

type recordingRuntime struct {
	mu      sync.Mutex
	loaded  map[string]string
	calls   []string
	failFor map[string]bool
}

func newRecordingRuntime() *recordingRuntime {
	return &recordingRuntime{loaded: map[string]string{}, failFor: map[string]bool{}}
}

func (r *recordingRuntime) Load(_ context.Context, it fleet.Item) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, "load "+it.Key())
	if r.failFor[it.Digest] {
		return errors.New("rejected")
	}
	r.loaded[it.Key()] = it.Digest
	return nil
}
func (r *recordingRuntime) Probe(context.Context, string) error { return nil }
func (r *recordingRuntime) Unload(_ context.Context, key string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, "unload "+key)
	delete(r.loaded, key)
	return nil
}

func snap(revision int64, items ...fleet.Item) fleet.Snapshot {
	s := fleet.Snapshot{FleetID: "f1", Revision: revision, Items: items, Pools: []fleet.Pool{}}
	if items == nil {
		s.Items = []fleet.Item{}
	}
	s.Digest = s.ComputeDigest()
	return s
}

func release(generation int64, artifact string) fleet.Item {
	it := item(artifact)
	it.Generation = generation
	return it
}

func newAgent(t *testing.T, c fleet.Control, rt fleet.Runtime, infra fleet.Infra, cache fleet.Cache) *fleet.Agent {
	t.Helper()
	a, err := fleet.New(c, rt, infra, cache, fleet.Options{MinBackoff: time.Millisecond, MaxBackoff: 5 * time.Millisecond, WaitTimeout: 5 * time.Millisecond, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestAgentActivatesReportsAndSkipsWhatIsDone(t *testing.T) {
	it := release(1, `{"v":1}`)
	c := &scriptedControl{snapshots: []fleet.Snapshot{snap(1, it)}}
	rt := newRecordingRuntime()
	a := newAgent(t, c, rt, nil, nil)
	if err := a.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if rt.loaded[it.Key()] != it.Digest {
		t.Fatalf("loaded %v", rt.loaded)
	}
	if st := c.lastStatus(t); st.Phase != "Ready" || st.Digest != it.Digest || st.Generation != 1 {
		t.Fatalf("status = %+v", st)
	}
	before := len(rt.calls)
	if err := a.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(rt.calls) != before {
		t.Fatalf("an unchanged snapshot caused calls: %v", rt.calls[before:])
	}
	if a.Accepted() != 1 || a.State()[it.Key()].Phase != "Ready" {
		t.Fatalf("accepted %d, state %+v", a.Accepted(), a.State())
	}
}

func TestAgentNeverGoesBackToAnOlderSnapshot(t *testing.T) {
	newer, older := release(2, `{"v":2}`), release(1, `{"v":1}`)
	c := &scriptedControl{snapshots: []fleet.Snapshot{snap(5, newer), snap(3, older)}}
	rt := newRecordingRuntime()
	a := newAgent(t, c, rt, nil, nil)
	for range 2 {
		if err := a.Reconcile(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if rt.loaded[newer.Key()] != newer.Digest || a.Accepted() != 5 {
		t.Fatalf("an older snapshot replaced the newer: loaded %v, accepted %d", rt.loaded, a.Accepted())
	}
}

func TestAgentRefusesATamperedSnapshotAndKeepsLastKnownGood(t *testing.T) {
	good, next := release(1, `{"v":1}`), release(2, `{"v":2}`)
	tampered := snap(2, next)
	tampered.Items[0].Artifact = `{"v":"evil"}` // the snapshot digest no longer matches
	c := &scriptedControl{snapshots: []fleet.Snapshot{snap(1, good), tampered}}
	rt := newRecordingRuntime()
	a := newAgent(t, c, rt, nil, nil)
	if err := a.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := a.Reconcile(context.Background()); err == nil {
		t.Fatal("a snapshot that does not match its digest was accepted")
	}
	if rt.loaded[good.Key()] != good.Digest || a.Accepted() != 1 {
		t.Fatalf("the last known good changed: %v, accepted %d", rt.loaded, a.Accepted())
	}
}

func TestAgentReportsWhyAReleaseWasNotActivated(t *testing.T) {
	good := release(1, `{"v":1}`)
	corrupt := release(2, `{"v":2}`)
	corrupt.Artifact = `{"v":"other"}` // does not match its digest
	future := release(2, `{"v":3}`)
	future.SchemaVersion = fleet.SupportedSchemaVersion + 1
	refused := release(2, `{"v":4}`)
	for name, tc := range map[string]struct {
		item  fleet.Item
		phase string
	}{"a corrupt artifact": {corrupt, "Degraded"}, "a newer schema": {future, "Blocked"}, "a runtime that refuses it": {refused, "Degraded"}} {
		c := &scriptedControl{snapshots: []fleet.Snapshot{snap(1, good), snap(2, tc.item)}}
		rt := newRecordingRuntime()
		rt.failFor[refused.Digest] = true
		a := newAgent(t, c, rt, nil, nil)
		for range 2 {
			if err := a.Reconcile(context.Background()); err != nil {
				t.Fatal(err)
			}
		}
		st := c.lastStatus(t)
		if st.Phase != tc.phase || st.Message == "" || st.Generation != 2 {
			t.Errorf("%s: status = %+v, want %s with a message at generation 2", name, st, tc.phase)
		}
		if rt.loaded[good.Key()] != good.Digest {
			t.Errorf("%s: the last known good was replaced: %v", name, rt.loaded)
		}
	}
}

func TestAgentUnloadsRevokedAndNoLongerAskedReleases(t *testing.T) {
	a1, a2 := release(1, `{"a":1}`), release(1, `{"a":2}`)
	a2.AgentID = "agent-2"
	revoked := a1
	revoked.State, revoked.Generation = "REVOKED", 2
	c := &scriptedControl{snapshots: []fleet.Snapshot{snap(1, a1, a2), snap(2, revoked), snap(3)}}
	rt := newRecordingRuntime()
	a := newAgent(t, c, rt, nil, nil)
	for i := range 3 {
		if err := a.Reconcile(context.Background()); err != nil {
			t.Fatal(err)
		}
		switch i {
		case 0:
			if len(rt.loaded) != 2 {
				t.Fatalf("loaded %v", rt.loaded)
			}
		case 1:
			if _, ok := rt.loaded[a1.Key()]; ok {
				t.Fatal("a revoked release is still loaded")
			}
			if st := c.statuses[len(c.statuses)-1]; st[0].Phase != "Applied" {
				t.Fatalf("a revocation reports Applied once unloaded, got %+v", st)
			}
		case 2:
			if len(rt.loaded) != 0 {
				t.Fatalf("releases the fleet is no longer asked to serve remain loaded: %v", rt.loaded)
			}
		}
	}
}

type memoryCache struct {
	snap fleet.Snapshot
	ok   bool
	err  error
}

func (m *memoryCache) Load() (fleet.Snapshot, bool, error) { return m.snap, m.ok, m.err }
func (m *memoryCache) Store(s fleet.Snapshot) error        { m.snap, m.ok = s, true; return nil }

func TestAgentServesFromTheCacheWithoutTheControlPlane(t *testing.T) {
	it := release(1, `{"v":1}`)
	cache := &memoryCache{snap: snap(4, it), ok: true}
	rt := newRecordingRuntime()
	a := newAgent(t, &scriptedControl{failNext: 100, snapshots: []fleet.Snapshot{snap(1)}}, rt, nil, cache)
	if err := a.Restore(context.Background()); err != nil {
		t.Fatal(err)
	}
	if rt.loaded[it.Key()] != it.Digest || a.Accepted() != 4 {
		t.Fatalf("a restart did not restore the cached snapshot: %v, accepted %d", rt.loaded, a.Accepted())
	}
	for name, bad := range map[string]*memoryCache{
		"an unreadable cache": {err: errors.New("disk")},
		"a tampered cache":    {snap: fleet.Snapshot{Revision: 9, Digest: "sha256:bad", Items: []fleet.Item{it}}, ok: true},
	} {
		rt := newRecordingRuntime()
		a := newAgent(t, &scriptedControl{snapshots: []fleet.Snapshot{snap(1)}}, rt, nil, bad)
		if err := a.Restore(context.Background()); err != nil || len(rt.loaded) != 0 || a.Accepted() != 0 {
			t.Errorf("%s: err %v, loaded %v, accepted %d: it must be ignored", name, err, rt.loaded, a.Accepted())
		}
	}
}

func TestRunRetriesAfterFailuresAndStopsWithItsContext(t *testing.T) {
	it := release(1, `{"v":1}`)
	c := &scriptedControl{failNext: 3, revision: 1, snapshots: []fleet.Snapshot{snap(1, it)}}
	rt := newRecordingRuntime()
	cache := &memoryCache{}
	a := newAgent(t, c, rt, nil, cache)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx) }()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		rt.mu.Lock()
		ok := rt.loaded[it.Key()] == it.Digest
		rt.mu.Unlock()
		if ok {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("Run returned %v, want context.Canceled", err)
	}
	if rt.loaded[it.Key()] != it.Digest || !cache.ok {
		t.Fatalf("the agent never converged through the failures: %v, cached %v", rt.loaded, cache.ok)
	}
}

type fakeInfra struct {
	ensured [][]fleet.Pool
	err     error
}

func (f *fakeInfra) Ensure(_ context.Context, p []fleet.Pool) error {
	f.ensured = append(f.ensured, p)
	return f.err
}

func (f *fakeInfra) Observe(context.Context) ([]fleet.PoolStatus, error) {
	return []fleet.PoolStatus{{PoolID: "p1", ObservedGeneration: 1}}, nil
}

func TestAgentProjectsPoolsAndReportsThemSeparately(t *testing.T) {
	it := release(1, `{"v":1}`)
	s := snap(1, it)
	s.Pools = []fleet.Pool{{ID: "p1", Name: "shared", Generation: 1}}
	s.Digest = s.ComputeDigest()
	c := &scriptedControl{snapshots: []fleet.Snapshot{s}}
	infra := &fakeInfra{}
	a := newAgent(t, c, newRecordingRuntime(), infra, nil)
	if err := a.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(infra.ensured) != 1 || infra.ensured[0][0].Name != "shared" || len(c.pools) != 1 {
		t.Fatalf("ensured %v, pool reports %v", infra.ensured, c.pools)
	}
	infra.err = errors.New("kubernetes unavailable")
	if err := a.Reconcile(context.Background()); err == nil {
		t.Fatal("an unavailable infrastructure API was not reported")
	}
	// Releases are served regardless of the infrastructure's health: they are separate dimensions.
	if st := c.lastStatus(t); st.Phase != "Ready" {
		t.Fatalf("a pool failure changed a release's phase to %q", st.Phase)
	}
}

func TestNewRequiresControlAndRuntime(t *testing.T) {
	if _, err := fleet.New(nil, newRecordingRuntime(), nil, nil, fleet.Options{}); err == nil {
		t.Fatal("no control connection was accepted")
	}
	if _, err := fleet.New(&scriptedControl{}, nil, nil, nil, fleet.Options{}); err == nil {
		t.Fatal("no runtime was accepted")
	}
}

// ---- the gRPC client, against a stub coordinator ------------------------------------------------------

type stubCoordinator struct {
	fleetv1.UnimplementedFleetSyncServer
	mu       sync.Mutex
	authHdr  string
	reported []*fleetv1.StatusReport
}

func (s *stubCoordinator) note(ctx context.Context) {
	md, _ := metadata.FromIncomingContext(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	if v := md.Get("authorization"); len(v) > 0 {
		s.authHdr = v[0]
	}
}

func (s *stubCoordinator) WaitRevision(ctx context.Context, r *fleetv1.WaitRevisionRequest) (*fleetv1.WaitRevisionResponse, error) {
	s.note(ctx)
	return &fleetv1.WaitRevisionResponse{Revision: r.GetAfter() + 1}, nil
}

func (s *stubCoordinator) GetSnapshot(ctx context.Context, _ *fleetv1.GetSnapshotRequest) (*fleetv1.Snapshot, error) {
	s.note(ctx)
	want := snap(7, withCandidate(release(2, `{"x":1}`), `{"x":2}`, 30))
	c := want.Items[0].Candidate
	return &fleetv1.Snapshot{FleetId: "f1", Revision: 7, Digest: want.Digest, Items: []*fleetv1.Item{{
		AccountId: "acct-1", AgentId: "agent-1", Environment: "dev",
		Generation: 2, State: "ACTIVE", ReleaseId: "rel-1", Digest: want.Items[0].Digest, SchemaVersion: 1, Artifact: `{"x":1}`,
		Candidate: &fleetv1.Candidate{ReleaseId: c.ReleaseID, Digest: c.Digest, SchemaVersion: int32(c.SchemaVersion), Artifact: c.Artifact, Percent: int32(c.Percent), Match: c.Match},
	}}}, nil
}

func (s *stubCoordinator) ReportStatus(ctx context.Context, r *fleetv1.ReportStatusRequest) (*fleetv1.ReportStatusResponse, error) {
	s.note(ctx)
	s.mu.Lock()
	s.reported = append(s.reported, r.GetReports()...)
	s.mu.Unlock()
	return &fleetv1.ReportStatusResponse{}, nil
}

func (s *stubCoordinator) ReportPools(ctx context.Context, _ *fleetv1.ReportPoolsRequest) (*fleetv1.ReportPoolsResponse, error) {
	s.note(ctx)
	return &fleetv1.ReportPoolsResponse{}, nil
}

func TestGRPCControlSendsItsCredentialAndRoundTripsASnapshot(t *testing.T) {
	stub := &stubCoordinator{}
	server := grpc.NewServer()
	fleetv1.RegisterFleetSyncServer(server, stub)
	l, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = server.Serve(l) }()
	t.Cleanup(server.Stop)

	c, err := fleet.Dial(fleet.DialOptions{Address: l.Addr().String(), Credential: "mfl_secret"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	ctx := context.Background()
	if rev, err := c.WaitRevision(ctx, 4, time.Second); err != nil || rev != 5 {
		t.Fatalf("WaitRevision = %d, %v", rev, err)
	}
	got, err := c.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := got.Verify(); err != nil {
		t.Fatalf("the snapshot does not verify after crossing the wire: %v", err)
	}
	if got.Revision != 7 || len(got.Items) != 1 || got.Items[0].Key() != "acct-1/agent-1/dev" {
		t.Fatalf("snapshot = %+v", got)
	}
	if cand := got.Items[0].Candidate; cand == nil || cand.Percent != 30 || cand.Match != "robotelos.io/channel=preview" || cand.Artifact != `{"x":2}` || cand.ReleaseID != "rel-2" {
		t.Fatalf("the candidate did not cross the wire: %+v", cand)
	}
	if err := c.ReportStatus(ctx, []fleet.StatusReport{{
		AccountID: "acct-1", AgentID: "agent-1", Environment: "dev", Generation: 2, Phase: "Ready", Digest: got.Items[0].Digest,
		CandidateDigest: got.Items[0].Candidate.Digest, CandidatePercent: 30,
	}}); err != nil {
		t.Fatal(err)
	}
	if err := c.ReportPools(ctx, []fleet.PoolStatus{{PoolID: "p1", ObservedGeneration: 1}}); err != nil {
		t.Fatal(err)
	}
	stub.mu.Lock()
	defer stub.mu.Unlock()
	if stub.authHdr != "Bearer mfl_secret" {
		t.Fatalf("authorization = %q: the credential must be sent as a bearer token", stub.authHdr)
	}
	if len(stub.reported) != 1 || stub.reported[0].GetPhase() != "Ready" || stub.reported[0].GetCandidatePercent() != 30 || stub.reported[0].GetCandidateDigest() == "" {
		t.Fatalf("reported %v, want the applied split to cross the wire", stub.reported)
	}
	if _, err := fleet.Dial(fleet.DialOptions{Address: "x"}); err == nil {
		t.Fatal("a dial without a credential was accepted")
	}
}

// changingInfra reports a pool whose readiness changes after it was projected, as a real
// cluster does: a pool is created first and becomes ready seconds later.
type changingInfra struct {
	mu    sync.Mutex
	ready int
}

func (f *changingInfra) Ensure(context.Context, []fleet.Pool) error { return nil }

func (f *changingInfra) Observe(context.Context) ([]fleet.PoolStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return []fleet.PoolStatus{{PoolID: "p1", ObservedGeneration: 1, ReadyReplicas: f.ready}}, nil
}

func (f *changingInfra) setReady(n int) { f.mu.Lock(); f.ready = n; f.mu.Unlock() }

func (c *scriptedControl) poolReports(ready int) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, r := range c.pools {
		if len(r) == 1 && r[0].ReadyReplicas == ready {
			n++
		}
	}
	return n
}

func TestAgentReportsAPoolBecomingReadyWithoutANewRevisionAndOnlyOnce(t *testing.T) {
	s := snap(1, release(1, `{"v":1}`))
	s.Pools = []fleet.Pool{{ID: "p1", Name: "shared", Generation: 1}}
	s.Digest = s.ComputeDigest()
	c := &scriptedControl{snapshots: []fleet.Snapshot{s}, revision: 1}
	infra := &changingInfra{}
	a, err := fleet.New(c, newRecordingRuntime(), infra, nil, fleet.Options{
		MinBackoff: time.Millisecond, MaxBackoff: 5 * time.Millisecond,
		WaitTimeout: 2 * time.Millisecond, ObserveEvery: 2 * time.Millisecond, ResyncEvery: time.Hour, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = a.Run(ctx) }()
	defer func() { cancel(); <-done }()

	deadline := time.Now().Add(5 * time.Second)
	for c.poolReports(0) == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	infra.setReady(2) // the cluster reports readiness; the revision did not change
	for c.poolReports(2) == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if c.poolReports(2) == 0 {
		t.Fatal("a pool that became ready was never reported: the control plane would show it not ready until the next resync")
	}
	time.Sleep(50 * time.Millisecond) // many observation intervals with nothing new
	if n := c.poolReports(2); n != 1 {
		t.Fatalf("the unchanged status was reported %d times, want once", n)
	}
	if n := c.poolReports(0); n != 1 {
		t.Fatalf("the first status was reported %d times, want once", n)
	}
}
