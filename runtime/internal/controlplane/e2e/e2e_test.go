//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package e2e runs the control plane end to end against a real PostgreSQL: the services, the
// reconciler, the fleet coordinator and real fleet agents, with only the data plane runtime
// and the infrastructure backend faked. Every scenario here is a behaviour the PRD requires.
package e2e_test

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/fleetsync"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/fakes"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
	"github.com/robotelos/robotelos/runtime/internal/testkit"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

// site is one fleet with its agent and its fakes.
type site struct {
	fleet   platformtest.Fleet
	runtime *fakes.Runtime
	infra   *fakes.Infra
	link    *fakes.Link
	agent   *fleet.Agent
	cache   string
}

func fast() fleet.Options {
	return fleet.Options{WaitTimeout: 100 * time.Millisecond, ResyncEvery: time.Hour, MinBackoff: 10 * time.Millisecond, MaxBackoff: 50 * time.Millisecond}
}

func newSite(t *testing.T, s *stack.Stack, class string, accounts ...platformtest.Account) *site {
	t.Helper()
	fleet := s.Env.NewFleet(class, accounts...)
	st := &site{fleet: fleet, runtime: fakes.NewRuntime(), infra: fakes.NewInfra(), link: fakes.NewLink(s.Coordinator, fleet.ID), cache: t.TempDir()}
	st.start(t)
	return st
}

// start (re)creates the agent process around the same cache directory and fakes.
func (st *site) start(t *testing.T) {
	t.Helper()
	cache, err := fleet.NewFileCache(st.cache)
	if err != nil {
		t.Fatal(err)
	}
	st.agent, err = fleet.New(st.link, st.runtime, st.infra, cache, fast())
	if err != nil {
		t.Fatal(err)
	}
}

func key(account, agent, env string) string { return account + "/" + agent + "/" + env }

// converge runs the control plane's workers and one agent pass until nothing moves.
func converge(t *testing.T, s *stack.Stack, sites ...*site) {
	t.Helper()
	ctx := s.Env.Ctx()
	for round := 0; round < 4; round++ {
		for {
			res, err := s.Reconciler.Dispatch(ctx)
			if err != nil {
				t.Fatalf("dispatch: %v", err)
			}
			if res.Events == 0 {
				break
			}
		}
		for _, st := range sites {
			if err := st.agent.Reconcile(ctx); err != nil {
				t.Fatalf("agent reconcile: %v", err)
			}
		}
		if _, err := s.Reconciler.Settle(ctx); err != nil {
			t.Fatalf("settle: %v", err)
		}
	}
}

func TestFirstVerticalSlice(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	st := newSite(t, s, "nonprod", tn.Account)

	// Given tenant A, an agent with valid dependencies, env=dev and one fleet.
	a, v1 := s.Publish(t, tn, "support")
	d, err := s.Deploy.Deploy(s.Env.Ctx(), tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"})
	if err != nil {
		t.Fatal(err)
	}
	// Then the desired state is generation 1 on release R1, and before any fleet acts, only Accepted.
	if status, _ := s.Deploy.Status(s.Env.Ctx(), tn.Developer, a.ID, "dev"); status.Phase != deploy.PhaseAccepted || status.DesiredGeneration != 1 {
		t.Fatalf("before the fleet acts: %+v", status)
	}

	converge(t, s, st)

	// The data plane activated the exact digest, and the status converged to Ready at generation 1.
	loaded, ok := st.runtime.Loaded(key(tn.Account.ID, a.ID, "dev"))
	if !ok || loaded.Digest != v1.Digest || loaded.Generation != 1 {
		t.Fatalf("the runtime serves %+v (loaded=%v), want digest %s at generation 1", loaded, ok, v1.Digest)
	}
	status, err := s.Deploy.Status(s.Env.Ctx(), tn.Developer, a.ID, "dev")
	if err != nil || status.Phase != deploy.PhaseReady {
		t.Fatalf("status = %+v, %v, want Ready", status, err)
	}
	if got := platformtest.Value[string](s.Env, `SELECT status FROM agent_rollout_revisions WHERE id = $1`, d.ID); got != "completed" {
		t.Fatalf("deployment status = %q, want completed", got)
	}
	// An execution can start on R1 with the control plane gone: it never asks for it.
	st.link.SetDown(true)
	exec, err := st.runtime.StartExecution(key(tn.Account.ID, a.ID, "dev"))
	if err != nil || exec.Digest != v1.Digest {
		t.Fatalf("execution = %+v, %v", exec, err)
	}
}

func TestARejectedReleaseDegradesTheDeploymentAndKeepsTheLastKnownGood(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	st := newSite(t, s, "nonprod", tn.Account)
	ctx := s.Env.Ctx()

	a, v1 := s.Publish(t, tn, "support")
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	converge(t, s, st)

	v2 := s.Republish(t, tn, a.ID, 0.3)
	st.runtime.RejectDigest(v2.Digest)
	d2, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 2, Environment: "dev", ExpectedGeneration: 1})
	if err != nil {
		t.Fatal(err)
	}
	converge(t, s, st)

	// Desired state is unchanged (generation 2 on v2); the runtime still serves v1.
	active, _ := s.Deploy.GetActive(ctx, tn.Developer, a.ID, "dev")
	if active.Generation != 2 || active.Digest != v2.Digest {
		t.Fatalf("desired state changed: %+v", active)
	}
	if l, _ := st.runtime.Loaded(key(tn.Account.ID, a.ID, "dev")); l.Digest != v1.Digest {
		t.Fatalf("the runtime serves %s, want the last known good %s", l.Digest, v1.Digest)
	}
	status, _ := s.Deploy.Status(ctx, tn.Developer, a.ID, "dev")
	if status.Phase != deploy.PhaseDegraded {
		t.Fatalf("status = %+v, want Degraded: a failed rollout must not claim success", status)
	}
	if got := platformtest.Value[string](s.Env, `SELECT status FROM agent_rollout_revisions WHERE id = $1`, d2.ID); got != "failed" {
		t.Fatalf("deployment status = %q, want failed", got)
	}
	// Rollback is a new desired generation on the previous immutable release, and it converges.
	rb, err := s.Deploy.Rollback(ctx, tn.Maintainer, deploy.RollbackInput{AgentID: a.ID, Environment: "dev", ExpectedGeneration: 2})
	if err != nil {
		t.Fatal(err)
	}
	if rb.Generation != 3 || rb.Digest != v1.Digest {
		t.Fatalf("rollback = %+v", rb)
	}
	converge(t, s, st)
	if status, _ := s.Deploy.Status(ctx, tn.Developer, a.ID, "dev"); status.Phase != deploy.PhaseReady || status.DesiredGeneration != 3 {
		t.Fatalf("after rollback: %+v", status)
	}
}

func TestAFleetServesThroughAnOutageAndConvergesAfterReconnect(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	st := newSite(t, s, "nonprod", tn.Account)
	ctx := s.Env.Ctx()

	a, v1 := s.Publish(t, tn, "support")
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	converge(t, s, st)

	// The fleet loses the control plane; meanwhile R1 becomes R2 centrally.
	st.link.SetDown(true)
	v2 := s.Republish(t, tn, a.ID, 0.3)
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 2, Environment: "dev", ExpectedGeneration: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reconciler.Dispatch(ctx); err != nil {
		t.Fatal(err)
	}
	if err := st.agent.Reconcile(ctx); err == nil {
		t.Fatal("a reconcile with the control plane down reported success")
	}
	if l, _ := st.runtime.Loaded(key(tn.Account.ID, a.ID, "dev")); l.Digest != v1.Digest {
		t.Fatalf("during the outage the runtime serves %s, want R1 %s", l.Digest, v1.Digest)
	}

	// The agent process restarts during the outage and serves from its cache.
	st.runtime = fakes.NewRuntime() // a fresh runtime has nothing loaded
	st.link = fakes.NewLink(s.Coordinator, st.fleet.ID)
	st.link.SetDown(true)
	st.start(t)
	if err := st.agent.Restore(ctx); err != nil {
		t.Fatal(err)
	}
	if l, ok := st.runtime.Loaded(key(tn.Account.ID, a.ID, "dev")); !ok || l.Digest != v1.Digest {
		t.Fatalf("after a restart with the control plane down the runtime serves %+v, want R1 from the cache", l)
	}

	// The control plane returns: one full resync, no missed final revision.
	st.link.SetDown(false)
	converge(t, s, st)
	if l, _ := st.runtime.Loaded(key(tn.Account.ID, a.ID, "dev")); l.Digest != v2.Digest || l.Generation != 2 {
		t.Fatalf("after reconnect the runtime serves %+v, want R2 at generation 2", l)
	}
	if status, _ := s.Deploy.Status(ctx, tn.Developer, a.ID, "dev"); status.Phase != deploy.PhaseReady || status.DesiredGeneration != 2 {
		t.Fatalf("status = %+v", status)
	}
}

func TestARunningExecutionStaysPinnedWhileTheDeploymentChanges(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	st := newSite(t, s, "nonprod", tn.Account)
	ctx := s.Env.Ctx()
	a, v1 := s.Publish(t, tn, "support")
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	converge(t, s, st)
	k := key(tn.Account.ID, a.ID, "dev")
	running, _ := st.runtime.StartExecution(k)

	v2 := s.Republish(t, tn, a.ID, 0.3)
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 2, Environment: "dev", ExpectedGeneration: 1}); err != nil {
		t.Fatal(err)
	}
	converge(t, s, st)

	fresh, _ := st.runtime.StartExecution(k)
	if running.Digest != v1.Digest || fresh.Digest != v2.Digest {
		t.Fatalf("running %s, new %s: the running execution must keep R1 (%s) and new work take R2 (%s)", running.Digest, fresh.Digest, v1.Digest, v2.Digest)
	}
}

// staleControl serves an old snapshot, as a delayed or reordered message would.
type staleControl struct {
	fleet.Control
	old fleetsync.Snapshot
}

func (s staleControl) Snapshot(context.Context) (fleetsync.Snapshot, error) { return s.old, nil }

func TestAnOlderSnapshotIsNeverActivated(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	st := newSite(t, s, "nonprod", tn.Account)
	ctx := s.Env.Ctx()
	a, v1 := s.Publish(t, tn, "support")
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	converge(t, s, st)
	old, _ := s.Coordinator.Snapshot(ctx, st.fleet.ID)

	v2 := s.Republish(t, tn, a.ID, 0.3)
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 2, Environment: "dev", ExpectedGeneration: 1}); err != nil {
		t.Fatal(err)
	}
	converge(t, s, st)

	// A late copy of the older snapshot arrives. It must change nothing.
	cache, _ := fleet.NewFileCache(st.cache)
	late, err := fleet.New(staleControl{Control: st.link, old: old}, st.runtime, st.infra, cache, fast())
	if err != nil {
		t.Fatal(err)
	}
	if err := late.Restore(ctx); err != nil { // loads the cache: revision of R2
		t.Fatal(err)
	}
	if err := late.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if l, _ := st.runtime.Loaded(key(tn.Account.ID, a.ID, "dev")); l.Digest != v2.Digest {
		t.Fatalf("the runtime serves %s after an old snapshot arrived, want R2 %s (not R1 %s)", l.Digest, v2.Digest, v1.Digest)
	}
}

// corruptingControl hands the agent a snapshot whose release no longer matches its digest, with
// a snapshot digest recomputed to match: a faulty or malicious source.
type corruptingControl struct{ fleet.Control }

func (c corruptingControl) Snapshot(ctx context.Context) (fleetsync.Snapshot, error) {
	snap, err := c.Control.Snapshot(ctx)
	if err != nil {
		return snap, err
	}
	for i := range snap.Items {
		snap.Items[i].Artifact += " "
	}
	snap.Digest = snap.ComputeDigest()
	return snap, nil
}

func TestACorruptReleaseFailsSafelyAndTheLastKnownGoodStaysActive(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	st := newSite(t, s, "nonprod", tn.Account)
	ctx := s.Env.Ctx()
	a, v1 := s.Publish(t, tn, "support")
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	converge(t, s, st)
	v2 := s.Republish(t, tn, a.ID, 0.3)
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 2, Environment: "dev", ExpectedGeneration: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reconciler.Dispatch(ctx); err != nil {
		t.Fatal(err)
	}
	cache, _ := fleet.NewFileCache(t.TempDir())
	bad, _ := fleet.New(corruptingControl{st.link}, st.runtime, st.infra, cache, fast())
	if err := bad.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if l, _ := st.runtime.Loaded(key(tn.Account.ID, a.ID, "dev")); l.Digest != v1.Digest {
		t.Fatalf("the runtime serves %s, want R1 %s: a corrupt R2 (%s) must not replace it", l.Digest, v1.Digest, v2.Digest)
	}
	if state := bad.State()[key(tn.Account.ID, a.ID, "dev")]; state.Phase != "Degraded" {
		t.Fatalf("state = %+v, want Degraded", state)
	}
}

func TestTwoAccountsShareAFleetWithoutLeakage(t *testing.T) {
	s := stack.New(t)
	t1, t2 := s.NewTenant(), s.NewTenant()
	st := newSite(t, s, "nonprod", t1.Account, t2.Account)
	ctx := s.Env.Ctx()
	a1, v1 := s.Publish(t, t1, "support")
	a2, v2 := s.Publish(t, t2, "support") // the same name, another account
	for _, c := range []struct {
		tn stack.Tenant
		id string
	}{{t1, a1.ID}, {t2, a2.ID}} {
		if _, err := s.Deploy.Deploy(ctx, c.tn.Developer, deploy.DeployInput{AgentID: c.id, VersionNumber: 1, Environment: "dev"}); err != nil {
			t.Fatal(err)
		}
	}
	converge(t, s, st)

	l1, ok1 := st.runtime.Loaded(key(t1.Account.ID, a1.ID, "dev"))
	l2, ok2 := st.runtime.Loaded(key(t2.Account.ID, a2.ID, "dev"))
	if !ok1 || !ok2 || l1.Digest != v1.Digest || l2.Digest != v2.Digest {
		t.Fatalf("loaded %+v / %+v, want each account's own release", l1, l2)
	}
	if len(st.runtime.Keys()) != 2 {
		t.Fatalf("the runtime serves %v, want exactly the two accounts' agents", st.runtime.Keys())
	}
	// Removing an account's grant makes the fleet stop serving it.
	s.Env.Exec(`DELETE FROM fleet_account_grants WHERE fleet_id = $1 AND account_id = $2`, st.fleet.ID, t2.Account.ID)
	s.Env.Exec(`UPDATE fleet_revisions SET revision = revision + 1 WHERE fleet_id = $1`, st.fleet.ID)
	converge(t, s, st)
	if keys := st.runtime.Keys(); len(keys) != 1 || keys[0] != key(t1.Account.ID, a1.ID, "dev") {
		t.Fatalf("after the grant was removed the runtime serves %v", keys)
	}
}

func TestRevokingUnloadsTheReleaseAndCompletes(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	st := newSite(t, s, "nonprod", tn.Account)
	ctx := s.Env.Ctx()
	a, _ := s.Publish(t, tn, "support")
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	converge(t, s, st)
	if _, err := s.Deploy.RevokeRollout(ctx, tn.Maintainer, a.ID, "dev", nil); err != nil {
		t.Fatal(err)
	}
	revisions, err := s.Deploy.ListRolloutRevisions(ctx, tn.Reporter, a.ID, "dev", 1)
	if err != nil || len(revisions) != 1 || revisions[0].Kind != "revoke" {
		t.Fatalf("the newest revision = %+v, %v; want the revoke", revisions, err)
	}
	rv := revisions[0]
	converge(t, s, st)
	if _, ok := st.runtime.Loaded(key(tn.Account.ID, a.ID, "dev")); ok {
		t.Fatal("a revoked release is still served")
	}
	if got := platformtest.Value[string](s.Env, `SELECT status FROM agent_rollout_revisions WHERE id = $1`, rv.ID); got != "completed" {
		t.Fatalf("the revocation = %q, want completed once the fleet unloaded it", got)
	}
}

func TestPoolIntentsAreProjectedAndObserved(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	st := newSite(t, s, "nonprod", tn.Account)
	ctx := s.Env.Ctx()
	poolID := platformtest.Value[string](s.Env, `INSERT INTO runtime_pool_intents (fleet_id, name, profile, replicas_min, replicas_max, digest)
		VALUES ($1, 'shared', '{"image":"robotelos/harness:1"}', 2, 4, 'sha256:p1') RETURNING id::text`, st.fleet.ID)
	s.Env.Exec(`INSERT INTO outbox_events (event_type, payload) VALUES ('pool.changed', jsonb_build_object('fleetId', $1::text))`, st.fleet.ID)
	converge(t, s, st)

	if pools := st.infra.Pools(); len(pools) != 1 || pools[0].Name != "shared" || pools[0].ReplicasMin != 2 {
		t.Fatalf("projected pools = %+v", pools)
	}
	if got := s.Env.Count(`SELECT count(*) FROM runtime_pool_status WHERE pool_id = $1 AND observed_generation = 1 AND ready_replicas = 2`, poolID); got != 1 {
		t.Fatal("the pool's observed status did not reach the control plane")
	}
	// Infrastructure health is separate from release readiness: no deployment exists, none is Ready.
	if n := s.Env.Count(`SELECT count(*) FROM agent_rollout_observations`); n != 0 {
		t.Fatalf("%d deployment statuses came from a pool", n)
	}
	_ = ctx
}

func TestARunningAgentFollowsTheControlPlaneAndConvergesQuickly(t *testing.T) {
	s := stack.New(t)
	s.Coordinator.SetPollInterval(10 * time.Millisecond)
	tn := s.NewTenant()
	st := newSite(t, s, "nonprod", tn.Account)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); _ = s.Reconciler.Run(ctx, 20*time.Millisecond) }()
	go func() { defer wg.Done(); _ = st.agent.Run(ctx) }()
	defer func() { cancel(); wg.Wait() }()

	a, v1 := s.Publish(t, tn, "support")
	start := time.Now()
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 10*time.Second, func() bool {
		status, err := s.Deploy.Status(ctx, tn.Developer, a.ID, "dev")
		return err == nil && status.Phase == deploy.PhaseReady
	})
	elapsed := time.Since(start)
	t.Logf("a deployment became Ready in %v with the control plane's workers and one fleet agent running", elapsed)
	if elapsed > 5*time.Second {
		t.Fatalf("convergence took %v; the PRD target for a connected fleet is 10 s at p95", elapsed)
	}
	if l, _ := st.runtime.Loaded(key(tn.Account.ID, a.ID, "dev")); l.Digest != v1.Digest {
		t.Fatalf("serving %s", l.Digest)
	}
}

func waitFor(t *testing.T, d time.Duration, cond func() bool) {
	t.Helper()
	testkit.WaitFor(t, d, cond)
}

func TestPromotionAcrossFleetsEndToEnd(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	devSite := newSite(t, s, "nonprod", tn.Account)
	prodSite := newSite(t, s, "prod", tn.Account)
	ctx := s.Env.Ctx()
	a, v1 := s.Publish(t, tn, "support")
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	converge(t, s, devSite, prodSite)
	if _, err := s.Deploy.RecordEvaluation(ctx, tn.Developer, deploy.EvaluationInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev", Name: "smoke", Passed: true}); err != nil {
		t.Fatal(err)
	}
	p, err := s.Deploy.RequestPromotion(ctx, tn.Developer, deploy.PromotionInput{AgentID: a.ID, VersionNumber: 1, From: "dev", To: "prod"})
	if err != nil {
		t.Fatal(err)
	}
	converge(t, s, devSite, prodSite)
	if _, ok := prodSite.runtime.Loaded(key(tn.Account.ID, a.ID, "prod")); ok {
		t.Fatal("production serves a release that no one approved")
	}
	if _, err := s.Deploy.ApprovePromotion(ctx, tn.Maintainer, p.ID, "ok"); err != nil {
		t.Fatal(err)
	}
	converge(t, s, devSite, prodSite)

	// The same digest that ran in dev runs in prod, on the prod fleet only.
	if l, ok := prodSite.runtime.Loaded(key(tn.Account.ID, a.ID, "prod")); !ok || l.Digest != v1.Digest {
		t.Fatalf("prod serves %+v, want the digest that was tested in dev: %s", l, v1.Digest)
	}
	if _, ok := devSite.runtime.Loaded(key(tn.Account.ID, a.ID, "prod")); ok {
		t.Fatal("the nonprod fleet serves a production release")
	}
	if got, _ := s.Deploy.GetPromotion(ctx, tn.Owner, p.ID); got.State != deploy.PromotionSucceeded {
		t.Fatalf("promotion state = %s, want succeeded once the prod fleet is Ready", got.State)
	}
}

// newSiteOver is a site whose agent reaches the control plane through control, whatever transport that is.
func newSiteOver(t *testing.T, s *stack.Stack, fl platformtest.Fleet, control fleet.Control) *site {
	t.Helper()
	st := &site{fleet: fl, runtime: fakes.NewRuntime(), infra: fakes.NewInfra(), cache: t.TempDir()}
	cache, err := fleet.NewFileCache(st.cache)
	if err != nil {
		t.Fatal(err)
	}
	if st.agent, err = fleet.New(control, st.runtime, st.infra, cache, fast()); err != nil {
		t.Fatal(err)
	}
	return st
}
