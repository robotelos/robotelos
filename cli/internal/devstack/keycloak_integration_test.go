// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package devstack

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestTheBuiltInKeycloakWithRealDocker starts the built-in Keycloak against real Docker with a name and port of its own, and checks
// what the fakes cannot: the realm file's owner and mode in the container, the discovery document, an admin creation that the
// published port does not offer, real tokens of both clients with their claims, and that dev down removes the container.
func TestTheBuiltInKeycloakWithRealDocker(t *testing.T) {
	if os.Getenv(dockerSwitch) != "1" {
		t.Skipf("opt-in: set %s=1 to run the built-in Keycloak against real Docker", dockerSwitch)
	}
	// Asked for by the switch, the test must run: a skip here would let a CI job pass without it.
	if err := exec.CommandContext(t.Context(), "docker", "version", "--format", "{{.Server.Version}}").Run(); err != nil {
		t.Fatalf("%s=1 asks for real Docker, which is not available: %v", dockerSwitch, err)
	}
	realDocker(t)
	o := testOptions(t, t.TempDir())
	o.IssuerURL, o.OIDCClientSecret = "", ""
	o.KeycloakPort = freePort(t)
	o.probeIssuer = fetchIssuer // the real readiness probe
	o = o.withDefaults()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		_, _ = runDocker(ctx, "rm", "-f", o.KeycloakContainerName)
	})
	st, err := LoadOrCreateState(o.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := prepareResources(t.Context(), o, &st, slog.New(slog.DiscardHandler)); err != nil { // both databases are external: Keycloak alone
		t.Fatal(err)
	}
	if err := waitKeycloak(t.Context(), o); err != nil {
		t.Fatal(err)
	}
	issuer := o.keycloakIssuer()

	// The realm file in the container: owned by the keycloak user, readable by it only.
	out, err := exec.CommandContext(t.Context(), "docker", "cp", o.KeycloakContainerName+":"+keycloakDataDir+"/import/"+keycloakRealmFile, "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	h, err := tar.NewReader(bytes.NewReader(out)).Next()
	if err != nil {
		t.Fatal(err)
	}
	if h.Uid != keycloakUID || os.FileMode(h.Mode).Perm() != 0o400 {
		t.Fatalf("realm file: uid %d mode %v, want %d and 0400", h.Uid, os.FileMode(h.Mode).Perm(), keycloakUID)
	}

	// No bootstrap administrator is set: the published port must not let anyone create one.
	assertNoAdminCreation(t, "http://127.0.0.1:"+itoa(o.KeycloakPort))

	// The web client: authorization code with the login form, then the ID token's claims.
	code := webLogin(t, issuer, o, st)
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {"http://" + o.WebAddr + "/auth/callback"}}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, issuer+"/protocol/openid-connect/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(defaultOIDCClientID, st.KeycloakClientSecret)
	var tok struct {
		IDToken     string `json:"id_token"`
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	postJSON(t, req, &tok)
	id := claims(t, tok.IDToken)
	if id["email"] != devUserEmail || id["email_verified"] != true || id["sub"] != st.KeycloakUserID {
		t.Fatalf("web ID token: email %v, email_verified %v, sub %v (want the seeded subject)", id["email"], id["email_verified"], id["sub"] == st.KeycloakUserID)
	}

	// The CLI client: device grant, approved through the verification page, then the access token's audience and scopes.
	access := deviceLogin(t, issuer, st)
	at := claims(t, access)
	aud := at["aud"]
	hasAud := aud == controlAPIAudience
	if list, ok := aud.([]any); ok {
		hasAud = slices.Contains(list, any(controlAPIAudience))
	}
	scope, _ := at["scope"].(string)
	if !hasAud || !strings.Contains(scope, "mcp:read") || !strings.Contains(scope, "mcp:write") {
		t.Fatalf("CLI access token: aud %v, scope %q", aud, scope)
	}

	// dev down removes it, also with both databases external.
	if err := Down(t.Context(), o, false, io.Discard); err != nil {
		t.Fatal(err)
	}
	if c, err := inspectContainer(t.Context(), o.KeycloakContainerName); err != nil || c != nil {
		t.Fatalf("down must remove the Keycloak container: %+v %v", c, err)
	}
}

var (
	// adminCreationURLRe matches a redirect to a page that creates the first administrator. adminCreationFormRe matches such a page's
	// form or its config for a local user. The "Local access required" page names the administrative user and bootstrap-admin in its
	// text, so the body is matched on form fields and headings, not on those words.
	adminCreationURLRe  = regexp.MustCompile(`(?i)create-?admin|bootstrap-?admin`)
	adminCreationFormRe = regexp.MustCompile(`(?i)"localUser"\s*:\s*true|name="passwordConfirmation"|name="stateChecker"|<h1[^>]*>\s*Create (a temporary |an )?administrative user`)
	stateCheckerRe      = regexp.MustCompile(`(?:"stateChecker"\s*:\s*"|name="stateChecker"[^>]*value=")([^"]+)"`)
)

// assertNoAdminCreation holds wherever Keycloak sees the request from (loopback on Docker Desktop, the bridge address on Linux): no
// page reached through the published port offers to create an administrator, a creation posted anyway (with the page's state checker if
// it gave one) creates none, and a master admin-cli password grant with those or guessed credentials fails.
func assertNoAdminCreation(t *testing.T, base string) {
	t.Helper()
	c := newBrowser(t)
	stateChecker := ""
	for _, p := range []string{"/", "/admin/master/console/", "/realms/master/"} {
		resp, err := c.Get(base + p)
		if err != nil {
			t.Fatal(err)
		}
		body := readBody(t, resp)
		if adminCreationURLRe.MatchString(resp.Request.URL.Path) || adminCreationFormRe.MatchString(body) {
			t.Fatalf("%s leads to an admin creation (%s):\n%.2000s", p, resp.Request.URL, body)
		}
		if m := stateCheckerRe.FindStringSubmatch(body); m != nil {
			stateChecker = html.UnescapeString(m[1])
		}
	}
	if stateChecker == "" {
		root, _ := url.Parse(base + "/")
		for _, ck := range c.Jar.Cookies(root) {
			if ck.Name == "WELCOME_STATE_CHECKER" {
				stateChecker = ck.Value
			}
		}
	}
	user, password := "r297admin"+randomSuffix(t), randomSuffix(t)+randomSuffix(t) // throwaway, never printed
	resp, err := c.PostForm(base+"/", url.Values{"username": {user}, "password": {password}, "passwordConfirmation": {password}, "stateChecker": {stateChecker}})
	if err != nil {
		t.Fatal(err)
	}
	if body := readBody(t, resp); regexp.MustCompile(`(?i)user created|"adminUserCreated"\s*:\s*true`).MatchString(body) {
		t.Fatalf("a posted admin creation succeeded (status %d)", resp.StatusCode)
	}
	for _, cred := range [][2]string{{user, password}, {"admin", "admin"}} {
		resp, err := http.PostForm(base+"/realms/master/protocol/openid-connect/token", url.Values{
			"grant_type": {"password"}, "client_id": {"admin-cli"}, "username": {cred[0]}, "password": {cred[1]}})
		if err != nil {
			t.Fatal(err)
		}
		var tok struct {
			AccessToken string `json:"access_token"`
			Error       string `json:"error"`
		}
		if err := json.Unmarshal([]byte(readBody(t, resp)), &tok); err != nil {
			t.Fatalf("master token endpoint (status %d): %v", resp.StatusCode, err)
		}
		if tok.AccessToken != "" || tok.Error != "invalid_grant" {
			t.Fatalf("a master admin-cli password grant must fail with invalid_grant: token %v, error %q", tok.AccessToken != "", tok.Error)
		}
	}
}

var (
	formRe   = regexp.MustCompile(`(?s)<form[^>]*action="([^"]+)"[^>]*>(.*?)</form>`)
	inputRe  = regexp.MustCompile(`<input[^>]*>`)
	nameRe   = regexp.MustCompile(`name="([^"]*)"`)
	valueRe  = regexp.MustCompile(`value="([^"]*)"`)
	buttonRe = regexp.MustCompile(`<(?:input|button)[^>]*name="(accept|login)"[^>]*>`)
)

func newBrowser(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Jar: jar, Timeout: 30 * time.Second, CheckRedirect: func(r *http.Request, _ []*http.Request) error {
		if strings.HasSuffix(r.URL.Path, "/auth/callback") {
			return http.ErrUseLastResponse
		}
		return nil
	}}
}

// submit fills the first form of page: the dev user's credentials, a user code, or the acceptance, and posts it.
func submit(t *testing.T, c *http.Client, base *url.URL, page string, st State, userCode string) *http.Response {
	t.Helper()
	m := formRe.FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("no form on the page:\n%.2000s", page)
	}
	v := url.Values{}
	for _, in := range inputRe.FindAllString(m[2], -1) {
		n := nameRe.FindStringSubmatch(in)
		if n == nil {
			continue
		}
		switch n[1] {
		case "username":
			v.Set("username", devUserName)
		case "password":
			v.Set("password", st.DevUserPassword)
		case "device_user_code":
			v.Set("device_user_code", userCode)
		default:
			if strings.Contains(in, `type="hidden"`) {
				if val := valueRe.FindStringSubmatch(in); val != nil {
					v.Set(n[1], html.UnescapeString(val[1]))
				}
			}
		}
	}
	if b := buttonRe.FindStringSubmatch(m[2]); b != nil {
		val := valueRe.FindStringSubmatch(b[0])
		if val != nil {
			v.Set(b[1], html.UnescapeString(val[1]))
		} else {
			v.Set(b[1], "Yes")
		}
	}
	action, err := base.Parse(html.UnescapeString(m[1]))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.PostForm(action.String(), v)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func readBody(t *testing.T, r *http.Response) string {
	t.Helper()
	defer func() { _ = r.Body.Close() }()
	b, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func webLogin(t *testing.T, issuer string, o Options, st State) string {
	t.Helper()
	c := newBrowser(t)
	q := url.Values{"client_id": {defaultOIDCClientID}, "response_type": {"code"}, "scope": {"openid email profile"},
		"redirect_uri": {"http://" + o.WebAddr + "/auth/callback"}, "state": {"s1"}}
	resp, err := c.Get(issuer + "/protocol/openid-connect/auth?" + q.Encode())
	if err != nil {
		t.Fatal(err)
	}
	base := resp.Request.URL
	page := readBody(t, resp)
	for range 3 {
		resp = submit(t, c, base, page, st, "")
		base = resp.Request.URL
		if resp.StatusCode == http.StatusFound {
			_ = resp.Body.Close()
			loc, err := url.Parse(resp.Header.Get("Location"))
			if err != nil || loc.Query().Get("code") == "" {
				t.Fatalf("the redirect has no code: %v", err)
			}
			return loc.Query().Get("code")
		}
		page = readBody(t, resp)
	}
	t.Fatalf("the web login did not end in a redirect with a code:\n%.2000s", page)
	return ""
}

func deviceLogin(t *testing.T, issuer string, st State) string {
	t.Helper()
	resp, err := http.PostForm(issuer+"/protocol/openid-connect/auth/device", url.Values{"client_id": {"robotelos-cli"}, "scope": {"openid"}})
	if err != nil {
		t.Fatal(err)
	}
	var dev struct {
		DeviceCode string `json:"device_code"`
		UserCode   string `json:"user_code"`
		URI        string `json:"verification_uri_complete"`
		Interval   int    `json:"interval"`
	}
	if err := json.Unmarshal([]byte(readBody(t, resp)), &dev); err != nil || dev.DeviceCode == "" {
		t.Fatalf("device authorization: %v", err)
	}
	c := newBrowser(t)
	resp, err = c.Get(dev.URI)
	if err != nil {
		t.Fatal(err)
	}
	base := resp.Request.URL
	page := readBody(t, resp)
	for range 4 {
		if !formRe.MatchString(page) {
			break
		}
		r := submit(t, c, base, page, st, dev.UserCode)
		base = r.Request.URL
		page = readBody(t, r)
	}
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.PostForm(issuer+"/protocol/openid-connect/token", url.Values{
			"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}, "client_id": {"robotelos-cli"}, "device_code": {dev.DeviceCode}})
		if err != nil {
			t.Fatal(err)
		}
		var tok struct {
			AccessToken string `json:"access_token"`
			Error       string `json:"error"`
		}
		_ = json.Unmarshal([]byte(readBody(t, resp)), &tok)
		if tok.AccessToken != "" {
			return tok.AccessToken
		}
		if tok.Error != "authorization_pending" && tok.Error != "slow_down" {
			t.Fatalf("device token: %s; last page:\n%.1500s", tok.Error, page)
		}
		time.Sleep(time.Duration(max(dev.Interval, 1)) * time.Second)
	}
	t.Fatalf("the device grant was not approved; last page:\n%.1500s", page)
	return ""
}

func postJSON(t *testing.T, req *http.Request, dst any) {
	t.Helper()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(readBody(t, resp)), dst); err != nil {
		t.Fatal(err)
	}
}

// claims decodes the payload of a JWT without checking it: the test reads what the issuer put in.
func claims(t *testing.T, jwt string) map[string]any {
	t.Helper()
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		t.Fatalf("not a JWT (%d parts)", len(parts))
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var c map[string]any
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	return c
}
