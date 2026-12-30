// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// keycloakOptions select the built-in Keycloak: no issuer, both databases external (so that Docker sees only Keycloak), the fakes.
func keycloakOptions(t *testing.T, dir string) Options {
	t.Helper()
	o := testOptions(t, dir)
	o.IssuerURL, o.OIDCClientSecret = "", ""
	o.KeycloakPort = freePort(t)
	o.KeycloakReadyTimeout = 2 * time.Second
	return o
}

type realmDoc struct {
	RegistrationAllowed bool `json:"registrationAllowed"`
	BruteForceProtected bool `json:"bruteForceProtected"`
	Clients             []struct {
		ClientID                  string            `json:"clientId"`
		Secret                    string            `json:"secret"`
		PublicClient              bool              `json:"publicClient"`
		StandardFlowEnabled       bool              `json:"standardFlowEnabled"`
		DirectAccessGrantsEnabled bool              `json:"directAccessGrantsEnabled"`
		ImplicitFlowEnabled       bool              `json:"implicitFlowEnabled"`
		RedirectURIs              []string          `json:"redirectUris"`
		DefaultClientScopes       []string          `json:"defaultClientScopes"`
		Attributes                map[string]string `json:"attributes"`
	} `json:"clients"`
	ClientScopes []struct {
		Name string `json:"name"`
	} `json:"clientScopes"`
	Users []struct {
		ID            string `json:"id"`
		Username      string `json:"username"`
		Email         string `json:"email"`
		EmailVerified bool   `json:"emailVerified"`
		Credentials   []struct {
			Value string `json:"value"`
		} `json:"credentials"`
	} `json:"users"`
}

func parseRealm(t *testing.T, raw []byte) realmDoc {
	t.Helper()
	var r realmDoc
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

// The realm holds no public development secret, the two clients as decided, the scopes they use and exactly one user.
func TestTheGeneratedRealm(t *testing.T) {
	o := keycloakOptions(t, t.TempDir()).withDefaults()
	st, err := LoadOrCreateState(o.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := realmDocument(o, st)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"local-only-client-secret", "RobotelosLocal", "grafana", "example.test", "robotelos.ai"} {
		if bytes.Contains(raw, []byte(bad)) || bytes.Contains(realmTemplate, []byte(bad)) {
			t.Errorf("the realm holds %q", bad)
		}
	}
	r := parseRealm(t, raw)
	if r.RegistrationAllowed || !r.BruteForceProtected {
		t.Errorf("no self registration, brute-force protection on: %+v", r)
	}
	if len(r.Clients) != 2 {
		t.Fatalf("two clients: %+v", r.Clients)
	}
	for _, c := range r.Clients {
		if c.DirectAccessGrantsEnabled || c.ImplicitFlowEnabled {
			t.Errorf("%s: no direct access grants, no implicit flow", c.ClientID)
		}
		switch c.ClientID {
		case "robotelos-web":
			if c.PublicClient || !c.StandardFlowEnabled || c.Secret != st.KeycloakClientSecret || len(c.Secret) < 32 {
				t.Errorf("web: confidential, standard flow, the state's secret: %+v", c.ClientID)
			}
			if !slices.Equal(c.RedirectURIs, []string{"http://127.0.0.1:18790/auth/callback"}) {
				t.Errorf("web: exactly the one redirect URI: %v", c.RedirectURIs)
			}
		case "robotelos-cli":
			if !c.PublicClient || c.StandardFlowEnabled || c.Secret != "" || c.Attributes["oauth2.device.authorization.grant.enabled"] != "true" {
				t.Errorf("cli: public, device grant only: %+v", c)
			}
			if !slices.Contains(c.DefaultClientScopes, "mcp:read") || !slices.Contains(c.DefaultClientScopes, "mcp:write") {
				t.Errorf("cli: the mcp scopes: %v", c.DefaultClientScopes)
			}
		default:
			t.Errorf("an unexpected client %s", c.ClientID)
		}
	}
	var scopes []string
	for _, s := range r.ClientScopes {
		scopes = append(scopes, s.Name)
	}
	for _, want := range []string{"basic", "profile", "email", "roles", "web-origins", "mcp:read", "mcp:write"} {
		if !slices.Contains(scopes, want) {
			t.Errorf("the realm lacks the client scope %s: %v", want, scopes)
		}
	}
	if len(r.Users) != 1 || r.Users[0].Username != "dev" || r.Users[0].Email != "dev@robotelos.localhost" || !r.Users[0].EmailVerified ||
		r.Users[0].ID != st.KeycloakUserID || len(r.Users[0].Credentials) != 1 || r.Users[0].Credentials[0].Value != st.DevUserPassword {
		t.Fatalf("exactly the dev user, verified, with the state's id and password: %+v", r.Users)
	}

	again, err := LoadOrCreateState(o.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	raw2, _ := realmDocument(o, again)
	if !bytes.Equal(raw, raw2) {
		t.Error("the realm must be stable within one state directory")
	}
	other, err := LoadOrCreateState(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if other.KeycloakClientSecret == st.KeycloakClientSecret || other.DevUserPassword == st.DevUserPassword ||
		other.KeycloakUserID == st.KeycloakUserID || other.DevUserID == st.DevUserID {
		t.Fatal("two state directories must have their own secrets and ids")
	}
}

func TestTheRealmArchiveIsOwnedByKeycloakAndReadableByItOnly(t *testing.T) {
	archive, err := realmTar([]byte(`{"realm":"robotelos"}`))
	if err != nil {
		t.Fatal(err)
	}
	r := tar.NewReader(bytes.NewReader(archive))
	var got []string
	for {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Uid != 1000 || h.Gid != 0 {
			t.Errorf("%s: uid %d gid %d, want 1000 and 0", h.Name, h.Uid, h.Gid)
		}
		got = append(got, h.Name+" "+os.FileMode(h.Mode).String())
	}
	if !slices.Equal(got, []string{"import/ -rwx------", "import/robotelos-realm.json -r--------"}) {
		t.Fatalf("entries: %v", got)
	}
}

// Up with the built-in Keycloak: the record comes before the container, no secret is on a command line, in the output or in a log, the
// dev user is seeded and is the platform administrator, and its password is in an owner-only file.
func TestUpWithTheBuiltInKeycloak(t *testing.T) {
	f := installFakeDocker(t)
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := keycloakOptions(t, dir)
	var recordedAtCreate string
	var probed []string
	o.probeIssuer = func(_ context.Context, issuer string) error { probed = append(probed, issuer); return nil }
	f.onRun = nil
	r := startUp(t, o)
	waitStack(t, record)
	st := readStateFile(t, o)
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
	for _, c := range f.calls {
		if c[0] == "create" {
			recordedAtCreate = c[slices.Index(c, "--name")+1]
		}
	}
	if st.KeycloakContainer != o.KeycloakContainerName || recordedAtCreate != o.KeycloakContainerName {
		t.Fatalf("record %q, created %q", st.KeycloakContainer, recordedAtCreate)
	}
	issuer := "http://127.0.0.1:" + itoa(o.KeycloakPort) + "/realms/robotelos"
	if len(probed) == 0 || probed[0] != issuer {
		t.Fatalf("readiness must poll the discovery document of %s: %v", issuer, probed)
	}
	wantCreate := []string{
		"create", "--name", o.KeycloakContainerName, "--label", "dev.robotelos.installation=" + st.InstallationID, "--env-file", filepath.Join(o.StateDir, "keycloak.env"),
		"-p", "127.0.0.1:" + itoa(o.KeycloakPort) + ":8080", defaultKeycloakImage, "start-dev", "--import-realm",
	}
	var order []string
	for _, c := range f.calls {
		if c[0] == "create" && !slices.Equal(c, wantCreate) {
			t.Errorf("create:\n got %v\nwant %v", c, wantCreate)
		}
		if c[0] == "create" || c[0] == "cp" || c[0] == "start" {
			order = append(order, c[0])
		}
		if c[0] == "cp" && !slices.Equal(c, []string{"cp", "-a", "-", f.containers[o.KeycloakContainerName].id + ":/opt/keycloak/data"}) {
			t.Errorf("cp: %v", c)
		}
	}
	if !slices.Equal(order, []string{"create", "cp", "start"}) {
		t.Fatalf("create, copy the realm, start: %v", order)
	}
	if len(f.inputs) != 1 || !bytes.Contains(f.inputs[0], []byte(st.KeycloakClientSecret)) {
		t.Fatal("the realm reaches the container only through docker cp")
	}
	secrets := []string{st.KeycloakClientSecret, st.DevUserPassword}
	var cmdlines []string
	for _, c := range f.calls {
		cmdlines = append(cmdlines, strings.Join(c, " "))
	}
	cmdlines = append(cmdlines, recorded(t, record)...)
	for _, s := range secrets {
		for _, l := range cmdlines {
			if strings.Contains(l, s) {
				t.Errorf("a command line holds a secret: %s", l)
			}
		}
		if strings.Contains(r.out.String(), s) || strings.Contains(r.log.String(), s) {
			t.Error("the output or the log holds a secret")
		}
		env, _ := os.ReadFile(filepath.Join(o.StateDir, "keycloak.env"))
		if strings.Contains(string(env), s) {
			t.Error("the container's env file holds a secret")
		}
	}
	seed := "robotelos-migrate dev-identity --issuer " + issuer + " --subject " + st.KeycloakUserID + " --user-id " + st.DevUserID + " --email dev@robotelos.localhost"
	if !slices.ContainsFunc(recorded(t, record), func(l string) bool { return strings.HasPrefix(l, seed+" ") }) {
		t.Fatalf("the dev user must be seeded: %v", recorded(t, record))
	}
	cp := envOf(t, record, controlPlaneBinary)
	if cp["ROBOTELOS_PLATFORM_ADMINS"] != st.DevUserID || cp["ROBOTELOS_WEB_OIDC_ISSUER"] != issuer || cp["ROBOTELOS_WEB_OIDC_CLIENT_SECRET"] != st.KeycloakClientSecret {
		t.Fatalf("the control plane uses the built-in Keycloak and the dev user administers: admins %q issuer %q", cp["ROBOTELOS_PLATFORM_ADMINS"], cp["ROBOTELOS_WEB_OIDC_ISSUER"])
	}
	pw, err := os.ReadFile(o.withDefaults().devUserPasswordFile())
	if err != nil || strings.TrimSpace(string(pw)) != st.DevUserPassword {
		t.Fatalf("the password file: %v", err)
	}
	assertOwnerOnly(t, o.withDefaults().devUserPasswordFile())
	for _, want := range []string{"dev (dev@robotelos.localhost)", o.withDefaults().devUserPasswordFile(), "--login", issuer, "sign in again after a restart"} {
		if !strings.Contains(r.out.String(), want) {
			t.Errorf("the banner lacks %q:\n%s", want, r.out.String())
		}
	}

	// A second up never reuses the container: it is removed and created again.
	first := f.containers[o.KeycloakContainerName].id
	f.calls = nil
	_ = os.Remove(record)
	r = startUp(t, o)
	waitStack(t, record)
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
	var second []string
	for _, c := range f.calls {
		if slices.Equal(c, []string{"rm", "-f", first}) || c[0] == "create" {
			second = append(second, c[0])
		}
	}
	if !slices.Equal(second, []string{"rm", "create"}) {
		t.Fatalf("a second up removes and creates again: %v", f.calls)
	}

	// dev down removes it also with both databases external, and clears the record; a second down makes no Docker call.
	f.calls = nil
	if err := Down(t.Context(), o, false, io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.containers[o.KeycloakContainerName]; ok || readStateFile(t, o).KeycloakContainer != "" {
		t.Fatalf("down must remove the Keycloak container and its record: %v", f.calls)
	}
	f.calls = nil
	if err := Down(t.Context(), o, false, io.Discard); err != nil || len(f.calls) != 0 {
		t.Fatalf("without a record no Docker call: %v %v", f.calls, err)
	}
}

func TestUpRefusesAForeignKeycloakContainer(t *testing.T) {
	f := installFakeDocker(t)
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := keycloakOptions(t, dir)
	f.addContainer(o.KeycloakContainerName, "running", "", "")
	err := upOnce(t, o)
	if err == nil || !strings.Contains(err.Error(), o.KeycloakContainerName) || !strings.Contains(err.Error(), "did not create") {
		t.Fatalf("a foreign container must be refused and named: %v", err)
	}
	for _, c := range f.calls {
		if c[0] == "rm" || c[0] == "create" {
			t.Fatalf("the foreign container must not be touched: %v", c)
		}
	}
	if st, ok, _ := readState(o.StateDir); ok && st.KeycloakContainer != "" {
		t.Fatal("no record for a foreign container")
	}
	for _, l := range recorded(t, record) {
		if !strings.HasPrefix(l, "robotelos-migrate ") {
			t.Fatalf("no server may start: %s", l)
		}
	}
}

func TestAKeycloakThatDoesNotAnswerFailsUpNamingTheContainer(t *testing.T) {
	installFakeDocker(t)
	prev := keycloakPoll
	keycloakPoll = 10 * time.Millisecond
	t.Cleanup(func() { keycloakPoll = prev })
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := keycloakOptions(t, dir)
	o.KeycloakReadyTimeout = 50 * time.Millisecond
	o.probeIssuer = func(context.Context, string) error { return errors.New("connection refused") }
	err := upOnce(t, o)
	if err == nil || !strings.Contains(err.Error(), o.KeycloakContainerName) || !strings.Contains(err.Error(), "docker logs "+o.KeycloakContainerName) {
		t.Fatalf("the failure must name the container and docker logs: %v", err)
	}
	for _, l := range recorded(t, record) {
		if strings.HasPrefix(l, dataPlaneBinary) || strings.HasPrefix(l, controlPlaneBinary) {
			t.Fatalf("no server may start: %s", l)
		}
	}
}

// Without Docker the default path is refused before anything starts and names both ways out.
func TestWithoutDockerTheBuiltInKeycloakIsRefused(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	err := upOnce(t, keycloakOptions(t, dir)) // TestMain's Docker refuses every call
	if err == nil || !strings.Contains(err.Error(), "identity provider") || !strings.Contains(err.Error(), "--issuer-url") || !strings.Contains(err.Error(), "--no-control-plane") {
		t.Fatalf("must be refused naming the identity provider, --issuer-url and --no-control-plane: %v", err)
	}
	assertNothingStarted(t, keycloakOptions(t, dir), record)
}

// Decision 1: the three branches without --issuer-url.
func TestWhichControlPlaneStartsWithoutAnIssuer(t *testing.T) {
	for _, tc := range []struct {
		name          string
		change        func(*Options)
		control, kc   bool
		refusedFlagOK bool
	}{
		{"--no-control-plane", func(o *Options) { o.NoControlPlane = true }, false, false, false},
		{"external data, no control database", func(o *Options) { o.ControlDatabaseURL = "" }, false, false, false},
		{"external data and control database", func(*Options) {}, true, true, true},
		{"container databases", func(o *Options) { o.DatabaseURL, o.ControlDatabaseURL = "", "" }, true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := keycloakOptions(t, t.TempDir())
			o.KeycloakPort = 0
			tc.change(&o)
			if o.controlPlane() != tc.control || o.builtinKeycloak() != tc.kc {
				t.Fatalf("control plane %v (want %v), built-in Keycloak %v (want %v)", o.controlPlane(), tc.control, o.builtinKeycloak(), tc.kc)
			}
			o.KeycloakPort = 18081
			if err := refuseControlWithoutIssuer(o); (err == nil) != tc.refusedFlagOK {
				t.Fatalf("--keycloak-port: %v", err)
			}
		})
	}
	o := keycloakOptions(t, t.TempDir())
	o.NoControlPlane, o.IssuerURL = true, testIssuer
	if err := refuseControlWithoutIssuer(o); err == nil || !strings.Contains(err.Error(), "--no-control-plane") {
		t.Fatalf("--no-control-plane with --issuer-url: %v", err)
	}
	o = keycloakOptions(t, t.TempDir())
	o.OIDCClientSecret = testClientSecret
	if err := refuseControlWithoutIssuer(o); err == nil || !strings.Contains(err.Error(), "--oidc-client-secret-file") || strings.Contains(err.Error(), testClientSecret) {
		t.Fatalf("a client secret for the built-in Keycloak: %v", err)
	}
	o = keycloakOptions(t, t.TempDir())
	o.IssuerURL = testIssuer
	if err := refuseControlWithoutIssuer(o); err == nil || !strings.Contains(err.Error(), "--keycloak-port") {
		t.Fatalf("--keycloak-port with --issuer-url: %v", err)
	}
}

func TestDataPlaneOnlyWithNoControlPlane(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := keycloakOptions(t, dir)
	o.KeycloakPort, o.NoControlPlane, o.ControlDatabaseURL = 0, true, ""
	o.WebAddr, o.FleetGRPCAddr, o.ControlAPIAddr = "", "", ""
	r := startUp(t, o)
	killStrays(t, waitForLine(t, record, dataPlaneBinary))
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
	for _, l := range recorded(t, record) {
		if strings.HasPrefix(l, controlPlaneBinary) || strings.Contains(l, "dev-identity") || strings.Contains(l, "up control") {
			t.Fatalf("--no-control-plane runs the data plane only: %v", l)
		}
	}
}
