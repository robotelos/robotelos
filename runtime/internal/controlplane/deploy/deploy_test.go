//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy_test

import (
	"errors"
	"os"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

type fixture struct {
	env        *platformtest.Env
	agents     *agents.Service
	deploy     *deploy.Service
	acct       platformtest.Account
	deps       platformtest.Dependencies
	owner      core.Actor
	developer  core.Actor
	maintainer core.Actor
	reporter   core.Actor
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	env := platformtest.New(t)
	as, err := agents.New(env.App)
	if err != nil {
		t.Fatal(err)
	}
	ds, err := deploy.New(env.App)
	if err != nil {
		t.Fatal(err)
	}
	acct := env.NewAccount()
	actor := func(u platformtest.User) core.Actor { return core.Actor{UserID: u.ID, AccountID: acct.ID} }
	return fixture{
		env: env, agents: as, deploy: ds, acct: acct, deps: acct.NewDependencies(),
		owner: actor(acct.Owner), developer: actor(acct.NewMember("developer")),
		maintainer: actor(acct.NewMember("maintainer")), reporter: actor(acct.NewMember("reporter")),
	}
}

// publish creates an agent and returns it with version 1; republish makes the next version.
func (f fixture) publish(t *testing.T, name string) (agents.Agent, agents.Release) {
	t.Helper()
	a, d, err := f.agents.CreateAgent(f.env.Ctx(), f.owner, agents.CreateAgent{Name: name, Spec: agents.Spec{
		ModelVersionID: f.deps.ModelVersionID, PromptVersionID: f.deps.PromptVersionID,
	}})
	if err != nil {
		t.Fatal(err)
	}
	v, err := f.agents.CreateRelease(f.env.Ctx(), f.owner, a.ID, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	return a, v
}

func (f fixture) republish(t *testing.T, agentID string, temperature float64) agents.Release {
	t.Helper()
	d, err := f.agents.GetDraft(f.env.Ctx(), f.owner, agentID)
	if err != nil {
		t.Fatal(err)
	}
	spec := d.Spec
	spec.Temperature = &temperature
	d, err = f.agents.UpdateDraft(f.env.Ctx(), f.owner, agentID, d.Revision, spec)
	if err != nil {
		t.Fatal(err)
	}
	v, err := f.agents.CreateRelease(f.env.Ctx(), f.owner, agentID, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func (f fixture) deployTo(t *testing.T, a agents.Agent, version int, env string, expected int64) deploy.Deployment {
	t.Helper()
	d, err := f.deploy.Deploy(f.env.Ctx(), f.developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: version, Environment: env, ExpectedGeneration: expected})
	if err != nil {
		t.Fatalf("Deploy v%d to %s: %v", version, env, err)
	}
	return d
}

func TestDeployMakesTheVersionActiveAndRecordsIt(t *testing.T) {
	f := newFixture(t)
	a, v := f.publish(t, "support")

	d := f.deployTo(t, a, 1, "dev", 0)
	if d.Generation != 1 || d.Kind != "deploy" || d.Digest != v.Digest || d.EnvironmentName != "dev" {
		t.Fatalf("deployment = %+v", d)
	}
	active, err := f.deploy.GetActive(f.env.Ctx(), f.reporter, a.ID, "dev")
	if err != nil {
		t.Fatal(err)
	}
	if active.Generation != 1 || active.State != "ACTIVE" || active.ReleaseID != v.RowID || active.VersionNumber != 1 {
		t.Fatalf("active = %+v", active)
	}
	events := f.env.OutboxEvents(f.acct.ID)
	if got := events[len(events)-1]; got != "deployment.changed" {
		t.Fatalf("last outbox event = %q", got)
	}
	audit := f.env.AuditActions(f.acct.ID)
	if got := audit[len(audit)-1]; got != "deployment.deploy" {
		t.Fatalf("last audit action = %q", got)
	}
	st, err := f.deploy.Status(f.env.Ctx(), f.reporter, a.ID, "dev")
	if err != nil {
		t.Fatal(err)
	}
	if st.Phase != deploy.PhaseAccepted || st.DesiredGeneration != 1 {
		t.Fatalf("with no fleet reporting, status = %+v, want Accepted at generation 1", st)
	}
}

func TestDeployingTheSameVersionAgainChangesNothing(t *testing.T) {
	f := newFixture(t)
	a, _ := f.publish(t, "support")
	first := f.deployTo(t, a, 1, "dev", 0)
	events := len(f.env.OutboxEvents(f.acct.ID))

	again, err := f.deploy.Deploy(f.env.Ctx(), f.developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev", ExpectedGeneration: 1})
	if err != nil {
		t.Fatalf("a repeated deploy: %v", err)
	}
	if again.ID != first.ID || again.Generation != 1 {
		t.Fatalf("a repeat created %+v, want the existing deployment", again)
	}
	if len(f.env.OutboxEvents(f.acct.ID)) != events {
		t.Fatal("a repeated deploy wrote an outbox event")
	}
}

func TestADeployIsCheckedAgainstTheGenerationTheCallerSaw(t *testing.T) {
	f := newFixture(t)
	a, _ := f.publish(t, "support")
	f.republish(t, a.ID, 0.3)
	f.deployTo(t, a, 1, "dev", 0)

	if _, err := f.deploy.Deploy(f.env.Ctx(), f.developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 2, Environment: "dev", ExpectedGeneration: 0}); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("a deploy on a stale generation = %v, want ErrConflict", err)
	}
	d := f.deployTo(t, a, 2, "dev", 1)
	if d.Generation != 2 {
		t.Fatalf("generation = %d, want 2", d.Generation)
	}
}

func TestDeployRefusesWhatIsNotAllowed(t *testing.T) {
	f := newFixture(t)
	a, _ := f.publish(t, "support")
	ctx := f.env.Ctx()

	cases := map[string]struct {
		actor core.Actor
		in    deploy.DeployInput
		want  error
	}{
		"production directly":     {f.developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "prod"}, core.ErrFailedPrecondition},
		"a disabled environment":  {f.developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "stg"}, core.ErrFailedPrecondition},
		"an unknown environment":  {f.developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "beta"}, core.ErrInvalid},
		"a version that is none":  {f.developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 9, Environment: "dev"}, core.ErrNotFound},
		"another account's agent": {core.Actor{UserID: f.env.NewAccount().Owner.ID, AccountID: f.acct.ID}, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}, core.ErrForbidden},
		"a reporter":              {f.reporter, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}, core.ErrForbidden},
	}
	for name, c := range cases {
		if _, err := f.deploy.Deploy(ctx, c.actor, c.in); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", name, err, c.want)
		}
	}
	if n := f.env.Count(`SELECT count(*) FROM agent_rollouts`); n != 0 {
		t.Fatalf("%d active versions after refused deploys", n)
	}
}

func TestOnlyAMaintainerEnablesStaging(t *testing.T) {
	f := newFixture(t)
	if err := f.deploy.SetEnvironmentEnabled(f.env.Ctx(), f.developer, "stg", true); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a developer enabling stg = %v, want ErrForbidden", err)
	}
	if err := f.deploy.SetEnvironmentEnabled(f.env.Ctx(), f.maintainer, "stg", true); err != nil {
		t.Fatal(err)
	}
	if err := f.deploy.SetEnvironmentEnabled(f.env.Ctx(), f.maintainer, "prod", false); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("disabling prod = %v, want ErrInvalid", err)
	}
	envs, err := f.deploy.ListEnvironments(f.env.Ctx(), f.reporter)
	if err != nil || len(envs) != 3 || !envs[1].Enabled {
		t.Fatalf("environments = %+v, %v", envs, err)
	}
}

func TestStagingCannotBeDisabledWhileItServesAVersion(t *testing.T) {
	f := newFixture(t)
	f.acct.EnableEnvironment("stg")
	a, _ := f.publish(t, "support")
	f.deployTo(t, a, 1, "stg", 0)
	if err := f.deploy.SetEnvironmentEnabled(f.env.Ctx(), f.maintainer, "stg", false); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("disabling an environment with an active version = %v, want ErrFailedPrecondition", err)
	}
}

func TestRollbackReassignsTheLastKnownGoodReleaseAsANewGeneration(t *testing.T) {
	f := newFixture(t)
	a, v1 := f.publish(t, "support")
	f.republish(t, a.ID, 0.3)

	if _, err := f.deploy.Rollback(f.env.Ctx(), f.developer, deploy.RollbackInput{AgentID: a.ID, Environment: "dev", ExpectedGeneration: 0}); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("a rollback with nothing deployed = %v, want ErrFailedPrecondition", err)
	}
	d1 := f.deployTo(t, a, 1, "dev", 0)
	f.env.Exec(`UPDATE agent_rollout_revisions SET status = 'completed' WHERE id = $1`, d1.ID) // v1 was observed healthy
	f.deployTo(t, a, 2, "dev", 1)

	rb, err := f.deploy.Rollback(f.env.Ctx(), f.developer, deploy.RollbackInput{AgentID: a.ID, Environment: "dev", ExpectedGeneration: 2})
	if err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	if rb.Kind != "rollback" || rb.Generation != 3 || rb.Digest != v1.Digest || rb.VersionNumber != 1 {
		t.Fatalf("rollback = %+v, want generation 3 on v1's digest", rb)
	}
	active, _ := f.deploy.GetActive(f.env.Ctx(), f.reporter, a.ID, "dev")
	if active.Generation != 3 || active.Digest != v1.Digest {
		t.Fatalf("active after rollback = %+v", active)
	}
	history, _ := f.deploy.History(f.env.Ctx(), f.reporter, a.ID, "dev", 10)
	if len(history) != 3 || history[0].Generation != 3 {
		t.Fatalf("history = %+v", history)
	}
}

func TestRevokeStopsServingWithoutDeletingHistory(t *testing.T) {
	f := newFixture(t)
	a, _ := f.publish(t, "support")
	f.deployTo(t, a, 1, "dev", 0)
	if _, err := f.deploy.RevokeRollout(f.env.Ctx(), f.developer, a.ID, "dev", gen(1)); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a developer revoking = %v, want ErrForbidden", err)
	}
	r, err := f.deploy.RevokeRollout(f.env.Ctx(), f.maintainer, a.ID, "dev", gen(1))
	if err != nil {
		t.Fatal(err)
	}
	history, _ := f.deploy.History(f.env.Ctx(), f.reporter, a.ID, "dev", 10)
	if r.Generation != 2 || len(history) != 2 || history[0].Kind != "revoke" || history[0].Generation != 2 {
		t.Fatalf("revoke = %+v, history = %+v", r, history)
	}
	active, _ := f.deploy.GetActive(f.env.Ctx(), f.reporter, a.ID, "dev")
	if active.State != "REVOKED" || active.Generation != 2 {
		t.Fatalf("active = %+v", active)
	}
}

// ---- promotion ---------------------------------------------------------------------

func (f fixture) readyForProd(t *testing.T, name string) (agents.Agent, agents.Release) {
	t.Helper()
	a, v := f.publish(t, name)
	f.deployTo(t, a, 1, "dev", 0)
	if _, err := f.deploy.RecordEvaluation(f.env.Ctx(), f.developer, deploy.EvaluationInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev", Name: "smoke", Passed: true}); err != nil {
		t.Fatal(err)
	}
	return a, v
}

func (f fixture) request(t *testing.T, a agents.Agent, from, to string, expected int64) (deploy.Promotion, error) {
	t.Helper()
	return f.deploy.RequestPromotion(f.env.Ctx(), f.developer, deploy.PromotionInput{AgentID: a.ID, VersionNumber: 1, From: from, To: to, ExpectedTargetGeneration: expected})
}

func TestPromotionMovesTheSameDigestToProductionAfterApproval(t *testing.T) {
	f := newFixture(t)
	a, v := f.readyForProd(t, "support")

	p, err := f.request(t, a, "dev", "prod", 0)
	if err != nil {
		t.Fatalf("RequestPromotion: %v", err)
	}
	if p.State != deploy.PromotionAwaitingApproval || !p.RequiresApproval {
		t.Fatalf("promotion = %+v", p)
	}
	if _, err := f.deploy.GetActive(f.env.Ctx(), f.reporter, a.ID, "prod"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("production changed before approval: %v", err)
	}

	done, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.maintainer, p.ID, "looks good")
	if err != nil {
		t.Fatalf("ApprovePromotion: %v", err)
	}
	if done.State != deploy.PromotionApplying || done.DeploymentID == "" {
		t.Fatalf("approved promotion = %+v", done)
	}
	active, err := f.deploy.GetActive(f.env.Ctx(), f.reporter, a.ID, "prod")
	if err != nil {
		t.Fatal(err)
	}
	if active.Digest != v.Digest || active.Generation != 1 {
		t.Fatalf("prod = %+v, want digest %s at generation 1", active, v.Digest)
	}
	if got := f.env.Count(`SELECT count(*) FROM promotion_approvals WHERE promotion_id = $1 AND release_digest = $2 AND decision = 'approved'`, p.ID, v.Digest); got != 1 {
		t.Fatal("the approval does not record the exact digest that was approved")
	}
	history, _ := f.deploy.History(f.env.Ctx(), f.reporter, a.ID, "prod", 5)
	if len(history) != 1 || history[0].Kind != "promotion" || history[0].PromotionID != p.ID {
		t.Fatalf("history = %+v", history)
	}
}

func TestPromotionToProductionNeedsAPassingEvaluation(t *testing.T) {
	f := newFixture(t)
	a, _ := f.publish(t, "support")
	f.deployTo(t, a, 1, "dev", 0)
	if _, err := f.request(t, a, "dev", "prod", 0); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("a promotion with no evaluation = %v, want ErrFailedPrecondition", err)
	}
	if _, err := f.deploy.RecordEvaluation(f.env.Ctx(), f.developer, deploy.EvaluationInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev", Name: "smoke", Passed: false}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.request(t, a, "dev", "prod", 0); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("a promotion with only a failed evaluation = %v, want ErrFailedPrecondition", err)
	}
	if n := f.env.Count(`SELECT count(*) FROM promotion_requests`); n != 0 {
		t.Fatalf("%d promotion requests were stored for refused requests", n)
	}
}

func TestOnlyWhatRunsInTheSourceCanBePromoted(t *testing.T) {
	f := newFixture(t)
	a, _ := f.readyForProd(t, "support")
	f.republish(t, a.ID, 0.3)
	f.deployTo(t, a, 2, "dev", 1) // dev now runs v2; v1 is no longer what was tested there
	if _, err := f.request(t, a, "dev", "prod", 0); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("promoting a version the source does not run = %v, want ErrFailedPrecondition", err)
	}
}

func TestThePromotionPathFollowsTheEnabledEnvironments(t *testing.T) {
	f := newFixture(t)
	a, _ := f.readyForProd(t, "support")
	f.acct.EnableEnvironment("stg")
	if _, err := f.request(t, a, "dev", "prod", 0); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("dev to prod while stg is enabled = %v, want ErrFailedPrecondition", err)
	}
	if _, err := f.request(t, a, "dev", "stg", 0); err != nil {
		t.Fatalf("dev to stg: %v", err)
	}
	if _, err := f.request(t, a, "prod", "dev", 0); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("a promotion backwards = %v, want ErrFailedPrecondition", err)
	}
}

func TestStagingPromotionNeedsNoApproval(t *testing.T) {
	f := newFixture(t)
	a, v := f.readyForProd(t, "support")
	f.acct.EnableEnvironment("stg")
	p, err := f.request(t, a, "dev", "stg", 0)
	if err != nil {
		t.Fatal(err)
	}
	if p.RequiresApproval || p.State != deploy.PromotionApplying {
		t.Fatalf("promotion to stg = %+v, want applied without approval", p)
	}
	active, _ := f.deploy.GetActive(f.env.Ctx(), f.reporter, a.ID, "stg")
	if active.Digest != v.Digest {
		t.Fatalf("stg = %+v", active)
	}
}

func TestTheRequesterCannotApproveAndARejectionChangesNothing(t *testing.T) {
	f := newFixture(t)
	a, _ := f.readyForProd(t, "support")
	// A maintainer requests: they may not approve their own request.
	p, err := f.deploy.RequestPromotion(f.env.Ctx(), f.maintainer, deploy.PromotionInput{AgentID: a.ID, VersionNumber: 1, From: "dev", To: "prod"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.maintainer, p.ID, ""); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("self-approval = %v, want ErrForbidden", err)
	}
	if _, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.developer, p.ID, ""); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("approval by a developer = %v, want ErrForbidden", err)
	}
	rejected, err := f.deploy.RejectPromotion(f.env.Ctx(), f.owner, p.ID, "not yet")
	if err != nil {
		t.Fatal(err)
	}
	if rejected.State != deploy.PromotionRejected {
		t.Fatalf("state = %s", rejected.State)
	}
	if _, err := f.deploy.GetActive(f.env.Ctx(), f.reporter, a.ID, "prod"); !errors.Is(err, core.ErrNotFound) {
		t.Fatal("a rejected promotion changed production")
	}
	if _, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.owner, p.ID, ""); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("approving a rejected promotion = %v, want ErrFailedPrecondition", err)
	}
}

func TestApprovalFailsWhenTheTargetMovedAfterTheRequest(t *testing.T) {
	f := newFixture(t)
	a, _ := f.readyForProd(t, "support")
	p, err := f.request(t, a, "dev", "prod", 0)
	if err != nil {
		t.Fatal(err)
	}
	// Someone else changed production (through another promotion) while this one waited.
	f.env.Exec(`INSERT INTO agent_rollouts (account_id, agent_id, agent_version_id, release_id, environment_id, environment_name)
		SELECT account_id, agent_id, agent_version_id, id, $3::uuid, 'prod' FROM (
		  SELECT r.account_id, r.agent_id, r.agent_version_id, r.id FROM agent_releases r WHERE r.agent_id = $1 AND r.account_id = $2) x`,
		a.ID, f.acct.ID, f.acct.EnvironmentID("prod"))
	if _, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.maintainer, p.ID, ""); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("approving against a moved target = %v, want ErrConflict", err)
	}
	got, _ := f.deploy.GetPromotion(f.env.Ctx(), f.reporter, p.ID)
	if got.State != deploy.PromotionFailed || got.FailureReason == "" {
		t.Fatalf("promotion = %+v, want failed with a reason", got)
	}
}

func TestConcurrentPromotionsOfOneTargetGenerationLetOneWin(t *testing.T) {
	f := newFixture(t)
	a, _ := f.readyForProd(t, "support")
	f.acct.EnableEnvironment("stg") // no approval needed on stg: both requests try to apply at once

	const callers = 6
	var wg sync.WaitGroup
	errs := make([]error, callers)
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = f.deploy.RequestPromotion(f.env.Ctx(), f.developer, deploy.PromotionInput{AgentID: a.ID, VersionNumber: 1, From: "dev", To: "stg", ExpectedTargetGeneration: 0})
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
		t.Fatalf("%d of %d concurrent promotions succeeded, want exactly 1", wins, callers)
	}
	if n := f.env.Count(`SELECT count(*) FROM agent_rollout_revisions WHERE environment_name = 'stg'`); n != 1 {
		t.Fatalf("%d stg deployments, want 1", n)
	}
}

func TestListPromotionsWithoutAnAgentListsTheAccountsPromotionsAndAMalformedIDIsInvalid(t *testing.T) {
	f := newFixture(t)
	a, _ := f.readyForProd(t, "support")
	b, _ := f.readyForProd(t, "billing")
	for _, agent := range []agents.Agent{a, b} {
		if _, err := f.request(t, agent, "dev", "prod", 0); err != nil {
			t.Fatal(err)
		}
	}
	all, err := f.deploy.ListPromotions(f.env.Ctx(), f.developer, "", 50)
	if err != nil || len(all) != 2 {
		t.Fatalf("every promotion of the account = %d, %v, want 2", len(all), err)
	}
	one, err := f.deploy.ListPromotions(f.env.Ctx(), f.developer, a.ID, 50)
	if err != nil || len(one) != 1 || one[0].AgentID != a.ID {
		t.Fatalf("one agent's promotions = %+v, %v", one, err)
	}
	if _, err := f.deploy.ListPromotions(f.env.Ctx(), f.developer, "not-a-uuid", 50); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("a malformed agent id = %v, want an invalid argument and not an internal error", err)
	}

	// Another account sees none of them.
	other := newFixture(t)
	if got, err := other.deploy.ListPromotions(other.env.Ctx(), other.developer, "", 50); err != nil || len(got) != 0 {
		t.Fatalf("another account's list = %+v, %v", got, err)
	}
}
