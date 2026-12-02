//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
)

// A canary moves through its steps by itself when a step has a pause and the pause has elapsed,
// and by a person's word when it has none. After the last step the candidate becomes the stable
// version. These tests drive the worker that does it with a clock they hold.

func timed(pauses ...time.Duration) deploy.Strategy {
	s := deploy.Strategy{Type: deploy.StrategyCanary}
	for i, p := range pauses {
		s.Steps = append(s.Steps, deploy.Step{Percent: (i + 1) * 10, Pause: p})
	}
	return s
}

// age makes the current step of an agent's candidate start d ago, as if that much time had passed.
func (f fixture) age(t *testing.T, a agents.Agent, d time.Duration) {
	t.Helper()
	if _, err := f.env.Admin.Exec(f.env.Ctx(), `UPDATE agent_rollouts SET step_started_at = now() - $2::interval WHERE agent_id = $1`, a.ID, d.String()); err != nil {
		t.Fatal(err)
	}
}

func (f fixture) due(t *testing.T) deploy.AdvanceResult {
	t.Helper()
	res, err := deploy.AdvanceDue(f.env.Ctx(), f.env.Control, time.Now(), 100)
	if err != nil {
		t.Fatalf("AdvanceDue: %v", err)
	}
	return res
}

func (f fixture) rollout(t *testing.T, a agents.Agent, env string) deploy.Rollout {
	t.Helper()
	r, err := f.deploy.GetRollout(f.env.Ctx(), f.reporter, a.ID, env)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestAStepAdvancesWhenItsPauseHasElapsedAndNotBefore(t *testing.T) {
	f := newFixture(t)
	a, _ := f.stableAndNext(t)
	before := f.applyStrategy(t, a, "dev", 2, timed(10*time.Minute, 10*time.Minute, 0), false, nil)

	if res := f.due(t); res.Advanced != 0 {
		t.Fatalf("a step that just began advanced: %+v", res)
	}
	f.age(t, a, 9*time.Minute)
	if res := f.due(t); res.Advanced != 0 {
		t.Fatalf("a step before its pause elapsed advanced: %+v", res)
	}
	f.age(t, a, 11*time.Minute)
	if res := f.due(t); res.Advanced != 1 {
		t.Fatalf("a due step did not advance: %+v", res)
	}
	r := f.rollout(t, a, "dev")
	if r.Status.CurrentStep != 1 || r.Status.Split.Percent != 20 || r.Generation != before.Generation+1 || r.Status.CurrentVersion != 1 || r.Status.CandidateVersion != 2 {
		t.Fatalf("after one step: %+v", r)
	}
	revisions, _ := f.deploy.ListRolloutRevisions(f.env.Ctx(), f.reporter, a.ID, "dev", 10)
	if revisions[0].Kind != "step" || revisions[0].Generation != r.Generation {
		t.Fatalf("revisions = %+v, want a step first", revisions[0])
	}
	if actions := f.env.AuditActions(f.acct.ID); actions[len(actions)-1] != "deployment.step" {
		t.Fatalf("audit = %v", actions)
	}
	// The next step's pause starts now, so nothing is due again at once.
	if res := f.due(t); res.Advanced != 0 {
		t.Fatalf("the next step was due at once: %+v", res)
	}
}

func TestAStepAdvancesOnceWhenReconcilersRunTogether(t *testing.T) {
	f := newFixture(t)
	a, _ := f.stableAndNext(t)
	f.applyStrategy(t, a, "dev", 2, timed(time.Minute, time.Minute, time.Minute), false, nil)
	f.age(t, a, time.Hour)

	const workers = 12
	advanced := make([]int, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := deploy.AdvanceDue(f.env.Ctx(), f.env.Control, time.Now(), 100)
			if err != nil {
				t.Errorf("worker %d: %v", i, err)
			}
			advanced[i] = res.Advanced
		}()
	}
	wg.Wait()
	total := 0
	for _, n := range advanced {
		total += n
	}
	if r := f.rollout(t, a, "dev"); total != 1 || r.Status.CurrentStep != 1 {
		t.Fatalf("%d workers advanced %d times; step = %d; want exactly one step", workers, total, r.Status.CurrentStep)
	}
}

func TestAStepWithoutAPauseWaitsForAPerson(t *testing.T) {
	f := newFixture(t)
	a, _ := f.stableAndNext(t)
	f.applyStrategy(t, a, "dev", 2, canary(5, 50), false, nil)
	f.age(t, a, 30*24*time.Hour)
	if res := f.due(t); res.Advanced != 0 {
		t.Fatalf("a step with no pause advanced by itself: %+v", res)
	}
}

func TestAPausedRolloutDoesNotMoveAndResumingRestartsTheClock(t *testing.T) {
	f := newFixture(t)
	a, _ := f.stableAndNext(t)
	f.applyStrategy(t, a, "dev", 2, timed(time.Minute, time.Minute), true, nil)
	f.age(t, a, time.Hour)
	if res := f.due(t); res.Advanced != 0 {
		t.Fatalf("a paused rollout advanced: %+v", res)
	}
	f.applyStrategy(t, a, "dev", 2, timed(time.Minute, time.Minute), false, nil)
	if res := f.due(t); res.Advanced != 0 {
		t.Fatalf("a resumed rollout advanced at once, with the time it was paused: %+v", res)
	}
	f.age(t, a, 2*time.Minute)
	if res := f.due(t); res.Advanced != 1 {
		t.Fatalf("a resumed rollout did not advance after its pause: %+v", res)
	}
}

func TestTheLastStepMakesTheCandidateTheStableVersion(t *testing.T) {
	f := newFixture(t)
	a, _ := f.stableAndNext(t)
	f.applyStrategy(t, a, "dev", 2, timed(time.Minute, time.Minute), false, nil)
	f.age(t, a, time.Hour)
	f.due(t)
	f.age(t, a, time.Hour)
	if res := f.due(t); res.Advanced != 1 {
		t.Fatalf("the last step did not complete: %+v", res)
	}
	r := f.rollout(t, a, "dev")
	if r.Status.CurrentVersion != 2 || r.Status.CandidateVersion != 0 || r.Status.Split != nil || r.Status.PreviousVersion != 1 ||
		r.Spec.Strategy.Type != deploy.StrategyImmediate || r.Spec.Version == nil || *r.Spec.Version != 2 {
		t.Fatalf("after completing: %+v", r)
	}
	revisions, _ := f.deploy.ListRolloutRevisions(f.env.Ctx(), f.reporter, a.ID, "dev", 10)
	if revisions[0].Kind != "complete" || revisions[0].VersionNumber != 2 {
		t.Fatalf("revisions = %+v", revisions[0])
	}
	if actions := f.env.AuditActions(f.acct.ID); actions[len(actions)-1] != "deployment.complete" {
		t.Fatalf("audit = %v", actions)
	}
	if res := f.due(t); res.Advanced != 0 {
		t.Fatalf("a finished rollout advanced: %+v", res)
	}
}

func TestAPersonAdvancesAStepAndTheLastStepCompletes(t *testing.T) {
	f := newFixture(t)
	a, _ := f.stableAndNext(t)
	r := f.applyStrategy(t, a, "dev", 2, canary(5, 50), false, nil)

	adv := func(actor core.Actor, expected *int64) (deploy.Rollout, error) {
		return f.deploy.AdvanceRollout(f.env.Ctx(), actor, deploy.AdvanceInput{AgentID: a.ID, Environment: "dev", ExpectedGeneration: expected})
	}
	if _, err := adv(f.reporter, nil); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a reporter advancing = %v, want ErrForbidden", err)
	}
	if _, err := adv(f.developer, gen(r.Generation+5)); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("a stale generation = %v, want ErrConflict", err)
	}
	r, err := adv(f.developer, gen(r.Generation))
	if err != nil || r.Status.CurrentStep != 1 || r.Status.Split.Percent != 50 || r.Status.CandidateVersion != 2 {
		t.Fatalf("first advance = %+v, %v", r, err)
	}
	r, err = adv(f.developer, nil)
	if err != nil || r.Status.CurrentVersion != 2 || r.Status.CandidateVersion != 0 {
		t.Fatalf("advancing the last step = %+v, %v; want the candidate made stable", r, err)
	}
	if _, err := adv(f.developer, nil); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("advancing with no candidate = %v, want ErrFailedPrecondition", err)
	}
}

func TestAPausedOrBlueGreenRolloutCannotBeAdvancedByHand(t *testing.T) {
	f := newFixture(t)
	a, _ := f.stableAndNext(t)
	adv := func() error {
		_, err := f.deploy.AdvanceRollout(f.env.Ctx(), f.developer, deploy.AdvanceInput{AgentID: a.ID, Environment: "dev"})
		return err
	}
	f.applyStrategy(t, a, "dev", 2, canary(5, 50), true, nil)
	if err := adv(); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("advancing a paused rollout = %v", err)
	}
	f.applyStrategy(t, a, "dev", 2, deploy.Strategy{Type: deploy.StrategyBlueGreen, Match: "robotelos.io/channel=preview"}, false, nil)
	if err := adv(); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("advancing a blue/green = %v", err)
	}
}

func TestAnApprovedCanaryInProductionAdvancesWithoutAnotherApproval(t *testing.T) {
	f := newFixture(t)
	a, _ := f.readyForProd(t, "support")
	first := f.applyProd(t, a, 1, gen(0))
	if _, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.maintainer, first.Status.PendingPromotion, "ok"); err != nil {
		t.Fatal(err)
	}
	f.republish(t, a.ID, 0.3)
	f.apply(t, a, "dev", ver(2), gen(1))
	if _, err := f.deploy.RecordEvaluation(f.env.Ctx(), f.developer, deploy.EvaluationInput{AgentID: a.ID, VersionNumber: 2, Environment: "dev", Name: "smoke", Passed: true}); err != nil {
		t.Fatal(err)
	}
	r := f.applyStrategy(t, a, "prod", 2, timed(time.Minute, time.Minute), false, gen(1))
	if _, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.maintainer, r.Status.PendingPromotion, "ok"); err != nil {
		t.Fatal(err)
	}
	f.age(t, a, time.Hour)
	// The dev rollout of the same agent has no candidate, so only production is due.
	if res := f.due(t); res.Advanced != 1 {
		t.Fatalf("the approved canary did not advance: %+v", res)
	}
	if got := f.rollout(t, a, "prod"); got.Status.CurrentStep != 1 {
		t.Fatalf("production = %+v", got)
	}
}

func TestOnlyDueRolloutsOfEveryAccountAdvanceAndNothingCrossesAccounts(t *testing.T) {
	f := newFixture(t)
	a, _ := f.stableAndNext(t)
	f.applyStrategy(t, a, "dev", 2, timed(time.Minute, time.Minute), false, nil)

	other := f.env.NewAccount()
	deps := other.NewDependencies()
	owner := core.Actor{UserID: other.Owner.ID, AccountID: other.ID}
	b, d, err := f.agents.CreateAgent(f.env.Ctx(), owner, agents.CreateAgent{Name: "support", Spec: agents.Spec{ModelVersionID: deps.ModelVersionID, PromptVersionID: deps.PromptVersionID}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.agents.CreateRelease(f.env.Ctx(), owner, b.ID, d.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err := f.deploy.ApplyRollout(f.env.Ctx(), owner, deploy.ApplyRolloutInput{AgentID: b.ID, Environment: "dev", Spec: deploy.RolloutSpec{Version: ver(1)}}); err != nil {
		t.Fatal(err)
	}
	// Only this account's canary is old enough.
	f.age(t, a, time.Hour)
	if res := f.due(t); res.Advanced != 1 {
		t.Fatalf("advanced %d, want only the due rollout", res.Advanced)
	}
	if got, err := f.deploy.GetRollout(f.env.Ctx(), owner, b.ID, "dev"); err != nil || got.Generation != 1 || got.Status.CandidateVersion != 0 {
		t.Fatalf("the other account's rollout = %+v, %v", got, err)
	}
}
