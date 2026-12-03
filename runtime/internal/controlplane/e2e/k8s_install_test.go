//go:build integration && k8sinstall

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// These tests check an installation made by scripts/k8s-install.sh: the two Helm charts on two kind
// clusters, a control plane namespace and a data plane namespace each. They do not start anything. They
// sign in through the real UI and Keycloak and use the Control API the way a browser does, and they read
// the clusters with kubectl. Prepare with `make k8s-install-up`, run with `make test-k8s-install`.
// They skip without ROBOTELOS_INSTALL_UI (the address of the UI, for example http://127.0.0.1:3100).

const (
	installControlContext = "kind-robotelos-install-nonprod"
	installProdContext    = "kind-robotelos-install-prod"
	installControlNS      = "robotelos-control"
	installDataNS         = "robotelos-data"
)

func installKubectl(t *testing.T, kubeContext string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), "kubectl", append([]string{"--context", kubeContext}, args...)...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("kubectl %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return strings.TrimSpace(out.String())
}

// installSQL runs one statement as the database owner inside the development PostgreSQL.
func installSQL(t *testing.T, statement string) string {
	t.Helper()
	return installKubectl(t, installControlContext, "-n", installControlNS, "exec", "robotelos-postgres-0", "--",
		"psql", "-X", "-At", "-U", "robotelos", "robotelos", "-c", statement)
}

func requireInstall(t *testing.T) string {
	t.Helper()
	ui := strings.TrimRight(os.Getenv("ROBOTELOS_INSTALL_UI"), "/")
	if ui == "" {
		t.Skip("ROBOTELOS_INSTALL_UI is not set; run make k8s-install-up, then make test-k8s-install")
	}
	return ui
}

func TestInstallKeepsTheControlPlaneAndTheDataPlaneApart(t *testing.T) {
	requireInstall(t)
	control := installKubectl(t, installControlContext, "-n", installControlNS, "get", "deploy,sts", "-o", "name")
	for _, forbidden := range []string{"operator", "fleet-agent"} {
		if strings.Contains(control, forbidden) {
			t.Errorf("%s holds %s: %s", installControlNS, forbidden, control)
		}
	}
	for _, kubeContext := range []string{installControlContext, installProdContext} {
		data := installKubectl(t, kubeContext, "-n", installDataNS, "get", "deploy,sts,svc", "-o", "name")
		for _, forbidden := range []string{"postgres", "controlplane", "keycloak", "robotelos-ui"} {
			if strings.Contains(data, forbidden) {
				t.Errorf("%s in %s holds %s: %s", installDataNS, kubeContext, forbidden, data)
			}
		}
		for _, want := range []string{"robotelos-fleet-agent", "robotelos-runtime-operator"} {
			if !strings.Contains(data, want) {
				t.Errorf("%s in %s has no %s: %s", installDataNS, kubeContext, want, data)
			}
		}
	}
	if out, err := exec.CommandContext(context.Background(), "kubectl", "--context", installProdContext, "get", "ns", installControlNS).CombinedOutput(); err == nil {
		t.Errorf("the prod cluster has a %s namespace: %s", installControlNS, out)
	}
	// The data plane takes no ingress from outside its namespace, and a fleet's credential never reaches the control plane.
	if got := installKubectl(t, installProdContext, "-n", installDataNS, "get", "networkpolicy", "-o", "name"); got == "" {
		t.Error("the data plane namespace has no network policy")
	}
	if got := installKubectl(t, installControlContext, "-n", installControlNS, "get", "secret", "-o", "name"); strings.Contains(got, "robotelos-fleet-credential") {
		t.Errorf("a fleet credential is stored in %s", installControlNS)
	}
}

func TestInstallBothFleetsAreConnectedToTheControlPlane(t *testing.T) {
	requireInstall(t)
	for _, fleet := range []string{"nonprod", "prod"} {
		query := fmt.Sprintf(`SELECT count(*) FROM fleet_observation_sessions s JOIN fleets f ON f.id = s.fleet_id WHERE f.name = '%s'`, fleet)
		deadline := time.Now().Add(90 * time.Second)
		for installSQL(t, query) == "0" {
			if time.Now().After(deadline) {
				t.Fatalf("fleet %s has opened no session with the control plane", fleet)
			}
			time.Sleep(2 * time.Second)
		}
	}
}

// ---- signing in through the UI and Keycloak ------------------------------------------------------------

type installSession struct {
	t      *testing.T
	ui     string
	client *http.Client
}

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// realmPassword reads a development user's password from the realm file that the chart imports.
func realmPassword(t *testing.T, username string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(repoRoot(t), "deploy", "dev", "keycloak", "robotelos-realm.json"))
	if err != nil {
		t.Fatal(err)
	}
	var realm struct {
		Users []struct {
			Username    string `json:"username"`
			Credentials []struct {
				Value string `json:"value"`
			} `json:"credentials"`
		} `json:"users"`
	}
	if err := json.Unmarshal(raw, &realm); err != nil {
		t.Fatal(err)
	}
	for _, u := range realm.Users {
		if u.Username == username && len(u.Credentials) > 0 {
			return u.Credentials[0].Value
		}
	}
	t.Fatalf("the development realm has no user %s", username)
	return ""
}

// newInstallClient is a browser's HTTP client: a fresh cookie jar, redirects followed, and *.localhost as loopback.
func newInstallClient(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	return &http.Client{
		Jar:     jar,
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			// *.localhost is the loopback address in a browser; Go's resolver does not promise that.
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				host, port, err := net.SplitHostPort(address)
				if err == nil && strings.HasSuffix(host, ".localhost") {
					address = net.JoinHostPort("127.0.0.1", port)
				}
				return dialer.DialContext(ctx, network, address)
			},
		},
	}
}

var loginAction = regexp.MustCompile(`<form[^>]*id="kc-form-login"[^>]*action="([^"]+)"`)

// signIn does what a browser does: opens the UI's sign-in, follows it to Keycloak, posts the development
// user's credentials and follows the redirect back, which leaves the UI's session cookie in the jar.
func signIn(t *testing.T, ui, username string) *installSession {
	t.Helper()
	client := newInstallClient(t)
	loginReq, err := http.NewRequestWithContext(context.Background(), http.MethodGet, ui+"/auth/login", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(loginReq)
	if err != nil {
		t.Fatalf("open the sign-in: %v", err)
	}
	page, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	match := loginAction.FindSubmatch(page)
	if match == nil {
		t.Fatalf("the identity provider's page (%s) has no login form: %.300s", resp.Request.URL, page)
	}
	action := html.UnescapeString(string(match[1]))
	form := url.Values{"username": {username}, "password": {realmPassword(t, username)}, "credentialId": {""}}
	postReq, err := http.NewRequestWithContext(context.Background(), http.MethodPost, action, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	postReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	post, err := client.Do(postReq)
	if err != nil {
		t.Fatalf("post the credentials: %v", err)
	}
	_ = post.Body.Close()
	if post.Request.URL.Host != strings.TrimPrefix(strings.TrimPrefix(ui, "http://"), "https://") {
		t.Fatalf("sign-in ended at %s, not at the UI %s", post.Request.URL, ui)
	}
	return &installSession{t: t, ui: ui, client: client}
}

// call sends a JSON request to the Control API through the UI's proxy, as the UI's own pages do, with the
// UI's origin so that the control plane's cross-origin check passes.
func (s *installSession) call(method, path string, body any, into any) int {
	s.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			s.t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(context.Background(), method, s.ui+path, reader)
	if err != nil {
		s.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", s.ui)
	resp, err := s.client.Do(req)
	if err != nil {
		s.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	if into != nil && resp.StatusCode == http.StatusOK {
		if err := json.Unmarshal(raw, into); err != nil {
			s.t.Fatalf("%s %s: %v: %.300s", method, path, err, raw)
		}
	} else if resp.StatusCode != http.StatusOK {
		s.t.Logf("%s %s -> %d %.400s", method, path, resp.StatusCode, raw)
	}
	return resp.StatusCode
}

func (s *installSession) must(method, path string, body any, into any) {
	s.t.Helper()
	if code := s.call(method, path, body, into); code != http.StatusOK {
		s.t.Fatalf("%s %s = %d", method, path, code)
	}
}

// TestInstallRolloutReachesTheFleetOfTheEnvironment is the journey of the whole installation: a person signs
// in through Keycloak, creates a model, an agent and a version, and applies a rollout to dev. The control
// plane in one namespace must hand it to the fleet agent in another, and the fleet must report that it
// serves it, which the rollout's status then shows.
func TestInstallRolloutReachesTheFleetOfTheEnvironment(t *testing.T) {
	ui := requireInstall(t)
	s := signIn(t, ui, "admin@robotelos.ai")

	var accounts struct {
		Accounts []struct {
			ID string `json:"id"`
		} `json:"accounts"`
	}
	s.must(http.MethodGet, "/api/v1/accounts", nil, &accounts)
	if len(accounts.Accounts) == 0 {
		t.Fatal("the signed-in user has no account: signing in should create a personal one")
	}
	account := accounts.Accounts[0].ID
	base := "/api/v1/accounts/" + url.PathEscape(account)
	suffix := strconv.FormatInt(time.Now().UnixNano(), 10)

	var model struct {
		ID string `json:"id"`
	}
	s.must(http.MethodPost, base+"/models", map[string]any{"spec": map[string]any{
		"name": "install-" + suffix, "provider": "openai", "provider_model_id": "gpt-4.1", "auth_strategy": "api_key",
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
	s.must(http.MethodPost, base+"/agents", map[string]any{"name": "install-" + suffix, "spec": map[string]any{"model_version_id": modelVersion}}, &created)
	agent := created.Agent.ID
	s.must(http.MethodPost, base+"/agents/"+agent+"/releases", map[string]any{"expected_revision": 0}, nil)

	rollout := base + "/agents/" + agent + "/environments/dev/rollout"
	s.must(http.MethodPut, rollout, map[string]any{"spec": map[string]any{"version": 1}, "expected_generation": 0}, nil)

	type rolloutBody struct {
		Generation string `json:"generation"`
		Status     struct {
			Phase          string `json:"phase"`
			Message        string `json:"message"`
			ObservedGen    string `json:"observedGeneration"`
			CurrentVersion int    `json:"currentVersion"`
		} `json:"status"`
	}
	var last rolloutBody
	deadline := time.Now().Add(120 * time.Second)
	for time.Now().Before(deadline) {
		s.must(http.MethodGet, rollout, nil, &last)
		if last.Status.Phase == "Ready" && last.Status.ObservedGen == last.Generation {
			return
		}
		time.Sleep(3 * time.Second)
	}
	t.Fatalf("the rollout did not become Ready on the fleet within 120 s: phase %q (observed generation %s of %s), message %q",
		last.Status.Phase, last.Status.ObservedGen, last.Generation, last.Status.Message)
}
