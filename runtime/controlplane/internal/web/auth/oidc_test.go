// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alexedwards/scs/v2/memstore"
	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/coreos/go-oidc/v3/oidc/oidctest"

	"github.com/robotelos/robotelos/runtime/controlplane/accounts"
)

const (
	testClientID     = "robotelos-web"
	testClientSecret = "local-only-client-secret"
	testRedirectURL  = "http://127.0.0.1:5173/auth/callback"
	testOrigin       = "http://127.0.0.1:5173"
)

// fakeOP is an OpenID provider for the browser flow. Discovery and keys come
// from go-oidc's test server; the token endpoint is here so tests can decide
// what the code exchange returns.
type fakeOP struct {
	t      *testing.T
	server *httptest.Server
	key    *rsa.PrivateKey

	mu          sync.Mutex
	tokenStatus int    // 0 means 200
	idToken     string // returned as id_token unless omitIDToken
	omitIDToken bool
	exchanges   []url.Values
}

func newFakeOP(t *testing.T) *fakeOP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	op := &fakeOP{t: t, key: key}
	keys := &oidctest.Server{PublicKeys: []oidctest.PublicKey{{PublicKey: key.Public(), KeyID: "k", Algorithm: oidc.RS256}}}
	mux := http.NewServeMux()
	mux.HandleFunc("/token", op.token)
	mux.Handle("/", keys)
	op.server = httptest.NewServer(mux)
	t.Cleanup(op.server.Close)
	keys.SetIssuer(op.server.URL)
	return op
}

func (op *fakeOP) token(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	op.mu.Lock()
	defer op.mu.Unlock()
	op.exchanges = append(op.exchanges, r.PostForm)
	w.Header().Set("Content-Type", "application/json")
	if op.tokenStatus != 0 {
		w.WriteHeader(op.tokenStatus)
		_, _ = io.WriteString(w, `{"error":"invalid_grant"}`)
		return
	}
	body := map[string]any{"access_token": "at", "token_type": "Bearer", "expires_in": 300}
	if !op.omitIDToken {
		body["id_token"] = op.idToken
	}
	_ = json.NewEncoder(w).Encode(body)
}

// signIDToken signs claims for the issuer, the client and the given nonce; overrides replace the valid defaults.
func (op *fakeOP) signIDToken(nonce string, overrides map[string]string) string {
	claims := map[string]string{
		"iss": strconv.Quote(op.server.URL), "aud": strconv.Quote(testClientID), "sub": `"kc-subject-1"`, "nonce": strconv.Quote(nonce),
		"exp":   strconv.FormatInt(time.Now().Add(5*time.Minute).Unix(), 10),
		"email": `"alex@example.test"`, "email_verified": "true", "name": `"Alex Example"`,
	}
	for k, v := range overrides {
		if v == "" {
			delete(claims, k)
			continue
		}
		claims[k] = v
	}
	var fields strings.Builder
	for k, v := range claims {
		if fields.Len() > 0 {
			fields.WriteString(",")
		}
		fields.WriteString(strconv.Quote(k) + ":" + v)
	}
	return oidctest.SignIDToken(op.key, "k", oidc.RS256, "{"+fields.String()+"}")
}

// identities records what the callback asks the account service to provision.
type identities struct {
	mu      sync.Mutex
	user    accounts.User
	err     error
	calls   int
	issuer  string
	subject string
	email   string
	name    string
}

func (i *identities) ProvisionIdentity(_ context.Context, issuer, subject, email, name string) (accounts.User, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.calls++
	i.issuer, i.subject, i.email, i.name = issuer, subject, email, name
	return i.user, i.err
}

type browser struct {
	t          *testing.T
	op         *fakeOP
	handler    http.Handler
	identities *identities
}

func newBrowser(t *testing.T, mutate func(*Config)) *browser {
	t.Helper()
	op := newFakeOP(t)
	cfg := Config{Issuer: op.server.URL, ClientID: testClientID, ClientSecret: testClientSecret, RedirectURL: testRedirectURL}
	if mutate != nil {
		mutate(&cfg)
	}
	ids := &identities{user: accounts.User{ID: "user-1", Email: "alex@example.test", DisplayName: "Alex Example"}}
	handler, _, err := newHandler(context.Background(), cfg, memstore.New(), &accounts.Service{}, ids, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("newHandler: %v", err)
	}
	return &browser{t: t, op: op, handler: handler, identities: ids}
}

func (b *browser) do(request *http.Request, cookies []*http.Cookie) *httptest.ResponseRecorder {
	for _, c := range cookies {
		request.AddCookie(c)
	}
	response := httptest.NewRecorder()
	b.handler.ServeHTTP(response, request)
	return response
}

func (b *browser) get(target string, cookies []*http.Cookie) *httptest.ResponseRecorder {
	return b.do(httptest.NewRequestWithContext(context.Background(), http.MethodGet, target, http.NoBody), cookies)
}

// startLogin begins sign-in and returns the flow cookies and the authorization request.
func (b *browser) startLogin(next string) (cookies []*http.Cookie, authorization url.Values) {
	b.t.Helper()
	target := "/auth/login"
	if next != "" {
		target += "?next=" + url.QueryEscape(next)
	}
	response := b.get(target, nil)
	if response.Code != http.StatusSeeOther {
		b.t.Fatalf("login status = %d, want 303", response.Code)
	}
	location, err := url.Parse(response.Header().Get("Location"))
	if err != nil {
		b.t.Fatal(err)
	}
	return response.Result().Cookies(), location.Query()
}

// finishLogin answers the callback as the provider would after the user signed in.
func (b *browser) finishLogin(cookies []*http.Cookie, state, code string) *httptest.ResponseRecorder {
	b.t.Helper()
	return b.get("/auth/callback?code="+url.QueryEscape(code)+"&state="+url.QueryEscape(state), cookies)
}

func cookieNamed(cookies []*http.Cookie, name string) *http.Cookie {
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestLoginRedirectsToTheProviderWithPKCEStateAndNonce(t *testing.T) {
	b := newBrowser(t, nil)
	cookies, query := b.startLogin("/workspace/acme")
	if query.Get("client_id") != testClientID || query.Get("redirect_uri") != testRedirectURL || query.Get("response_type") != "code" {
		t.Fatalf("authorization request = %v", query)
	}
	if !strings.Contains(query.Get("scope"), "openid") || !strings.Contains(query.Get("scope"), "email") {
		t.Fatalf("scope = %q", query.Get("scope"))
	}
	if query.Get("code_challenge_method") != "S256" || query.Get("code_challenge") == "" || query.Get("state") == "" || query.Get("nonce") == "" {
		t.Fatalf("missing PKCE, state or nonce: %v", query)
	}
	for _, name := range []string{stateCookie, nonceCookie, verifierCookie, nextCookie} {
		c := cookieNamed(cookies, name)
		if c == nil || !c.HttpOnly || c.Path != "/auth/callback" || c.MaxAge != 300 || c.Value == "" {
			t.Fatalf("flow cookie %s = %+v", name, c)
		}
	}
	if cookieNamed(cookies, nextCookie).Value != "/workspace/acme" {
		t.Fatalf("next = %q", cookieNamed(cookies, nextCookie).Value)
	}
	// The challenge must be the S256 hash of the verifier kept in the cookie.
	sum := sha256.Sum256([]byte(cookieNamed(cookies, verifierCookie).Value))
	if query.Get("code_challenge") != base64.RawURLEncoding.EncodeToString(sum[:]) {
		t.Fatal("the code challenge is not the S256 hash of the stored verifier")
	}
	// Two logins never share state, nonce or verifier.
	_, other := b.startLogin("")
	if other.Get("state") == query.Get("state") || other.Get("nonce") == query.Get("nonce") {
		t.Fatal("state or nonce was reused between logins")
	}
}

func TestLoginOnlyKeepsLocalNextPaths(t *testing.T) {
	b := newBrowser(t, nil)
	for _, next := range []string{"//evil.example", "https://evil.example/x", `/\evil`, "no-slash", "/a\r\nSet-Cookie: x=y"} {
		cookies, _ := b.startLogin(next)
		if got := cookieNamed(cookies, nextCookie).Value; got != "/" {
			t.Errorf("next %q was kept as %q, want /", next, got)
		}
	}
}

func TestCallbackSignsTheUserInAndProvisionsTheIdentity(t *testing.T) {
	b := newBrowser(t, nil)
	cookies, query := b.startLogin("/workspace/acme")
	b.op.idToken = b.op.signIDToken(query.Get("nonce"), nil)
	response := b.finishLogin(cookies, query.Get("state"), "the-code")
	if response.Code != http.StatusSeeOther || response.Header().Get("Location") != "/workspace/acme" {
		t.Fatalf("callback = %d -> %q (%s)", response.Code, response.Header().Get("Location"), response.Body.String())
	}
	session := cookieNamed(response.Result().Cookies(), "robotelos_session")
	if session == nil || !session.HttpOnly || session.SameSite != http.SameSiteLaxMode || session.Value == "" {
		t.Fatalf("session cookie = %+v", session)
	}
	if b.identities.issuer != b.op.server.URL || b.identities.subject != "kc-subject-1" || b.identities.email != "alex@example.test" || b.identities.name != "Alex Example" {
		t.Fatalf("provisioned %q/%q/%q/%q", b.identities.issuer, b.identities.subject, b.identities.email, b.identities.name)
	}
	// The code exchange proves possession of the PKCE verifier and uses the registered redirect.
	form := b.op.exchanges[0]
	if form.Get("code") != "the-code" || form.Get("redirect_uri") != testRedirectURL || form.Get("code_verifier") != cookieNamed(cookies, verifierCookie).Value {
		t.Fatalf("code exchange = %v", form)
	}
	for _, c := range response.Result().Cookies() {
		if strings.HasPrefix(c.Name, "robotelos_oidc_") && c.MaxAge >= 0 {
			t.Errorf("flow cookie %s was not cleared", c.Name)
		}
	}
}

func TestCallbackDefaultsToTheRootAndFallsBackToThePreferredUsername(t *testing.T) {
	b := newBrowser(t, nil)
	cookies, query := b.startLogin("")
	b.op.idToken = b.op.signIDToken(query.Get("nonce"), map[string]string{"name": "", "preferred_username": `"alex"`})
	response := b.finishLogin(cookies, query.Get("state"), "c")
	if response.Code != http.StatusSeeOther || response.Header().Get("Location") != "/" {
		t.Fatalf("callback = %d -> %q", response.Code, response.Header().Get("Location"))
	}
	if b.identities.name != "alex" {
		t.Fatalf("display name = %q, want the preferred username", b.identities.name)
	}
}

func TestCallbackRejectsEveryBrokenSignIn(t *testing.T) {
	type scenario struct {
		name   string
		status int
		setup  func(b *browser, cookies []*http.Cookie, query url.Values) (target string, sent []*http.Cookie)
	}
	valid := func(b *browser, cookies []*http.Cookie, query url.Values) (string, []*http.Cookie) {
		b.op.idToken = b.op.signIDToken(query.Get("nonce"), nil)
		return "/auth/callback?code=c&state=" + url.QueryEscape(query.Get("state")), cookies
	}
	withToken := func(overrides map[string]string) func(*browser, []*http.Cookie, url.Values) (string, []*http.Cookie) {
		return func(b *browser, cookies []*http.Cookie, query url.Values) (string, []*http.Cookie) {
			b.op.idToken = b.op.signIDToken(query.Get("nonce"), overrides)
			return "/auth/callback?code=c&state=" + url.QueryEscape(query.Get("state")), cookies
		}
	}
	scenarios := []scenario{
		{"the provider reports an error", http.StatusUnauthorized, func(*browser, []*http.Cookie, url.Values) (string, []*http.Cookie) {
			return "/auth/callback?error=access_denied", nil
		}},
		{"no flow cookies", http.StatusBadRequest, func(b *browser, _ []*http.Cookie, q url.Values) (string, []*http.Cookie) {
			target, _ := valid(b, nil, q)
			return target, nil
		}},
		{"state does not match", http.StatusBadRequest, func(b *browser, cookies []*http.Cookie, q url.Values) (string, []*http.Cookie) {
			valid(b, cookies, q)
			return "/auth/callback?code=c&state=forged", cookies
		}},
		{"the code exchange fails", http.StatusUnauthorized, func(b *browser, cookies []*http.Cookie, q url.Values) (string, []*http.Cookie) {
			b.op.tokenStatus = http.StatusBadRequest
			return valid(b, cookies, q)
		}},
		{"no ID token is returned", http.StatusUnauthorized, func(b *browser, cookies []*http.Cookie, q url.Values) (string, []*http.Cookie) {
			b.op.omitIDToken = true
			return valid(b, cookies, q)
		}},
		{"the nonce was replayed from another login", http.StatusUnauthorized, withToken(map[string]string{"nonce": `"another-nonce"`})},
		{"the audience is another client", http.StatusUnauthorized, withToken(map[string]string{"aud": `"someone-else"`})},
		{"the token is expired", http.StatusUnauthorized, withToken(map[string]string{"exp": strconv.FormatInt(time.Now().Add(-time.Minute).Unix(), 10)})},
		{"the email is not verified", http.StatusForbidden, withToken(map[string]string{"email_verified": "false"})},
		{"there is no email", http.StatusForbidden, withToken(map[string]string{"email": ""})},
	}
	for _, s := range scenarios {
		t.Run(s.name, func(t *testing.T) {
			b := newBrowser(t, nil)
			cookies, query := b.startLogin("/x")
			target, sent := s.setup(b, cookies, query)
			response := b.get(target, sent)
			if response.Code != s.status {
				t.Fatalf("status = %d, want %d (%s)", response.Code, s.status, strings.TrimSpace(response.Body.String()))
			}
			if cookieNamed(response.Result().Cookies(), "robotelos_session") != nil {
				t.Fatal("a session was created for a failed sign-in")
			}
			if b.identities.calls != 0 {
				t.Fatal("an identity was provisioned for a failed sign-in")
			}
		})
	}
}

func TestCallbackHidesProvisioningFailures(t *testing.T) {
	b := newBrowser(t, nil)
	b.identities.err = errors.New("pq: password authentication failed for user robotelos")
	cookies, query := b.startLogin("")
	b.op.idToken = b.op.signIDToken(query.Get("nonce"), nil)
	response := b.finishLogin(cookies, query.Get("state"), "c")
	if response.Code != http.StatusInternalServerError || strings.Contains(response.Body.String(), "password") {
		t.Fatalf("status = %d, body = %q; want a generic 500", response.Code, response.Body.String())
	}
	if cookieNamed(response.Result().Cookies(), "robotelos_session") != nil {
		t.Fatal("a session was created although the account could not be set up")
	}
}

func TestLogoutNeedsTheSameOriginAndOnlyRedirectsLocally(t *testing.T) {
	b := newBrowser(t, nil)
	logout := func(origin, next string) *httptest.ResponseRecorder {
		request := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/auth/logout", strings.NewReader("next="+url.QueryEscape(next)))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if origin != "" {
			request.Header.Set("Origin", origin)
		}
		return b.do(request, nil)
	}
	if response := logout("", "/"); response.Code != http.StatusForbidden {
		t.Fatalf("no Origin header: status = %d, want 403", response.Code)
	}
	if response := logout("https://evil.example", "/"); response.Code != http.StatusForbidden {
		t.Fatalf("foreign Origin: status = %d, want 403", response.Code)
	}
	if response := logout(testOrigin, "/signed-out"); response.Code != http.StatusSeeOther || response.Header().Get("Location") != "/signed-out" {
		t.Fatalf("logout = %d -> %q", response.Code, response.Header().Get("Location"))
	}
	if response := logout(testOrigin, "//evil.example"); response.Header().Get("Location") != "/" {
		t.Fatalf("open redirect: Location = %q, want /", response.Header().Get("Location"))
	}
	if response := logout(testOrigin, "/x"); cookieNamed(response.Result().Cookies(), "robotelos_session") == nil {
		t.Fatal("logout did not expire the session cookie")
	}
}

func TestControlAPIRejectsCrossOriginWritesButNotReads(t *testing.T) {
	b := newBrowser(t, nil)
	write := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/accounts", strings.NewReader(`{"name":"X"}`))
	write.Header.Set("Origin", "https://evil.example")
	if response := b.do(write, nil); response.Code != http.StatusForbidden {
		t.Fatalf("cross-origin write: status = %d, want 403", response.Code)
	}
	noOrigin := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/accounts", strings.NewReader(`{"name":"X"}`))
	if response := b.do(noOrigin, nil); response.Code != http.StatusForbidden {
		t.Fatalf("write without Origin: status = %d, want 403", response.Code)
	}
	sameOrigin := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/accounts", strings.NewReader(`{"name":"X"}`))
	sameOrigin.Header.Set("Origin", testOrigin)
	if response := b.do(sameOrigin, nil); response.Code != http.StatusUnauthorized {
		t.Fatalf("same-origin write without a session: status = %d, want 401 from the Control API", response.Code)
	}
	if response := b.get("/api/v1/accounts", nil); response.Code != http.StatusUnauthorized {
		t.Fatalf("read without a session: status = %d, want 401", response.Code)
	}
}

func TestSecureDeploymentsUseHostPrefixedCookies(t *testing.T) {
	b := newBrowser(t, func(c *Config) { c.RedirectURL = "https://robotelos.example.com/auth/callback"; c.CookieSecure = true })
	cookies, query := b.startLogin("")
	for _, c := range cookies {
		if !c.Secure {
			t.Errorf("flow cookie %s is not Secure", c.Name)
		}
	}
	b.op.idToken = b.op.signIDToken(query.Get("nonce"), nil)
	response := b.finishLogin(cookies, query.Get("state"), "c")
	session := cookieNamed(response.Result().Cookies(), "__Host-robotelos_session")
	if session == nil || !session.Secure || session.Path != "/" {
		t.Fatalf("session cookie = %+v; want a Secure __Host- cookie scoped to /", session)
	}
}

func TestHandlerValidatesItsConfiguration(t *testing.T) {
	op := newFakeOP(t)
	valid := Config{Issuer: op.server.URL, ClientID: testClientID, ClientSecret: testClientSecret, RedirectURL: testRedirectURL}
	ids := &identities{}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	for name, mutate := range map[string]func(*Config){
		"no issuer":                 func(c *Config) { c.Issuer = "" },
		"no client id":              func(c *Config) { c.ClientID = "" },
		"no client secret":          func(c *Config) { c.ClientSecret = "" },
		"no redirect URL":           func(c *Config) { c.RedirectURL = "" },
		"relative redirect URL":     func(c *Config) { c.RedirectURL = "/auth/callback" },
		"redirect to another path":  func(c *Config) { c.RedirectURL = "http://127.0.0.1:5173/callback" },
		"cleartext remote redirect": func(c *Config) { c.RedirectURL = "http://robotelos.example.com/auth/callback" },
		"https without secure":      func(c *Config) { c.RedirectURL = "https://robotelos.example.com/auth/callback" },
		"unreachable issuer":        func(c *Config) { c.Issuer = "http://127.0.0.1:1" },
	} {
		cfg := valid
		mutate(&cfg)
		if _, _, err := newHandler(context.Background(), cfg, memstore.New(), &accounts.Service{}, ids, logger); err == nil {
			t.Errorf("%s: accepted an invalid configuration", name)
		}
	}
	if _, _, err := newHandler(context.Background(), valid, memstore.New(), nil, ids, logger); err == nil {
		t.Error("accepted a missing account service")
	}
	if _, _, err := newHandler(context.Background(), valid, nil, &accounts.Service{}, ids, logger); err == nil {
		t.Error("accepted a missing session store")
	}
	// Handler keeps its own checks before touching the database.
	if _, _, err := Handler(context.Background(), valid, nil, &accounts.Service{}, logger); err == nil || !strings.Contains(err.Error(), "pool") {
		t.Errorf("Handler without a pool: %v", err)
	}
	if _, _, err := Handler(context.Background(), valid, nil, nil, logger); err == nil {
		t.Error("Handler accepted a missing pool and account service")
	}
}
