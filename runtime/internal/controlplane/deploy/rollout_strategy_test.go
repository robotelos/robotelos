//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
)

// A rollout can say how a new version reaches an environment: all at once (the default), as a
// canary that takes a rising share of the conversations, or as a blue/green that only matching
// conversations reach until it is promoted. The stable version keeps serving the rest. These
// tests describe what is desired; delivering the split to fleets and advancing the steps come later.

func canary(percents ...int) deploy.Strategy {
	s := deploy.Strategy{Type: deploy.StrategyCanary}
	for _, p := range percents {
		s.Steps = append(s.Steps, deploy.Step{Percent: p})
	}
	return s
}

func (f fixture) applyStrategy(t *testing.T, a agents.Agent, env string, version int, s deploy.Strategy, paused bool, expected *int64) deploy.Rollout {
	t.Helper()
	r, err := f.deploy.ApplyRollout(f.env.Ctx(), f.developer, deploy.ApplyRolloutInput{
		AgentID: a.ID, Environment: env, Spec: deploy.RolloutSpec{Version: ver(version), Strategy: s, Paused: paused}, ExpectedGeneration: expected,
	})
	if err != nil {
		t.Fatalf("ApplyRollout(%s, v%d, %s): %v", env, version, s.Type, err)
	}
	return r
}

func (f fixture) applyStrategyErr(a agents.Agent, env string, version *int, s deploy.Strategy, paused bool) error {
	_, err := f.deploy.ApplyRollout(f.env.Ctx(), f.developer, deploy.ApplyRolloutInput{
		AgentID: a.ID, Environment: env, Spec: deploy.RolloutSpec{Version: version, Strategy: s, Paused: paused},
	})
	return err
}

// stableAndNext deploys v1 to dev and publishes v2 and v3.
func (f fixture) stableAndNext(t *testing.T) (agents.Agent, agents.Release) {
	t.Helper()
	a, v1 := f.publish(t, "support")
	f.apply(t, a, "dev", ver(1), gen(0))
	f.republish(t, a.ID, 0.3)
	f.republish(t, a.ID, 0.5)
	return a, v1
}

func TestACanaryServesTheNewVersionToAShareAndKeepsTheStableOne(t *testing.T) {
	f := newFixture(t)
	a, v1 := f.stableAndNext(t)

	r := f.applyStrategy(t, a, "dev", 2, canary(5, 25, 50), false, gen(1))
	if r.Generation != 2 || r.Spec.Version == nil || *r.Spec.Version != 2 || r.Spec.Strategy.Type != deploy.StrategyCanary || len(r.Spec.Strategy.Steps) != 3 {
		t.Fatalf("rollout = %+v", r)
	}
	st := r.Status
	if st.CurrentVersion != 1 || st.Digest != v1.Digest || st.CandidateVersion != 2 || st.CurrentStep != 0 || st.Split == nil || st.Split.Percent != 5 || st.Split.Match != "" {
		t.Fatalf("status = %+v, want stable v1, candidate v2, step 0 at 5%%", st)
	}
	revisions, _ := f.deploy.ListRolloutRevisions(f.env.Ctx(), f.reporter, a.ID, "dev", 10)
	if revisions[0].Kind != "canary" || revisions[0].VersionNumber != 2 || revisions[0].Generation != 2 {
		t.Fatalf("revisions = %+v, want the canary of v2 first", revisions)
	}
	if actions := f.env.AuditActions(f.acct.ID); actions[len(actions)-1] != "deployment.canary" {
		t.Fatalf("audit = %v, want deployment.canary last", actions)
	}
}

func TestApplyingTheSameStrategyAgainChangesNothing(t *testing.T) {
	f := newFixture(t)
	a, _ := f.stableAndNext(t)
	first := f.applyStrategy(t, a, "dev", 2, canary(5, 25, 50), false, gen(1))
	events, audit := len(f.env.OutboxEvents(f.acct.ID)), len(f.env.AuditActions(f.acct.ID))

	for _, expected := range []*int64{gen(2), nil} {
		again := f.applyStrategy(t, a, "dev", 2, canary(5, 25, 50), false, expected)
		if again.Generation != first.Generation {
			t.Fatalf("a repeat produced generation %d, want %d", again.Generation, first.Generation)
		}
	}
	if len(f.env.OutboxEvents(f.acct.ID)) != events || len(f.env.AuditActions(f.acct.ID)) != audit {
		t.Fatal("a repeated apply wrote events or audit entries")
	}
	if _, err := f.deploy.ApplyRollout(f.env.Ctx(), f.developer, deploy.ApplyRolloutInput{
		AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{Version: ver(2), Strategy: canary(5, 25, 50)}, ExpectedGeneration: gen(1),
	}); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("a repeat on a stale generation = %v, want ErrConflict", err)
	}
}

func TestChangingTheStepsOfTheSameCandidateIsANewGenerationOnTheSameCandidate(t *testing.T) {
	f := newFixture(t)
	a, _ := f.stableAndNext(t)
	f.applyStrategy(t, a, "dev", 2, canary(5, 25, 50), false, nil)
	r := f.applyStrategy(t, a, "dev", 2, canary(10, 100), false, nil)
	if r.Generation != 3 || r.Status.CandidateVersion != 2 || r.Status.CurrentStep != 0 || r.Status.Split.Percent != 10 || len(r.Spec.Strategy.Steps) != 2 {
		t.Fatalf("rollout = %+v", r)
	}
}

func TestAStepThatNoLongerExistsIsClampedToTheLastOne(t *testing.T) {
	f := newFixture(t)
	a, _ := f.stableAndNext(t)
	f.applyStrategy(t, a, "dev", 2, canary(5, 25, 50), false, nil)
	if _, err := f.env.Admin.Exec(f.env.Ctx(), `UPDATE agent_rollouts SET current_step = 2 WHERE agent_id = $1`, a.ID); err != nil {
		t.Fatal(err)
	}
	r := f.applyStrategy(t, a, "dev", 2, canary(5, 25), false, nil)
	if r.Status.CurrentStep != 1 || r.Status.Split.Percent != 25 {
		t.Fatalf("status = %+v, want step 1 at 25%%", r.Status)
	}
}

func TestANewVersionWhileACanaryProgressesReplacesTheCandidate(t *testing.T) {
	f := newFixture(t)
	a, _ := f.stableAndNext(t)
	f.applyStrategy(t, a, "dev", 2, canary(5, 50), false, nil)
	if _, err := f.env.Admin.Exec(f.env.Ctx(), `UPDATE agent_rollouts SET current_step = 1 WHERE agent_id = $1`, a.ID); err != nil {
		t.Fatal(err)
	}
	r := f.applyStrategy(t, a, "dev", 3, canary(5, 50), false, nil)
	if r.Status.CurrentVersion != 1 || r.Status.CandidateVersion != 3 || r.Status.CurrentStep != 0 || r.Status.Split.Percent != 5 {
		t.Fatalf("status = %+v, want stable v1, candidate v3 restarted at step 0", r.Status)
	}
}

func TestApplyingTheStableVersionAgainAbortsTheCandidate(t *testing.T) {
	f := newFixture(t)
	a, _ := f.stableAndNext(t)
	f.applyStrategy(t, a, "dev", 2, canary(5), false, nil)

	r := f.apply(t, a, "dev", ver(1), nil)
	if r.Generation != 3 || *r.Spec.Version != 1 || r.Status.CandidateVersion != 0 || r.Status.Split != nil || r.Spec.Strategy.Type != deploy.StrategyImmediate {
		t.Fatalf("after the abort: %+v", r)
	}
	revisions, _ := f.deploy.ListRolloutRevisions(f.env.Ctx(), f.reporter, a.ID, "dev", 10)
	if revisions[0].Kind != "abort" || revisions[0].VersionNumber != 1 {
		t.Fatalf("revisions = %+v, want an abort back to v1", revisions[0])
	}
	if actions := f.env.AuditActions(f.acct.ID); actions[len(actions)-1] != "deployment.abort" {
		t.Fatalf("audit = %v", actions)
	}
	if again := f.apply(t, a, "dev", ver(1), nil); again.Generation != 3 {
		t.Fatalf("a second abort produced generation %d", again.Generation)
	}
}

func TestApplyingTheCandidateWithoutAStrategyPromotesItAtOnce(t *testing.T) {
	f := newFixture(t)
	a, _ := f.stableAndNext(t)
	f.applyStrategy(t, a, "dev", 2, canary(5), false, nil)

	r := f.apply(t, a, "dev", ver(2), nil)
	if r.Generation != 3 || r.Status.CurrentVersion != 2 || r.Status.CandidateVersion != 0 || r.Status.Split != nil || r.Status.PreviousVersion != 1 {
		t.Fatalf("rollout = %+v, want v2 stable, no candidate, v1 as previous", r)
	}
	revisions, _ := f.deploy.ListRolloutRevisions(f.env.Ctx(), f.reporter, a.ID, "dev", 10)
	if revisions[0].Kind != "deploy" || revisions[0].VersionNumber != 2 {
		t.Fatalf("revisions = %+v", revisions[0])
	}
}

func TestABlueGreenIsReachedOnlyByTheMatchAndIsFlippedByApplyingItAsStable(t *testing.T) {
	f := newFixture(t)
	a, _ := f.stableAndNext(t)
	bg := deploy.Strategy{Type: deploy.StrategyBlueGreen, Match: "robotelos.io/channel=preview"}
	r := f.applyStrategy(t, a, "dev", 2, bg, false, nil)
	if r.Status.CurrentVersion != 1 || r.Status.CandidateVersion != 2 || r.Status.Split == nil || r.Status.Split.Percent != 100 || r.Status.Split.Match != "robotelos.io/channel=preview" {
		t.Fatalf("status = %+v, want v2 on 100%% of the preview channel", r.Status)
	}
	revisions, _ := f.deploy.ListRolloutRevisions(f.env.Ctx(), f.reporter, a.ID, "dev", 10)
	if revisions[0].Kind != "blue-green" {
		t.Fatalf("kind = %q", revisions[0].Kind)
	}
	flip := f.apply(t, a, "dev", ver(2), nil)
	if flip.Status.CurrentVersion != 2 || flip.Status.CandidateVersion != 0 {
		t.Fatalf("after the flip: %+v", flip.Status)
	}
}

func TestAPausedRolloutIsRecordedAndOnlyMakesSenseWithACandidate(t *testing.T) {
	f := newFixture(t)
	a, _ := f.stableAndNext(t)
	r := f.applyStrategy(t, a, "dev", 2, canary(5, 50), true, nil)
	if !r.Spec.Paused || !r.Status.Paused {
		t.Fatalf("rollout = %+v, want paused", r)
	}
	r = f.applyStrategy(t, a, "dev", 2, canary(5, 50), false, nil)
	if r.Spec.Paused || r.Generation != 3 {
		t.Fatalf("resumed = %+v, want generation 3 and not paused", r)
	}
	if err := f.applyStrategyErr(a, "dev", ver(3), deploy.Strategy{}, true); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("paused without a strategy = %v, want ErrInvalid", err)
	}
}

func TestStoppingAnEnvironmentAlsoEndsTheCandidate(t *testing.T) {
	f := newFixture(t)
	a, _ := f.stableAndNext(t)
	f.applyStrategy(t, a, "dev", 2, canary(5), false, nil)
	r, err := f.deploy.ApplyRollout(f.env.Ctx(), f.maintainer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{Version: ver(1), Revoked: true}})
	if err != nil {
		t.Fatal(err)
	}
	if r.Status.State != "REVOKED" || r.Status.CandidateVersion != 0 || r.Status.Split != nil || r.Spec.Version == nil || *r.Spec.Version != 1 || !r.Spec.Revoked {
		t.Fatalf("rollout = %+v", r)
	}
}

func TestAStrategyThatIsNotValidIsRefusedAndChangesNothing(t *testing.T) {
	f := newFixture(t)
	a, _ := f.stableAndNext(t)
	many := make([]int, 21)
	for i := range many {
		many[i] = i + 1
	}
	steps := func(s ...deploy.Step) deploy.Strategy { return deploy.Strategy{Type: deploy.StrategyCanary, Steps: s} }
	for name, c := range map[string]struct {
		version *int
		s       deploy.Strategy
		want    error
	}{
		"unknown type":            {ver(2), deploy.Strategy{Type: "rolling"}, core.ErrInvalid},
		"canary without steps":    {ver(2), deploy.Strategy{Type: deploy.StrategyCanary}, core.ErrInvalid},
		"too many steps":          {ver(2), canary(many...), core.ErrInvalid},
		"percent zero":            {ver(2), canary(0, 50), core.ErrInvalid},
		"percent over 100":        {ver(2), canary(5, 101), core.ErrInvalid},
		"not increasing":          {ver(2), canary(50, 25), core.ErrInvalid},
		"equal steps":             {ver(2), canary(25, 25), core.ErrInvalid},
		"negative pause":          {ver(2), steps(deploy.Step{Percent: 5, Pause: -time.Second}), core.ErrInvalid},
		"pause beyond a week":     {ver(2), steps(deploy.Step{Percent: 5, Pause: 8 * 24 * time.Hour}), core.ErrInvalid},
		"pause in fractions":      {ver(2), steps(deploy.Step{Percent: 5, Pause: 1500 * time.Millisecond}), core.ErrInvalid},
		"step match unparseable":  {ver(2), steps(deploy.Step{Percent: 5, Match: "team in ("}), core.ErrInvalid},
		"step match numeric":      {ver(2), steps(deploy.Step{Percent: 5, Match: "tier>3"}), core.ErrInvalid},
		"step match too long":     {ver(2), steps(deploy.Step{Percent: 5, Match: "a=" + strings.Repeat("b", 2100)}), core.ErrInvalid},
		"canary with a match":     {ver(2), deploy.Strategy{Type: deploy.StrategyCanary, Match: "a=b", Steps: []deploy.Step{{Percent: 5}}}, core.ErrInvalid},
		"canary auto promote":     {ver(2), deploy.Strategy{Type: deploy.StrategyCanary, AutoPromote: true, Steps: []deploy.Step{{Percent: 5}}}, core.ErrInvalid},
		"blue green no match":     {ver(2), deploy.Strategy{Type: deploy.StrategyBlueGreen}, core.ErrInvalid},
		"blue green bad match":    {ver(2), deploy.Strategy{Type: deploy.StrategyBlueGreen, Match: "team in ("}, core.ErrInvalid},
		"blue green with steps":   {ver(2), deploy.Strategy{Type: deploy.StrategyBlueGreen, Match: "a=b", Steps: []deploy.Step{{Percent: 5}}}, core.ErrInvalid},
		"immediate with steps":    {ver(2), deploy.Strategy{Type: deploy.StrategyImmediate, Steps: []deploy.Step{{Percent: 5}}}, core.ErrInvalid},
		"strategy while stopping": {nil, canary(5), core.ErrInvalid},
	} {
		if err := f.applyStrategyErr(a, "dev", c.version, c.s, false); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", name, err, c.want)
		}
	}
	got, err := f.deploy.GetRollout(f.env.Ctx(), f.reporter, a.ID, "dev")
	if err != nil || got.Generation != 1 || got.Status.CandidateVersion != 0 {
		t.Fatalf("after the refusals: %+v, %v; want generation 1 and no candidate", got, err)
	}
}

func TestACanaryNeedsSomethingToCompareAgainst(t *testing.T) {
	f := newFixture(t)
	a, _ := f.publish(t, "support")
	if err := f.applyStrategyErr(a, "dev", ver(1), canary(5), false); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("a canary on an empty environment = %v, want ErrFailedPrecondition", err)
	}
	f.apply(t, a, "dev", ver(1), nil)
	if _, err := f.deploy.ApplyRollout(f.env.Ctx(), f.maintainer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{Version: ver(1), Revoked: true}}); err != nil {
		t.Fatal(err)
	}
	f.republish(t, a.ID, 0.3)
	if err := f.applyStrategyErr(a, "dev", ver(2), canary(5), false); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("a canary on a stopped environment = %v, want ErrFailedPrecondition", err)
	}
}

func TestACanaryNeedsTheDeployPermission(t *testing.T) {
	f := newFixture(t)
	a, _ := f.stableAndNext(t)
	_, err := f.deploy.ApplyRollout(f.env.Ctx(), f.reporter, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{Version: ver(2), Strategy: canary(5)}})
	if !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a reporter's canary = %v, want ErrForbidden", err)
	}
}

func TestACanaryInProductionWaitsForApprovalAndChangesNothingUntilThen(t *testing.T) {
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

	r := f.applyStrategy(t, a, "prod", 2, canary(5, 50), false, gen(1))
	if r.Generation != 1 || r.Status.PendingPromotion == "" || r.Status.CandidateVersion != 0 {
		t.Fatalf("rollout = %+v, want nothing changed and a promotion waiting", r)
	}
	// The same request returns the same promotion; another strategy supersedes it.
	if same := f.applyStrategy(t, a, "prod", 2, canary(5, 50), false, gen(1)); same.Status.PendingPromotion != r.Status.PendingPromotion {
		t.Fatalf("the same strategy created %s, want %s", same.Status.PendingPromotion, r.Status.PendingPromotion)
	}
	other := f.applyStrategy(t, a, "prod", 2, canary(10, 100), false, gen(1))
	if other.Status.PendingPromotion == "" || other.Status.PendingPromotion == r.Status.PendingPromotion {
		t.Fatalf("a different strategy kept promotion %s", other.Status.PendingPromotion)
	}
	if old, _ := f.deploy.GetPromotion(f.env.Ctx(), f.reporter, r.Status.PendingPromotion); old.State != deploy.PromotionCancelled {
		t.Fatalf("the superseded promotion is %s", old.State)
	}

	if _, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.maintainer, other.Status.PendingPromotion, "ok"); err != nil {
		t.Fatal(err)
	}
	done, err := f.deploy.GetRollout(f.env.Ctx(), f.reporter, a.ID, "prod")
	if err != nil {
		t.Fatal(err)
	}
	if done.Generation != 2 || done.Status.CurrentVersion != 1 || done.Status.CandidateVersion != 2 || done.Status.Split.Percent != 10 || len(done.Spec.Strategy.Steps) != 2 {
		t.Fatalf("after approval: %+v", done)
	}
}

func TestACanaryInProductionNeedsAStableReleaseThere(t *testing.T) {
	f := newFixture(t)
	a, _ := f.readyForProd(t, "support")
	if err := f.applyStrategyErr(a, "prod", ver(1), canary(5), false); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("a canary on an empty production = %v, want ErrFailedPrecondition", err)
	}
}
