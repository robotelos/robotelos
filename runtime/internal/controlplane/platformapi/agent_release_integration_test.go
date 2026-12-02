//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi_test

import (
	"net/http"
	"testing"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// One message describes an agent release. Its id is the one every other resource names it by, its route is
// .../releases, and only the read of a single release carries the compiled artifact.
func TestAnAgentReleaseHasOneIDAndCarriesItsArtifactOnlyWhenReadAlone(t *testing.T) {
	a := newAPI(t)
	acct, dev := a.tn.Account.ID, a.tn.Developer.UserID
	base := "/api/v1/accounts/" + acct + "/agents"

	code, out := a.rest(t, http.MethodPost, base, dev, map[string]any{"name": "support", "spec": map[string]any{
		"modelVersionId": a.tn.Deps.ModelVersionID, "promptVersionId": a.tn.Deps.PromptVersionID,
	}})
	if code != http.StatusOK {
		t.Fatalf("POST agents = %d %v", code, out)
	}
	agent := out["agent"].(map[string]any)["id"].(string)
	revision := out["draft"].(map[string]any)["revision"]
	noArtifact := func(release map[string]any) bool { return release["artifact"] == nil || release["artifact"] == "" }

	code, created := a.rest(t, http.MethodPost, base+"/"+agent+"/releases", dev, map[string]any{"expectedRevision": revision})
	if code != http.StatusOK || created["number"] != float64(1) {
		t.Fatalf("POST releases = %d %v", code, created)
	}
	id, _ := created["id"].(string)
	if id == "" || !noArtifact(created) {
		t.Fatalf("a created release = %v, want an id and no artifact", created)
	}
	for _, gone := range []string{"releaseId", "schemaVersion", "version"} {
		if _, has := created[gone]; has {
			t.Errorf("a release still has %q: %v", gone, created)
		}
	}

	code, list := a.rest(t, http.MethodGet, base+"/"+agent+"/releases", dev, nil)
	items, _ := list["releases"].([]any)
	if code != http.StatusOK || len(items) != 1 {
		t.Fatalf("GET releases = %d %v", code, list)
	}
	if first := items[0].(map[string]any); first["id"] != id || !noArtifact(first) {
		t.Errorf("a listed release = %v, want id %s and no artifact", first, id)
	}
	code, single := a.rest(t, http.MethodGet, base+"/"+agent+"/releases/1", dev, nil)
	if code != http.StatusOK || single["id"] != id || noArtifact(single) {
		t.Fatalf("GET releases/1 = %d %v, want id %s and the artifact", code, single, id)
	}
	code, got := a.rest(t, http.MethodGet, base+"/"+agent, dev, nil)
	if code != http.StatusOK || got["currentReleaseId"] != id {
		t.Errorf("GET agent = %d %v, want currentReleaseId %s", code, got, id)
	}

	code, dep := a.rest(t, http.MethodPost, base+"/"+agent+"/environments/dev/deployments", dev, map[string]any{"version": 1})
	if code != http.StatusOK || dep["releaseId"] != id {
		t.Errorf("deploy = %d %v, want releaseId %s", code, dep, id)
	}
	code, history := a.rest(t, http.MethodGet, base+"/"+agent+"/environments/dev/rollout/revisions", dev, nil)
	if revisions, _ := history["revisions"].([]any); code != http.StatusOK || len(revisions) != 1 || revisions[0].(map[string]any)["releaseId"] != id {
		t.Errorf("revisions = %d %v, want releaseId %s", code, history, id)
	}

	// A promotion names the release by the same id when it is requested, approved and read.
	if _, err := a.deploys.RecordEvaluation(as(dev), &controlplanev1.RecordEvaluationRequest{AccountId: acct, AgentId: agent, Environment: "dev", Version: 1, Name: "smoke", Passed: true}); err != nil {
		t.Fatal(err)
	}
	promotions := "/api/v1/accounts/" + acct + "/promotions"
	code, requested := a.rest(t, http.MethodPost, promotions, dev, map[string]any{"agentId": agent, "version": 1, "fromEnvironment": "dev", "toEnvironment": "prod"})
	if code != http.StatusOK || requested["releaseId"] != id || requested["state"] != "awaiting_approval" {
		t.Fatalf("POST promotions = %d %v, want releaseId %s awaiting approval", code, requested, id)
	}
	promotion, _ := requested["id"].(string)

	// Another account reaches it neither through this account's path nor through its own.
	other := a.s.NewTenant()
	for path, want := range map[string]int{promotions: http.StatusForbidden, "/api/v1/accounts/" + other.Account.ID + "/promotions": http.StatusNotFound} {
		if code, out := a.rest(t, http.MethodGet, path+"/"+promotion, other.Owner.UserID, nil); code != want || out["releaseId"] != nil {
			t.Errorf("another account reads %s = %d %v, want %d", path, code, out, want)
		}
		if code, out := a.rest(t, http.MethodPost, path+"/"+promotion+":approve", other.Owner.UserID, map[string]any{}); code != want || out["releaseId"] != nil {
			t.Errorf("another account approves at %s = %d %v, want %d", path, code, out, want)
		}
	}

	code, approved := a.rest(t, http.MethodPost, promotions+"/"+promotion+":approve", a.tn.Maintainer.UserID, map[string]any{"comment": "ok"})
	if code != http.StatusOK || approved["releaseId"] != id || approved["state"] != "applying" {
		t.Errorf("approve = %d %v, want releaseId %s applying", code, approved, id)
	}
	code, read := a.rest(t, http.MethodGet, promotions+"/"+promotion, dev, nil)
	if code != http.StatusOK || read["releaseId"] != id {
		t.Errorf("GET promotion = %d %v, want releaseId %s", code, read, id)
	}
}
