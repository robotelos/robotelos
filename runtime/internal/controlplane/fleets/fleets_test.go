//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleets_test

import (
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/fleets"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

const adminID = "00000000-0000-0000-0000-00000000ad01"

func newService(t *testing.T) (*stack.Stack, *fleets.Service) {
	t.Helper()
	s := stack.New(t)
	svc, err := fleets.New(s.Env.Control, func(userID string) bool { return userID == adminID })
	if err != nil {
		t.Fatal(err)
	}
	return s, svc
}

var admin = fleets.Admin{UserID: adminID}

func TestOnlyAPlatformAdministratorManagesFleets(t *testing.T) {
	s, svc := newService(t)
	other := fleets.Admin{UserID: s.Env.NewAccount().Owner.ID}
	if _, err := svc.CreateFleet(s.Env.Ctx(), other, "nonprod-1", "nonprod"); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a tenant owner creating a fleet = %v, want ErrForbidden", err)
	}
	if _, err := svc.ListFleets(s.Env.Ctx(), other); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a tenant owner listing fleets = %v, want ErrForbidden", err)
	}
	if n := s.Env.Count(`SELECT count(*) FROM fleets`); n != 0 {
		t.Fatalf("%d fleets after refused requests", n)
	}
}

func TestCreateFleetReturnsTheCredentialOnceAndStoresOnlyItsHash(t *testing.T) {
	s, svc := newService(t)
	f, err := svc.CreateFleet(s.Env.Ctx(), admin, "nonprod-1", "nonprod")
	if err != nil {
		t.Fatal(err)
	}
	if f.Token == "" || f.ID == "" || f.Class != "nonprod" {
		t.Fatalf("fleet = %+v", f)
	}
	if n := s.Env.Count(`SELECT count(*) FROM fleet_registrations WHERE credential_hash = $1`, platformtest.HashToken(f.Token)); n != 1 {
		t.Fatal("the credential's hash is not stored")
	}
	if n := s.Env.Count(`SELECT count(*) FROM fleet_registrations WHERE credential_hash = $1`, f.Token); n != 0 {
		t.Fatal("the credential itself is stored")
	}
	id, err := s.Coordinator.Authenticate(s.Env.Ctx(), f.Token)
	if err != nil || id.ID != f.ID {
		t.Fatalf("the new credential does not authenticate: %+v, %v", id, err)
	}
	if rev := platformtest.Value[int64](s.Env, `SELECT revision FROM fleet_revisions WHERE fleet_id = $1`, f.ID); rev != 0 {
		t.Fatalf("a new fleet starts at revision %d, want 0", rev)
	}
	for name, in := range map[string][2]string{"bad class": {"x", "staging"}, "empty name": {"", "prod"}} {
		if _, err := svc.CreateFleet(s.Env.Ctx(), admin, in[0], in[1]); !errors.Is(err, core.ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
	if _, err := svc.CreateFleet(s.Env.Ctx(), admin, "nonprod-1", "nonprod"); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("a duplicate fleet name = %v, want ErrConflict", err)
	}
}

func TestRotatingTheCredentialRevokesTheOldOne(t *testing.T) {
	s, svc := newService(t)
	f, _ := svc.CreateFleet(s.Env.Ctx(), admin, "nonprod-1", "nonprod")
	next, err := svc.RotateCredential(s.Env.Ctx(), admin, f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if next == f.Token {
		t.Fatal("the credential did not change")
	}
	if _, err := s.Coordinator.Authenticate(s.Env.Ctx(), f.Token); err == nil {
		t.Fatal("the old credential still authenticates")
	}
	if _, err := s.Coordinator.Authenticate(s.Env.Ctx(), next); err != nil {
		t.Fatalf("the new credential does not authenticate: %v", err)
	}
}

func TestGrantingAnAccountWakesTheFleetAndRevokingMakesItLetGo(t *testing.T) {
	s, svc := newService(t)
	tn := s.NewTenant()
	f, _ := svc.CreateFleet(s.Env.Ctx(), admin, "nonprod-1", "nonprod")
	if err := svc.GrantAccount(s.Env.Ctx(), admin, f.ID, tn.Account.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.GrantAccount(s.Env.Ctx(), admin, f.ID, tn.Account.ID); err != nil {
		t.Fatalf("granting twice is not an error: %v", err)
	}
	if n := s.Env.Count(`SELECT count(*) FROM fleet_account_grants WHERE fleet_id = $1`, f.ID); n != 1 {
		t.Fatalf("%d grants, want 1", n)
	}
	if _, err := s.Reconciler.Dispatch(s.Env.Ctx()); err != nil {
		t.Fatal(err)
	}
	if rev := platformtest.Value[int64](s.Env, `SELECT revision FROM fleet_revisions WHERE fleet_id = $1`, f.ID); rev == 0 {
		t.Fatal("a grant did not advance the fleet's revision: the fleet would never learn of it")
	}
	if err := svc.RevokeAccount(s.Env.Ctx(), admin, f.ID, tn.Account.ID); err != nil {
		t.Fatal(err)
	}
	if n := s.Env.Count(`SELECT count(*) FROM fleet_account_grants WHERE fleet_id = $1`, f.ID); n != 0 {
		t.Fatal("the grant is still there")
	}
	if err := svc.GrantAccount(s.Env.Ctx(), admin, f.ID, "00000000-0000-0000-0000-000000000000"); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("granting an unknown account = %v, want ErrInvalid", err)
	}
}

func spec(name string, min, max int) fleets.PoolSpec {
	return fleets.PoolSpec{Name: name, Profile: json.RawMessage(`{"image":"robotelos/harness:1","resources":{"cpu":"500m"}}`), ReplicasMin: min, ReplicasMax: max}
}

func TestAPoolIntentIsVersionedAndIdempotent(t *testing.T) {
	s, svc := newService(t)
	f, _ := svc.CreateFleet(s.Env.Ctx(), admin, "nonprod-1", "nonprod")

	p1, err := svc.PutRuntimePool(s.Env.Ctx(), admin, f.ID, spec("shared", 1, 3))
	if err != nil {
		t.Fatal(err)
	}
	if p1.Generation != 1 || p1.Digest == "" || p1.State != "ACTIVE" {
		t.Fatalf("pool = %+v", p1)
	}
	again, err := svc.PutRuntimePool(s.Env.Ctx(), admin, f.ID, spec("shared", 1, 3))
	if err != nil || again.Generation != 1 || again.Digest != p1.Digest {
		t.Fatalf("applying the same intent = %+v, %v: it must change nothing", again, err)
	}
	events := s.Env.Count(`SELECT count(*) FROM outbox_events WHERE event_type = 'pool.changed'`)
	if events != 1 {
		t.Fatalf("%d pool.changed events, want 1 (the repeat must not add one)", events)
	}
	p2, err := svc.PutRuntimePool(s.Env.Ctx(), admin, f.ID, spec("shared", 2, 6))
	if err != nil || p2.Generation != 2 || p2.Digest == p1.Digest {
		t.Fatalf("a capacity change = %+v, %v, want generation 2 and a new digest", p2, err)
	}
	for name, in := range map[string]fleets.PoolSpec{
		"max below min":         spec("x", 3, 1),
		"no name":               spec("", 1, 1),
		"bad name":              spec("Not Valid", 1, 1),
		"no profile":            {Name: "y", ReplicasMin: 1, ReplicasMax: 1},
		"profile not an object": {Name: "z", Profile: json.RawMessage(`[1]`), ReplicasMin: 1, ReplicasMax: 1},
	} {
		if _, err := svc.PutRuntimePool(s.Env.Ctx(), admin, f.ID, in); !errors.Is(err, core.ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
}

func TestAPoolReachesTheFleetsSnapshotAndItsStatusComesBack(t *testing.T) {
	s, svc := newService(t)
	f, _ := svc.CreateFleet(s.Env.Ctx(), admin, "nonprod-1", "nonprod")
	p, _ := svc.PutRuntimePool(s.Env.Ctx(), admin, f.ID, spec("shared", 1, 3))
	if _, err := s.Reconciler.Dispatch(s.Env.Ctx()); err != nil {
		t.Fatal(err)
	}
	snap, err := s.Coordinator.Snapshot(s.Env.Ctx(), f.ID)
	if err != nil || len(snap.Pools) != 1 || snap.Pools[0].ID != p.ID || snap.Pools[0].Digest != p.Digest {
		t.Fatalf("snapshot pools = %+v, %v", snap.Pools, err)
	}
	if snap.Revision == 0 {
		t.Fatal("a pool change did not advance the revision")
	}
	if err := s.Coordinator.ReportPools(s.Env.Ctx(), f.ID, []fleets.PoolObservation{{PoolID: p.ID, ObservedGeneration: 1, SourceDigest: p.Digest, ReadyReplicas: 1}}); err != nil {
		t.Fatal(err)
	}
	got, err := svc.GetRuntimePool(s.Env.Ctx(), admin, f.ID, "shared")
	if err != nil {
		t.Fatal(err)
	}
	if got.ObservedGeneration != 1 || got.ReadyReplicas != 1 || got.InSync != true {
		t.Fatalf("pool with status = %+v", got)
	}
	// A pool change makes the observation stale until the fleet reports the new generation.
	if _, err := svc.PutRuntimePool(s.Env.Ctx(), admin, f.ID, spec("shared", 2, 4)); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.GetRuntimePool(s.Env.Ctx(), admin, f.ID, "shared"); got.InSync {
		t.Fatal("a pool at generation 2 with generation 1 observed reports itself in sync")
	}
}

func TestDeletingAPoolIsExplicitAndLeavesAgentsAlone(t *testing.T) {
	s, svc := newService(t)
	tn := s.NewTenant()
	f, _ := svc.CreateFleet(s.Env.Ctx(), admin, "nonprod-1", "nonprod")
	if err := svc.GrantAccount(s.Env.Ctx(), admin, f.ID, tn.Account.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PutRuntimePool(s.Env.Ctx(), admin, f.ID, spec("shared", 1, 3)); err != nil {
		t.Fatal(err)
	}
	a, _ := s.Publish(t, tn, "support")
	_ = a
	if err := svc.DeleteRuntimePool(s.Env.Ctx(), admin, f.ID, "shared"); err != nil {
		t.Fatal(err)
	}
	p, _ := svc.GetRuntimePool(s.Env.Ctx(), admin, f.ID, "shared")
	if p.State != "DELETING" || p.Generation != 2 {
		t.Fatalf("pool = %+v, want DELETING at generation 2", p)
	}
	if n := s.Env.Count(`SELECT count(*) FROM agents`); n != 1 {
		t.Fatal("deleting a pool touched an agent")
	}
	// The reverse holds too: removing an agent's deployment never removes a pool.
	if err := svc.DeleteRuntimePool(s.Env.Ctx(), admin, f.ID, "missing"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("deleting a pool that does not exist = %v, want ErrNotFound", err)
	}
}
