//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
)

// A revoke is explicit (ADR 0018, design-delete-rollout.md section 4): spec.revoked stops an
// environment serving, spec.version stays required, and RevokeRollout is the verb over that field.

func (f fixture) applySpec(actor core.Actor, agentID, env string, spec deploy.RolloutSpec, expected *int64) (deploy.Rollout, error) {
	return f.deploy.ApplyRollout(f.env.Ctx(), actor, deploy.ApplyRolloutInput{AgentID: agentID, Environment: env, Spec: spec, ExpectedGeneration: expected})
}

func TestApplyingNoVersionIsRefusedAndChangesNothing(t *testing.T) {
	f := newFixture(t)
	a, _ := f.publish(t, "support")
	f.apply(t, a, "dev", ver(1), gen(0))
	events := len(f.env.OutboxEvents(f.acct.ID))

	for name, spec := range map[string]deploy.RolloutSpec{"empty": {}, "revoked only": {Revoked: true}} {
		_, err := f.applySpec(f.maintainer, a.ID, "dev", spec, nil)
		if !errors.Is(err, core.ErrInvalid) || !strings.Contains(err.Error(), "spec.version is required") {
			t.Errorf("%s: err = %v, want ErrInvalid naming spec.version", name, err)
		}
	}
	got := f.rollout(t, a, "dev")
	if got.Generation != 1 || got.Status.State != "ACTIVE" || got.Spec.Revoked || len(f.env.OutboxEvents(f.acct.ID)) != events {
		t.Fatalf("a refused apply changed the rollout: %+v", got)
	}
}

func TestRevokedTrueStopsServingAndKeepsTheVersion(t *testing.T) {
	f := newFixture(t)
	a, _ := f.publish(t, "support")
	f.apply(t, a, "dev", ver(1), gen(0))

	if _, err := f.applySpec(f.developer, a.ID, "dev", deploy.RolloutSpec{Version: ver(1), Revoked: true}, gen(1)); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a developer revoking = %v, want ErrForbidden", err)
	}
	r, err := f.applySpec(f.maintainer, a.ID, "dev", deploy.RolloutSpec{Version: ver(1), Revoked: true}, gen(1))
	if err != nil || r.Generation != 2 || r.Status.State != "REVOKED" || r.Spec.Version == nil || *r.Spec.Version != 1 || !r.Spec.Revoked {
		t.Fatalf("revoke = %+v, %v; want generation 2, REVOKED, version 1 and revoked", r, err)
	}
	got := f.rollout(t, a, "dev")
	if got.Generation != 2 || got.Spec.Version == nil || *got.Spec.Version != 1 || !got.Spec.Revoked || got.Status.State != "REVOKED" {
		t.Fatalf("read-back = %+v", got)
	}
	revisions, _ := f.deploy.ListRolloutRevisions(f.env.Ctx(), f.reporter, a.ID, "dev", 10)
	if len(revisions) != 2 || revisions[0].Kind != "revoke" {
		t.Fatalf("revisions = %+v, want the revoke on top", revisions)
	}
}

func TestApplyingTheReadBackOfARevokedRolloutChangesNothing(t *testing.T) {
	f := newFixture(t)
	a, _ := f.publish(t, "support")
	f.apply(t, a, "dev", ver(1), gen(0))
	if _, err := f.applySpec(f.maintainer, a.ID, "dev", deploy.RolloutSpec{Version: ver(1), Revoked: true}, gen(1)); err != nil {
		t.Fatal(err)
	}
	events, audit := len(f.env.OutboxEvents(f.acct.ID)), len(f.env.AuditActions(f.acct.ID))

	read := f.rollout(t, a, "dev")
	again, err := f.applySpec(f.maintainer, a.ID, "dev", read.Spec, gen(read.Generation))
	if err != nil || again.Generation != 2 || again.Status.State != "REVOKED" {
		t.Fatalf("applying the read-back = %+v, %v; want generation 2 and REVOKED", again, err)
	}
	again, err = f.applySpec(f.maintainer, a.ID, "dev", deploy.RolloutSpec{Version: ver(1), Revoked: true}, nil)
	if err != nil || again.Generation != 2 {
		t.Fatalf("revoking twice = %+v, %v; want no new generation", again, err)
	}
	if len(f.env.OutboxEvents(f.acct.ID)) != events || len(f.env.AuditActions(f.acct.ID)) != audit {
		t.Fatal("a repeated revoke wrote an outbox event or an audit entry")
	}
}

func TestRevokingWithAnotherVersionOrAStrategyIsRefused(t *testing.T) {
	f := newFixture(t)
	a, _ := f.stableAndNext(t)
	cases := map[string]struct {
		spec deploy.RolloutSpec
		want error
		text string
	}{
		"another version":    {deploy.RolloutSpec{Version: ver(2), Revoked: true}, core.ErrFailedPrecondition, "apply the new version first"},
		"a canary":           {deploy.RolloutSpec{Version: ver(1), Revoked: true, Strategy: canary(5)}, core.ErrInvalid, "stopping takes no strategy"},
		"a blue/green":       {deploy.RolloutSpec{Version: ver(1), Revoked: true, Strategy: deploy.Strategy{Type: deploy.StrategyBlueGreen, Match: "a=b"}}, core.ErrInvalid, "stopping takes no strategy"},
		"paused":             {deploy.RolloutSpec{Version: ver(1), Revoked: true, Paused: true}, core.ErrInvalid, "stopping takes no strategy"},
		"steps without type": {deploy.RolloutSpec{Version: ver(1), Revoked: true, Strategy: deploy.Strategy{Steps: []deploy.Step{{Percent: 5}}}}, core.ErrInvalid, "stopping takes no strategy"},
	}
	for name, c := range cases {
		_, err := f.applySpec(f.maintainer, a.ID, "dev", c.spec, nil)
		if !errors.Is(err, c.want) || !strings.Contains(err.Error(), c.text) {
			t.Errorf("%s: err = %v, want %v with %q", name, err, c.want, c.text)
		}
	}
	if got := f.rollout(t, a, "dev"); got.Generation != 1 || got.Status.State != "ACTIVE" {
		t.Fatalf("a refused revoke changed the rollout: %+v", got)
	}
}

func TestRevokingARolloutThatDoesNotExistIsNotFound(t *testing.T) {
	f := newFixture(t)
	a, _ := f.publish(t, "support")
	if _, err := f.applySpec(f.maintainer, a.ID, "dev", deploy.RolloutSpec{Version: ver(1), Revoked: true}, nil); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("apply revoked on nothing = %v, want ErrNotFound", err)
	}
	if _, err := f.deploy.RevokeRollout(f.env.Ctx(), f.maintainer, a.ID, "dev", nil); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("RevokeRollout on nothing = %v, want ErrNotFound", err)
	}
}

func TestServingAgainAfterARevoke(t *testing.T) {
	f := newFixture(t)
	a, _ := f.publish(t, "support")
	f.republish(t, a.ID, 0.3)
	f.apply(t, a, "dev", ver(1), gen(0))
	if _, err := f.deploy.RevokeRollout(f.env.Ctx(), f.maintainer, a.ID, "dev", gen(1)); err != nil {
		t.Fatal(err)
	}
	back, err := f.applySpec(f.developer, a.ID, "dev", deploy.RolloutSpec{Version: ver(1)}, gen(2))
	if err != nil || back.Generation != 3 || back.Status.State != "ACTIVE" || back.Spec.Revoked {
		t.Fatalf("revoked false on the same version = %+v, %v; want generation 3 and ACTIVE", back, err)
	}
	if _, err := f.deploy.RevokeRollout(f.env.Ctx(), f.maintainer, a.ID, "dev", gen(3)); err != nil {
		t.Fatal(err)
	}
	next, err := f.applySpec(f.developer, a.ID, "dev", deploy.RolloutSpec{Version: ver(2)}, gen(4))
	if err != nil || next.Generation != 5 || next.Status.State != "ACTIVE" || next.Spec.Revoked || next.Spec.Version == nil || *next.Spec.Version != 2 {
		t.Fatalf("a new version after a revoke = %+v, %v; want generation 5, ACTIVE, version 2", next, err)
	}
}

func TestRevokingDuringACanaryEndsTheCandidateAndKeepsTheStableVersion(t *testing.T) {
	f := newFixture(t)
	a, _ := f.stableAndNext(t)
	f.applyStrategy(t, a, "dev", 2, canary(5), false, nil)
	r, err := f.deploy.RevokeRollout(f.env.Ctx(), f.maintainer, a.ID, "dev", nil)
	if err != nil {
		t.Fatal(err)
	}
	if r.Status.State != "REVOKED" || r.Status.CandidateVersion != 0 || r.Status.Split != nil || r.Spec.Version == nil || *r.Spec.Version != 1 || !r.Spec.Revoked {
		t.Fatalf("rollout = %+v, want REVOKED, no candidate, stable version 1", r)
	}
	if r.Spec.Strategy.Type != deploy.StrategyImmediate || r.Spec.Paused {
		t.Fatalf("spec = %+v, want the immediate strategy and not paused", r.Spec)
	}
}

func TestRevokeRolloutUsesTheCurrentSpecAndTheGenerationCheck(t *testing.T) {
	f := newFixture(t)
	a, _ := f.publish(t, "support")
	f.apply(t, a, "dev", ver(1), gen(0))

	if _, err := f.deploy.RevokeRollout(f.env.Ctx(), f.developer, a.ID, "dev", nil); !errors.Is(err, core.ErrForbidden) || !strings.Contains(err.Error(), "deployments.manage") {
		t.Fatalf("a developer revoking = %v, want ErrForbidden naming deployments.manage", err)
	}
	if _, err := f.deploy.RevokeRollout(f.env.Ctx(), f.maintainer, a.ID, "dev", gen(7)); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("a stale expected generation = %v, want ErrConflict (ABORTED)", err)
	}
	if got := f.rollout(t, a, "dev"); got.Generation != 1 || got.Status.State != "ACTIVE" {
		t.Fatalf("a refused revoke changed the rollout: %+v", got)
	}
	r, err := f.deploy.RevokeRollout(f.env.Ctx(), f.maintainer, a.ID, "dev", gen(1))
	if err != nil || r.Generation != 2 || r.Status.State != "REVOKED" || !r.Spec.Revoked || r.Spec.Version == nil || *r.Spec.Version != 1 {
		t.Fatalf("RevokeRollout = %+v, %v", r, err)
	}
	// Repeated, with the generation it now has or with none: nothing changes.
	for _, expected := range []*int64{gen(2), nil} {
		again, err := f.deploy.RevokeRollout(f.env.Ctx(), f.maintainer, a.ID, "dev", expected)
		if err != nil || again.Generation != 2 {
			t.Fatalf("revoking again = %+v, %v; want generation 2", again, err)
		}
	}
	if _, err := f.deploy.RevokeRollout(f.env.Ctx(), f.maintainer, a.ID, "dev", gen(1)); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("a repeat on a stale generation = %v, want ErrConflict", err)
	}
}

func TestRevokeRolloutRefusesAnUnknownAgentAndAnotherAccountsAgent(t *testing.T) {
	f := newFixture(t)
	a, _ := f.publish(t, "support")
	f.apply(t, a, "dev", ver(1), gen(0))

	if _, err := f.deploy.RevokeRollout(f.env.Ctx(), f.maintainer, "not-a-uuid", "dev", nil); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("a bad agent id = %v, want ErrNotFound", err)
	}
	if _, err := f.deploy.RevokeRollout(f.env.Ctx(), f.maintainer, "00000000-0000-0000-0000-000000000001", "dev", nil); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("an unknown agent = %v, want ErrNotFound", err)
	}
	other := f.env.NewAccount()
	stranger := core.Actor{UserID: other.Owner.ID, AccountID: other.ID}
	if _, err := f.deploy.RevokeRollout(f.env.Ctx(), stranger, a.ID, "dev", nil); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("another account's agent = %v, want ErrNotFound", err)
	}
	if got := f.rollout(t, a, "dev"); got.Generation != 1 || got.Status.State != "ACTIVE" {
		t.Fatalf("a refused revoke changed the rollout: %+v", got)
	}
}

func TestRevokingProductionIsNotAPromotionAndNeedsNoApproval(t *testing.T) {
	f := newFixture(t)
	a, _ := f.readyForProd(t, "support")
	first := f.applyProd(t, a, 1, nil)
	if _, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.maintainer, first.Status.PendingPromotion, ""); err != nil {
		t.Fatal(err)
	}
	promotions := f.env.Count(`SELECT count(*) FROM promotion_requests`)

	r, err := f.deploy.RevokeRollout(f.env.Ctx(), f.maintainer, a.ID, "prod", gen(1))
	if err != nil || r.Generation != 2 || r.Status.State != "REVOKED" || r.Status.PendingPromotion != "" || !r.Spec.Revoked {
		t.Fatalf("RevokeRollout in production = %+v, %v; want generation 2, REVOKED and no pending promotion", r, err)
	}
	if n := f.env.Count(`SELECT count(*) FROM promotion_requests`); n != promotions {
		t.Fatalf("%d promotions, want %d: a revoke is not a promotion", n, promotions)
	}

	// The same through the apply field, on a second agent whose production rollout serves.
	b, _ := f.readyForProd(t, "other")
	second := f.applyProd(t, b, 1, nil)
	if _, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.maintainer, second.Status.PendingPromotion, ""); err != nil {
		t.Fatal(err)
	}
	promotions = f.env.Count(`SELECT count(*) FROM promotion_requests`)
	r, err = f.applySpec(f.maintainer, b.ID, "prod", deploy.RolloutSpec{Version: ver(1), Revoked: true}, gen(1))
	if err != nil || r.Generation != 2 || r.Status.State != "REVOKED" || r.Status.PendingPromotion != "" {
		t.Fatalf("apply revoked in production = %+v, %v", r, err)
	}
	if n := f.env.Count(`SELECT count(*) FROM promotion_requests`); n != promotions {
		t.Fatalf("%d promotions, want %d: an apply with revoked is not a promotion", n, promotions)
	}
}

func TestARevokeDoesNotCancelAPendingPromotion(t *testing.T) {
	f := newFixture(t)
	a, _ := f.readyForProd(t, "support")
	first := f.applyProd(t, a, 1, nil)
	if _, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.maintainer, first.Status.PendingPromotion, ""); err != nil {
		t.Fatal(err)
	}
	f.republish(t, a.ID, 0.3)
	f.apply(t, a, "dev", ver(2), gen(1))
	if _, err := f.deploy.RecordEvaluation(f.env.Ctx(), f.developer, deploy.EvaluationInput{AgentID: a.ID, VersionNumber: 2, Environment: "dev", Name: "r", Passed: true}); err != nil {
		t.Fatal(err)
	}
	second := f.applyProd(t, a, 2, gen(1))
	if second.Status.PendingPromotion == "" {
		t.Fatal("no promotion is pending")
	}
	r, err := f.deploy.RevokeRollout(f.env.Ctx(), f.maintainer, a.ID, "prod", gen(1))
	if err != nil || r.Status.State != "REVOKED" || r.Status.PendingPromotion != second.Status.PendingPromotion {
		t.Fatalf("revoke = %+v, %v; want REVOKED with the promotion still pending", r, err)
	}
	p, _ := f.deploy.GetPromotion(f.env.Ctx(), f.reporter, second.Status.PendingPromotion)
	if p.State != deploy.PromotionAwaitingApproval {
		t.Fatalf("the promotion = %q, want it still awaiting approval", p.State)
	}
}
