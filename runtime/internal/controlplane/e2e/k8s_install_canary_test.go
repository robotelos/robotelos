//go:build integration && k8sinstall

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

type installRollout struct {
	Generation string `json:"generation"`
	Status     struct {
		Phase            string `json:"phase"`
		Message          string `json:"message"`
		ObservedGen      string `json:"observedGeneration"`
		CurrentVersion   int    `json:"currentVersion"`
		CandidateVersion int    `json:"candidateVersion"`
		Split            struct {
			Percent int `json:"percent"`
		} `json:"split"`
		Observations []struct {
			Phase            string `json:"phase"`
			Message          string `json:"message"`
			CandidateDigest  string `json:"candidateDigest"`
			CandidatePercent int    `json:"candidatePercent"`
		} `json:"observations"`
	} `json:"status"`
}

// installReady waits until the rollout is Ready at its generation. Ready is required: a rollout that is merely
// not Degraded yet has not reached the fleet.
func installReady(s *installSession, path, what string) installRollout {
	s.t.Helper()
	var last installRollout
	deadline := time.Now().Add(120 * time.Second)
	for time.Now().Before(deadline) {
		last = installRollout{}
		s.must(http.MethodGet, path, nil, &last)
		if last.Status.Phase == "Ready" && last.Status.ObservedGen == last.Generation {
			return last
		}
		time.Sleep(3 * time.Second)
	}
	s.t.Fatalf("%s: not Ready on the fleet within 120 s: phase %q (observed generation %s of %s), message %q",
		what, last.Status.Phase, last.Status.ObservedGen, last.Generation, last.Status.Message)
	return last
}

// installDataSQL runs one statement in the data database of a fleet, the way its owner would.
func installDataSQL(t *testing.T, kubeContext, statement string) string {
	t.Helper()
	return installKubectl(t, kubeContext, "-n", installDataNS, "exec", "robotelos-conversation-db-0", "--",
		"psql", "-X", "-At", "-v", "ON_ERROR_STOP=1", "-U", "robotelos", "robotelos_data", "-c", statement)
}

// TestInstallCanaryIsReadyWithItsSplit takes the nonprod fleet through a canary: v1, v2 next to it at 20 percent,
// v2 promoted, and v1 again. The fleet must report each as Ready, with the split it applied, and its data database
// must hold the pointer that says so.
func TestInstallCanaryIsReadyWithItsSplit(t *testing.T) {
	ui := requireInstall(t)
	s := signIn(t, ui, "admin@robotelos.ai")
	var accounts struct {
		Accounts []struct {
			ID string `json:"id"`
		} `json:"accounts"`
	}
	s.must(http.MethodGet, "/api/v1/accounts", nil, &accounts)
	if len(accounts.Accounts) == 0 {
		t.Fatal("the signed-in user has no account")
	}
	account := accounts.Accounts[0].ID
	base := "/api/v1/accounts/" + url.PathEscape(account)
	suffix := strconv.FormatInt(time.Now().UnixNano(), 10)

	var model struct {
		ID string `json:"id"`
	}
	s.must(http.MethodPost, base+"/models", map[string]any{"spec": map[string]any{
		"name": "canary-" + suffix, "provider": "openai", "provider_model_id": "gpt-4.1", "auth_strategy": "api_key",
		"credential": "dev-placeholder-not-a-real-key",
	}}, &model)
	modelVersion := installSQL(t, fmt.Sprintf(`SELECT id FROM ai_model_versions WHERE ai_model_id = '%s' LIMIT 1`, model.ID))
	if modelVersion == "" {
		t.Fatal("the model has no version")
	}
	var created struct {
		Agent struct {
			ID string `json:"id"`
		} `json:"agent"`
	}
	s.must(http.MethodPost, base+"/agents", map[string]any{"name": "canary-" + suffix, "spec": map[string]any{"model_version_id": modelVersion}}, &created)
	agent := base + "/agents/" + created.Agent.ID
	s.must(http.MethodPost, agent+"/releases", map[string]any{"expected_revision": 0}, nil)
	rollout := agent + "/environments/dev/rollout"
	pointer := func() string {
		return installDataSQL(t, installControlContext, fmt.Sprintf(
			`SELECT state || ' ' || coalesce(candidate_percent::text, 'none') FROM serving_releases WHERE agent_id = '%s' AND environment = 'dev'`, created.Agent.ID))
	}

	s.must(http.MethodPut, rollout, map[string]any{"spec": map[string]any{"version": 1}}, nil)
	installReady(s, rollout, "v1")

	// A second release: a release is created only when the draft changed.
	var draft struct {
		Revision string `json:"revision"`
	}
	s.must(http.MethodGet, agent+"/draft", nil, &draft)
	s.must(http.MethodPut, agent+"/draft", map[string]any{
		"expected_revision": draft.Revision, "spec": map[string]any{"model_version_id": modelVersion, "temperature": 0.3},
	}, &draft)
	s.must(http.MethodPost, agent+"/releases", map[string]any{"expected_revision": draft.Revision}, nil)

	s.must(http.MethodPut, rollout, map[string]any{"spec": map[string]any{"version": 2, "strategy": map[string]any{
		"type": "canary", "steps": []map[string]any{{"percent": 20}},
	}}}, nil)
	canary := installReady(s, rollout, "canary of v2 at 20 percent")
	if st := canary.Status; st.CurrentVersion != 1 || st.CandidateVersion != 2 || st.Split.Percent != 20 || len(st.Observations) == 0 {
		t.Fatalf("canary status = %+v, want v1 stable, v2 candidate at 20 percent and an observation", st)
	}
	for _, o := range canary.Status.Observations {
		if o.CandidatePercent != 20 || o.CandidateDigest == "" {
			t.Fatalf("the fleet applied %+v, want the candidate at 20 percent", o)
		}
	}
	if got := pointer(); got != "ACTIVE 20" {
		t.Fatalf("the data database's pointer = %q, want ACTIVE 20", got)
	}

	s.must(http.MethodPost, rollout+":advance", map[string]any{}, nil)
	promoted := installReady(s, rollout, "v2 stable")
	if st := promoted.Status; st.CurrentVersion != 2 || st.CandidateVersion != 0 {
		t.Fatalf("after the advance status = %+v, want v2 stable and no candidate", st)
	}
	if got := pointer(); got != "ACTIVE none" {
		t.Fatalf("the data database's pointer = %q, want ACTIVE none", got)
	}

	s.must(http.MethodPut, rollout, map[string]any{"spec": map[string]any{"version": 1}}, nil)
	back := installReady(s, rollout, "rollback to v1")
	if st := back.Status; st.CurrentVersion != 1 || st.CandidateVersion != 0 {
		t.Fatalf("after the rollback status = %+v, want v1 stable and no candidate", st)
	}
}

// TestInstallBothFleetsPublishIntoADataDatabase covers the prod fleet without passing the promotion gate (a prod
// rollout needs an evaluation in dev and a second person's approval): what a canary needs of a fleet is that its
// agent activates releases in a data database, with a login that row level security binds.
func TestInstallBothFleetsPublishIntoADataDatabase(t *testing.T) {
	requireInstall(t)
	for _, kubeContext := range []string{installControlContext, installProdContext} {
		env := installKubectl(t, kubeContext, "-n", installDataNS, "get", "deploy", "robotelos-fleet-agent", "-o",
			"jsonpath={.spec.template.spec.containers[0].env[*].name}")
		if !strings.Contains(env, "ROBOTELOS_FLEET_DATA_DATABASE_URL_FILE") || strings.Contains(env, "ROBOTELOS_FLEET_RELEASE_DIR") {
			t.Fatalf("%s: the fleet agent does not publish into a data database: %s", kubeContext, env)
		}
		installKubectl(t, kubeContext, "-n", installDataNS, "rollout", "status", "deploy/robotelos-fleet-agent", "--timeout=60s")
		if got := installDataSQL(t, kubeContext, `SELECT rolsuper OR rolbypassrls FROM pg_roles WHERE rolname = 'robotelos_release_writer_login'`); got != "f" {
			t.Errorf("%s: the release writer login is superuser or bypasses row level security, or is missing: %q", kubeContext, got)
		}
		if got := installDataSQL(t, kubeContext, `SELECT to_regclass('serving_releases') IS NOT NULL`); got != "t" {
			t.Errorf("%s: the data database has no release store: %q", kubeContext, got)
		}
	}
}
