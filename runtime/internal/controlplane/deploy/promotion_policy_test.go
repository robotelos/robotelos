//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

// What it takes to move a version into an environment is data on the environment: whether evidence
// and approval are needed, which roles may approve, and how many approvals. These tests describe it.

func (f fixture) env_(t *testing.T, name string) deploy.Environment {
	t.Helper()
	envs, err := f.deploy.ListEnvironments(f.env.Ctx(), f.reporter)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range envs {
		if e.Name == name {
			return e
		}
	}
	t.Fatalf("no environment %s", name)
	return deploy.Environment{}
}

func TestProductionIsGatedByDefaultAndTheOthersAreNot(t *testing.T) {
	f := newFixture(t)
	prod := f.env_(t, "prod")
	if !prod.PromotionRequiresApproval || !prod.PromotionRequiresEvaluation || prod.PromotionMinApprovals != 1 || !slices.Equal(prod.PromotionApproverRoles, []string{"owner", "maintainer"}) {
		t.Fatalf("prod policy = %+v", prod)
	}
	for _, name := range []string{"dev", "stg"} {
		if e := f.env_(t, name); e.PromotionRequiresApproval || e.PromotionRequiresEvaluation {
			t.Fatalf("%s is gated by default: %+v", name, e)
		}
	}
}

func TestOnlyWhoManagesEnvironmentsChangesThePolicyAndItMustMakeSense(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	ok := deploy.PromotionPolicy{RequireEvaluation: true, RequireApproval: true, ApproverRoles: []string{"owner"}, MinApprovals: 2}
	if err := f.deploy.SetPromotionPolicy(ctx, f.developer, "prod", ok); !errors.Is(err, core.ErrForbidden) || !strings.Contains(err.Error(), "environments.manage") {
		t.Fatalf("a developer changing the policy = %v, want ErrForbidden naming environments.manage", err)
	}
	for name, bad := range map[string]deploy.PromotionPolicy{
		"no approvals":        {RequireApproval: true, ApproverRoles: []string{"owner"}, MinApprovals: 0},
		"too many approvals":  {RequireApproval: true, ApproverRoles: []string{"owner"}, MinApprovals: 6},
		"no approver roles":   {RequireApproval: true, MinApprovals: 1},
		"an unknown role":     {RequireApproval: true, ApproverRoles: []string{"wizard"}, MinApprovals: 1},
		"a repeated role":     {RequireApproval: true, ApproverRoles: []string{"owner", "owner"}, MinApprovals: 1},
		"more than the roles": {RequireApproval: true, ApproverRoles: []string{"owner"}, MinApprovals: 2, RequireEvaluation: false},
	} {
		err := f.deploy.SetPromotionPolicy(ctx, f.maintainer, "prod", bad)
		if name == "more than the roles" {
			// One role can supply any number of approvers; this is allowed.
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		if !errors.Is(err, core.ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
	if err := f.deploy.SetPromotionPolicy(ctx, f.maintainer, "dev", ok); !errors.Is(err, core.ErrInvalid) {
		t.Errorf("a policy for dev = %v, want ErrInvalid: nothing is promoted into dev", err)
	}
	if err := f.deploy.SetPromotionPolicy(ctx, f.maintainer, "beta", ok); !errors.Is(err, core.ErrInvalid) {
		t.Errorf("a policy for an unknown environment = %v, want ErrInvalid", err)
	}
	if err := f.deploy.SetPromotionPolicy(ctx, f.maintainer, "prod", ok); err != nil {
		t.Fatal(err)
	}
	got := f.env_(t, "prod")
	if got.PromotionMinApprovals != 2 || !slices.Equal(got.PromotionApproverRoles, []string{"owner"}) {
		t.Fatalf("prod policy = %+v", got)
	}
	if !slices.Contains(f.env.AuditActions(f.acct.ID), "environment.promotion_policy") {
		t.Fatal("a change of policy is not in the audit trail")
	}
}

func TestOnlyTheRolesTheEnvironmentNamesMayApproveAndHoldingThePermissionIsNotEnough(t *testing.T) {
	f := newFixture(t)
	a, _ := f.readyForProd(t, "support")
	if err := f.deploy.SetPromotionPolicy(f.env.Ctx(), f.maintainer, "prod", deploy.PromotionPolicy{RequireEvaluation: true, RequireApproval: true, ApproverRoles: []string{"owner"}, MinApprovals: 1}); err != nil {
		t.Fatal(err)
	}
	id := f.applyProd(t, a, 1, nil).Status.PendingPromotion

	if _, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.maintainer, id, ""); !errors.Is(err, core.ErrForbidden) || !strings.Contains(err.Error(), "owner") {
		t.Fatalf("a maintainer approving where only owners may = %v, want ErrForbidden naming the approvers", err)
	}
	// A developer who was given the permission is still not an approver of this environment.
	f.env.Exec(`INSERT INTO role_permissions (role, permission) VALUES ('developer', 'promotions.review')`)
	other := f.developer
	if _, err := f.deploy.ApprovePromotion(f.env.Ctx(), other, id, ""); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a developer holding promotions.review approving = %v, want ErrForbidden", err)
	}
	if _, err := f.deploy.RejectPromotion(f.env.Ctx(), f.maintainer, id, ""); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a maintainer rejecting where only owners may = %v, want ErrForbidden", err)
	}
	if _, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.owner, id, "ok"); err != nil {
		t.Fatalf("the owner approving: %v", err)
	}
}

func TestSeveralApprovalsAreNeededFromDifferentPeopleAndOneRejectionEndsIt(t *testing.T) {
	f := newFixture(t)
	a, _ := f.readyForProd(t, "support")
	if err := f.deploy.SetPromotionPolicy(f.env.Ctx(), f.maintainer, "prod", deploy.PromotionPolicy{RequireEvaluation: true, RequireApproval: true, ApproverRoles: []string{"owner", "maintainer"}, MinApprovals: 2}); err != nil {
		t.Fatal(err)
	}
	id := f.applyProd(t, a, 1, nil).Status.PendingPromotion

	p, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.maintainer, id, "first")
	if err != nil || p.State != deploy.PromotionAwaitingApproval || p.Approvals != 1 || p.ApprovalsNeeded != 2 {
		t.Fatalf("after one approval = %+v, %v; want still awaiting, 1 of 2", p, err)
	}
	if _, err := f.deploy.GetActive(f.env.Ctx(), f.reporter, a.ID, "prod"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("production changed after one of two approvals: %v", err)
	}
	if _, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.maintainer, id, "again"); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("the same person approving twice = %v, want ErrFailedPrecondition", err)
	}
	p, err = f.deploy.ApprovePromotion(f.env.Ctx(), f.owner, id, "second")
	if err != nil || p.State != deploy.PromotionApplying || p.Approvals != 2 {
		t.Fatalf("after the second approval = %+v, %v", p, err)
	}
	if n := f.env.Count(`SELECT count(*) FROM agent_rollout_revisions WHERE environment_name = 'prod'`); n != 1 {
		t.Fatalf("%d production revisions, want 1", n)
	}

	// A rejection by any one approver ends a promotion that is still waiting.
	f.republish(t, a.ID, 0.3)
	f.apply(t, a, "dev", ver(2), gen(1))
	if _, err := f.deploy.RecordEvaluation(f.env.Ctx(), f.developer, deploy.EvaluationInput{AgentID: a.ID, VersionNumber: 2, Environment: "dev", Name: "r", Passed: true}); err != nil {
		t.Fatal(err)
	}
	second := f.applyProd(t, a, 2, nil).Status.PendingPromotion
	if _, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.maintainer, second, ""); err != nil {
		t.Fatal(err)
	}
	if r, err := f.deploy.RejectPromotion(f.env.Ctx(), f.owner, second, "no"); err != nil || r.State != deploy.PromotionRejected {
		t.Fatalf("a rejection after one approval = %+v, %v", r, err)
	}
}

func TestAnEnvironmentWithoutEvidenceOrApprovalIsChangedAtOnce(t *testing.T) {
	f := newFixture(t)
	a, _ := f.publish(t, "support")
	f.apply(t, a, "dev", ver(1), gen(0))
	if err := f.deploy.SetPromotionPolicy(f.env.Ctx(), f.maintainer, "prod", deploy.PromotionPolicy{ApproverRoles: []string{"owner", "maintainer"}, MinApprovals: 1}); err != nil {
		t.Fatal(err)
	}
	r := f.applyProd(t, a, 1, gen(0)) // no evaluation, no approval needed
	if r.Generation != 1 || r.Status.PendingPromotion != "" {
		t.Fatalf("rollout = %+v, want generation 1 at once", r)
	}
}

func TestAPolicyChangeAppliesToWhatIsStillWaiting(t *testing.T) {
	f := newFixture(t)
	a, _ := f.readyForProd(t, "support")
	id := f.applyProd(t, a, 1, nil).Status.PendingPromotion // asked under "one approval"
	if err := f.deploy.SetPromotionPolicy(f.env.Ctx(), f.maintainer, "prod", deploy.PromotionPolicy{RequireEvaluation: true, RequireApproval: true, ApproverRoles: []string{"owner", "maintainer"}, MinApprovals: 2}); err != nil {
		t.Fatal(err)
	}
	p, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.maintainer, id, "")
	if err != nil || p.State != deploy.PromotionAwaitingApproval || p.ApprovalsNeeded != 2 {
		t.Fatalf("a tightened policy: %+v, %v; want the waiting promotion to need two approvals", p, err)
	}
}

// How long a deployment may stay Degraded before it fails is part of the environment's policy: five minutes to begin
// with, set with the rest of the policy, a whole number of seconds up to a day.
func TestTheProgressDeadlineIsPartOfThePolicyAndItMustBeSane(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	if got := f.env_(t, "prod").ProgressDeadline; got != 5*time.Minute {
		t.Fatalf("the deadline of a new environment = %v, want 5m", got)
	}
	policy := deploy.PromotionPolicy{RequireEvaluation: true, RequireApproval: true, ApproverRoles: []string{"owner"}, MinApprovals: 1, ProgressDeadline: 90 * time.Second}
	if err := f.deploy.SetPromotionPolicy(ctx, f.maintainer, "prod", policy); err != nil {
		t.Fatal(err)
	}
	if got := f.env_(t, "prod").ProgressDeadline; got != 90*time.Second {
		t.Fatalf("the deadline after setting it = %v, want 90s", got)
	}
	policy.ProgressDeadline = 0
	if err := f.deploy.SetPromotionPolicy(ctx, f.maintainer, "prod", policy); err != nil || f.env_(t, "prod").ProgressDeadline != 0 {
		t.Fatalf("a deadline of 0 (fail at once) must be accepted: %v", err)
	}
	for name, d := range map[string]time.Duration{"beyond a day": 25 * time.Hour, "negative": -time.Second, "not whole seconds": 1500 * time.Millisecond} {
		policy.ProgressDeadline = d
		if err := f.deploy.SetPromotionPolicy(ctx, f.maintainer, "prod", policy); !errors.Is(err, core.ErrInvalid) {
			t.Errorf("%s: err = %v, want invalid", name, err)
		}
	}
}

// A promotion is waiting, applying or over: the states nothing writes are not allowed, and the class of fleet that
// serves an environment is the same answer in Go and in the database.
func TestOnlyTheStatesOfAPromotionThatAreWrittenAreAllowedAndTheFleetClassAgreesWithTheDatabase(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	var def string
	if err := f.env.Admin.QueryRow(ctx, `SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname = 'promotion_requests_state_valid'`).Scan(&def); err != nil {
		t.Fatal(err)
	}
	for _, dead := range []string{"requested", "validating", "approved"} {
		if strings.Contains(def, "'"+dead+"'") {
			t.Errorf("the state %q is allowed but never written: %s", dead, def)
		}
	}
	for _, env := range []string{"dev", "stg", "prod", "other"} {
		var inDB string
		if err := f.env.Admin.QueryRow(ctx, `SELECT fleet_class_of($1)`, env).Scan(&inDB); err != nil {
			t.Fatal(err)
		}
		if got := deploy.FleetClass(env); got != inDB {
			t.Errorf("FleetClass(%q) = %q in Go and %q in the database", env, got, inDB)
		}
	}
}

func TestAPolicyChangeBuiltOnAStaleVersionIsRefusedUnlessForced(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	seen := f.env_(t, "prod").Version // the version both writers saw
	first := deploy.PromotionPolicy{RequireEvaluation: true, RequireApproval: true, ApproverRoles: []string{"owner"}, MinApprovals: 2}
	if err := f.deploy.SetPromotionPolicy(ctx, f.maintainer, "prod", first, deploy.ExpectVersion(seen)); err != nil {
		t.Fatalf("a change built on the current version: %v", err)
	}
	if got := f.env_(t, "prod").Version; got != seen+1 {
		t.Fatalf("the version after a change = %d, want %d", got, seen+1)
	}
	second := first
	second.MinApprovals = 3
	err := f.deploy.SetPromotionPolicy(ctx, f.maintainer, "prod", second, deploy.ExpectVersion(seen))
	var conflict *core.VersionConflict
	if !errors.As(err, &conflict) || conflict.Current != int64(seen+1) || conflict.Attempted != int64(seen) || !errors.Is(err, core.ErrConflict) {
		t.Fatalf("a stale change = %v, want a version conflict at %d, built on %d", err, seen+1, seen)
	}
	if got := f.env_(t, "prod").PromotionMinApprovals; got != 2 {
		t.Fatalf("the stale change was stored: %d approvals", got)
	}
	if err := f.deploy.SetPromotionPolicy(ctx, f.maintainer, "prod", second, deploy.ExpectVersion(seen), deploy.ForceUpdate()); err != nil {
		t.Fatalf("a forced change: %v", err)
	}
	if got := f.env_(t, "prod").PromotionMinApprovals; got != 3 {
		t.Fatalf("the forced change was not stored: %d approvals", got)
	}
	// Without an expected version a caller inside the service applies to what is current, as before.
	second.MinApprovals = 1
	if err := f.deploy.SetPromotionPolicy(ctx, f.maintainer, "prod", second); err != nil {
		t.Fatalf("a change with no expectation: %v", err)
	}
}

func TestTurningStagingOnOrOffIsCheckedAgainstTheVersionTheCallerSaw(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	stg := f.env_(t, "stg")
	flipped := !stg.Enabled // a switch that changes something is the one that moves the version
	if err := f.deploy.SetEnvironmentEnabled(ctx, f.maintainer, "stg", flipped, deploy.ExpectVersion(stg.Version)); err != nil {
		t.Fatalf("a switch on the current version: %v", err)
	}
	if err := f.deploy.SetEnvironmentEnabled(ctx, f.maintainer, "stg", stg.Enabled, deploy.ExpectVersion(stg.Version)); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("a stale switch = %v, want ErrConflict", err)
	}
	if err := f.deploy.SetEnvironmentEnabled(ctx, f.maintainer, "stg", stg.Enabled, deploy.ExpectVersion(stg.Version), deploy.ForceUpdate()); err != nil {
		t.Fatalf("a forced switch: %v", err)
	}
	if got := f.env_(t, "stg").Enabled; got != stg.Enabled {
		t.Fatalf("the forced switch was not stored: enabled = %v", got)
	}
}

func TestSavingThePolicyThatIsAlreadyStoredCreatesNoVersionAndNoAudit(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	audits := func() int64 {
		return platformtest.Value[int64](f.env, `SELECT count(*) FROM audit_events WHERE account_id = $1 AND action = 'environment.promotion_policy'`, f.acct.ID)
	}
	updated := func() time.Time {
		return platformtest.Value[time.Time](f.env, `SELECT updated_at FROM environments WHERE account_id = $1 AND environment_name = 'prod'`, f.acct.ID)
	}
	policy := deploy.PromotionPolicy{
		RequireEvaluation: true, RequireApproval: true, ApproverRoles: []string{"owner", "maintainer"}, MinApprovals: 2, ProgressDeadline: time.Minute,
	}
	before := f.env_(t, "prod").Version
	if err := f.deploy.SetPromotionPolicy(ctx, f.maintainer, "prod", policy, deploy.ExpectVersion(before)); err != nil {
		t.Fatalf("a change: %v", err)
	}
	version, count, at := f.env_(t, "prod").Version, audits(), updated()
	if version != before+1 {
		t.Fatalf("the version after a change = %d, want %d", version, before+1)
	}

	reordered := policy
	reordered.ApproverRoles = []string{"maintainer", "owner"}
	same := []struct {
		name   string
		policy deploy.PromotionPolicy
		opts   []deploy.EnvOption
	}{
		{"the same policy", policy, []deploy.EnvOption{deploy.ExpectVersion(version)}},
		{"the roles in another order", reordered, []deploy.EnvOption{deploy.ExpectVersion(version)}},
		{"the same policy, forced", policy, []deploy.EnvOption{deploy.ForceUpdate()}},
	}
	for _, c := range same {
		if err := f.deploy.SetPromotionPolicy(ctx, f.maintainer, "prod", c.policy, c.opts...); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := f.env_(t, "prod").Version; got != version {
			t.Errorf("%s: version = %d, want %d", c.name, got, version)
		}
		if got := audits(); got != count {
			t.Errorf("%s: %d audit rows, want %d", c.name, got, count)
		}
		if got := updated(); !got.Equal(at) {
			t.Errorf("%s: updated_at moved from %s to %s", c.name, at, got)
		}
	}

	// A stale version is refused first, even when nothing would change.
	if err := f.deploy.SetPromotionPolicy(ctx, f.maintainer, "prod", policy, deploy.ExpectVersion(before)); !errors.Is(err, core.ErrConflict) {
		t.Errorf("an unchanged policy on a stale version = %v, want ErrConflict", err)
	}

	// Every field counts, the deadline alone included.
	changed := policy
	changed.ProgressDeadline = 2 * time.Minute
	if err := f.deploy.SetPromotionPolicy(ctx, f.maintainer, "prod", changed, deploy.ExpectVersion(version)); err != nil {
		t.Fatalf("a change of the deadline: %v", err)
	}
	if got := f.env_(t, "prod").Version; got != version+1 {
		t.Errorf("the version after a change of the deadline = %d, want %d", got, version+1)
	}
	if got := audits(); got != count+1 {
		t.Errorf("%d audit rows after the change, want %d", got, count+1)
	}
}
