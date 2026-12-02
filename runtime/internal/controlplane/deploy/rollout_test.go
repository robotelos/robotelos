//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy_test

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
)

// An AgentRollout is the desired state of one agent in one environment: the version it should
// run, a generation that counts every change to that, and a status that reports how far the
// fleets have got (ADR 0018). These tests describe the resource over the existing tables.

func ver(n int) *int { return &n }

func gen(n int64) *int64 { return &n }

func (f fixture) apply(t *testing.T, a agents.Agent, env string, version *int, expected *int64) deploy.Rollout {
	t.Helper()
	r, err := f.deploy.ApplyRollout(f.env.Ctx(), f.developer, deploy.ApplyRolloutInput{
		AgentID: a.ID, Environment: env, Spec: deploy.RolloutSpec{Version: version}, ExpectedGeneration: expected,
	})
	if err != nil {
		t.Fatalf("ApplyRollout(%s): %v", env, err)
	}
	return r
}

func TestApplyingARolloutCreatesGenerationOneAndReportsItsStatus(t *testing.T) {
	f := newFixture(t)
	a, v := f.publish(t, "support")

	r := f.apply(t, a, "dev", ver(1), gen(0))
	if r.AgentID != a.ID || r.Environment != "dev" || r.Generation != 1 || r.Spec.Version == nil || *r.Spec.Version != 1 {
		t.Fatalf("rollout = %+v", r)
	}
	if r.Status.Digest != v.Digest || r.Status.CurrentVersion != 1 || r.Status.PreviousVersion != 0 {
		t.Fatalf("status = %+v, want v1's digest, current 1, no previous", r.Status)
	}
	if r.Status.Phase != deploy.PhaseAccepted || r.Status.ObservedGeneration != 0 {
		t.Fatalf("with no fleet reporting, status = %+v, want Accepted and observed generation 0", r.Status)
	}
	got, err := f.deploy.GetRollout(f.env.Ctx(), f.reporter, a.ID, "dev")
	if err != nil || got.Generation != 1 || got.Status.Digest != v.Digest {
		t.Fatalf("GetRollout = %+v, %v", got, err)
	}
}

func TestApplyingTheSameRolloutTwiceCreatesOneGeneration(t *testing.T) {
	f := newFixture(t)
	a, _ := f.publish(t, "support")
	first := f.apply(t, a, "dev", ver(1), gen(0))
	events, audit := len(f.env.OutboxEvents(f.acct.ID)), len(f.env.AuditActions(f.acct.ID))

	for _, expected := range []*int64{gen(1), nil} {
		again := f.apply(t, a, "dev", ver(1), expected)
		if again.Generation != first.Generation {
			t.Fatalf("a repeat produced generation %d, want %d", again.Generation, first.Generation)
		}
	}
	if len(f.env.OutboxEvents(f.acct.ID)) != events || len(f.env.AuditActions(f.acct.ID)) != audit {
		t.Fatal("a repeated apply wrote an outbox event or an audit entry")
	}
	revisions, err := f.deploy.ListRolloutRevisions(f.env.Ctx(), f.reporter, a.ID, "dev", 10)
	if err != nil || len(revisions) != 1 {
		t.Fatalf("revisions = %+v, %v; want exactly one", revisions, err)
	}
}

func TestApplyingTheSameRolloutOnAStaleGenerationIsStillRefused(t *testing.T) {
	f := newFixture(t)
	a, _ := f.publish(t, "support")
	f.republish(t, a.ID, 0.3)
	f.apply(t, a, "dev", ver(1), gen(0))
	f.apply(t, a, "dev", ver(2), gen(1))

	// The caller still believes generation 1 is current and asks for the version that was current then.
	_, err := f.deploy.ApplyRollout(f.env.Ctx(), f.developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{Version: ver(2)}, ExpectedGeneration: gen(1)})
	if !errors.Is(err, core.ErrConflict) {
		t.Fatalf("a no-op on a stale generation = %v, want ErrConflict", err)
	}
}

func TestChangingTheVersionMakesANewGenerationAndRemembersThePreviousOne(t *testing.T) {
	f := newFixture(t)
	a, _ := f.publish(t, "support")
	f.republish(t, a.ID, 0.3)
	f.apply(t, a, "dev", ver(1), gen(0))

	r := f.apply(t, a, "dev", ver(2), gen(1))
	if r.Generation != 2 || r.Status.CurrentVersion != 2 || r.Status.PreviousVersion != 1 {
		t.Fatalf("rollout = %+v, want generation 2, current 2, previous 1", r)
	}
}

func TestARolloutAppliedOnAStaleGenerationIsRefusedAndChangesNothing(t *testing.T) {
	f := newFixture(t)
	a, v1 := f.publish(t, "support")
	f.republish(t, a.ID, 0.3)
	f.apply(t, a, "dev", ver(1), gen(0))
	events := len(f.env.OutboxEvents(f.acct.ID))

	_, err := f.deploy.ApplyRollout(f.env.Ctx(), f.developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{Version: ver(2)}, ExpectedGeneration: gen(0)})
	if !errors.Is(err, core.ErrConflict) {
		t.Fatalf("an apply on a stale generation = %v, want ErrConflict", err)
	}
	got, _ := f.deploy.GetRollout(f.env.Ctx(), f.reporter, a.ID, "dev")
	if got.Generation != 1 || got.Status.Digest != v1.Digest || len(f.env.OutboxEvents(f.acct.ID)) != events {
		t.Fatalf("a refused apply changed the rollout: %+v", got)
	}
}

func TestARolloutAppliedWithoutAPreconditionOverwritesTheCurrentGeneration(t *testing.T) {
	f := newFixture(t)
	a, _ := f.publish(t, "support")
	f.republish(t, a.ID, 0.3)
	f.apply(t, a, "dev", ver(1), gen(0))
	f.apply(t, a, "dev", ver(2), gen(1))

	r := f.apply(t, a, "dev", ver(1), nil) // last write wins, and it is recorded as a new generation
	if r.Generation != 3 || r.Status.CurrentVersion != 1 {
		t.Fatalf("rollout = %+v, want generation 3 on version 1", r)
	}
}

func TestApplyingAnEarlierVersionIsARollbackToThatRelease(t *testing.T) {
	f := newFixture(t)
	a, v1 := f.publish(t, "support")
	f.republish(t, a.ID, 0.3)
	f.apply(t, a, "dev", ver(1), gen(0))
	f.apply(t, a, "dev", ver(2), gen(1))

	r := f.apply(t, a, "dev", ver(1), gen(2))
	active, _ := f.deploy.GetActive(f.env.Ctx(), f.reporter, a.ID, "dev")
	if r.Generation != 3 || r.Status.Digest != v1.Digest || active.ReleaseID != v1.RowID || active.Generation != 3 {
		t.Fatalf("rollout = %+v, active = %+v; want generation 3 on v1's release, as Rollback would give", r, active)
	}
}

func TestApplyingNoVersionStopsServingAndTheRolloutCanServeAgain(t *testing.T) {
	f := newFixture(t)
	a, _ := f.publish(t, "support")
	f.apply(t, a, "dev", ver(1), gen(0))

	if _, err := f.deploy.ApplyRollout(f.env.Ctx(), f.developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{}, ExpectedGeneration: gen(1)}); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a developer revoking = %v, want ErrForbidden", err)
	}
	revoke := deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{}, ExpectedGeneration: gen(1)}
	r, err := f.deploy.ApplyRollout(f.env.Ctx(), f.maintainer, revoke)
	if err != nil || r.Generation != 2 || r.Spec.Version != nil || r.Status.State != "REVOKED" {
		t.Fatalf("revoke = %+v, %v; want generation 2, no version, state REVOKED", r, err)
	}
	revoke.ExpectedGeneration = gen(2)
	if again, err := f.deploy.ApplyRollout(f.env.Ctx(), f.maintainer, revoke); err != nil || again.Generation != 2 {
		t.Fatalf("revoking twice = %+v, %v; want no new generation", again, err)
	}
	back := f.apply(t, a, "dev", ver(1), gen(2))
	if back.Generation != 3 || back.Status.State != "ACTIVE" || back.Spec.Version == nil {
		t.Fatalf("serving again = %+v, want generation 3 and ACTIVE", back)
	}
}

func TestApplyRolloutRefusesWhatIsNotAllowed(t *testing.T) {
	f := newFixture(t)
	a, _ := f.publish(t, "support")
	ctx := f.env.Ctx()
	outsider := core.Actor{UserID: f.env.NewAccount().Owner.ID, AccountID: f.acct.ID}

	cases := map[string]struct {
		actor core.Actor
		in    deploy.ApplyRolloutInput
		want  error
	}{
		"production directly, even by a maintainer": {f.maintainer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "prod", Spec: deploy.RolloutSpec{Version: ver(1)}}, core.ErrFailedPrecondition},
		"a disabled environment":                    {f.developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "stg", Spec: deploy.RolloutSpec{Version: ver(1)}}, core.ErrFailedPrecondition},
		"an unknown environment":                    {f.developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "beta", Spec: deploy.RolloutSpec{Version: ver(1)}}, core.ErrInvalid},
		"a version that does not exist":             {f.developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{Version: ver(9)}}, core.ErrNotFound},
		"a version below one":                       {f.developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{Version: ver(0)}}, core.ErrInvalid},
		"a reporter":                                {f.reporter, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{Version: ver(1)}}, core.ErrForbidden},
		"a user of another account":                 {outsider, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{Version: ver(1)}}, core.ErrForbidden},
		"no version when nothing is deployed":       {f.maintainer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{}}, core.ErrFailedPrecondition},
	}
	for name, c := range cases {
		if _, err := f.deploy.ApplyRollout(ctx, c.actor, c.in); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", name, err, c.want)
		}
	}
	if n := f.env.Count(`SELECT count(*) FROM agent_rollouts`); n != 0 {
		t.Fatalf("%d active versions after refused applies", n)
	}
}

// ---- production: applying a rollout to a gated environment derives a promotion ---------------------------

func (f fixture) applyProd(t *testing.T, a agents.Agent, version int, expected *int64) deploy.Rollout {
	t.Helper()
	r, err := f.deploy.ApplyRollout(f.env.Ctx(), f.developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "prod", Spec: deploy.RolloutSpec{Version: ver(version)}, ExpectedGeneration: expected})
	if err != nil {
		t.Fatalf("ApplyRollout(prod, v%d): %v", version, err)
	}
	return r
}

func TestApplyingAProductionRolloutRequestsAPromotionAndChangesNothing(t *testing.T) {
	f := newFixture(t)
	a, v := f.readyForProd(t, "support")

	r := f.applyProd(t, a, 1, gen(0))
	if r.Generation != 0 || r.Status.PendingPromotion == "" {
		t.Fatalf("rollout = %+v, want generation 0 and a pending promotion", r)
	}
	if _, err := f.deploy.GetActive(f.env.Ctx(), f.reporter, a.ID, "prod"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("production changed before approval: %v", err)
	}
	p, err := f.deploy.GetPromotion(f.env.Ctx(), f.reporter, r.Status.PendingPromotion)
	if err != nil || p.State != deploy.PromotionAwaitingApproval || p.From != "dev" || p.To != "prod" || p.Digest != v.Digest || p.RequestedBy != f.developer.UserID {
		t.Fatalf("promotion = %+v, %v", p, err)
	}
	got, err := f.deploy.GetRollout(f.env.Ctx(), f.reporter, a.ID, "prod")
	if err != nil || got.Generation != 0 || got.Status.PendingPromotion != p.ID {
		t.Fatalf("GetRollout while pending = %+v, %v", got, err)
	}

	if _, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.developer, p.ID, "ok"); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("approval by a developer = %v, want ErrForbidden", err)
	}
	if _, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.maintainer, p.ID, "ok"); err != nil {
		t.Fatal(err)
	}
	done, err := f.deploy.GetRollout(f.env.Ctx(), f.reporter, a.ID, "prod")
	if err != nil || done.Generation != 1 || done.Status.Digest != v.Digest || done.Status.PendingPromotion != "" || done.Spec.Version == nil || *done.Spec.Version != 1 {
		t.Fatalf("production rollout after approval = %+v, %v; want exactly generation 1 on v1 and nothing pending", done, err)
	}
	revisions, _ := f.deploy.ListRolloutRevisions(f.env.Ctx(), f.reporter, a.ID, "prod", 10)
	if len(revisions) != 1 || revisions[0].Kind != "promotion" || revisions[0].PromotionID != p.ID {
		t.Fatalf("revisions = %+v, want the one promotion", revisions)
	}
}

func TestApplyingTheSameProductionRolloutAgainReturnsTheSamePromotion(t *testing.T) {
	f := newFixture(t)
	a, _ := f.readyForProd(t, "support")
	first := f.applyProd(t, a, 1, gen(0))
	events := len(f.env.OutboxEvents(f.acct.ID))

	again := f.applyProd(t, a, 1, nil)
	if again.Status.PendingPromotion != first.Status.PendingPromotion {
		t.Fatalf("a repeat created promotion %q, want %q", again.Status.PendingPromotion, first.Status.PendingPromotion)
	}
	if n := f.env.Count(`SELECT count(*) FROM promotion_requests`); n != 1 {
		t.Fatalf("%d promotions, want 1", n)
	}
	if len(f.env.OutboxEvents(f.acct.ID)) != events {
		t.Fatal("a repeated apply wrote an outbox event")
	}
}

func TestApplyingAnotherVersionSupersedesThePendingPromotion(t *testing.T) {
	f := newFixture(t)
	a, _ := f.readyForProd(t, "support")
	f.republish(t, a.ID, 0.3)
	f.apply(t, a, "dev", ver(2), gen(1))
	if _, err := f.deploy.RecordEvaluation(f.env.Ctx(), f.developer, deploy.EvaluationInput{AgentID: a.ID, VersionNumber: 2, Environment: "dev", Name: "smoke", Passed: true}); err != nil {
		t.Fatal(err)
	}
	f.republish(t, a.ID, 0.4) // a version 3 that never ran in dev

	// Version 1 no longer runs in dev, so only version 2 can be requested.
	if _, err := f.deploy.ApplyRollout(f.env.Ctx(), f.developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "prod", Spec: deploy.RolloutSpec{Version: ver(1)}}); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("a version that is not what dev serves = %v, want ErrFailedPrecondition", err)
	}
	first := f.applyProd(t, a, 2, nil)

	// Go back to version 1 in dev, evaluate it, and ask for it: the latest declared intent wins.
	f.apply(t, a, "dev", ver(1), nil)
	if _, err := f.deploy.RecordEvaluation(f.env.Ctx(), f.developer, deploy.EvaluationInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev", Name: "smoke2", Passed: true}); err != nil {
		t.Fatal(err)
	}
	second := f.applyProd(t, a, 1, nil)
	if second.Status.PendingPromotion == first.Status.PendingPromotion {
		t.Fatal("a different version reused the pending promotion")
	}
	old, _ := f.deploy.GetPromotion(f.env.Ctx(), f.reporter, first.Status.PendingPromotion)
	if old.State != deploy.PromotionCancelled || !strings.Contains(old.FailureReason, "superseded") {
		t.Fatalf("the earlier promotion = %+v, want cancelled as superseded", old)
	}
	if n := f.env.Count(`SELECT count(*) FROM promotion_requests WHERE state = 'awaiting_approval'`); n != 1 {
		t.Fatalf("%d promotions awaiting approval, want exactly 1", n)
	}
}

func TestARejectedPromotionChangesNothingAndTheVersionCanBeAppliedAgain(t *testing.T) {
	f := newFixture(t)
	a, _ := f.readyForProd(t, "support")
	first := f.applyProd(t, a, 1, nil)
	if _, err := f.deploy.RejectPromotion(f.env.Ctx(), f.maintainer, first.Status.PendingPromotion, "not yet"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.deploy.GetRollout(f.env.Ctx(), f.reporter, a.ID, "prod"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("a rejected promotion left a rollout: %v", err)
	}
	again := f.applyProd(t, a, 1, nil)
	if again.Status.PendingPromotion == "" || again.Status.PendingPromotion == first.Status.PendingPromotion {
		t.Fatalf("after a rejection the apply should request a new promotion, got %+v", again.Status)
	}
}

func TestAProductionRolloutNeedsEvidenceFromTheUpstreamEnvironment(t *testing.T) {
	f := newFixture(t)
	a, _ := f.publish(t, "support")
	f.apply(t, a, "dev", ver(1), gen(0)) // running in dev, but no passing evaluation

	_, err := f.deploy.ApplyRollout(f.env.Ctx(), f.developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "prod", Spec: deploy.RolloutSpec{Version: ver(1)}})
	if !errors.Is(err, core.ErrFailedPrecondition) || !strings.Contains(err.Error(), "passing evaluation") {
		t.Fatalf("a production rollout without evidence = %v, want a precondition failure that names the evaluation", err)
	}
	if n := f.env.Count(`SELECT count(*) FROM promotion_requests`); n != 0 {
		t.Fatalf("%d promotions after a refused request, want 0", n)
	}
}

func TestStagingIsTheUpstreamOfProductionWhenItIsEnabled(t *testing.T) {
	f := newFixture(t)
	f.acct.EnableEnvironment("stg")
	a, _ := f.readyForProd(t, "support")
	if _, err := f.deploy.ApplyRollout(f.env.Ctx(), f.developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "prod", Spec: deploy.RolloutSpec{Version: ver(1)}}); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("a production rollout that skips an enabled staging = %v, want ErrFailedPrecondition", err)
	}
	f.apply(t, a, "stg", ver(1), gen(0))
	if _, err := f.deploy.RecordEvaluation(f.env.Ctx(), f.developer, deploy.EvaluationInput{AgentID: a.ID, VersionNumber: 1, Environment: "stg", Name: "smoke", Passed: true}); err != nil {
		t.Fatal(err)
	}
	r := f.applyProd(t, a, 1, nil)
	p, _ := f.deploy.GetPromotion(f.env.Ctx(), f.reporter, r.Status.PendingPromotion)
	if p.From != "stg" || p.To != "prod" {
		t.Fatalf("promotion = %+v, want stg to prod", p)
	}
}

func TestAProductionApplyOnAStaleGenerationIsRefused(t *testing.T) {
	f := newFixture(t)
	a, _ := f.readyForProd(t, "support")
	if _, err := f.deploy.ApplyRollout(f.env.Ctx(), f.developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "prod", Spec: deploy.RolloutSpec{Version: ver(1)}, ExpectedGeneration: gen(5)}); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("a production apply on a stale generation = %v, want ErrConflict", err)
	}
	if n := f.env.Count(`SELECT count(*) FROM promotion_requests`); n != 0 {
		t.Fatalf("%d promotions after a refused apply, want 0", n)
	}
}

func TestAReporterCannotRequestAProductionChange(t *testing.T) {
	f := newFixture(t)
	a, _ := f.readyForProd(t, "support")
	if _, err := f.deploy.ApplyRollout(f.env.Ctx(), f.reporter, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "prod", Spec: deploy.RolloutSpec{Version: ver(1)}}); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a reporter requesting production = %v, want ErrForbidden", err)
	}
}

func TestARolloutOfNothingIsNotFound(t *testing.T) {
	f := newFixture(t)
	a, _ := f.publish(t, "support")
	if _, err := f.deploy.GetRollout(f.env.Ctx(), f.reporter, a.ID, "dev"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("GetRollout of nothing = %v, want ErrNotFound", err)
	}
	if _, err := f.deploy.ListRolloutRevisions(f.env.Ctx(), f.reporter, a.ID, "beta", 10); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("revisions of an unknown environment = %v, want ErrInvalid", err)
	}
}

func TestRolloutRevisionsAreNewestFirstAndLimited(t *testing.T) {
	f := newFixture(t)
	a, _ := f.publish(t, "support")
	f.republish(t, a.ID, 0.3)
	f.apply(t, a, "dev", ver(1), gen(0))
	f.apply(t, a, "dev", ver(2), gen(1))
	f.apply(t, a, "dev", ver(1), gen(2))

	all, err := f.deploy.ListRolloutRevisions(f.env.Ctx(), f.reporter, a.ID, "dev", 10)
	if err != nil || len(all) != 3 || all[0].Generation != 3 || all[2].Generation != 1 {
		t.Fatalf("revisions = %+v, %v", all, err)
	}
	two, _ := f.deploy.ListRolloutRevisions(f.env.Ctx(), f.reporter, a.ID, "dev", 2)
	if len(two) != 2 || two[1].Generation != 2 {
		t.Fatalf("limited revisions = %+v", two)
	}
}

func TestTheRolloutStatusShowsWhatTheFleetsObserved(t *testing.T) {
	f := newFixture(t)
	f.acct.EnableEnvironment("stg")
	a, v := f.publish(t, "support")
	f.republish(t, a.ID, 0.3)
	f.apply(t, a, "dev", ver(1), gen(0))
	f.apply(t, a, "dev", ver(2), gen(1))

	fleet := f.env.NewFleet("nonprod", f.acct)
	f.env.Exec(`INSERT INTO agent_rollout_observations (account_id, agent_id, environment_id, fleet_id, observed_generation, phase, observed_release_digest, message)
		SELECT $1, $2, id, $3, 1, 'Ready', $4, '' FROM environments WHERE environment_name = 'dev'`, f.acct.ID, a.ID, fleet.ID, v.Digest)

	r, err := f.deploy.GetRollout(f.env.Ctx(), f.reporter, a.ID, "dev")
	if err != nil {
		t.Fatal(err)
	}
	if r.Generation != 2 || r.Status.ObservedGeneration != 1 || r.Status.Phase != deploy.PhaseProgressing {
		t.Fatalf("status = %+v, want generation 2 desired, 1 observed, Progressing: delivery of the old one is not the new one", r)
	}
}

func TestConcurrentAppliesOnOneGenerationLetOneWin(t *testing.T) {
	f := newFixture(t)
	a, _ := f.publish(t, "support")
	for i := 0; i < 5; i++ {
		f.republish(t, a.ID, 0.1*float64(i+2))
	}
	f.apply(t, a, "dev", ver(1), gen(0))

	const callers = 5
	var wg sync.WaitGroup
	errs := make([]error, callers)
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = f.deploy.ApplyRollout(f.env.Ctx(), f.developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{Version: ver(i + 2)}, ExpectedGeneration: gen(1)})
		}()
	}
	wg.Wait()
	wins := 0
	for _, err := range errs {
		switch {
		case err == nil:
			wins++
		case errors.Is(err, core.ErrConflict):
		default:
			t.Errorf("unexpected error: %v", err)
		}
	}
	if wins != 1 {
		t.Fatalf("%d of %d concurrent applies won, want exactly 1", wins, callers)
	}
	if n := f.env.Count(`SELECT count(*) FROM agent_rollout_revisions WHERE environment_name = 'dev'`); n != 2 {
		t.Fatalf("%d dev revisions, want 2 (the first apply and the winner)", n)
	}
}
