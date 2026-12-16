//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/platform"
	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/platformtest/fakes"
	"github.com/robotelos/robotelos/runtime/controlplane/platformtest/stack"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

// dataSite is a fleet whose data plane is a real database of its own: its agent activates every
// release in that database, through the release store, and nowhere else.
type dataSite struct {
	*site
	data   *platformtest.DataDB
	reader *releasestore.Reader
}

func newDataSite(t *testing.T, s *stack.Stack, class string, accounts ...platformtest.Account) *dataSite {
	t.Helper()
	data := platformtest.NewDataDB(t)
	writer, err := releasestore.NewWriter(data.Writer)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := releasestore.NewReader(data.App)
	if err != nil {
		t.Fatal(err)
	}
	f := s.Env.NewFleet(class, accounts...)
	st := &site{fleet: f, infra: fakes.NewInfra(), link: fakes.NewLink(s.Coordinator, f.ID), cache: t.TempDir()}
	cache, err := fleet.NewFileCache(st.cache)
	if err != nil {
		t.Fatal(err)
	}
	opts := fast()
	opts.Marks = writer // the Writer stores revisions, so the agent reads its marks
	if st.agent, err = fleet.New(st.link, writer, st.infra, cache, opts); err != nil {
		t.Fatal(err)
	}
	return &dataSite{site: st, data: data, reader: reader}
}

func (d *dataSite) count(t *testing.T, table string) int {
	t.Helper()
	var n int
	if err := d.data.Admin.QueryRow(context.Background(), `SELECT count(*) FROM `+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// active reads the pointer without failing when there is none.
func (d *dataSite) active(account, agent, env string) (digest, release string, generation int64, state string, ok bool) {
	err := d.data.Admin.QueryRow(context.Background(), `SELECT digest, release_id::text, generation, state FROM serving_releases
		WHERE account_id = $1 AND agent_id = $2 AND environment = $3`, account, agent, env).Scan(&digest, &release, &generation, &state)
	return digest, release, generation, state, err == nil
}

func (d *dataSite) pointer(t *testing.T, account, agent, env string) (digest, release string, generation int64, state string) {
	t.Helper()
	digest, release, generation, state, ok := d.active(account, agent, env)
	if !ok {
		t.Fatalf("no pointer of %s in %s", agent, env)
	}
	return digest, release, generation, state
}

func code(err error) codes.Code { return status.Code(err) }

// journey is everything the end-to-end journey needs from its environment. The same steps run
// against fleets in the test process and against fleets that are real processes in two kind
// clusters; only the way they wait, and the extra checks at each checkpoint, differ.
type journey struct {
	s       *stack.Stack
	tn      stack.Tenant
	api     *stack.API
	nonprod *dataSite // serves dev and stg
	prod    *dataSite // serves prod
	// until waits for cond. In the process it drives the workers until nothing moves, then
	// requires cond; with real agents it polls.
	until func(t *testing.T, what string, cond func() bool)
	// quiet gives the fleets time to do anything they were going to do, before a negative check.
	quiet func(t *testing.T)
	// hook runs environment specific checks at a named checkpoint (may be nil).
	hook func(t *testing.T, checkpoint string)
}

func (j *journey) checkpoint(t *testing.T, name string) {
	t.Helper()
	if j.hook != nil {
		j.hook(t, name)
	}
}

// run is the whole journey: the agent is created through the Platform API and promoted from dev
// through stg to prod, with the control plane and the data planes on different databases.
func (j *journey) run(t *testing.T) {
	t.Helper()
	s, tn, nonprod, prod := j.s, j.tn, j.nonprod, j.prod
	acct := tn.Account.ID
	developer := dialAPI(t, j.api, tn.Developer.UserID)
	maintainer := dialAPI(t, j.api, tn.Maintainer.UserID)
	owner := dialAPI(t, j.api, tn.Owner.UserID)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	// The databases are three, and they are different ones.
	names := map[string]bool{
		platformtest.CurrentDatabase(t, s.Env.Control): true,
		nonprod.data.Name: true,
		prod.data.Name:    true,
	}
	if len(names) != 3 {
		t.Fatalf("control, nonprod and prod data must be three databases, got %v", names)
	}
	for _, table := range []string{"compiled_releases", "serving_releases"} {
		if platformtest.TableExists(t, s.Env.Control, table) {
			t.Fatalf("the control database has the data plane table %s", table)
		}
	}
	dataEmpty := func() bool { return nonprod.count(t, "compiled_releases")+prod.count(t, "compiled_releases") == 0 }

	// 1. Create the agent through the API. It lives in the control database only.
	created, err := developer.Agents.CreateAgent(ctx, &controlplanev1.CreateAgentRequest{
		AccountId: acct, Name: "support", Description: "first line support",
		Spec: &controlplanev1.AgentSpec{
			ModelVersionId: tn.Deps.ModelVersionID, PromptVersionId: tn.Deps.PromptVersionID,
			SkillVersionIds: []string{tn.Deps.SkillVersionID}, McpServers: []*controlplanev1.McpServerPin{{ServerId: tn.Deps.ServerID, ServerVersionId: tn.Deps.ServerVersionID, Tools: []string{tn.Deps.ToolName}}},
		},
	})
	if err != nil {
		t.Fatalf("CreateAgent: %v", err)
	}
	agent := created.GetAgent().GetId()
	if n := s.Env.Count(`SELECT count(*) FROM agents WHERE id = $1 AND account_id = $2 AND name = 'support'`, agent, acct); n != 1 {
		t.Fatalf("the agent is not in the control database: %d rows", n)
	}
	if n := s.Env.Count(`SELECT count(*) FROM agent_versions WHERE agent_id = $1 AND is_working_draft`, agent); n != 1 {
		t.Fatalf("the working draft is not in the control database: %d rows", n)
	}
	j.quiet(t)
	if !dataEmpty() {
		t.Fatal("creating an agent wrote to a data database")
	}

	// 2. Publish version 1. A release is compiled and stored in the control database; the data
	// plane learns nothing until a deployment asks for it.
	v1, err := developer.Agents.CreateAgentRelease(ctx, &controlplanev1.CreateAgentReleaseRequest{AccountId: acct, AgentId: agent, ExpectedRevision: created.GetDraft().GetRevision()})
	if err != nil {
		t.Fatalf("CreateAgentRelease: %v", err)
	}
	digest := v1.GetDigest()
	if n := s.Env.Count(`SELECT count(*) FROM agent_releases WHERE account_id = $1 AND digest = $2`, acct, digest); n != 1 {
		t.Fatalf("the compiled release is not in the control database: %d rows", n)
	}
	j.quiet(t)
	if !dataEmpty() {
		t.Fatal("publishing wrote to a data database: only a deployment may")
	}

	// 3. Deploy to dev. Only the nonprod fleet receives it, and it stores the release by value.
	statusOf := func(env string) *controlplanev1.DeploymentStatus {
		st, err := developer.Deployments.GetDeploymentStatus(ctx, &controlplanev1.GetDeploymentStatusRequest{AccountId: acct, AgentId: agent, Environment: env})
		if err != nil {
			return &controlplanev1.DeploymentStatus{}
		}
		return st
	}
	if _, err := developer.Deployments.DeployAgentRelease(ctx, &controlplanev1.DeployAgentReleaseRequest{AccountId: acct, AgentId: agent, Environment: "dev", Version: 1}); err != nil {
		t.Fatalf("deploy to dev: %v", err)
	}
	j.until(t, "the nonprod data database to hold the dev release", func() bool {
		d, _, g, st, ok := nonprod.active(acct, agent, "dev")
		return ok && d == digest && g == 1 && st == "ACTIVE"
	})
	j.until(t, "dev to be Ready in the control plane", func() bool { st := statusOf("dev"); return st.GetPhase() == "Ready" && st.GetDigest() == digest })
	_, dRelease, _, _ := nonprod.pointer(t, acct, agent, "dev")
	if prod.count(t, "compiled_releases") != 0 {
		t.Fatal("the prod fleet received a dev deployment")
	}
	j.checkpoint(t, "dev")

	// 4. Promote dev to stg: staging is off by default, so the account owner turns it on first.
	if _, err := developer.Promotions.RequestPromotion(ctx, &controlplanev1.RequestPromotionRequest{AccountId: acct, AgentId: agent, Version: 1, FromEnvironment: "dev", ToEnvironment: "stg"}); err == nil {
		t.Fatal("a promotion into a disabled environment was accepted")
	}
	if _, err := owner.Deployments.SetEnvironmentEnabled(ctx, &controlplanev1.SetEnvironmentEnabledRequest{AccountId: acct, Environment: "stg", Enabled: true, Force: true}); err != nil {
		t.Fatalf("enable stg: %v", err)
	}
	evaluate := func(env string) {
		t.Helper()
		if _, err := developer.Deployments.RecordEvaluation(ctx, &controlplanev1.RecordEvaluationRequest{AccountId: acct, AgentId: agent, Environment: env, Version: 1, Name: "regression-suite", Passed: true}); err != nil {
			t.Fatalf("record evaluation in %s: %v", env, err)
		}
	}
	evaluate("dev")
	toStg, err := developer.Promotions.RequestPromotion(ctx, &controlplanev1.RequestPromotionRequest{AccountId: acct, AgentId: agent, Version: 1, FromEnvironment: "dev", ToEnvironment: "stg"})
	if err != nil {
		t.Fatalf("promote dev to stg: %v", err)
	}
	promotion := func(id string) string {
		p, err := developer.Promotions.GetPromotion(ctx, &controlplanev1.GetPromotionRequest{AccountId: acct, PromotionId: id})
		if err != nil {
			return "error: " + err.Error()
		}
		return p.GetState()
	}
	j.until(t, "the stg promotion to succeed", func() bool { return promotion(toStg.GetId()) == "succeeded" })
	sDigest, sRelease, _, sState := nonprod.pointer(t, acct, agent, "stg")
	if sDigest != digest || sRelease != dRelease || sState != "ACTIVE" {
		t.Fatalf("stg pointer = %s release %s, want the very release of dev (%s): a promotion moves the same immutable release", sDigest, sRelease, dRelease)
	}
	if nonprod.count(t, "compiled_releases") != 1 {
		t.Fatalf("the release is stored %d times in the nonprod data database, want once for both environments", nonprod.count(t, "compiled_releases"))
	}
	if prod.count(t, "compiled_releases") != 0 {
		t.Fatal("a promotion to stg reached the prod fleet")
	}
	j.checkpoint(t, "stg")

	// 5. Promote stg to prod: it needs approval, and the prod fleet receives nothing before it.
	evaluate("stg")
	toProd, err := developer.Promotions.RequestPromotion(ctx, &controlplanev1.RequestPromotionRequest{AccountId: acct, AgentId: agent, Version: 1, FromEnvironment: "stg", ToEnvironment: "prod"})
	if err != nil {
		t.Fatalf("promote stg to prod: %v", err)
	}
	if toProd.GetState() != "awaiting_approval" || !toProd.GetRequiresApproval() {
		t.Fatalf("the promotion to prod = %s, want it to wait for approval", toProd.GetState())
	}
	j.quiet(t)
	if prod.count(t, "compiled_releases") != 0 || prod.count(t, "serving_releases") != 0 {
		t.Fatal("the prod data plane changed before the promotion was approved")
	}
	if _, err := developer.Promotions.ApprovePromotion(ctx, &controlplanev1.DecidePromotionRequest{AccountId: acct, PromotionId: toProd.GetId()}); code(err) != codes.PermissionDenied {
		t.Fatalf("a developer approving a production promotion = %v, want PermissionDenied", err)
	}
	approved, err := maintainer.Promotions.ApprovePromotion(ctx, &controlplanev1.DecidePromotionRequest{AccountId: acct, PromotionId: toProd.GetId(), Comment: "reviewed"})
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if approved.GetState() == "succeeded" {
		t.Fatal("approval is not success: the fleets have not reported yet")
	}
	j.until(t, "the prod promotion to succeed", func() bool { return promotion(toProd.GetId()) == "succeeded" })
	pDigest, pRelease, _, pState := prod.pointer(t, acct, agent, "prod")
	if pDigest != digest || pRelease != dRelease || pState != "ACTIVE" {
		t.Fatalf("prod pointer = %s release %s, want the same release as dev (%s)", pDigest, pRelease, dRelease)
	}
	j.checkpoint(t, "prod")

	// 6. What the control plane says matches what the data planes hold.
	var o platform.Overview
	j.until(t, "dev, stg and prod to be Synced and Healthy in the overview", func() bool {
		o, err = developer.Overview(ctx, acct)
		if err != nil {
			return false
		}
		for _, env := range []string{"dev", "stg", "prod"} {
			c := cell(t, o, "support", env)
			if c.Sync != platform.Synced || c.Health != platform.Healthy || c.Digest != digest {
				return false
			}
		}
		return true
	})
	if n := s.Env.Count(`SELECT count(*) FROM promotion_requests WHERE agent_id = $1 AND state = 'succeeded'`, agent); n != 2 {
		t.Fatalf("succeeded promotions in the control database = %d, want 2", n)
	}
	// The same compiled text, byte for byte, is in both data databases, and it is what the digest covers.
	var devText, prodText string
	if err := nonprod.data.Admin.QueryRow(ctx, `SELECT artifact FROM compiled_releases`).Scan(&devText); err != nil {
		t.Fatal(err)
	}
	if err := prod.data.Admin.QueryRow(ctx, `SELECT artifact FROM compiled_releases`).Scan(&prodText); err != nil {
		t.Fatal(err)
	}
	if devText != prodText || fleet.ReleaseDigest([]byte(devText)) != digest {
		t.Fatalf("the data databases hold different text, or text that does not hash to %s", digest)
	}

	// 7. The data plane starts runs without the control plane. Every control plane database
	// connection is closed, and admission still resolves each environment from its own database.
	s.Env.Control.Close()
	s.Env.Fleet.Close()
	s.Env.App.Close()
	for env, site := range map[string]*dataSite{"dev": nonprod, "stg": nonprod, "prod": prod} {
		got, err := site.reader.Admit(ctx, acct, agent, env)
		if err != nil || got.Digest != digest || got.Artifact != devText {
			t.Errorf("admission in %s with the control plane gone = %+v, %v", env, got, err)
		}
	}
	// And a fleet only ever serves its own environments.
	if _, err := prod.reader.Admit(ctx, acct, agent, "dev"); !errors.Is(err, releasestore.ErrNotActive) {
		t.Errorf("the prod data plane admitted a dev run: %v", err)
	}
	if _, err := nonprod.reader.Admit(ctx, acct, agent, "prod"); !errors.Is(err, releasestore.ErrNotActive) {
		t.Errorf("the nonprod data plane admitted a prod run: %v", err)
	}
}

// TestAnAgentIsCreatedThroughThePlatformAPIAndPromotedFromDevToProd runs the journey with the
// fleets in the test process: each has a real fleet agent and a real data database of its own.
//
// The environments are the fixed catalog dev, stg and prod. The control plane maps dev and stg to
// nonprod fleets and prod to prod fleets, so one nonprod fleet (serving dev and stg) and one prod
// fleet stand for them. Only the infrastructure under a fleet (the runtime pools) is faked.
func TestAnAgentIsCreatedThroughThePlatformAPIAndPromotedFromDevToProd(t *testing.T) {
	s := stack.New(t)
	api := s.ServeAPI(t, "")
	tn := s.NewTenant()
	nonprod := newDataSite(t, s, "nonprod", tn.Account)
	prod := newDataSite(t, s, "prod", tn.Account)
	j := &journey{
		s: s, tn: tn, api: api, nonprod: nonprod, prod: prod,
		until: func(t *testing.T, what string, cond func() bool) {
			t.Helper()
			converge(t, s, nonprod.site, prod.site)
			if !cond() {
				t.Fatalf("after the workers ran: %s did not happen", what)
			}
		},
		quiet: func(t *testing.T) { t.Helper(); converge(t, s, nonprod.site, prod.site) },
	}
	j.run(t)
}

// releasestoreReader returns an admission reader over the data database's application role.
func releasestoreReader(t *testing.T, data *platformtest.DataDB) (*releasestore.Reader, *releasestore.Writer) {
	t.Helper()
	r, err := releasestore.NewReader(data.App)
	if err != nil {
		t.Fatal(err)
	}
	w, err := releasestore.NewWriter(data.Writer)
	if err != nil {
		t.Fatal(err)
	}
	return r, w
}
