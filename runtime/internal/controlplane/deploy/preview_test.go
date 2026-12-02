//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core/page"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
)

// A preview is how a draft is tested: a numbered, immutable build of the draft that runs in dev
// and nowhere else. It can never be promoted and its evidence is never evidence for a published
// version, so the path to production always passes through a version that was published and then
// ran in dev.

func (f fixture) previewOf(t *testing.T, name string) (agents.Agent, agents.Release) {
	t.Helper()
	a, d, err := f.agents.CreateAgent(f.env.Ctx(), f.owner, agents.CreateAgent{Name: name, Spec: agents.Spec{
		ModelVersionID: f.deps.ModelVersionID, PromptVersionID: f.deps.PromptVersionID,
	}})
	if err != nil {
		t.Fatal(err)
	}
	v, err := f.agents.CreatePreview(f.env.Ctx(), f.developer, a.ID, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	return a, v
}

func TestAPreviewIsATestBuildOfTheDraftThatIsNeverTheCurrentVersion(t *testing.T) {
	f := newFixture(t)
	a, p := f.previewOf(t, "support")
	if p.Status != "preview" || p.Number != 1 || !strings.HasPrefix(p.Digest, "sha256:") {
		t.Fatalf("preview = %+v", p)
	}
	got, err := f.agents.GetAgent(f.env.Ctx(), f.reporter, a.ID)
	if err != nil || got.CurrentReleaseID != "" {
		t.Fatalf("agent = %+v, %v; a preview must not become the current version", got, err)
	}
	// Asking again for a preview of an unchanged draft returns the same build.
	d, _ := f.agents.GetDraft(f.env.Ctx(), f.owner, a.ID)
	again, err := f.agents.CreatePreview(f.env.Ctx(), f.developer, a.ID, d.Revision)
	if err != nil || again.ID != p.ID {
		t.Fatalf("a second preview of the same draft = %+v, %v; want the first", again, err)
	}
}

func TestPublishingAfterAPreviewMakesANewVersionWithItsOwnDigest(t *testing.T) {
	f := newFixture(t)
	a, p := f.previewOf(t, "support")
	d, _ := f.agents.GetDraft(f.env.Ctx(), f.owner, a.ID)

	v, err := f.agents.CreateRelease(f.env.Ctx(), f.developer, a.ID, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if v.ID == p.ID || v.Status != "published" || v.Number != 2 {
		t.Fatalf("published = %+v after preview %+v; want a new published version 2", v, p)
	}
	// The draft did not change, so the release is byte for byte the one that was tested.
	if v.Digest != p.Digest {
		t.Fatalf("the published digest %s differs from the preview's %s for the same draft", v.Digest, p.Digest)
	}
	if got, _ := f.agents.GetAgent(f.env.Ctx(), f.reporter, a.ID); got.CurrentReleaseID != v.ID {
		t.Fatalf("the current version is %q, want the published %q", got.CurrentReleaseID, v.ID)
	}
	// Publishing again, and asking for a preview, return the published version while nothing changed.
	if again, _ := f.agents.CreateRelease(f.env.Ctx(), f.developer, a.ID, d.Revision); again.ID != v.ID {
		t.Fatalf("publishing an unchanged draft again made %+v", again)
	}
	if again, _ := f.agents.CreatePreview(f.env.Ctx(), f.developer, a.ID, d.Revision); again.ID != v.ID {
		t.Fatalf("a preview of a draft that equals a published version made %+v; that version is already testable", again)
	}
	listed, _ := f.agents.ListReleases(f.env.Ctx(), f.reporter, a.ID, page.First(agents.ReleasePageSpec, 100))
	versions := listed.Releases
	if len(versions) != 2 || versions[0].Status != "preview" || versions[1].Status != "published" {
		t.Fatalf("versions = %+v", versions)
	}
}

func TestAPreviewRunsInDevAndNowhereElse(t *testing.T) {
	f := newFixture(t)
	f.acct.EnableEnvironment("stg")
	a, p := f.previewOf(t, "support")

	r := f.apply(t, a, "dev", ver(1), gen(0))
	if r.Status.Digest != p.Digest {
		t.Fatalf("dev serves %s, want the preview %s", r.Status.Digest, p.Digest)
	}
	for env, call := range map[string]func() error{
		"stg": func() error {
			_, err := f.deploy.ApplyRollout(f.env.Ctx(), f.developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "stg", Spec: deploy.RolloutSpec{Version: ver(1)}})
			return err
		},
		"prod": func() error {
			_, err := f.deploy.ApplyRollout(f.env.Ctx(), f.developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "prod", Spec: deploy.RolloutSpec{Version: ver(1)}})
			return err
		},
		"deploy stg": func() error {
			_, err := f.deploy.Deploy(f.env.Ctx(), f.developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "stg"})
			return err
		},
		"promotion": func() error {
			_, err := f.deploy.RequestPromotion(f.env.Ctx(), f.developer, deploy.PromotionInput{AgentID: a.ID, VersionNumber: 1, From: "dev", To: "stg"})
			return err
		},
	} {
		err := call()
		if !errors.Is(err, core.ErrFailedPrecondition) || !strings.Contains(err.Error(), "preview") {
			t.Errorf("%s: err = %v, want a precondition failure that says the version is a preview", env, err)
		}
	}
	if n := f.env.Count(`SELECT count(*) FROM agent_rollouts WHERE environment_name <> 'dev'`); n != 0 {
		t.Fatalf("%d rollouts outside dev for a preview", n)
	}
	if n := f.env.Count(`SELECT count(*) FROM promotion_requests`); n != 0 {
		t.Fatalf("%d promotions for a preview", n)
	}
}

func TestTheEvidenceOfAPreviewIsNotEvidenceForThePublishedVersionAndTheWayToProductionStillWorks(t *testing.T) {
	f := newFixture(t)
	a, p := f.previewOf(t, "support")
	f.apply(t, a, "dev", ver(1), gen(0))
	if _, err := f.deploy.RecordEvaluation(f.env.Ctx(), f.developer, deploy.EvaluationInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev", Name: "smoke", Passed: true}); err != nil {
		t.Fatal(err)
	}
	d, _ := f.agents.GetDraft(f.env.Ctx(), f.owner, a.ID)
	v, err := f.agents.CreateRelease(f.env.Ctx(), f.developer, a.ID, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	f.apply(t, a, "dev", ver(v.Number), gen(1))
	// The published version ran in dev, but nothing was evaluated for it: the preview's pass does not count.
	if _, err := f.deploy.ApplyRollout(f.env.Ctx(), f.developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "prod", Spec: deploy.RolloutSpec{Version: ver(v.Number)}}); !errors.Is(err, core.ErrFailedPrecondition) || !strings.Contains(err.Error(), "passing evaluation") {
		t.Fatalf("a production request on a preview's evidence = %v, want a failure naming the evaluation", err)
	}
	if _, err := f.deploy.RecordEvaluation(f.env.Ctx(), f.developer, deploy.EvaluationInput{AgentID: a.ID, VersionNumber: v.Number, Environment: "dev", Name: "smoke", Passed: true}); err != nil {
		t.Fatal(err)
	}
	r, err := f.deploy.ApplyRollout(f.env.Ctx(), f.developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "prod", Spec: deploy.RolloutSpec{Version: ver(v.Number)}})
	if err != nil || r.Status.PendingPromotion == "" {
		t.Fatalf("after evaluating the published version: %+v, %v", r, err)
	}
	if pr, _ := f.deploy.GetPromotion(f.env.Ctx(), f.reporter, r.Status.PendingPromotion); pr.Digest != v.Digest || pr.VersionNumber != v.Number || pr.VersionNumber == p.Number {
		t.Fatalf("the promotion is for version %d (%s), want the published version %d (%s) and not the preview %d", pr.VersionNumber, pr.Digest, v.Number, v.Digest, p.Number)
	}
}

func TestAPublishedVersionCannotDependOnAPreviewSubAgent(t *testing.T) {
	f := newFixture(t)
	_, child := f.previewOf(t, "child")
	parent, d, err := f.agents.CreateAgent(f.env.Ctx(), f.owner, agents.CreateAgent{Name: "parent", Spec: agents.Spec{
		ModelVersionID: f.deps.ModelVersionID, PromptVersionID: f.deps.PromptVersionID, SubAgentReleaseIDs: []string{child.ID},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.agents.CreateRelease(f.env.Ctx(), f.developer, parent.ID, d.Revision); !errors.Is(err, core.ErrInvalid) || !strings.Contains(err.Error(), "preview") {
		t.Fatalf("publishing a parent of a preview = %v, want an invalid-argument error that names the preview", err)
	}
	if _, err := f.agents.CreatePreview(f.env.Ctx(), f.developer, parent.ID, d.Revision); err != nil {
		t.Fatalf("a preview of a parent of a preview should work: %v", err)
	}
}

// The rule is a property of the data, not only of the service: a writer that skips the service is refused too.
func TestTheDatabaseRefusesAPreviewOutsideDevAndInAPromotion(t *testing.T) {
	f := newFixture(t)
	a, p := f.previewOf(t, "support")
	ctx := f.env.Ctx()
	var releaseID, stgID, devID string
	row := func(q string, args ...any) string {
		var s string
		if err := f.env.Admin.QueryRow(ctx, q, args...).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	releaseID = row(`SELECT id::text FROM agent_releases WHERE agent_version_id = $1`, p.ID)
	stgID = row(`SELECT id::text FROM environments WHERE account_id = $1 AND environment_name = 'stg'`, f.acct.ID)
	devID = row(`SELECT id::text FROM environments WHERE account_id = $1 AND environment_name = 'dev'`, f.acct.ID)
	if _, err := f.env.Admin.Exec(ctx, `UPDATE environments SET enabled = true WHERE account_id = $1`, f.acct.ID); err != nil {
		t.Fatal(err)
	}
	insert := func(env, name string) error {
		_, err := f.env.Admin.Exec(ctx, `INSERT INTO agent_rollouts (account_id, agent_id, environment_id, environment_name, agent_version_id, release_id, generation, state)
			VALUES ($1, $2, $3, $4, $5, $6, 1, 'ACTIVE')`, f.acct.ID, a.ID, env, name, p.ID, releaseID)
		return err
	}
	if err := insert(stgID, "stg"); core.PgCode(err) != "23514" {
		t.Fatalf("a preview serving stg: err = %v, want a check violation", err)
	}
	if err := insert(devID, "dev"); err != nil {
		t.Fatalf("a preview serving dev must be allowed: %v", err)
	}
	_, err := f.env.Admin.Exec(ctx, `INSERT INTO promotion_requests (account_id, agent_id, release_id, source_environment_id, target_environment_id, expected_target_generation, requested_by)
		VALUES ($1, $2, $3, $4, $5, 0, $6)`, f.acct.ID, a.ID, releaseID, devID, stgID, f.acct.Owner.ID)
	if core.PgCode(err) != "23514" {
		t.Fatalf("a promotion of a preview: err = %v, want a check violation", err)
	}
}
