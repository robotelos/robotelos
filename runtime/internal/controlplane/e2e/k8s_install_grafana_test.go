// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration && k8sinstall

package e2e_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// grafanaGet sends a GET to the installation's Grafana, as admin when a password is given, and decodes a 200.
func grafanaGet(t *testing.T, path, password string, into any) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, envOr("ROBOTELOS_INSTALL_GRAFANA", "http://127.0.0.1:3330")+path, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	if password != "" {
		req.SetBasicAuth("admin", password)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusOK && into != nil {
		if err := json.NewDecoder(resp.Body).Decode(into); err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
	}
	return resp.StatusCode
}

func grafanaPassword(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot(t), ".k8s-install", "grafana-admin.credential"))
	if err != nil {
		t.Fatalf("the install script writes Grafana's password to .k8s-install: %v", err)
	}
	return strings.TrimSpace(string(b))
}

// TestInstallGrafanaShowsTheInstallation checks that Grafana asks for credentials, holds Robotelos's dashboards and
// alert rules, and receives metrics of the control plane and of the gateway.
func TestInstallGrafanaShowsTheInstallation(t *testing.T) {
	requireInstall(t)
	for _, path := range []string{"/api/datasources", "/api/search", "/api/datasources/proxy/uid/prometheus/api/v1/query?query=up"} {
		if code := grafanaGet(t, path, "", nil); code != http.StatusUnauthorized {
			t.Fatalf("GET %s without credentials = %d, want 401", path, code)
		}
	}
	password := grafanaPassword(t)

	var found []struct {
		UID string `json:"uid"`
	}
	if code := grafanaGet(t, "/api/search?type=dash-db&limit=500", password, &found); code != http.StatusOK {
		t.Fatalf("search the dashboards = %d", code)
	}
	provisioned := map[string]bool{}
	for _, d := range found {
		provisioned[d.UID] = true
	}
	files, err := filepath.Glob(filepath.Join(repoRoot(t), "deploy", "dev", "grafana", "dashboards", "*.json"))
	if err != nil || len(files) != 3 {
		t.Fatalf("want three dashboard files: %d %v", len(files), err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var d struct {
			UID string `json:"uid"`
		}
		if err := json.Unmarshal(b, &d); err != nil {
			t.Fatal(err)
		}
		if !provisioned[d.UID] {
			t.Errorf("dashboard %s is not provisioned", d.UID)
		}
	}

	var rules []struct {
		UID string `json:"uid"`
	}
	if code := grafanaGet(t, "/api/v1/provisioning/alert-rules", password, &rules); code != http.StatusOK {
		t.Fatalf("read the alert rules = %d", code)
	}
	have := map[string]bool{}
	for _, r := range rules {
		have[r.UID] = true
	}
	raw, err := os.ReadFile(filepath.Join(repoRoot(t), "deploy", "dev", "grafana", "provisioning", "alert-rules.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	wanted := regexp.MustCompile(`(?m)^\s+- uid: (\S+)`).FindAllStringSubmatch(string(raw), -1)
	if len(wanted) != 7 {
		t.Fatalf("want seven alert rules in the file, found %d", len(wanted))
	}
	for _, w := range wanted {
		if !have[w[1]] {
			t.Errorf("alert rule %s is not provisioned", w[1])
		}
	}

	// What the two exporting processes count: an applied rollout and a chat message.
	t.Run("rollout", TestInstallRolloutReachesTheFleetOfTheEnvironment)
	t.Run("chat", TestInstallChatThroughTheUIReachesTheGatewayAgent)
	for _, query := range []string{
		`robotelos_rollouts_applied_total{job="robotelos-controlplane"}`,
		`robotelos_commands_total{job="robotelos-dataplane"}`,
	} {
		deadline := time.Now().Add(90 * time.Second)
		for {
			var answer struct {
				Data struct {
					Result []json.RawMessage `json:"result"`
				} `json:"data"`
			}
			code := grafanaGet(t, "/api/datasources/proxy/uid/prometheus/api/v1/query?query="+url.QueryEscape(query), password, &answer)
			if code == http.StatusOK && len(answer.Data.Result) > 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Errorf("Prometheus has no %s after 90 s (status %d)", query, code)
				break
			}
			time.Sleep(3 * time.Second)
		}
	}
}
