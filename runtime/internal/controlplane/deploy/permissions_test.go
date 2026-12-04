//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core/page"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
)

// What a role may do is data in role_permissions. These tests check every operation against every
// role, and that changing the data changes the answer at once.

func TestEveryOperationIsAllowedExactlyToTheRolesThatHoldItsPermission(t *testing.T) {
	f := newFixture(t)
	operator := core.Actor{UserID: f.acct.NewMember("operator").ID, AccountID: f.acct.ID}
	a, _ := f.publish(t, "existing")
	ctx := f.env.Ctx()
	const unknown = "00000000-0000-0000-0000-000000000001"
	n := 0
	ops := map[string]struct {
		allowed []string // the roles that may
		run     func(actor core.Actor) error
	}{
		"agents.read": {[]string{"owner", "maintainer", "developer", "reporter", "operator"}, func(x core.Actor) error {
			_, err := f.agents.ListAgents(ctx, x, agents.ListParams{Page: page.First(agents.PageSpec, 5)})
			return err
		}},
		"deployments.read": {[]string{"owner", "maintainer", "developer", "reporter", "operator"}, func(x core.Actor) error { _, err := f.deploy.ListEnvironments(ctx, x); return err }},
		"promotions.read":  {[]string{"owner", "maintainer", "developer", "reporter", "operator"}, func(x core.Actor) error { _, err := f.deploy.GetPromotion(ctx, x, unknown); return err }},
		"agents.create": {[]string{"owner", "maintainer", "developer"}, func(x core.Actor) error {
			n++
			_, _, err := f.agents.CreateAgent(ctx, x, agents.CreateAgent{Name: "a" + strings.Repeat("b", n), Spec: agents.Spec{ModelVersionID: f.deps.ModelVersionID, PromptVersionID: f.deps.PromptVersionID}})
			return err
		}},
		"agents.update":    {[]string{"owner", "maintainer", "developer"}, func(x core.Actor) error { _, err := f.agents.UpdateDraft(ctx, x, a.ID, 0, agents.Spec{}); return err }},
		"versions.publish": {[]string{"owner", "maintainer", "developer"}, func(x core.Actor) error { _, err := f.agents.CreateRelease(ctx, x, a.ID, 0); return err }},
		"agents.deploy": {[]string{"owner", "maintainer", "developer"}, func(x core.Actor) error {
			_, err := f.deploy.ApplyRollout(ctx, x, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{Version: ver(9)}})
			return err
		}},
		"evaluations.record": {[]string{"owner", "maintainer", "developer"}, func(x core.Actor) error {
			_, err := f.deploy.RecordEvaluation(ctx, x, deploy.EvaluationInput{AgentID: a.ID, VersionNumber: 9, Environment: "dev", Name: "r", Passed: true})
			return err
		}},
		"promotions.request": {[]string{"owner", "maintainer", "developer"}, func(x core.Actor) error {
			_, err := f.deploy.RequestPromotion(ctx, x, deploy.PromotionInput{AgentID: a.ID, VersionNumber: 9, From: "dev", To: "prod"})
			return err
		}},
		"promotions.review": {[]string{"owner", "maintainer"}, func(x core.Actor) error { _, err := f.deploy.ApprovePromotion(ctx, x, unknown, ""); return err }},
		"deployments.manage": {[]string{"owner", "maintainer"}, func(x core.Actor) error {
			if _, err := f.deploy.RevokeRollout(ctx, x, a.ID, "dev", nil); errors.Is(err, core.ErrForbidden) {
				return err
			}
			_, err := f.deploy.ApplyRollout(ctx, x, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{Version: ver(1), Revoked: true}})
			return err
		}},
		"environments.manage": {[]string{"owner", "maintainer"}, func(x core.Actor) error { return f.deploy.SetEnvironmentEnabled(ctx, x, "stg", true) }},
	}
	actors := map[string]core.Actor{"owner": f.owner, "maintainer": f.maintainer, "developer": f.developer, "reporter": f.reporter, "operator": operator}
	for perm, op := range ops {
		for role, actor := range actors {
			err := op.run(actor)
			may := slices.Contains(op.allowed, role)
			denied := errors.Is(err, core.ErrForbidden)
			if may && denied {
				t.Errorf("%s: the %s was refused (%v), but holds %s", perm, role, err, perm)
			}
			if !may && !denied {
				t.Errorf("%s: the %s was not refused (err = %v), but does not hold %s", perm, role, err, perm)
			}
			if !may && denied && !strings.Contains(err.Error(), perm) {
				t.Errorf("%s: the refusal does not name the permission: %v", perm, err)
			}
		}
	}
}

func TestChangingWhatARoleMayDoTakesEffectAtOnce(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	const unknown = "00000000-0000-0000-0000-000000000001"
	approve := func(actor core.Actor) error { _, err := f.deploy.ApprovePromotion(ctx, actor, unknown, ""); return err }

	if err := approve(f.developer); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a developer approving = %v, want ErrForbidden", err)
	}
	f.env.Exec(`INSERT INTO role_permissions (role, permission) VALUES ('developer', 'promotions.review')`)
	if err := approve(f.developer); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("after granting the permission, a developer approving = %v, want it to get as far as ErrNotFound", err)
	}
	f.env.Exec(`DELETE FROM role_permissions WHERE role = 'maintainer' AND permission = 'promotions.review'`)
	if err := approve(f.maintainer); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("after removing the permission, a maintainer approving = %v, want ErrForbidden", err)
	}
	if err := approve(f.owner); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("an owner still holds it: %v", err)
	}
}

func TestACallerCanAskWhatTheyMayDo(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	dev, err := f.deploy.Permissions(ctx, f.developer)
	if err != nil {
		t.Fatal(err)
	}
	if dev.Role != "developer" || !slices.Contains(dev.Permissions, "agents.deploy") || slices.Contains(dev.Permissions, "promotions.review") {
		t.Fatalf("a developer's permissions = %+v", dev)
	}
	if !slices.IsSorted(dev.Permissions) {
		t.Fatalf("the permissions are not sorted: %v", dev.Permissions)
	}
	rep, _ := f.deploy.Permissions(ctx, f.reporter)
	for _, p := range rep.Permissions {
		if !strings.HasSuffix(p, ".read") {
			t.Fatalf("a reporter holds %s, which is not a read permission", p)
		}
	}
	stranger := core.Actor{UserID: f.env.NewAccount().Owner.ID, AccountID: f.acct.ID}
	if _, err := f.deploy.Permissions(context.Background(), stranger); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a non-member asking = %v, want ErrForbidden", err)
	}
}
