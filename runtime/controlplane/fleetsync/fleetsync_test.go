//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsync_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/controlplane/fleetsync"
	"github.com/robotelos/robotelos/runtime/controlplane/platformtest/stack"
	"github.com/robotelos/robotelos/runtime/controlplane/releases"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

func deployDev(t *testing.T, s *stack.Stack, tn stack.Tenant, agentID string, version int, expected int64) {
	t.Helper()
	if _, err := s.Deploy.Deploy(s.Env.Ctx(), tn.Developer, deploy.DeployInput{AgentID: agentID, VersionNumber: version, Environment: "dev", ExpectedGeneration: expected}); err != nil {
		t.Fatalf("deploy: %v", err)
	}
}

func TestAuthenticateResolvesOnlyAnActiveCredential(t *testing.T) {
	s := stack.New(t)
	fleet := s.Env.NewFleet("nonprod")
	id, err := s.Coordinator.Authenticate(s.Env.Ctx(), fleet.Token)
	if err != nil || id.ID != fleet.ID || id.Class != "nonprod" {
		t.Fatalf("Authenticate = %+v, %v", id, err)
	}
	for name, token := range map[string]string{"empty": "", "unknown": "fleet-nope", "the stored hash": platformtest.HashToken(fleet.Token)} {
		if _, err := s.Coordinator.Authenticate(s.Env.Ctx(), token); !errors.Is(err, fleetsync.ErrUnauthenticated) {
			t.Errorf("%s: err = %v, want ErrUnauthenticated", name, err)
		}
	}
	s.Env.Exec(`UPDATE fleet_registrations SET revoked_at = now() WHERE fleet_id = $1`, fleet.ID)
	if _, err := s.Coordinator.Authenticate(s.Env.Ctx(), fleet.Token); !errors.Is(err, fleetsync.ErrUnauthenticated) {
		t.Fatalf("a revoked credential = %v, want ErrUnauthenticated", err)
	}
}

func TestADisabledFleetCannotAuthenticate(t *testing.T) {
	s := stack.New(t)
	fleet := s.Env.NewFleet("nonprod")
	s.Env.Exec(`UPDATE fleets SET status = 'disabled' WHERE id = $1`, fleet.ID)
	if _, err := s.Coordinator.Authenticate(s.Env.Ctx(), fleet.Token); !errors.Is(err, fleetsync.ErrUnauthenticated) {
		t.Fatalf("a disabled fleet = %v, want ErrUnauthenticated", err)
	}
}

func TestSnapshotHoldsOnlyWhatThisFleetServes(t *testing.T) {
	s := stack.New(t)
	mine, other := s.NewTenant(), s.NewTenant()
	nonprod := s.Env.NewFleet("nonprod", mine.Account)
	prod := s.Env.NewFleet("prod", mine.Account)

	a, v := s.Publish(t, mine, "support")
	deployDev(t, s, mine, a.ID, 1, 0)
	oa, _ := s.Publish(t, other, "secret-agent")
	deployDev(t, s, other, oa.ID, 1, 0)

	snap, err := s.Coordinator.Snapshot(s.Env.Ctx(), nonprod.ID)
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(snap.Items) != 1 || snap.Items[0].AgentID != a.ID || snap.Items[0].Environment != "dev" || snap.Items[0].Digest != v.Digest {
		t.Fatalf("items = %+v, want only the granted account's dev release", snap.Items)
	}
	if err := releases.Verify([]byte(snap.Items[0].Artifact), snap.Items[0].Digest); err != nil {
		t.Fatalf("the artifact in the snapshot does not match its digest: %v", err)
	}
	if err := snap.Verify(); err != nil {
		t.Fatal(err)
	}
	pSnap, err := s.Coordinator.Snapshot(s.Env.Ctx(), prod.ID)
	if err != nil || len(pSnap.Items) != 0 {
		t.Fatalf("a prod fleet serves nothing from a dev deployment: %+v, %v", pSnap.Items, err)
	}
	stranger := s.Env.NewFleet("nonprod")
	if sSnap, err := s.Coordinator.Snapshot(s.Env.Ctx(), stranger.ID); err != nil || len(sSnap.Items) != 0 {
		t.Fatalf("a fleet with no grants sees %+v, %v", sSnap.Items, err)
	}
}

func TestTheSnapshotDigestIsContentNotRevision(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	fleet := s.Env.NewFleet("nonprod", tn.Account)
	a, _ := s.Publish(t, tn, "support")
	deployDev(t, s, tn, a.ID, 1, 0)

	first, _ := s.Coordinator.Snapshot(s.Env.Ctx(), fleet.ID)
	s.Env.Exec(`UPDATE fleet_revisions SET revision = revision + 5 WHERE fleet_id = $1`, fleet.ID)
	second, _ := s.Coordinator.Snapshot(s.Env.Ctx(), fleet.ID)
	if first.Digest != second.Digest || second.Revision != first.Revision+5 {
		t.Fatalf("digests %s / %s, revisions %d / %d", first.Digest, second.Digest, first.Revision, second.Revision)
	}
	second.Items[0].Digest = "sha256:" + string(make([]byte, 0)) + "tampered"
	if err := second.Verify(); err == nil {
		t.Fatal("a tampered snapshot verified")
	}
}

func TestARevokedReleaseStaysInTheSnapshotSoFleetsUnloadIt(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	fleet := s.Env.NewFleet("nonprod", tn.Account)
	a, _ := s.Publish(t, tn, "support")
	deployDev(t, s, tn, a.ID, 1, 0)
	if _, err := s.Deploy.RevokeRollout(s.Env.Ctx(), tn.Maintainer, a.ID, "dev", nil); err != nil {
		t.Fatal(err)
	}
	snap, _ := s.Coordinator.Snapshot(s.Env.Ctx(), fleet.ID)
	if len(snap.Items) != 1 || snap.Items[0].State != "REVOKED" || snap.Items[0].Generation != 2 {
		t.Fatalf("items = %+v", snap.Items)
	}
}

func TestSnapshotsStayConsistentWhileDeploymentsHappen(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	fleet := s.Env.NewFleet("nonprod", tn.Account)
	const agents = 6
	ids := make([]string, agents)
	for i := range ids {
		a, _ := s.Publish(t, tn, "agent-"+string(rune('a'+i)))
		ids[i] = a.ID
	}
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for round := 0; ctx.Err() == nil && round < 5; round++ {
			for _, id := range ids {
				if _, err := s.Deploy.Deploy(context.Background(), tn.Developer, deploy.DeployInput{AgentID: id, VersionNumber: 1, Environment: "dev", ExpectedGeneration: expectedFor(round)}); err != nil && !errors.Is(err, core.ErrConflict) {
					t.Errorf("deploy: %v", err)
					return
				}
			}
			if _, err := s.Reconciler.Dispatch(context.Background()); err != nil {
				t.Errorf("dispatch: %v", err)
				return
			}
		}
	}()
	for i := 0; i < 40; i++ {
		snap, err := s.Coordinator.Snapshot(context.Background(), fleet.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := snap.Verify(); err != nil {
			t.Fatalf("snapshot %d: %v", i, err)
		}
		for _, it := range snap.Items {
			if err := releases.Verify([]byte(it.Artifact), it.Digest); err != nil {
				t.Fatalf("snapshot %d: item %s: %v", i, it.Key(), err)
			}
		}
	}
	cancel()
	wg.Wait()
}

func expectedFor(round int) int64 {
	if round == 0 {
		return 0
	}
	return 1 // a repeat of the same version is idempotent at generation 1
}

func TestReportStatusIsScopedValidatedAndNeverRegresses(t *testing.T) {
	s := stack.New(t)
	tn, other := s.NewTenant(), s.NewTenant()
	fleet := s.Env.NewFleet("nonprod", tn.Account)
	a, v := s.Publish(t, tn, "support")
	s.Republish(t, tn, a.ID, 0.3)
	deployDev(t, s, tn, a.ID, 1, 0)
	deployDev(t, s, tn, a.ID, 2, 1) // desired generation 2
	oa, ov := s.Publish(t, other, "theirs")
	deployDev(t, s, other, oa.ID, 1, 0)
	ctx := s.Env.Ctx()

	report := func(account, agent string, gen int64, phase, digest string) error {
		return s.Coordinator.ReportStatus(ctx, fleet.ID, []fleetsync.StatusReport{{AccountID: account, AgentID: agent, Environment: "dev", Generation: gen, Phase: phase, Digest: digest}})
	}
	if err := report(tn.Account.ID, a.ID, 2, "Applied", v.Digest); err != nil {
		t.Fatalf("a valid report: %v", err)
	}
	if err := report(tn.Account.ID, a.ID, 1, "Ready", v.Digest); err != nil { // delayed: must not regress
		t.Fatalf("a delayed report is harmless, not an error: %v", err)
	}
	gen := platformtest.Value[int64](s.Env, `SELECT observed_generation FROM agent_rollout_observations WHERE agent_id = $1`, a.ID)
	phase := platformtest.Value[string](s.Env, `SELECT phase FROM agent_rollout_observations WHERE agent_id = $1`, a.ID)
	if gen != 2 || phase != "Applied" {
		t.Fatalf("stored generation %d, phase %s: an older report replaced a newer one", gen, phase)
	}
	if err := report(tn.Account.ID, a.ID, 3, "Ready", v.Digest); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("claiming a generation never desired = %v, want ErrInvalid", err)
	}
	if err := report(other.Account.ID, oa.ID, 1, "Ready", ov.Digest); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("reporting for an account the fleet was not granted = %v, want ErrForbidden", err)
	}
	if err := report(tn.Account.ID, a.ID, 2, "Great", v.Digest); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("an unknown phase = %v, want ErrInvalid", err)
	}
	prodReport := []fleetsync.StatusReport{{AccountID: tn.Account.ID, AgentID: a.ID, Environment: "prod", Generation: 1, Phase: "Ready", Digest: v.Digest}}
	if err := s.Coordinator.ReportStatus(ctx, fleet.ID, prodReport); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a nonprod fleet reporting on prod = %v, want ErrForbidden", err)
	}
	if got := s.Env.Count(`SELECT count(*) FROM agent_rollout_observations WHERE account_id = $1`, other.Account.ID); got != 0 {
		t.Fatal("a report was stored for an account the fleet was not granted")
	}
}

func TestAFleetCannotReportAsAnotherFleet(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	s.Env.NewFleet("nonprod", tn.Account)
	impostor := s.Env.NewFleet("nonprod") // authenticated, but granted nothing
	a, v := s.Publish(t, tn, "support")
	deployDev(t, s, tn, a.ID, 1, 0)
	err := s.Coordinator.ReportStatus(s.Env.Ctx(), impostor.ID, []fleetsync.StatusReport{{AccountID: tn.Account.ID, AgentID: a.ID, Environment: "dev", Generation: 1, Phase: "Ready", Digest: v.Digest}})
	if !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a fleet without a grant reporting = %v, want ErrForbidden", err)
	}
}

func TestWaitRevisionReturnsOnChangeOrTimeout(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	fleet := s.Env.NewFleet("nonprod", tn.Account)
	s.Coordinator.SetPollInterval(20 * time.Millisecond)

	start := time.Now()
	rev, err := s.Coordinator.WaitRevision(s.Env.Ctx(), fleet.ID, 0, 150*time.Millisecond)
	if err != nil || rev != 0 || time.Since(start) < 140*time.Millisecond {
		t.Fatalf("with no change: rev %d, err %v, after %v", rev, err, time.Since(start))
	}
	go func() {
		time.Sleep(60 * time.Millisecond)
		s.Env.Exec(`UPDATE fleet_revisions SET revision = revision + 1 WHERE fleet_id = $1`, fleet.ID)
	}()
	start = time.Now()
	rev, err = s.Coordinator.WaitRevision(s.Env.Ctx(), fleet.ID, 0, 5*time.Second)
	if err != nil || rev != 1 || time.Since(start) > 2*time.Second {
		t.Fatalf("on a change: rev %d, err %v, after %v", rev, err, time.Since(start))
	}
}

func TestRotateEpochWakesEveryFleetAndRefusesWhenRowLevelSecurityHidesRevisions(t *testing.T) {
	env := platformtest.New(t)
	env.NewFleet("nonprod")
	env.NewFleet("prod")
	epoch := func() string { return platformtest.Value[string](env, `SELECT epoch::text FROM control_epoch`) }
	before := epoch()

	rotated, err := fleetsync.RotateEpoch(env.Ctx(), env.Control)
	if err != nil || rotated == before || rotated != epoch() {
		t.Fatalf("RotateEpoch = %q, %v; epoch %s -> %s", rotated, err, before, epoch())
	}
	if n := env.Count(`SELECT count(*) FROM fleet_revisions WHERE revision = 1`); n != 2 {
		t.Fatalf("%d fleets were woken, want 2", n)
	}

	// A role that cannot see the revisions updates 0 rows of 2 fleets. That is a failure, never a success:
	// the whole transaction rolls back, so the epoch is not rotated either.
	env.Exec(`DROP POLICY control_all ON fleet_revisions`)
	env.Exec(`CREATE POLICY control_all ON fleet_revisions FOR ALL TO robotelos_control USING (false) WITH CHECK (false)`)
	before = epoch()
	if _, err := fleetsync.RotateEpoch(env.Ctx(), env.Control); err == nil || !strings.Contains(err.Error(), "0 fleet revisions") || !strings.Contains(err.Error(), "2 fleets") {
		t.Fatalf("RotateEpoch with hidden revisions: err = %v, want one that names 0 revisions and 2 fleets", err)
	}
	if after := epoch(); after != before {
		t.Fatalf("a refused rotation changed the epoch %s -> %s", before, after)
	}
}

func TestRotateEpochNamesTheRoleItNeedsWhenTheLoginIsNotAMember(t *testing.T) {
	env := platformtest.New(t)
	env.NewFleet("nonprod")
	before := platformtest.Value[string](env, `SELECT epoch::text FROM control_epoch`)

	// A login that is not a member of robotelos_control cannot see the fleets through row level security. The error
	// must name the role it needs instead of a missing grant or a count of zero.
	_, err := fleetsync.RotateEpoch(env.Ctx(), env.App)
	if err == nil || !strings.Contains(err.Error(), "robotelos_control") {
		t.Fatalf("RotateEpoch as robotelos_app: err = %v, want one that names robotelos_control", err)
	}
	if after := platformtest.Value[string](env, `SELECT epoch::text FROM control_epoch`); after != before {
		t.Fatalf("a refused rotation changed the epoch %s -> %s", before, after)
	}
}
