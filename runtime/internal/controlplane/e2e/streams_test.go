//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/internal/testpki"
	"github.com/robotelos/robotelos/platform"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
)

type streamRig struct {
	s     *stack.Stack
	tn    stack.Tenant
	fleet platformtest.Fleet
	other platformtest.Fleet
	rig   *transportRig
	ca    *testpki.CA
	cert  testpki.Pair
}

func newStreamRig(t *testing.T) *streamRig {
	t.Helper()
	s := stack.New(t)
	s.Coordinator.SetPollInterval(time.Hour)
	s.Coordinator.SetSafetyInterval(time.Hour) // only a notification can wake a waiter quickly
	s.Coordinator.SetBookmarkInterval(300 * time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := s.Coordinator.StartNotifications(ctx); err != nil {
		t.Fatal(err)
	}
	tn := s.NewTenant()
	fl, other := s.Env.NewFleet("nonprod", tn.Account), s.Env.NewFleet("nonprod", tn.Account)
	ca := testpki.NewCA(t)
	return &streamRig{s: s, tn: tn, fleet: fl, other: other, ca: ca, rig: startTransports(t, s, ca, true), cert: ca.Client(t, fleet.IdentityURI(fl.ID))}
}

func (r *streamRig) control(t *testing.T) *fleet.GRPCControl {
	t.Helper()
	return r.rig.control("grpc", r.fleet.Token, &r.cert, r.ca)
}

func nextWatch(t *testing.T, w fleet.WatchStream, within time.Duration) (fleet.WatchEvent, error) {
	t.Helper()
	type res struct {
		ev  fleet.WatchEvent
		err error
	}
	ch := make(chan res, 1)
	go func() { ev, err := w.Next(); ch <- res{ev, err} }()
	select {
	case r := <-ch:
		return r.ev, r.err
	case <-time.After(within):
		t.Fatalf("no event within %v", within)
		return fleet.WatchEvent{}, nil
	}
}

func TestWatchAnnouncesChangesAtOnceAndBookmarksWhenIdle(t *testing.T) {
	r := newStreamRig(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w, err := r.control(t).Watch(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()

	// Nothing changed: the stream says it is alive, with the current revision.
	if ev, err := nextWatch(t, w, 3*time.Second); err != nil || !ev.Bookmark || ev.Revision != 0 {
		t.Fatalf("an idle stream = %+v, %v, want a bookmark of revision 0", ev, err)
	}
	// A change of this fleet is announced at once.
	changed := time.Now()
	bump(t, r.s.Env, r.fleet.ID)
	ev, err := nextWatch(t, w, 3*time.Second)
	for err == nil && ev.Bookmark { // a bookmark may have been in flight
		ev, err = nextWatch(t, w, 3*time.Second)
	}
	if err != nil || ev.Revision != 1 || time.Since(changed) > 2*time.Second {
		t.Fatalf("a change = %+v, %v after %v, want revision 1 at once", ev, err, time.Since(changed))
	}
	// A change of another fleet is not announced here.
	bump(t, r.s.Env, r.other.ID)
	if ev, err := nextWatch(t, w, 3*time.Second); err != nil || !ev.Bookmark || ev.Revision != 1 {
		t.Fatalf("after another fleet's change = %+v, %v, want only a bookmark of this fleet's revision 1", ev, err)
	}
}

func TestWatchStartsFromWhereTheClientIs(t *testing.T) {
	r := newStreamRig(t)
	for range 3 {
		bump(t, r.s.Env, r.fleet.ID)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w, err := r.control(t).Watch(ctx, 1) // the client has revision 1, the fleet is at 3
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()
	if ev, err := nextWatch(t, w, 3*time.Second); err != nil || ev.Bookmark || ev.Revision != 3 {
		t.Fatalf("the first event = %+v, %v, want the current revision 3 as a change", ev, err)
	}
	w2, err := r.control(t).Watch(ctx, 3) // up to date: nothing to announce yet
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w2.Close() }()
	if ev, err := nextWatch(t, w2, 3*time.Second); err != nil || !ev.Bookmark {
		t.Fatalf("an up to date client = %+v, %v, want a bookmark", ev, err)
	}
}

func TestWatchIsRefusedLikeEveryOtherCall(t *testing.T) {
	r := newStreamRig(t)
	ctx := context.Background()
	bad := r.rig.control("grpc", "fleet-not-a-credential", &r.cert, r.ca)
	w, err := bad.Watch(ctx, 0)
	if err == nil {
		_, err = nextWatch(t, w, 3*time.Second)
		_ = w.Close()
	}
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("an unknown credential = %v, want Unauthenticated", err)
	}
	otherCert := r.ca.Client(t, fleet.IdentityURI(r.other.ID))
	w, err = r.rig.control("grpc", r.fleet.Token, &otherCert, r.ca).Watch(ctx, 0)
	if err == nil {
		_, err = nextWatch(t, w, 3*time.Second)
		_ = w.Close()
	}
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("another fleet's certificate = %v, want PermissionDenied", err)
	}
}

func await(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestObserveKeepsTheLatestStateInOrderAndShowsItToTheRestOfTheControlPlane(t *testing.T) {
	r := newStreamRig(t)
	s, tn := r.s, r.tn
	api := s.ServeAPI(t, "")
	admin, err := platform.Dial(platform.Options{Address: api.Addr, Token: stack.Token(api.AdminID)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close() }()
	ctx := context.Background()

	// A deployed release and a declared pool, to be observed.
	a, v1 := s.Publish(t, tn, "support")
	if _, err := s.Deploy.Deploy(s.Env.Ctx(), tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	profile, _ := structpb.NewStruct(map[string]any{"image": "runtime:1"})
	pool, err := admin.Fleets.PutRuntimePool(ctx, &controlplanev1.PutRuntimePoolRequest{FleetId: r.fleet.ID, Name: "shared", Profile: profile, ReplicasMin: 1, ReplicasMax: 2})
	if err != nil {
		t.Fatal(err)
	}
	release := fleet.ObservedObject{Kind: "release", Name: tn.Account.ID + "/" + a.ID + "/dev", Generation: 1, Phase: "Ready", Digest: v1.Digest}
	poolObj := fleet.ObservedObject{Kind: "pool", Name: pool.GetId(), Generation: pool.GetGeneration(), Digest: pool.GetDigest(), ReadyReplicas: 2}

	sess, err := r.control(t).Observe(ctx, "epoch-1", "test")
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	defer func() { _ = sess.Close() }()
	if err := sess.SendState(1, []fleet.ObservedObject{release, poolObj}); err != nil {
		t.Fatal(err)
	}
	await(t, "the state of the world to be acknowledged", func() bool { return sess.Acked() == 1 })

	// The rest of the control plane sees what the stream said, through the tables it always read.
	if _, err := s.Reconciler.Settle(ctx); err != nil {
		t.Fatal(err)
	}
	if st, err := s.Deploy.Status(ctx, tn.Developer, a.ID, "dev"); err != nil || st.Phase != deploy.PhaseReady {
		t.Fatalf("the deployment status = %+v, %v, want Ready from the stream", st, err)
	}
	if got, err := admin.FleetOverview(ctx); err != nil || got.Counts.PoolsOutOfSync != 0 || got.Counts.Pools != 1 {
		t.Fatalf("pools = %+v, %v, want the pool in sync from the stream", got.Counts, err)
	}
	obs, err := s.Coordinator.Observed(ctx, r.fleet.ID)
	if err != nil || len(obs.Objects) != 2 || obs.Session.Epoch != "epoch-1" || obs.Session.LastSeq != 1 {
		t.Fatalf("observed = %+v, %v, want two objects in epoch-1 at sequence 1", obs, err)
	}

	// A change is applied; an older sequence is not.
	degraded := release
	degraded.Phase, degraded.Message = "Degraded", "probe failed"
	if err := sess.SendUpsert(2, degraded); err != nil {
		t.Fatal(err)
	}
	await(t, "the upsert to be acknowledged", func() bool { return sess.Acked() == 2 })
	stale := release
	stale.Phase = "Ready"
	if err := sess.SendUpsert(1, stale); err != nil { // a late, reordered message
		t.Fatal(err)
	}
	if err := sess.SendHeartbeat(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	obs, _ = s.Coordinator.Observed(ctx, r.fleet.ID)
	for _, o := range obs.Objects {
		if o.Kind == "release" && (o.Phase != "Degraded" || o.Seq != 2) {
			t.Fatalf("the release is %s at sequence %d after a late message, want Degraded at 2: an older sequence must change nothing", o.Phase, o.Seq)
		}
	}

	// A new epoch replaces the whole set: what is not in the state of the world is gone.
	sess2, err := r.control(t).Observe(ctx, "epoch-2", "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess2.Close() }()
	if err := sess2.SendState(1, []fleet.ObservedObject{poolObj}); err != nil {
		t.Fatal(err)
	}
	await(t, "the new epoch to be applied", func() bool { return sess2.Acked() == 1 })
	obs, _ = s.Coordinator.Observed(ctx, r.fleet.ID)
	if len(obs.Objects) != 1 || obs.Objects[0].Kind != "pool" || obs.Session.Epoch != "epoch-2" {
		t.Fatalf("after a new epoch = %+v, want only the pool: the release vanished while the agent was away", obs)
	}

	// The old stream is told it was superseded, and cannot write any more.
	_ = sess.SendUpsert(9, release)
	select {
	case <-sess.Done():
		if status.Code(sess.Err()) != codes.FailedPrecondition {
			t.Fatalf("a superseded stream ended with %v, want FailedPrecondition", sess.Err())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a stream of an old epoch kept writing")
	}
	obs, _ = s.Coordinator.Observed(ctx, r.fleet.ID)
	if len(obs.Objects) != 1 {
		t.Fatalf("the superseded stream changed the set: %+v", obs)
	}
}

func TestObserveHeartbeatKeepsALastSeenTime(t *testing.T) {
	r := newStreamRig(t)
	ctx := context.Background()
	sess, err := r.control(t).Observe(ctx, uuid.NewString(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()
	if err := sess.SendState(1, nil); err != nil {
		t.Fatal(err)
	}
	await(t, "the first state", func() bool { return sess.Acked() == 1 })
	obs, _ := r.s.Coordinator.Observed(ctx, r.fleet.ID)
	first := obs.Session.LastSeenAt
	time.Sleep(1200 * time.Millisecond)
	if err := sess.SendHeartbeat(); err != nil {
		t.Fatal(err)
	}
	await(t, "the heartbeat to move the last seen time", func() bool {
		o, _ := r.s.Coordinator.Observed(ctx, r.fleet.ID)
		return o.Session.LastSeenAt.After(first)
	})
}

func TestObserveNeedsAHelloFirstAndAKnownCredential(t *testing.T) {
	r := newStreamRig(t)
	ctx := context.Background()
	bad := r.rig.control("grpc", "fleet-not-a-credential", &r.cert, r.ca)
	if sess, err := bad.Observe(ctx, "e", "t"); err == nil {
		<-sess.Done()
		if status.Code(sess.Err()) != codes.Unauthenticated {
			t.Fatalf("an unknown credential = %v, want Unauthenticated", sess.Err())
		}
	} else if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("an unknown credential = %v, want Unauthenticated", err)
	}
	empty, err := r.control(t).Observe(ctx, "", "t") // a hello without an epoch
	if err == nil {
		<-empty.Done()
		err = empty.Err()
	}
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("a hello without an epoch = %v, want InvalidArgument", err)
	}
}

// bump changes a fleet's revision the way the reconciler does, in a transaction of its own.
func bump(t *testing.T, e *platformtest.Env, fleetID string) {
	t.Helper()
	e.Exec(`UPDATE fleet_revisions SET revision = revision + 1 WHERE fleet_id = $1`, fleetID)
}
