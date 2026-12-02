//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package reconcile_test

import (
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
)

func age(s *stack.Stack, agentID string, env string) {
	s.Env.Exec(`UPDATE agent_rollouts SET step_started_at = now() - interval '2 hours' WHERE agent_id = $1 AND environment_name = $2`, agentID, env)
}

// A canary step is taken when its pause has elapsed and the fleets that serve it report Ready at its split.
// A fleet that is not there yet makes the step wait; a fleet that reports Degraded pauses the rollout, so that
// a failing candidate never reaches the next share on the clock alone.
func TestACanaryStepWaitsForReadyFleetsAndAnUnhealthyFleetPausesIt(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	fleet := s.Env.NewFleet("nonprod", tn.Account)
	a, v1 := s.Publish(t, tn, "support")
	ctx := s.Env.Ctx()
	if _, err := s.Deploy.ApplyRollout(ctx, tn.Developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{Version: intp(1)}}); err != nil {
		t.Fatal(err)
	}
	v2 := s.Republish(t, tn, a.ID, 0.3)
	strategy := deploy.Strategy{Type: deploy.StrategyCanary, Steps: []deploy.Step{{Percent: 10, Pause: time.Minute}, {Percent: 50, Pause: time.Minute}}}
	r, err := s.Deploy.ApplyRollout(ctx, tn.Developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{Version: intp(2), Strategy: strategy}})
	if err != nil {
		t.Fatal(err)
	}
	age(s, a.ID, "dev")

	// The fleet has not reported anything: the step waits.
	if res, err := s.Reconciler.Progress(ctx); err != nil || res.Advanced != 0 {
		t.Fatalf("a fleet that has not reported: %+v, %v, want no step", res, err)
	}
	// Ready, but not yet at the desired split: Aggregate calls that Degraded, and the rollout pauses.
	reportSplit(s, fleet.ID, tn.Account.ID, a.ID, "dev", r.Generation, "Ready", v1.Digest, "", 0)
	if res, err := s.Reconciler.Progress(ctx); err != nil || res.Advanced != 1 {
		t.Fatalf("a fleet without the split: %+v, %v, want the rollout held", res, err)
	}
	held, _ := s.Deploy.GetRollout(ctx, tn.Reporter, a.ID, "dev")
	if !held.Spec.Paused || held.Status.CurrentStep != 0 || held.Status.CandidateVersion != 2 {
		t.Fatalf("rollout = %+v, want paused at step 0 with its candidate", held)
	}
	// A paused rollout never moves on its own, whatever the fleets say afterwards.
	age(s, a.ID, "dev")
	reportSplit(s, fleet.ID, tn.Account.ID, a.ID, "dev", held.Generation, "Ready", v1.Digest, v2.Digest, 10)
	if res, err := s.Reconciler.Progress(ctx); err != nil || res.Advanced != 0 {
		t.Fatalf("a paused rollout: %+v, %v, want no step", res, err)
	}
}

func TestAHealthyCanaryTakesTheStepOnTheClock(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	fleet := s.Env.NewFleet("nonprod", tn.Account)
	a, v1 := s.Publish(t, tn, "support")
	ctx := s.Env.Ctx()
	if _, err := s.Deploy.ApplyRollout(ctx, tn.Developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{Version: intp(1)}}); err != nil {
		t.Fatal(err)
	}
	v2 := s.Republish(t, tn, a.ID, 0.3)
	strategy := deploy.Strategy{Type: deploy.StrategyCanary, Steps: []deploy.Step{{Percent: 10, Pause: time.Minute}, {Percent: 50, Pause: time.Minute}}}
	r, err := s.Deploy.ApplyRollout(ctx, tn.Developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{Version: intp(2), Strategy: strategy}})
	if err != nil {
		t.Fatal(err)
	}
	age(s, a.ID, "dev")
	reportSplit(s, fleet.ID, tn.Account.ID, a.ID, "dev", r.Generation, "Applied", v1.Digest, v2.Digest, 10)
	if res, err := s.Reconciler.Progress(ctx); err != nil || res.Advanced != 0 {
		t.Fatalf("a fleet that is Applied but not Ready: %+v, %v, want the step to wait", res, err)
	}
	reportSplit(s, fleet.ID, tn.Account.ID, a.ID, "dev", r.Generation, "Ready", v1.Digest, v2.Digest, 10)
	if res, err := s.Reconciler.Progress(ctx); err != nil || res.Advanced != 1 {
		t.Fatalf("a Ready fleet: %+v, %v, want the step taken", res, err)
	}
	if got, _ := s.Deploy.GetRollout(ctx, tn.Reporter, a.ID, "dev"); got.Status.CurrentStep != 1 || got.Spec.Paused {
		t.Fatalf("rollout = %+v, want step 1, not paused", got)
	}
}

// A promotion of a canary is not over when its first revision is: at 5 percent nothing has been released.
// It succeeds when the candidate became the stable release and that generation is Ready, and fails when the
// rollout is ended first.
func TestAProductionCanaryPromotionSucceedsOnlyWhenTheRolloutCompletes(t *testing.T) {
	for _, ending := range []string{"completes", "is aborted"} {
		t.Run(ending, func(t *testing.T) {
			s := stack.New(t)
			tn := s.NewTenant()
			devFleet, prodFleet := s.Env.NewFleet("nonprod", tn.Account), s.Env.NewFleet("prod", tn.Account)
			a, v1 := s.Publish(t, tn, "support")
			ctx := s.Env.Ctx()
			if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
				t.Fatal(err)
			}
			report(s, devFleet.ID, tn.Account.ID, a.ID, "dev", 1, "Ready", v1.Digest)
			request := func(version int, expected int64, strategy deploy.Strategy) deploy.Promotion {
				if _, err := s.Deploy.RecordEvaluation(ctx, tn.Developer, deploy.EvaluationInput{AgentID: a.ID, VersionNumber: version, Environment: "dev", Name: "smoke", Passed: true}); err != nil {
					t.Fatal(err)
				}
				p, err := s.Deploy.RequestPromotion(ctx, tn.Developer, deploy.PromotionInput{AgentID: a.ID, VersionNumber: version, From: "dev", To: "prod", ExpectedTargetGeneration: expected, Strategy: strategy})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := s.Deploy.ApprovePromotion(ctx, tn.Maintainer, p.ID, ""); err != nil {
					t.Fatal(err)
				}
				return p
			}
			request(1, 0, deploy.Strategy{})
			report(s, prodFleet.ID, tn.Account.ID, a.ID, "prod", 1, "Ready", v1.Digest)
			if _, err := s.Reconciler.Settle(ctx); err != nil {
				t.Fatal(err)
			}
			v2 := s.Republish(t, tn, a.ID, 0.3)
			if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 2, Environment: "dev", ExpectedGeneration: 1}); err != nil {
				t.Fatal(err)
			}
			strategy := deploy.Strategy{Type: deploy.StrategyCanary, Steps: []deploy.Step{{Percent: 5, Pause: time.Minute}, {Percent: 50, Pause: time.Minute}}}
			p := request(2, 1, strategy)
			state := func() string {
				got, err := s.Deploy.GetPromotion(ctx, tn.Owner, p.ID)
				if err != nil {
					t.Fatal(err)
				}
				return got.State
			}
			settle := func() {
				if _, err := s.Reconciler.Settle(ctx); err != nil {
					t.Fatal(err)
				}
			}
			// Generation 2: the canary at 5 percent is Ready. Its revision completes; the promotion does not.
			reportSplit(s, prodFleet.ID, tn.Account.ID, a.ID, "prod", 2, "Ready", v1.Digest, v2.Digest, 5)
			settle()
			if got := state(); got != deploy.PromotionApplying {
				t.Fatalf("at 5 percent the promotion is %s, want applying: nothing has been released yet", got)
			}
			// Generation 3: the second step. The first revision is superseded, and that is no failure.
			age(s, a.ID, "prod")
			if res, err := s.Reconciler.Progress(ctx); err != nil || res.Advanced != 1 {
				t.Fatalf("Progress = %+v, %v", res, err)
			}
			settle()
			if got := state(); got != deploy.PromotionApplying {
				t.Fatalf("after a step the promotion is %s, want applying", got)
			}
			reportSplit(s, prodFleet.ID, tn.Account.ID, a.ID, "prod", 3, "Ready", v1.Digest, v2.Digest, 50)

			if ending == "is aborted" {
				if _, err := s.Deploy.ApplyRollout(ctx, tn.Maintainer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "prod", Spec: deploy.RolloutSpec{Version: intp(1)}}); err != nil {
					t.Fatal(err)
				}
				settle()
				if got := state(); got != deploy.PromotionFailed {
					t.Fatalf("after an abort the promotion is %s, want failed", got)
				}
				return
			}
			age(s, a.ID, "prod")
			if res, err := s.Reconciler.Progress(ctx); err != nil || res.Advanced != 1 {
				t.Fatalf("the last step: %+v, %v", res, err)
			}
			settle()
			if got := state(); got != deploy.PromotionSucceeded {
				// The completing revision is applying until the fleet reports it, and the promotion follows it.
				reportSplit(s, prodFleet.ID, tn.Account.ID, a.ID, "prod", 4, "Ready", v2.Digest, "", 0)
				settle()
			}
			if got := state(); got != deploy.PromotionSucceeded {
				t.Fatalf("after the rollout completed the promotion is %s, want succeeded (completed revisions: %v)", got,
					platformtest.Value[int64](s.Env, `SELECT count(*) FROM agent_rollout_revisions WHERE kind = 'complete' AND status = 'completed'`))
			}
		})
	}
}
