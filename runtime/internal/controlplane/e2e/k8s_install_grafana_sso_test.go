// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration && k8sinstall

package e2e_test

import (
	"context"
	"encoding/json"
	"html"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// grafanaSignInWithKeycloak does what a browser does: opens Grafana's /login/generic_oauth, follows it to Keycloak's
// login form, posts the development user's credentials and follows the redirects back. The client has a jar of its own.
func grafanaSignInWithKeycloak(t *testing.T, grafana, username string) *http.Client {
	t.Helper()
	client := newInstallClient(t)
	start := grafana + "/login/generic_oauth"
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, start, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("open %s: %v", start, err)
	}
	page, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	match := loginAction.FindSubmatch(page)
	if match == nil {
		t.Fatalf("the page at %s has no Keycloak login form (status %d)", resp.Request.URL.Redacted(), resp.StatusCode)
	}
	form := url.Values{"username": {username}, "password": {realmPassword(t, username)}, "credentialId": {""}}
	post, err := http.NewRequestWithContext(context.Background(), http.MethodPost, html.UnescapeString(string(match[1])), strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	done, err := client.Do(post)
	if err != nil {
		t.Fatalf("post the credentials: %v", err)
	}
	_ = done.Body.Close()
	if want := strings.TrimPrefix(grafana, "http://"); done.Request.URL.Host != want {
		t.Fatalf("sign-in ended at %s, not at Grafana %s (status %d)", done.Request.URL.Redacted(), grafana, done.StatusCode)
	}
	return client
}

func grafanaJSON(t *testing.T, client *http.Client, grafana, path string, into any) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, grafana+path, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s = %d", path, resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(into); err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
}

// TestInstallGrafanaSignsInWithKeycloak signs the development accounts in to Grafana through Keycloak: admin@robotelos.ai
// becomes Grafana Admin with the organization role Admin, any other account a Viewer. It skips where the installation
// has the sign-in off (another ROBOTELOS_GRAFANA_PORT).
func TestInstallGrafanaSignsInWithKeycloak(t *testing.T) {
	requireInstall(t)
	enabled := installKubectl(t, installControlContext, "-n", "robotelos-observability", "get", "deploy", "robotelos-grafana",
		"-o", `jsonpath={.spec.template.spec.containers[0].env[?(@.name=="GF_AUTH_GENERIC_OAUTH_ENABLED")].value}`)
	if enabled != "true" {
		t.Skip("Grafana's Deployment has the sign-in with Keycloak off (password login only)")
	}
	// The realm's redirect address is fixed: the sign-in is on only for Grafana at this address.
	grafana := envOr("ROBOTELOS_INSTALL_GRAFANA", "http://127.0.0.1:3330")
	for _, tc := range []struct {
		username string
		admin    bool
		orgRole  string
	}{
		{"admin@robotelos.ai", true, "Admin"},
		{"dev@robotelos.ai", false, "Viewer"},
	} {
		t.Run(tc.username, func(t *testing.T) {
			client := grafanaSignInWithKeycloak(t, grafana, tc.username)
			var user struct {
				Email          string `json:"email"`
				IsGrafanaAdmin bool   `json:"isGrafanaAdmin"`
			}
			grafanaJSON(t, client, grafana, "/api/user", &user)
			if user.Email != tc.username {
				t.Errorf("Grafana's user has email %q, want %q", user.Email, tc.username)
			}
			if user.IsGrafanaAdmin != tc.admin {
				t.Errorf("isGrafanaAdmin = %v, want %v", user.IsGrafanaAdmin, tc.admin)
			}
			var orgs []struct {
				Role string `json:"role"`
			}
			grafanaJSON(t, client, grafana, "/api/user/orgs", &orgs)
			if len(orgs) != 1 || orgs[0].Role != tc.orgRole {
				t.Errorf("organizations = %+v, want one with the role %s", orgs, tc.orgRole)
			}
		})
	}
}
