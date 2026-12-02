//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package reconcile_test

import (
	"os"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

func revision(s *stack.Stack, fleetID string) int64 {
	return platformtest.Value[int64](s.Env, `SELECT revision FROM fleet_revisions WHERE fleet_id = $1`, fleetID)
}

func pending(s *stack.Stack) int64 {
	return s.Env.Count(`SELECT count(*) FROM outbox_events WHERE processed_at IS NULL`)
}

func TestADeploymentAdvancesOnlyTheRevisionOfTheFleetsThatServeIt(t *testing.T) {
	s := stack.New(t)
	tn, other := s.NewTenant(), s.NewTenant()
	nonprod := s.Env.NewFleet("nonprod", tn.Account)
	prod := s.Env.NewFleet("prod", tn.Account)
	strangers := s.Env.NewFleet("nonprod", other.Account) // another account's fleet

	a, _ := s.Publish(t, tn, "support")
	if _, err := s.Deploy.Deploy(s.Env.Ctx(), tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	res, err := s.Reconciler.Dispatch(s.Env.Ctx())
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if res.Events == 0 || res.FleetsAdvanced != 1 {
		t.Fatalf("result = %+v, want events handled and exactly one fleet advanced", res)
	}
	if revision(s, nonprod.ID) != 1 {
		t.Fatalf("the nonprod fleet of the account is at revision %d, want 1", revision(s, nonprod.ID))
	}
	if revision(s, prod.ID) != 0 {
		t.Fatal("a dev deployment advanced a prod fleet")
	}
	if revision(s, strangers.ID) != 0 {
		t.Fatal("a deployment advanced a fleet that was not granted the account")
	}
	if n := pending(s); n != 0 {
		t.Fatalf("%d events are still pending", n)
	}
}

func TestDispatchingAgainChangesNothing(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	fleet := s.Env.NewFleet("nonprod", tn.Account)
	a, _ := s.Publish(t, tn, "support")
	if _, err := s.Deploy.Deploy(s.Env.Ctx(), tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reconciler.Dispatch(s.Env.Ctx()); err != nil {
		t.Fatal(err)
	}
	before := revision(s, fleet.ID)
	res, err := s.Reconciler.Dispatch(s.Env.Ctx())
	if err != nil || res.Events != 0 || revision(s, fleet.ID) != before {
		t.Fatalf("a second dispatch = %+v, %v, revision %d -> %d", res, err, before, revision(s, fleet.ID))
	}
}

func TestEventsThatNoFleetNeedsDoNotAdvanceAnyRevision(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	fleet := s.Env.NewFleet("nonprod", tn.Account)
	s.Publish(t, tn, "support") // created, versioned, but never deployed
	res, err := s.Reconciler.Dispatch(s.Env.Ctx())
	if err != nil {
		t.Fatal(err)
	}
	if res.Events == 0 || res.FleetsAdvanced != 0 || revision(s, fleet.ID) != 0 {
		t.Fatalf("result = %+v, revision %d: authoring events must not wake fleets", res, revision(s, fleet.ID))
	}
}

func TestConcurrentWorkersHandleEveryEventExactlyOnce(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	s.Env.NewFleet("nonprod", tn.Account)
	for i := 0; i < 12; i++ {
		a, _ := s.Publish(t, tn, "agent-"+string(rune('a'+i)))
		if _, err := s.Deploy.Deploy(s.Env.Ctx(), tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
			t.Fatal(err)
		}
	}
	total := s.Env.Count(`SELECT count(*) FROM outbox_events`)

	var wg sync.WaitGroup
	handled := make([]int, 4)
	for w := range handled {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				res, err := s.Reconciler.Dispatch(s.Env.Ctx())
				if err != nil {
					t.Errorf("worker %d: %v", w, err)
					return
				}
				if res.Events == 0 {
					return
				}
				handled[w] += res.Events
			}
		}()
	}
	wg.Wait()
	sum := 0
	for _, n := range handled {
		sum += n
	}
	if int64(sum) != total {
		t.Fatalf("workers handled %d events in total, want %d (each exactly once)", sum, total)
	}
	if pending(s) != 0 {
		t.Fatal("events are still pending")
	}
}

func report(s *stack.Stack, fleetID, accountID, agentID, env string, generation int64, phase, digest string) {
	s.Env.Exec(`INSERT INTO agent_rollout_observations (account_id, agent_id, environment_id, fleet_id, observed_generation, observed_release_digest, phase, message)
		SELECT $1, $2, id, $3, $4, $5, $6, '' FROM environments WHERE account_id = $1 AND environment_name = $7
		ON CONFLICT (account_id, agent_id, environment_id, fleet_id) DO UPDATE SET observed_generation = EXCLUDED.observed_generation,
		  observed_release_digest = EXCLUDED.observed_release_digest, phase = EXCLUDED.phase`, accountID, agentID, fleetID, generation, digest, phase, env)
}

// reportSplit is report with the split the fleet applied.
func reportSplit(s *stack.Stack, fleetID, accountID, agentID, env string, generation int64, phase, digest, candidate string, percent int) {
	s.Env.Exec(`INSERT INTO agent_rollout_observations (account_id, agent_id, environment_id, fleet_id, observed_generation, observed_release_digest, phase, message, observed_candidate_digest, observed_candidate_percent)
		SELECT $1, $2, id, $3, $4, $5, $6, '', $8, $9 FROM environments WHERE account_id = $1 AND environment_name = $7
		ON CONFLICT (account_id, agent_id, environment_id, fleet_id) DO UPDATE SET observed_generation = EXCLUDED.observed_generation,
		  observed_release_digest = EXCLUDED.observed_release_digest, phase = EXCLUDED.phase,
		  observed_candidate_digest = EXCLUDED.observed_candidate_digest, observed_candidate_percent = EXCLUDED.observed_candidate_percent`,
		accountID, agentID, fleetID, generation, digest, phase, env, candidate, percent)
}

func deployment(s *stack.Stack, id string) (status, message string) {
	return platformtest.Value[string](s.Env, `SELECT status FROM agent_rollout_revisions WHERE id = $1`, id), platformtest.Value[string](s.Env, `SELECT COALESCE(error_message, '') FROM agent_rollout_revisions WHERE id = $1`, id)
}

func TestADeploymentCompletesWhenEveryServingFleetIsReady(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	f1, f2 := s.Env.NewFleet("nonprod", tn.Account), s.Env.NewFleet("nonprod", tn.Account)
	a, v := s.Publish(t, tn, "support")
	d, err := s.Deploy.Deploy(s.Env.Ctx(), tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.Reconciler.Settle(s.Env.Ctx()); err != nil {
		t.Fatal(err)
	}
	if st, _ := deployment(s, d.ID); st != "applying" {
		t.Fatalf("status with no observations = %q, want applying", st)
	}
	report(s, f1.ID, tn.Account.ID, a.ID, "dev", 1, "Ready", v.Digest)
	if _, err := s.Reconciler.Settle(s.Env.Ctx()); err != nil {
		t.Fatal(err)
	}
	if st, _ := deployment(s, d.ID); st != "applying" {
		t.Fatalf("with one of two fleets ready, status = %q, want applying", st)
	}
	report(s, f2.ID, tn.Account.ID, a.ID, "dev", 1, "Ready", v.Digest)
	res, err := s.Reconciler.Settle(s.Env.Ctx())
	if err != nil || res.Completed != 1 {
		t.Fatalf("Settle = %+v, %v", res, err)
	}
	if st, _ := deployment(s, d.ID); st != "completed" {
		t.Fatalf("status = %q, want completed", st)
	}
}

func TestADeploymentFailsWhenAFleetDoesNotConverge(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	f := s.Env.NewFleet("nonprod", tn.Account)
	a, v := s.Publish(t, tn, "support")
	d, _ := s.Deploy.Deploy(s.Env.Ctx(), tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"})
	report(s, f.ID, tn.Account.ID, a.ID, "dev", 1, "Degraded", v.Digest)
	res, err := s.Reconciler.Settle(s.Env.Ctx())
	if err != nil || res.Failed != 1 {
		t.Fatalf("Settle = %+v, %v", res, err)
	}
	st, msg := deployment(s, d.ID)
	if st != "failed" || msg == "" {
		t.Fatalf("status = %q, message %q: a failed rollout must say so, never claim success", st, msg)
	}
}

func TestADeploymentNobodyServesStaysApplyingAndSaysWhy(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant() // no fleet was granted this account
	a, _ := s.Publish(t, tn, "support")
	d, _ := s.Deploy.Deploy(s.Env.Ctx(), tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"})
	if _, err := s.Reconciler.Settle(s.Env.Ctx()); err != nil {
		t.Fatal(err)
	}
	st, msg := deployment(s, d.ID)
	if st != "applying" || msg == "" {
		t.Fatalf("status = %q, message %q: with no fleet the deployment waits and explains", st, msg)
	}
}

func TestANewerGenerationSupersedesAnUnfinishedDeployment(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	s.Env.NewFleet("nonprod", tn.Account)
	a, _ := s.Publish(t, tn, "support")
	s.Republish(t, tn, a.ID, 0.3)
	d1, _ := s.Deploy.Deploy(s.Env.Ctx(), tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"})
	if _, err := s.Deploy.Deploy(s.Env.Ctx(), tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 2, Environment: "dev", ExpectedGeneration: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reconciler.Settle(s.Env.Ctx()); err != nil {
		t.Fatal(err)
	}
	if st, _ := deployment(s, d1.ID); st != "cancelled" {
		t.Fatalf("the superseded deployment = %q, want cancelled", st)
	}
}

func TestAPromotionSucceedsOnlyWhenItsDeploymentConverged(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	devFleet, prodFleet := s.Env.NewFleet("nonprod", tn.Account), s.Env.NewFleet("prod", tn.Account)
	a, v := s.Publish(t, tn, "support")
	ctx := s.Env.Ctx()
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	report(s, devFleet.ID, tn.Account.ID, a.ID, "dev", 1, "Ready", v.Digest)
	if _, err := s.Deploy.RecordEvaluation(ctx, tn.Developer, deploy.EvaluationInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev", Name: "smoke", Passed: true}); err != nil {
		t.Fatal(err)
	}
	p, err := s.Deploy.RequestPromotion(ctx, tn.Developer, deploy.PromotionInput{AgentID: a.ID, VersionNumber: 1, From: "dev", To: "prod"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Deploy.ApprovePromotion(ctx, tn.Maintainer, p.ID, ""); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Reconciler.Settle(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Deploy.GetPromotion(ctx, tn.Owner, p.ID); got.State != deploy.PromotionApplying {
		t.Fatalf("approved but not converged, state = %s: approval is not success", got.State)
	}
	report(s, prodFleet.ID, tn.Account.ID, a.ID, "prod", 1, "Ready", v.Digest)
	if _, err := s.Reconciler.Settle(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Deploy.GetPromotion(ctx, tn.Owner, p.ID); got.State != deploy.PromotionSucceeded {
		t.Fatalf("converged, state = %s, want succeeded", got.State)
	}
}

func TestAFailedPromotionLeavesARollbackPath(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	devFleet, prodFleet := s.Env.NewFleet("nonprod", tn.Account), s.Env.NewFleet("prod", tn.Account)
	a, v1 := s.Publish(t, tn, "support")
	ctx := s.Env.Ctx()

	// v1 reaches production and is healthy there.
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	report(s, devFleet.ID, tn.Account.ID, a.ID, "dev", 1, "Ready", v1.Digest)
	promote := func(version int, expected int64) deploy.Promotion {
		if _, err := s.Deploy.RecordEvaluation(ctx, tn.Developer, deploy.EvaluationInput{AgentID: a.ID, VersionNumber: version, Environment: "dev", Name: "smoke", Passed: true}); err != nil {
			t.Fatal(err)
		}
		p, err := s.Deploy.RequestPromotion(ctx, tn.Developer, deploy.PromotionInput{AgentID: a.ID, VersionNumber: version, From: "dev", To: "prod", ExpectedTargetGeneration: expected})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Deploy.ApprovePromotion(ctx, tn.Maintainer, p.ID, ""); err != nil {
			t.Fatal(err)
		}
		return p
	}
	promote(1, 0)
	report(s, prodFleet.ID, tn.Account.ID, a.ID, "prod", 1, "Ready", v1.Digest)
	if _, err := s.Reconciler.Settle(ctx); err != nil {
		t.Fatal(err)
	}

	// v2 is promoted and the prod fleet cannot run it.
	v2 := s.Republish(t, tn, a.ID, 0.3)
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 2, Environment: "dev", ExpectedGeneration: 1}); err != nil {
		t.Fatal(err)
	}
	report(s, devFleet.ID, tn.Account.ID, a.ID, "dev", 2, "Ready", v2.Digest)
	p2 := promote(2, 1)
	report(s, prodFleet.ID, tn.Account.ID, a.ID, "prod", 2, "Degraded", v2.Digest)
	if _, err := s.Reconciler.Settle(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Deploy.GetPromotion(ctx, tn.Owner, p2.ID); got.State != deploy.PromotionFailed {
		t.Fatalf("state = %s, want failed", got.State)
	}
	rb, err := s.Deploy.Rollback(ctx, tn.Maintainer, deploy.RollbackInput{AgentID: a.ID, Environment: "prod", ExpectedGeneration: 2})
	if err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	if rb.Digest != v1.Digest || rb.Generation != 3 {
		t.Fatalf("rollback = %+v, want v1's digest at generation 3", rb)
	}
}

func TestAnElapsedCanaryPauseAdvancesTheStepAndTheFleetsLearnOfIt(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	fleet := s.Env.NewFleet("nonprod", tn.Account)
	a, v1 := s.Publish(t, tn, "support")
	ctx := s.Env.Ctx()
	if _, err := s.Deploy.ApplyRollout(ctx, tn.Developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{Version: intp(1)}}); err != nil {
		t.Fatal(err)
	}
	v2 := s.Republish(t, tn, a.ID, 0.3)
	steps := deploy.Strategy{Type: deploy.StrategyCanary, Steps: []deploy.Step{{Percent: 10, Pause: time.Minute}, {Percent: 50}}}
	if _, err := s.Deploy.ApplyRollout(ctx, tn.Developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{Version: intp(2), Strategy: steps}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reconciler.Dispatch(ctx); err != nil {
		t.Fatal(err)
	}
	before := revision(s, fleet.ID)

	if res, err := s.Reconciler.Progress(ctx); err != nil || res.Advanced != 0 {
		t.Fatalf("Progress before the pause ran = %+v, %v", res, err)
	}
	if _, err := s.Env.Admin.Exec(ctx, `UPDATE agent_rollouts SET step_started_at = now() - interval '2 minutes' WHERE agent_id = $1`, a.ID); err != nil {
		t.Fatal(err)
	}
	// The pause ran, but the step is taken only once the fleet serves the current one.
	reportSplit(s, fleet.ID, tn.Account.ID, a.ID, "dev", 2, "Ready", v1.Digest, v2.Digest, 10)
	if res, err := s.Reconciler.Progress(ctx); err != nil || res.Advanced != 1 {
		t.Fatalf("Progress after the pause ran = %+v, %v", res, err)
	}
	if _, err := s.Reconciler.Dispatch(ctx); err != nil {
		t.Fatal(err)
	}
	if after := revision(s, fleet.ID); after != before+1 {
		t.Fatalf("fleet revision %d -> %d: a step must reach the fleets that serve the environment", before, after)
	}
	r, err := s.Deploy.GetRollout(ctx, tn.Reporter, a.ID, "dev")
	if err != nil || r.Status.CurrentStep != 1 || r.Status.Split.Percent != 50 {
		t.Fatalf("rollout = %+v, %v", r, err)
	}
}

func intp(n int) *int { return &n }
