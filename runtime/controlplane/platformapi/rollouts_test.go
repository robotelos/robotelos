//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi_test

import (
	"net/http"
	"strconv"
	"testing"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

// publishedAgent creates an agent and publishes version 1 through the API.
func (a *api) publishedAgent(t *testing.T, name string) (agentID, digest string) {
	t.Helper()
	dev, acct := a.tn.Developer.UserID, a.tn.Account.ID
	created, err := a.agents.CreateAgent(as(dev), &controlplanev1.CreateAgentRequest{AccountId: acct, Name: name, Spec: a.spec()})
	if err != nil {
		t.Fatalf("CreateAgent: %v", err)
	}
	v, err := a.agents.CreateAgentRelease(as(dev), &controlplanev1.CreateAgentReleaseRequest{AccountId: acct, AgentId: created.GetAgent().GetId(), ExpectedRevision: created.GetDraft().GetRevision()})
	if err != nil {
		t.Fatalf("CreateAgentRelease: %v", err)
	}
	return created.GetAgent().GetId(), v.GetDigest()
}

func TestAnAgentRolloutIsAppliedReadAndListedOverTheAPI(t *testing.T) {
	a := newAPI(t)
	dev, acct := a.tn.Developer.UserID, a.tn.Account.ID
	agent, digest := a.publishedAgent(t, "support")

	r, err := a.rollouts.ApplyAgentRollout(as(dev), &controlplanev1.ApplyAgentRolloutRequest{
		AccountId: acct, AgentId: agent, Environment: "dev", Spec: &controlplanev1.AgentRolloutSpec{Version: ptr(int32(1))}, ExpectedGeneration: ptr(int64(0)),
	})
	if err != nil || r.GetGeneration() != 1 || r.GetSpec().Version == nil || r.GetSpec().GetVersion() != 1 || r.GetStatus().GetDigest() != digest || r.GetStatus().GetPhase() != "Accepted" {
		t.Fatalf("ApplyAgentRollout = %+v, %v", r, err)
	}
	again, err := a.rollouts.ApplyAgentRollout(as(dev), &controlplanev1.ApplyAgentRolloutRequest{AccountId: acct, AgentId: agent, Environment: "dev", Spec: &controlplanev1.AgentRolloutSpec{Version: ptr(int32(1))}})
	if err != nil || again.GetGeneration() != 1 {
		t.Fatalf("a repeated apply = %+v, %v; want the same generation", again, err)
	}
	got, err := a.rollouts.GetAgentRollout(as(a.tn.Reporter.UserID), &controlplanev1.GetAgentRolloutRequest{AccountId: acct, AgentId: agent, Environment: "dev"})
	if err != nil || got.GetGeneration() != 1 || got.GetStatus().GetCurrentVersion() != 1 {
		t.Fatalf("GetAgentRollout = %+v, %v", got, err)
	}
	revs, err := a.rollouts.ListAgentRolloutRevisions(as(dev), &controlplanev1.ListAgentRolloutRevisionsRequest{AccountId: acct, AgentId: agent, Environment: "dev"})
	if err != nil || len(revs.GetRevisions()) != 1 || revs.GetRevisions()[0].GetGeneration() != 1 {
		t.Fatalf("ListAgentRolloutRevisions = %+v, %v", revs, err)
	}
}

func TestAnAgentRolloutMapsItsRefusalsToStatusCodes(t *testing.T) {
	a := newAPI(t)
	dev, acct := a.tn.Developer.UserID, a.tn.Account.ID
	agent, _ := a.publishedAgent(t, "support")
	apply := func(user, env string, version *int32, expected *int64) error {
		_, err := a.rollouts.ApplyAgentRollout(as(user), &controlplanev1.ApplyAgentRolloutRequest{
			AccountId: acct, AgentId: agent, Environment: env, Spec: &controlplanev1.AgentRolloutSpec{Version: version}, ExpectedGeneration: expected,
		})
		return err
	}
	revokeBySpec := func(user, env string, version int32) error {
		_, err := a.rollouts.ApplyAgentRollout(as(user), &controlplanev1.ApplyAgentRolloutRequest{
			AccountId: acct, AgentId: agent, Environment: env, Spec: &controlplanev1.AgentRolloutSpec{Version: ptr(version), Revoked: true},
		})
		return err
	}
	revokeByVerb := func(user, env, agentID string, expected *int64) error {
		_, err := a.rollouts.RevokeAgentRollout(as(user), &controlplanev1.RevokeAgentRolloutRequest{AccountId: acct, AgentId: agentID, Environment: env, ExpectedGeneration: expected})
		return err
	}
	if err := apply(dev, "dev", ptr(int32(1)), ptr(int64(0))); err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		err  error
		want codes.Code
	}{
		"a stale generation":       {apply(dev, "dev", ptr(int32(1)), ptr(int64(7))), codes.Aborted},
		"production directly":      {apply(a.tn.Owner.UserID, "prod", ptr(int32(1)), nil), codes.FailedPrecondition},
		"a version that is none":   {apply(dev, "dev", ptr(int32(9)), nil), codes.NotFound},
		"an unknown environment":   {apply(dev, "beta", ptr(int32(1)), nil), codes.InvalidArgument},
		"a reporter writing":       {apply(a.tn.Reporter.UserID, "dev", ptr(int32(1)), nil), codes.PermissionDenied},
		"no version":               {apply(dev, "dev", nil, nil), codes.InvalidArgument},
		"a developer stopping it":  {revokeBySpec(dev, "dev", 1), codes.PermissionDenied},
		"a developer revoking it":  {revokeByVerb(dev, "dev", agent, nil), codes.PermissionDenied},
		"revoking another version": {revokeBySpec(a.tn.Maintainer.UserID, "dev", 2), codes.FailedPrecondition},
		"revoking with a strategy": {func() error {
			_, err := a.rollouts.ApplyAgentRollout(as(a.tn.Maintainer.UserID), &controlplanev1.ApplyAgentRolloutRequest{
				AccountId: acct, AgentId: agent, Environment: "dev",
				Spec: &controlplanev1.AgentRolloutSpec{Version: ptr(int32(1)), Revoked: true, Strategy: &controlplanev1.RolloutStrategy{Type: "canary", Steps: []*controlplanev1.CanaryStep{{Percent: 5}}}},
			})
			return err
		}(), codes.InvalidArgument},
		"revoking on a stale generation":     {revokeByVerb(a.tn.Maintainer.UserID, "dev", agent, ptr(int64(7))), codes.Aborted},
		"revoking in a disabled environment": {revokeByVerb(a.tn.Maintainer.UserID, "stg", agent, nil), codes.FailedPrecondition},
		"revoking an agent that is none":     {revokeByVerb(a.tn.Maintainer.UserID, "dev", "nope", nil), codes.NotFound},
		"revoking what never began":          {revokeByVerb(a.tn.Maintainer.UserID, "dev", func() string { id, _ := a.publishedAgent(t, "other"); return id }(), nil), codes.NotFound},
		"a stranger":                         {apply(a.s.NewTenant().Owner.UserID, "dev", ptr(int32(1)), nil), codes.PermissionDenied},
		"a rollout that never began": {func() error {
			_, err := a.rollouts.GetAgentRollout(as(dev), &controlplanev1.GetAgentRolloutRequest{AccountId: acct, AgentId: agent, Environment: "stg"})
			return err
		}(), codes.NotFound},
	}
	for name, c := range cases {
		if got := code(c.err); got != c.want {
			t.Errorf("%s: code = %v (%v), want %v", name, got, c.err, c.want)
		}
	}
	// Stopping it needs a maintainer, and the spec keeps the version and says revoked.
	r, err := a.rollouts.ApplyAgentRollout(as(a.tn.Maintainer.UserID), &controlplanev1.ApplyAgentRolloutRequest{AccountId: acct, AgentId: agent, Environment: "dev", Spec: &controlplanev1.AgentRolloutSpec{Version: ptr(int32(1)), Revoked: true}})
	if err != nil || r.GetSpec().GetVersion() != 1 || !r.GetSpec().GetRevoked() || r.GetStatus().GetState() != "REVOKED" || r.GetGeneration() != 2 {
		t.Fatalf("stopping the rollout = %+v, %v", r, err)
	}
}

func TestAnAgentRolloutIsServedOverREST(t *testing.T) {
	a := newAPI(t)
	dev, acct := a.tn.Developer.UserID, a.tn.Account.ID
	agent, _ := a.publishedAgent(t, "support")
	path := "/api/v1/accounts/" + acct + "/agents/" + agent + "/environments/dev/rollout"

	status, out := a.rest(t, http.MethodPut, path, dev, map[string]any{"spec": map[string]any{"version": 1}, "expectedGeneration": "0"})
	if status != http.StatusOK || out["generation"] != "1" {
		t.Fatalf("PUT rollout = %d %v", status, out)
	}
	status, out = a.rest(t, http.MethodGet, path, dev, nil)
	if status != http.StatusOK || out["spec"].(map[string]any)["version"] != float64(1) {
		t.Fatalf("GET rollout = %d %v", status, out)
	}
	status, out = a.rest(t, http.MethodGet, path+"/revisions", dev, nil)
	if status != http.StatusOK || len(out["revisions"].([]any)) != 1 {
		t.Fatalf("GET revisions = %d %v", status, out)
	}
	status, _ = a.rest(t, http.MethodPut, "/api/v1/accounts/"+acct+"/agents/"+agent+"/environments/prod/rollout", dev, map[string]any{"spec": map[string]any{"version": 1}})
	if status != http.StatusBadRequest && status != http.StatusPreconditionFailed {
		t.Fatalf("a direct prod rollout = %d, want a precondition failure", status)
	}
}

func TestApplyingAProductionRolloutOverTheAPIRequestsAPromotion(t *testing.T) {
	a := newAPI(t)
	dev, maint, acct := a.tn.Developer.UserID, a.tn.Maintainer.UserID, a.tn.Account.ID
	agent, digest := a.publishedAgent(t, "support")
	apply := func(user, env string) (*controlplanev1.AgentRollout, error) {
		return a.rollouts.ApplyAgentRollout(as(user), &controlplanev1.ApplyAgentRolloutRequest{AccountId: acct, AgentId: agent, Environment: env, Spec: &controlplanev1.AgentRolloutSpec{Version: ptr(int32(1))}})
	}
	if _, err := apply(dev, "dev"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.deploys.RecordEvaluation(as(dev), &controlplanev1.RecordEvaluationRequest{AccountId: acct, AgentId: agent, Environment: "dev", Version: 1, Name: "smoke", Passed: true}); err != nil {
		t.Fatal(err)
	}
	r, err := apply(dev, "prod")
	if err != nil || r.GetGeneration() != 0 || r.GetStatus().GetPendingPromotion() == "" {
		t.Fatalf("a production apply = %+v, %v; want generation 0 and a pending promotion", r, err)
	}
	if _, err := a.promos.ApprovePromotion(as(maint), &controlplanev1.DecidePromotionRequest{AccountId: acct, PromotionId: r.GetStatus().GetPendingPromotion()}); err != nil {
		t.Fatal(err)
	}
	got, err := a.rollouts.GetAgentRollout(as(dev), &controlplanev1.GetAgentRolloutRequest{AccountId: acct, AgentId: agent, Environment: "prod"})
	if err != nil || got.GetGeneration() != 1 || got.GetStatus().GetDigest() != digest || got.GetStatus().GetPendingPromotion() != "" {
		t.Fatalf("production after approval = %+v, %v", got, err)
	}
}

func TestACallerCanAskWhatTheyMayDoOverTheAPI(t *testing.T) {
	a := newAPI(t)
	acct := a.tn.Account.ID
	perms := controlplanev1.NewPermissionsClient(a.conn)

	dev, err := perms.ListPermissions(as(a.tn.Developer.UserID), &controlplanev1.ListPermissionsRequest{AccountId: acct})
	if err != nil || dev.GetRole() != "developer" {
		t.Fatalf("a developer = %+v, %v", dev, err)
	}
	has := func(list []string, p string) bool {
		for _, x := range list {
			if x == p {
				return true
			}
		}
		return false
	}
	if !has(dev.GetPermissions(), "agents.deploy") || has(dev.GetPermissions(), "promotions.review") {
		t.Fatalf("a developer's permissions = %v", dev.GetPermissions())
	}
	mnt, _ := perms.ListPermissions(as(a.tn.Maintainer.UserID), &controlplanev1.ListPermissionsRequest{AccountId: acct})
	if !has(mnt.GetPermissions(), "promotions.review") {
		t.Fatalf("a maintainer cannot review promotions: %v", mnt.GetPermissions())
	}
	if _, err := perms.ListPermissions(as(a.s.NewTenant().Owner.UserID), &controlplanev1.ListPermissionsRequest{AccountId: acct}); code(err) != codes.PermissionDenied {
		t.Fatalf("a non-member asking = %v, want PERMISSION_DENIED", err)
	}
	status, out := a.rest(t, http.MethodGet, "/api/v1/accounts/"+acct+"/permissions", a.tn.Developer.UserID, nil)
	if status != http.StatusOK || out["role"] != "developer" {
		t.Fatalf("GET permissions = %d %v", status, out)
	}
}

func TestADraftIsTestedAsAPreviewOnDevAndNeverGoesFurtherOverTheAPI(t *testing.T) {
	a := newAPI(t)
	dev, acct := a.tn.Developer.UserID, a.tn.Account.ID
	created, err := a.agents.CreateAgent(as(dev), &controlplanev1.CreateAgentRequest{AccountId: acct, Name: "support", Spec: a.spec()})
	if err != nil {
		t.Fatal(err)
	}
	agent := created.GetAgent().GetId()
	v, err := a.agents.CreateAgentRelease(as(dev), &controlplanev1.CreateAgentReleaseRequest{AccountId: acct, AgentId: agent, ExpectedRevision: created.GetDraft().GetRevision(), Preview: true})
	if err != nil || v.GetStatus() != "preview" || v.GetNumber() != 1 {
		t.Fatalf("a preview = %+v, %v", v, err)
	}
	apply := func(env string) error {
		_, err := a.rollouts.ApplyAgentRollout(as(dev), &controlplanev1.ApplyAgentRolloutRequest{AccountId: acct, AgentId: agent, Environment: env, Spec: &controlplanev1.AgentRolloutSpec{Version: ptr(int32(1))}})
		return err
	}
	if err := apply("dev"); err != nil {
		t.Fatalf("a preview in dev: %v", err)
	}
	for _, env := range []string{"stg", "prod"} {
		if err := apply(env); err == nil {
			t.Errorf("a preview was applied to %s", env)
		} else if c := code(err); c != codes.FailedPrecondition {
			t.Errorf("%s: code = %v (%v), want FAILED_PRECONDITION", env, c, err)
		}
	}
	list, err := a.agents.ListAgentReleases(as(dev), &controlplanev1.ListAgentReleasesRequest{AccountId: acct, AgentId: agent})
	if err != nil || len(list.GetReleases()) != 1 || list.GetReleases()[0].GetStatus() != "preview" {
		t.Fatalf("versions = %+v, %v", list, err)
	}
}

func TestThePromotionPolicyOfAnEnvironmentIsReadAndChangedOverTheAPI(t *testing.T) {
	a := newAPI(t)
	acct := a.tn.Account.ID
	envs, err := a.deploys.ListEnvironments(as(a.tn.Reporter.UserID), &controlplanev1.ListEnvironmentsRequest{AccountId: acct})
	if err != nil {
		t.Fatal(err)
	}
	var prod *controlplanev1.Environment
	for _, e := range envs.GetEnvironments() {
		if e.GetName() == "prod" {
			prod = e
		}
	}
	if prod == nil || !prod.GetPromotionRequiresApproval() || prod.GetPromotionMinApprovals() != 1 || len(prod.GetPromotionApproverRoles()) != 2 {
		t.Fatalf("prod = %+v", prod)
	}
	policy := &controlplanev1.PromotionPolicy{RequireEvaluation: true, RequireApproval: true, ApproverRoles: []string{"owner"}, MinApprovals: 2}
	if _, err := a.deploys.SetPromotionPolicy(as(a.tn.Developer.UserID), &controlplanev1.SetPromotionPolicyRequest{AccountId: acct, Environment: "prod", Policy: policy, Force: true}); code(err) != codes.PermissionDenied {
		t.Fatalf("a developer changing the policy = %v, want PERMISSION_DENIED", err)
	}
	got, err := a.deploys.SetPromotionPolicy(as(a.tn.Maintainer.UserID), &controlplanev1.SetPromotionPolicyRequest{AccountId: acct, Environment: "prod", Policy: policy, Force: true})
	if err != nil || got.GetPromotionMinApprovals() != 2 || len(got.GetPromotionApproverRoles()) != 1 {
		t.Fatalf("the changed environment = %+v, %v", got, err)
	}
	policy.MinApprovals = 9
	if _, err := a.deploys.SetPromotionPolicy(as(a.tn.Maintainer.UserID), &controlplanev1.SetPromotionPolicyRequest{AccountId: acct, Environment: "prod", Policy: policy, Force: true}); code(err) != codes.InvalidArgument {
		t.Fatalf("nine approvals = %v, want INVALID_ARGUMENT", err)
	}
}

func TestTheAuditTrailIsReadAndFilteredOverTheAPI(t *testing.T) {
	a := newAPI(t)
	dev, maint, acct := a.tn.Developer.UserID, a.tn.Maintainer.UserID, a.tn.Account.ID
	agent, _ := a.publishedAgent(t, "support")
	if _, err := a.rollouts.ApplyAgentRollout(as(dev), &controlplanev1.ApplyAgentRolloutRequest{AccountId: acct, AgentId: agent, Environment: "dev", Spec: &controlplanev1.AgentRolloutSpec{Version: ptr(int32(1))}}); err != nil {
		t.Fatal(err)
	}
	auditClient := controlplanev1.NewAuditClient(a.conn)
	if _, err := auditClient.ListAuditEvents(as(dev), &controlplanev1.ListAuditEventsRequest{AccountId: acct}); code(err) != codes.PermissionDenied {
		t.Fatalf("a developer reading the trail = %v, want PERMISSION_DENIED", err)
	}
	all, err := auditClient.ListAuditEvents(as(maint), &controlplanev1.ListAuditEventsRequest{AccountId: acct, AgentId: agent})
	if err != nil || len(all.GetEvents()) < 3 {
		t.Fatalf("the agent's trail = %+v, %v; want its creation, its version and its rollout", all, err)
	}
	first := all.GetEvents()[0]
	if first.GetAction() != "deployment.deploy" || first.GetActorUserId() != dev || first.GetResourceId() != agent || first.GetCreateTime() == nil {
		t.Fatalf("the newest entry = %+v", first)
	}
	page, err := auditClient.ListAuditEvents(as(maint), &controlplanev1.ListAuditEventsRequest{AccountId: acct, AgentId: agent, PageSize: 1})
	if err != nil || len(page.GetEvents()) != 1 || page.GetNextPageToken() == "" {
		t.Fatalf("a page of one = %+v, %v", page, err)
	}
	next, err := auditClient.ListAuditEvents(as(maint), &controlplanev1.ListAuditEventsRequest{AccountId: acct, AgentId: agent, PageSize: 1, PageToken: page.GetNextPageToken()})
	if err != nil || len(next.GetEvents()) != 1 || next.GetEvents()[0].GetId() >= page.GetEvents()[0].GetId() {
		t.Fatalf("the next page = %+v, %v", next, err)
	}
	if _, err := auditClient.ListAuditEvents(as(maint), &controlplanev1.ListAuditEventsRequest{AccountId: acct, PageToken: "not-a-number"}); code(err) != codes.InvalidArgument {
		t.Fatalf("a bad page token = %v, want INVALID_ARGUMENT", err)
	}
	status, out := a.rest(t, http.MethodGet, "/api/v1/accounts/"+acct+"/audit-events?agentId="+agent+"&action=deployment.", maint, nil)
	if status != http.StatusOK || len(out["events"].([]any)) == 0 {
		t.Fatalf("GET audit-events = %d %v", status, out)
	}
}

func TestAnEnvironmentChangeOverTheAPINamesTheVersionItWasBuiltOnOrForces(t *testing.T) {
	a := newAPI(t)
	acct, maint := a.tn.Account.ID, a.tn.Maintainer.UserID
	envs, err := a.deploys.ListEnvironments(as(maint), &controlplanev1.ListEnvironmentsRequest{AccountId: acct})
	if err != nil {
		t.Fatal(err)
	}
	var prod *controlplanev1.Environment
	for _, e := range envs.GetEnvironments() {
		if e.GetName() == "prod" {
			prod = e
		}
	}
	if prod == nil || prod.GetVersion() < 1 {
		t.Fatalf("prod = %+v (the environment must carry the version to build a change on)", prod)
	}
	policy := &controlplanev1.PromotionPolicy{RequireApproval: true, ApproverRoles: []string{"owner"}, MinApprovals: 2}
	if _, err := a.deploys.SetPromotionPolicy(as(maint), &controlplanev1.SetPromotionPolicyRequest{AccountId: acct, Environment: "prod", Policy: policy}); code(err) != codes.InvalidArgument {
		t.Fatalf("a change that names no version and does not force = %v, want INVALID_ARGUMENT", err)
	}
	v := prod.GetVersion()
	changed, err := a.deploys.SetPromotionPolicy(as(maint), &controlplanev1.SetPromotionPolicyRequest{AccountId: acct, Environment: "prod", Policy: policy, ExpectedVersion: &v})
	if err != nil || changed.GetVersion() != v+1 {
		t.Fatalf("a change built on the current version = %+v, %v", changed, err)
	}
	policy.MinApprovals = 3
	_, err = a.deploys.SetPromotionPolicy(as(maint), &controlplanev1.SetPromotionPolicyRequest{AccountId: acct, Environment: "prod", Policy: policy, ExpectedVersion: &v})
	st := status.Convert(err)
	if st.Code() != codes.Aborted {
		t.Fatalf("a stale change = %v, want ABORTED", err)
	}
	found := false
	for _, d := range st.Details() {
		if info, ok := d.(*errdetails.ErrorInfo); ok && info.GetReason() == "VERSION_CONFLICT" && info.GetMetadata()["current_version"] == strconv.Itoa(int(v+1)) {
			found = true
		}
	}
	if !found {
		t.Fatalf("no VERSION_CONFLICT with the current version in the details: %v", st.Details())
	}
	if forced, err := a.deploys.SetPromotionPolicy(as(maint), &controlplanev1.SetPromotionPolicyRequest{AccountId: acct, Environment: "prod", Policy: policy, Force: true}); err != nil || forced.GetPromotionMinApprovals() != 3 {
		t.Fatalf("a forced change = %+v, %v", forced, err)
	}
}

func TestRevokingARolloutOverTheAPIKeepsTheVersionAndReadsBackAsRevoked(t *testing.T) {
	a := newAPI(t)
	dev, maint, acct := a.tn.Developer.UserID, a.tn.Maintainer.UserID, a.tn.Account.ID
	agent, _ := a.publishedAgent(t, "support")
	path := "/api/v1/accounts/" + acct + "/agents/" + agent + "/environments/dev/rollout"
	if _, err := a.rollouts.ApplyAgentRollout(as(dev), &controlplanev1.ApplyAgentRolloutRequest{AccountId: acct, AgentId: agent, Environment: "dev", Spec: &controlplanev1.AgentRolloutSpec{Version: ptr(int32(1))}}); err != nil {
		t.Fatal(err)
	}

	r, err := a.rollouts.RevokeAgentRollout(as(maint), &controlplanev1.RevokeAgentRolloutRequest{AccountId: acct, AgentId: agent, Environment: "dev", ExpectedGeneration: ptr(int64(1))})
	if err != nil || r.GetGeneration() != 2 || r.GetStatus().GetState() != "REVOKED" || r.GetSpec().GetVersion() != 1 || !r.GetSpec().GetRevoked() {
		t.Fatalf("RevokeAgentRollout = %+v, %v", r, err)
	}
	// What is read back applies again without a change.
	got, err := a.rollouts.GetAgentRollout(as(dev), &controlplanev1.GetAgentRolloutRequest{AccountId: acct, AgentId: agent, Environment: "dev"})
	if err != nil || !got.GetSpec().GetRevoked() || got.GetSpec().GetVersion() != 1 {
		t.Fatalf("GetAgentRollout = %+v, %v", got, err)
	}
	again, err := a.rollouts.ApplyAgentRollout(as(maint), &controlplanev1.ApplyAgentRolloutRequest{AccountId: acct, AgentId: agent, Environment: "dev", Spec: got.GetSpec()})
	if err != nil || again.GetGeneration() != 2 {
		t.Fatalf("applying the read-back = %+v, %v; want generation 2", again, err)
	}

	// Over REST: the new route exists and the old one is gone.
	status, out := a.rest(t, http.MethodPost, path+":revoke", maint, map[string]any{"expectedGeneration": "2"})
	if status != http.StatusOK || out["generation"] != "2" || out["spec"].(map[string]any)["revoked"] != true {
		t.Fatalf("POST rollout:revoke = %d %v", status, out)
	}
	status, _ = a.rest(t, http.MethodPost, "/api/v1/accounts/"+acct+"/agents/"+agent+"/environments/dev:revoke", maint, map[string]any{})
	if status != http.StatusNotFound && status != http.StatusMethodNotAllowed {
		t.Fatalf("POST environments/dev:revoke = %d, want the old route to be gone", status)
	}
}

// The connections of a rollout go through the API: a read-back holds what the generation pins, naming another binding
// version writes one generation of the same release, and the refusals keep their codes.
func TestAgentRolloutConnectionsGoThroughTheAPI(t *testing.T) {
	a := newAPI(t)
	dev, acct := a.tn.Developer.UserID, a.tn.Account.ID
	agent, digest := a.publishedAgent(t, "rebind")
	first, err := a.rollouts.ApplyAgentRollout(as(dev), &controlplanev1.ApplyAgentRolloutRequest{AccountId: acct, AgentId: agent, Environment: "dev", Spec: &controlplanev1.AgentRolloutSpec{Version: ptr(int32(1))}})
	if err != nil {
		t.Fatal(err)
	}
	conns := first.GetSpec().GetConnections()
	if len(conns) != 1 || conns[0].GetServer() == "" || conns[0].GetBindingVersion() < 1 || conns[0].GetScope() == "" {
		t.Fatalf("the read-back connections = %+v", conns)
	}
	pinned := conns[0]
	bindingID := platformtest.Value[string](a.s.Env, `SELECT b.id::text FROM mcp_server_bindings b JOIN mcp_server_binding_versions bv ON bv.binding_id = b.id
		WHERE b.server_id = $1 AND bv.version = $2`, a.tn.Deps.ServerID, pinned.GetBindingVersion())
	next := pinned.GetBindingVersion() + 1
	a.s.Env.Exec(`INSERT INTO mcp_server_binding_versions (account_id, binding_id, version, url, secret_ref) VALUES ($1, $2, $3, 'https://next.example.test/mcp', $4)`,
		acct, bindingID, next, "secret://mcp-bindings/"+bindingID)

	apply := func(c *controlplanev1.RolloutConnection) (*controlplanev1.AgentRollout, error) {
		return a.rollouts.ApplyAgentRollout(as(dev), &controlplanev1.ApplyAgentRolloutRequest{
			AccountId: acct, AgentId: agent, Environment: "dev",
			Spec: &controlplanev1.AgentRolloutSpec{Version: ptr(int32(1)), Connections: []*controlplanev1.RolloutConnection{c}},
		})
	}
	r, err := apply(&controlplanev1.RolloutConnection{Server: pinned.GetServer(), BindingVersion: next, Scope: pinned.GetScope()})
	if err != nil || r.GetGeneration() != 2 || r.GetStatus().GetDigest() != digest || r.GetSpec().GetConnections()[0].GetBindingVersion() != next {
		t.Fatalf("a rebind over the API = %+v, %v", r, err)
	}
	if _, err := apply(&controlplanev1.RolloutConnection{Server: pinned.GetServer(), BindingVersion: 99, Scope: pinned.GetScope()}); code(err) != codes.FailedPrecondition {
		t.Fatalf("a missing binding version = %v, want FailedPrecondition", err)
	}
	if _, err := apply(&controlplanev1.RolloutConnection{Server: pinned.GetServer(), BindingVersion: next, Scope: "sideways"}); code(err) != codes.InvalidArgument {
		t.Fatalf("an unknown scope = %v, want InvalidArgument", err)
	}
}
