//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package secretintake_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiidentity"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/mcpservers"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/models"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/secretintake"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/secretstore"
	"github.com/robotelos/robotelos/runtime/internal/credentialseal"
	"github.com/robotelos/robotelos/runtime/internal/mcpclient"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

const secretValue = "sk-the-secret-value-0123456789"

type fixture struct {
	env                                         *platformtest.Env
	models                                      *models.Service
	servers                                     *mcpservers.Service
	store                                       *secretstore.File
	intake                                      *secretintake.Intake
	server                                      *httptest.Server
	logs                                        *bytes.Buffer
	now                                         atomic.Int64 // unix nanoseconds the intake believes it is
	acct                                        platformtest.Account
	other                                       platformtest.Account
	owner                                       core.Actor
	reporter, developer, maintainer, otherOwner core.Actor
	model                                       models.Model
}

// syncBuffer is a log destination that two goroutines may write.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func newFixture(t *testing.T) (*fixture, *syncBuffer) {
	t.Helper()
	env := platformtest.New(t)
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	keyPath := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(keyPath, []byte(base64.StdEncoding.EncodeToString(key)), 0o600); err != nil {
		t.Fatal(err)
	}
	sealer, err := credentialseal.FromKeyFile(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	store, err := secretstore.NewFile(t.TempDir(), sealer, "test")
	if err != nil {
		t.Fatal(err)
	}
	msvc, err := models.New(env.App, store)
	if err != nil {
		t.Fatal(err)
	}
	policy, err := mcpclient.ParsePolicy(true, "localhost")
	if err != nil {
		t.Fatal(err)
	}
	ssvc, err := mcpservers.New(env.App, store, mcpclient.New(policy, mcpclient.DefaultLimits()))
	if err != nil {
		t.Fatal(err)
	}
	logs := &syncBuffer{}
	f := &fixture{env: env, models: msvc, servers: ssvc, store: store}
	f.now.Store(time.Now().UnixNano())
	f.intake, err = secretintake.New(secretintake.Config{
		Pool: env.App, Store: store, Kinds: []secretintake.Kind{models.CredentialKind{}, mcpservers.CredentialKind{}}, PublicURL: "https://robotelos.test",
		LinkTTL: 10 * time.Minute, Logger: slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
		Now: func() time.Time { return time.Unix(0, f.now.Load()) },
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	f.intake.Register(mux, func(r *http.Request) (apiidentity.Principal, error) {
		if id := r.Header.Get("X-Test-User"); id != "" {
			return apiidentity.Principal{UserID: id}, nil
		}
		return apiidentity.Principal{}, errors.New("not signed in")
	})
	f.server = httptest.NewServer(mux)
	t.Cleanup(f.server.Close)
	f.acct, f.other = env.NewAccount(), env.NewAccount()
	as := func(a platformtest.Account, u platformtest.User) core.Actor {
		return core.Actor{UserID: u.ID, AccountID: a.ID}
	}
	f.owner, f.otherOwner = as(f.acct, f.acct.Owner), as(f.other, f.other.Owner)
	f.reporter, f.developer, f.maintainer = as(f.acct, f.acct.NewMember("reporter")), as(f.acct, f.acct.NewMember("developer")), as(f.acct, f.acct.NewMember("maintainer"))
	f.model, err = msvc.Create(env.Ctx(), f.owner, models.Spec{Name: "gpt", Provider: "openai", ProviderModelID: "gpt-4.1", AuthStrategy: "api_key"})
	if err != nil {
		t.Fatal(err)
	}
	return f, logs
}

// path is the intake's address of a reference in an account.
func path(account, ref string) string {
	return "/api/v1/accounts/" + account + "/credentials/" + strings.TrimPrefix(ref, "secret://")
}

func (f *fixture) do(t *testing.T, method, path, user, body string) (int, string, http.Header) {
	t.Helper()
	req, err := http.NewRequestWithContext(f.env.Ctx(), method, f.server.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if user != "" {
		req.Header.Set("X-Test-User", user)
	}
	req.Header.Set("Content-Type", "text/plain")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(out), resp.Header
}

func (f *fixture) has(t *testing.T) bool {
	t.Helper()
	ok, err := f.store.Has(f.env.Ctx(), f.acct.ID, f.model.SecretRef)
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

func (f *fixture) value(t *testing.T) string {
	t.Helper()
	v, err := f.store.Get(f.env.Ctx(), f.acct.ID, f.model.SecretRef)
	if err != nil {
		return ""
	}
	return string(v)
}

// noTrace fails the test if the value shows up anywhere the platform writes: logs, audit, outbox, the database tables.
func (f *fixture) noTrace(t *testing.T, logs *syncBuffer, value string) {
	t.Helper()
	if strings.Contains(logs.String(), value) {
		t.Errorf("the value is in the log:\n%s", logs.String())
	}
	for _, q := range []string{
		`SELECT count(*) FROM audit_events WHERE detail::text LIKE '%' || $1 || '%' OR resource_id LIKE '%' || $1 || '%'`,
		`SELECT count(*) FROM outbox_events WHERE payload::text LIKE '%' || $1 || '%'`,
		`SELECT count(*) FROM credential_links WHERE credential_links::text LIKE '%' || $1 || '%'`,
		`SELECT count(*) FROM ai_model_versions WHERE ai_model_versions::text LIKE '%' || $1 || '%'`,
	} {
		if n := f.env.Count(q, value); n != 0 {
			t.Errorf("the value is in %d rows of: %s", n, q)
		}
	}
}

func TestAMemberWhoMayManageModelsWritesTheCredentialAndGetsNoValueBack(t *testing.T) {
	f, logs := newFixture(t)
	status, body, header := f.do(t, http.MethodPut, path(f.acct.ID, f.model.SecretRef), f.owner.UserID, secretValue)
	if status != http.StatusOK {
		t.Fatalf("PUT = %d %s", status, body)
	}
	if strings.Contains(body, secretValue) || !strings.Contains(body, `"has_credential":true`) || !strings.Contains(body, f.model.SecretRef) {
		t.Fatalf("the answer = %s; want the reference and the fact that a value is stored, and nothing else", body)
	}
	if header.Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q", header.Get("Cache-Control"))
	}
	if got := f.value(t); got != secretValue {
		t.Fatalf("the store holds %q", got)
	}
	m, err := f.models.Get(f.env.Ctx(), f.reporter, f.model.ID)
	if err != nil || !m.HasCredential || m.Version != 1 {
		t.Fatalf("the model after the write = %+v, %v; want a credential and no new version", m, err)
	}
	if actions := f.env.AuditActions(f.acct.ID); actions[len(actions)-1] != "credential.set" {
		t.Fatalf("audit = %v; want credential.set last", actions)
	}
	f.noTrace(t, logs, secretValue)
}

func TestRotationReplacesTheValueAndLeavesTheModelAlone(t *testing.T) {
	f, logs := newFixture(t)
	for _, v := range []string{"sk-first-value", "sk-second-value"} {
		if status, body, _ := f.do(t, http.MethodPut, path(f.acct.ID, f.model.SecretRef), f.maintainer.UserID, v); status != http.StatusOK {
			t.Fatalf("PUT = %d %s", status, body)
		}
	}
	if got := f.value(t); got != "sk-second-value" {
		t.Fatalf("after a rotation the store holds %q", got)
	}
	m, _ := f.models.Get(f.env.Ctx(), f.owner, f.model.ID)
	if m.Version != f.model.Version || m.VersionID != f.model.VersionID || m.SecretRef != f.model.SecretRef {
		t.Fatalf("a rotation changed the model: %+v", m)
	}
	f.noTrace(t, logs, "sk-first-value")
	f.noTrace(t, logs, "sk-second-value")
}

func TestDeleteRemovesTheValueAndIsAudited(t *testing.T) {
	f, _ := newFixture(t)
	f.do(t, http.MethodPut, path(f.acct.ID, f.model.SecretRef), f.owner.UserID, secretValue)
	status, body, _ := f.do(t, http.MethodDelete, path(f.acct.ID, f.model.SecretRef), f.owner.UserID, "")
	if status != http.StatusNoContent || body != "" {
		t.Fatalf("DELETE = %d %q", status, body)
	}
	if f.has(t) {
		t.Fatal("the value outlived the delete")
	}
	if m, _ := f.models.Get(f.env.Ctx(), f.owner, f.model.ID); m.HasCredential {
		t.Fatal("the model still reports a credential")
	}
	if actions := f.env.AuditActions(f.acct.ID); actions[len(actions)-1] != "credential.delete" {
		t.Fatalf("audit = %v", actions)
	}
	if status, _, _ := f.do(t, http.MethodDelete, path(f.acct.ID, f.model.SecretRef), f.owner.UserID, ""); status != http.StatusNoContent {
		t.Fatalf("a second DELETE = %d; deleting nothing succeeds", status)
	}
}

func TestOnlyAMemberWhoMayManageModelsWrites(t *testing.T) {
	f, _ := newFixture(t)
	for name, user := range map[string]string{"reporter": f.reporter.UserID, "developer": f.developer.UserID} {
		if status, _, _ := f.do(t, http.MethodPut, path(f.acct.ID, f.model.SecretRef), user, secretValue); status != http.StatusForbidden {
			t.Errorf("%s PUT = %d, want 403", name, status)
		}
		if status, _, _ := f.do(t, http.MethodDelete, path(f.acct.ID, f.model.SecretRef), user, ""); status != http.StatusForbidden {
			t.Errorf("%s DELETE = %d, want 403", name, status)
		}
	}
	if f.has(t) {
		t.Fatal("a refused write stored a value")
	}
	if status, _, _ := f.do(t, http.MethodPut, path(f.acct.ID, f.model.SecretRef), "", secretValue); status != http.StatusUnauthorized {
		t.Errorf("an unauthenticated PUT = %d, want 401", status)
	}
	if f.has(t) {
		t.Fatal("an unauthenticated write stored a value")
	}
}

func TestACredentialIsNeverWrittenAcrossAccounts(t *testing.T) {
	f, _ := newFixture(t)
	// The owner of another account, naming the account of the model: not a member.
	if status, _, _ := f.do(t, http.MethodPut, path(f.acct.ID, f.model.SecretRef), f.otherOwner.UserID, secretValue); status != http.StatusForbidden {
		t.Errorf("a stranger's PUT into this account = %d, want 403", status)
	}
	// The same owner naming their own account and the reference of a model of another account: no such model there.
	if status, _, _ := f.do(t, http.MethodPut, path(f.other.ID, f.model.SecretRef), f.otherOwner.UserID, secretValue); status != http.StatusNotFound {
		t.Errorf("a PUT of another account's reference into the own account = %d, want 404", status)
	}
	if ok, _ := f.store.Has(f.env.Ctx(), f.other.ID, f.model.SecretRef); ok || f.has(t) {
		t.Fatal("a refused write stored a value")
	}
}

func TestARequestThatIsNotAWellFormedReferenceIsRefusedBeforeAnythingIsStored(t *testing.T) {
	f, _ := newFixture(t)
	for name, p := range map[string]string{
		"an unknown kind":          "/api/v1/accounts/" + f.acct.ID + "/credentials/mcp-servers/" + f.model.ID,
		"a path":                   "/api/v1/accounts/" + f.acct.ID + "/credentials/models/" + f.model.ID + "/extra",
		"a model that is no model": "/api/v1/accounts/" + f.acct.ID + "/credentials/models/00000000-0000-0000-0000-000000000000",
		"an uppercase one":         "/api/v1/accounts/" + f.acct.ID + "/credentials/MODELS/" + f.model.ID,
		"no id of account":         "/api/v1/accounts/not-an-id/credentials/models/" + f.model.ID,
	} {
		status, _, _ := f.do(t, http.MethodPut, p, f.owner.UserID, secretValue)
		if status != http.StatusNotFound && status != http.StatusBadRequest {
			t.Errorf("%s: PUT = %d, want 400 or 404", name, status)
		}
	}
	if f.has(t) {
		t.Fatal("a refused write stored a value")
	}
}

func TestAValueThatDoesNotFitTheModelIsRefusedWithoutBeingRepeated(t *testing.T) {
	f, logs := newFixture(t)
	bad := "sk-line-one\nsk-line-two"
	status, body, _ := f.do(t, http.MethodPut, path(f.acct.ID, f.model.SecretRef), f.owner.UserID, bad)
	if status != http.StatusBadRequest || strings.Contains(body, "sk-line") {
		t.Fatalf("PUT = %d %s; want 400 without the value", status, body)
	}
	if f.has(t) {
		t.Fatal("a refused value was stored")
	}
	status, body, _ = f.do(t, http.MethodPut, path(f.acct.ID, f.model.SecretRef), f.owner.UserID, strings.Repeat("k", 20<<10))
	if status != http.StatusRequestEntityTooLarge {
		t.Fatalf("a value of 20 KiB = %d %s, want 413", status, body)
	}
	if status, _, _ = f.do(t, http.MethodPut, path(f.acct.ID, f.model.SecretRef), f.owner.UserID, ""); status != http.StatusBadRequest {
		t.Fatalf("an empty value = %d, want 400", status)
	}
	f.noTrace(t, logs, "sk-line-one")
}

func TestACancelledRequestStoresNothing(t *testing.T) {
	f, _ := newFixture(t)
	ctx, cancel := context.WithCancel(f.env.Ctx())
	cancel()
	req := httptest.NewRequestWithContext(ctx, http.MethodPut, path(f.acct.ID, f.model.SecretRef), strings.NewReader(secretValue))
	req.Header.Set("X-Test-User", f.owner.UserID)
	mux := http.NewServeMux()
	f.intake.Register(mux, func(r *http.Request) (apiidentity.Principal, error) {
		return apiidentity.Principal{UserID: r.Header.Get("X-Test-User")}, nil
	})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code < 400 {
		t.Fatalf("a cancelled request = %d, want an error", rec.Code)
	}
	if f.has(t) {
		t.Fatal("a cancelled request stored a value")
	}
	if n := f.env.Count(`SELECT count(*) FROM audit_events WHERE action = 'credential.set'`); n != 0 {
		t.Fatalf("a cancelled request was audited %d times", n)
	}
}

// The one-time link.

func (f *fixture) issue(t *testing.T) secretintake.Link {
	t.Helper()
	link, err := f.intake.Issue(f.env.Ctx(), f.owner, f.model.SecretRef)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	return link
}

func (f *fixture) pathOf(t *testing.T, link secretintake.Link) string {
	t.Helper()
	u, err := url.Parse(link.URL)
	if err != nil || u.Host != "robotelos.test" || u.Scheme != "https" {
		t.Fatalf("link = %q (%v); want an https link on the public address", link.URL, err)
	}
	return u.Path
}

func (f *fixture) submit(t *testing.T, p, value string) (int, string, http.Header) {
	t.Helper()
	form := url.Values{"credential": {value}}
	req, err := http.NewRequestWithContext(f.env.Ctx(), http.MethodPost, f.server.URL+p, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(out), resp.Header
}

func TestTheLinkOpensAFormThatNamesTheReferenceAndTheValueIsTypedThere(t *testing.T) {
	f, logs := newFixture(t)
	link := f.issue(t)
	if !link.ExpiresAt.After(time.Unix(0, f.now.Load())) || link.ExpiresAt.After(time.Unix(0, f.now.Load()).Add(11*time.Minute)) {
		t.Fatalf("expires at %v; want about ten minutes from now", link.ExpiresAt)
	}
	p := f.pathOf(t, link)
	status, page, header := f.do(t, http.MethodGet, p, "", "")
	if status != http.StatusOK || !strings.Contains(page, f.model.SecretRef) || !strings.Contains(page, "<form") || !strings.Contains(page, `name="credential"`) || !strings.Contains(page, "text-security") {
		t.Fatalf("GET = %d %s", status, page)
	}
	for k, want := range map[string]string{"Cache-Control": "no-store", "Referrer-Policy": "no-referrer", "X-Content-Type-Options": "nosniff", "X-Frame-Options": "DENY"} {
		if header.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, header.Get(k), want)
		}
	}
	if csp := header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Errorf("Content-Security-Policy = %q", csp)
	}
	if strings.Contains(page, strings.TrimPrefix(p, "/api/v1/credential-links/")) && !strings.Contains(page, `action="`+p+`"`) {
		t.Error("the page repeats the token somewhere but in the form's action")
	}
	if f.has(t) {
		t.Fatal("opening the link stored a value")
	}
	// Opening it again changes nothing: only a stored value spends it.
	if status, _, _ := f.do(t, http.MethodGet, p, "", ""); status != http.StatusOK {
		t.Fatalf("the second GET = %d", status)
	}

	status, page, _ = f.submit(t, p, secretValue)
	if status != http.StatusOK || strings.Contains(page, secretValue) {
		t.Fatalf("POST = %d %s", status, page)
	}
	if got := f.value(t); got != secretValue {
		t.Fatalf("the store holds %q after the form", got)
	}
	// Audited in the name of the person who asked for the link, with no token and no value.
	var actor, via string
	if err := f.env.Admin.QueryRow(f.env.Ctx(), `SELECT actor_user_id::text, detail->>'via' FROM audit_events WHERE action = 'credential.set' ORDER BY id DESC LIMIT 1`).Scan(&actor, &via); err != nil {
		t.Fatal(err)
	}
	if actor != f.owner.UserID || via != "one-time link" {
		t.Fatalf("audit actor %q via %q", actor, via)
	}
	f.noTrace(t, logs, secretValue)
	f.noTrace(t, logs, strings.TrimPrefix(p, "/api/v1/credential-links/"))
}

func TestALinkWorksOnce(t *testing.T) {
	f, _ := newFixture(t)
	p := f.pathOf(t, f.issue(t))
	if status, _, _ := f.submit(t, p, "sk-first"); status != http.StatusOK {
		t.Fatalf("first POST = %d", status)
	}
	if status, page, _ := f.submit(t, p, "sk-second"); status != http.StatusGone || strings.Contains(page, "sk-second") {
		t.Fatalf("second POST = %d, want 410", status)
	}
	if status, _, _ := f.do(t, http.MethodGet, p, "", ""); status != http.StatusGone {
		t.Fatalf("GET of a spent link = %d, want 410", status)
	}
	if got := f.value(t); got != "sk-first" {
		t.Fatalf("the store holds %q", got)
	}
}

func TestTwoSubmissionsAtOnceStoreExactlyOneValue(t *testing.T) {
	f, _ := newFixture(t)
	p := f.pathOf(t, f.issue(t))
	var wg sync.WaitGroup
	statuses := make(chan int, 8)
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			status, _, _ := f.submit(t, p, "sk-writer-"+string(rune('a'+i)))
			statuses <- status
		}()
	}
	wg.Wait()
	close(statuses)
	ok := 0
	for s := range statuses {
		if s == http.StatusOK {
			ok++
		} else if s != http.StatusGone {
			t.Errorf("a submission = %d, want 200 or 410", s)
		}
	}
	if ok != 1 {
		t.Fatalf("%d submissions succeeded, want exactly 1", ok)
	}
	if n := f.env.Count(`SELECT count(*) FROM audit_events WHERE action = 'credential.set'`); n != 1 {
		t.Fatalf("%d credential.set audit events, want 1", n)
	}
}

func TestALinkExpires(t *testing.T) {
	f, _ := newFixture(t)
	p := f.pathOf(t, f.issue(t))
	f.now.Add(int64(11 * time.Minute))
	if status, _, _ := f.do(t, http.MethodGet, p, "", ""); status != http.StatusGone {
		t.Fatalf("GET of an expired link = %d, want 410", status)
	}
	if status, _, _ := f.submit(t, p, secretValue); status != http.StatusGone {
		t.Fatalf("POST to an expired link = %d, want 410", status)
	}
	if f.has(t) {
		t.Fatal("an expired link stored a value")
	}
}

func TestALinkIsBoundToItsReferenceAndAnUnknownTokenOpensNothing(t *testing.T) {
	f, _ := newFixture(t)
	p := f.pathOf(t, f.issue(t))
	// A form field that names another reference or account is ignored: the link decides.
	form := url.Values{"credential": {secretValue}, "secret_ref": {"secret://models/other"}, "account_id": {f.other.ID}}
	req, _ := http.NewRequestWithContext(f.env.Ctx(), http.MethodPost, f.server.URL+p, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || f.value(t) != secretValue {
		t.Fatalf("POST = %d; the value is %q", resp.StatusCode, f.value(t))
	}
	if ok, _ := f.store.Has(f.env.Ctx(), f.other.ID, "secret://models/other"); ok {
		t.Fatal("a form field redirected the value")
	}
	for _, bad := range []string{"/api/v1/credential-links/nope", "/api/v1/credential-links/" + strings.Repeat("a", 43), "/api/v1/credential-links/" + strings.Repeat("a", 500)} {
		if status, _, _ := f.do(t, http.MethodGet, bad, "", ""); status != http.StatusGone && status != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404 or 410", bad[:40], status)
		}
		if status, _, _ := f.submit(t, bad, "sk-x"); status != http.StatusGone && status != http.StatusNotFound {
			t.Errorf("POST %s = %d, want 404 or 410", bad[:40], status)
		}
	}
}

func TestAValueThatDoesNotFitDoesNotSpendTheLink(t *testing.T) {
	f, _ := newFixture(t)
	p := f.pathOf(t, f.issue(t))
	if status, page, _ := f.submit(t, p, "line one\nline two"); status != http.StatusBadRequest || strings.Contains(page, "line one") {
		t.Fatalf("a value of two lines = %d, want 400 without the value", status)
	}
	if status, _, _ := f.submit(t, p, secretValue); status != http.StatusOK {
		t.Fatalf("the retry with a good value = %d, want 200", status)
	}
}

func TestOnlyAMemberWhoMayManageModelsGetsALinkAndLosingThatRightSpoilsTheLink(t *testing.T) {
	f, _ := newFixture(t)
	if _, err := f.intake.Issue(f.env.Ctx(), f.reporter, f.model.SecretRef); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a reporter's Issue = %v, want ErrForbidden", err)
	}
	if _, err := f.intake.Issue(f.env.Ctx(), f.otherOwner, f.model.SecretRef); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Issue for a reference of another account = %v, want ErrNotFound", err)
	}
	if _, err := f.intake.Issue(f.env.Ctx(), f.owner, "secret://models/00000000-0000-0000-0000-000000000000"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Issue for a model that does not exist = %v, want ErrNotFound", err)
	}
	if _, err := f.intake.Issue(f.env.Ctx(), f.owner, "sk-a-value-not-a-reference"); err == nil {
		t.Fatal("Issue accepted a value as a reference")
	}
	if n := f.env.Count(`SELECT count(*) FROM credential_links`); n != 0 {
		t.Fatalf("%d links exist after refused requests", n)
	}
	// The maintainer asks for a link and is then made a reporter: the link no longer writes.
	link, err := f.intake.Issue(f.env.Ctx(), f.maintainer, f.model.SecretRef)
	if err != nil {
		t.Fatal(err)
	}
	f.env.Exec(`UPDATE accounts_memberships SET account_role = 'reporter' WHERE user_id = $1 AND account_id = $2`, f.maintainer.UserID, f.acct.ID)
	if status, _, _ := f.submit(t, f.pathOf(t, link), secretValue); status != http.StatusForbidden && status != http.StatusGone {
		t.Fatalf("POST to the link of a member who lost the right = %d, want 403 or 410", status)
	}
	if f.has(t) {
		t.Fatal("a link outlived the right of the person who asked for it")
	}
}

func TestTheDatabaseKeepsNeitherTheTokenNorTheValue(t *testing.T) {
	f, logs := newFixture(t)
	link := f.issue(t)
	token := strings.TrimPrefix(f.pathOf(t, link), "/api/v1/credential-links/")
	if len(token) < 40 {
		t.Fatalf("the token is %d characters: too short to be unguessable", len(token))
	}
	f.noTrace(t, logs, token)
	if n := f.env.Count(`SELECT count(*) FROM audit_events WHERE action = 'credential.link.create' AND resource_id = $1`, f.model.SecretRef); n != 1 {
		t.Fatalf("the creation of the link is audited %d times with its reference, want 1", n)
	}
	other := f.issue(t)
	if other.URL == link.URL {
		t.Fatal("two links are the same")
	}
}

func TestTheIntakeRefusesToBeBuiltWithoutWhatItNeeds(t *testing.T) {
	env := platformtest.New(t)
	for name, cfg := range map[string]secretintake.Config{
		"no pool":            {Store: nil, Kinds: []secretintake.Kind{models.CredentialKind{}}, PublicURL: "https://x.test"},
		"no store":           {Pool: env.App, Kinds: []secretintake.Kind{models.CredentialKind{}}, PublicURL: "https://x.test"},
		"no kind":            {Pool: env.App, PublicURL: "https://x.test"},
		"no address":         {Pool: env.App, Kinds: []secretintake.Kind{models.CredentialKind{}}},
		"a relative address": {Pool: env.App, Kinds: []secretintake.Kind{models.CredentialKind{}}, PublicURL: "/credentials"},
	} {
		if _, err := secretintake.New(cfg); err == nil {
			t.Errorf("%s: New succeeded", name)
		}
	}
}

// A model with auth strategy none takes no credential: the intake refuses a value for its (never stored) reference.
func TestAValueForAModelThatTakesNoCredentialIsRefused(t *testing.T) {
	f, logs := newFixture(t)
	local, err := f.models.Create(f.env.Ctx(), f.owner, models.Spec{Name: "local", Provider: "ollama", ProviderModelID: "llama3", AuthStrategy: "none"})
	if err != nil {
		t.Fatal(err)
	}
	ref := models.SecretRefOf(local.ID)
	status, body, _ := f.do(t, http.MethodPut, path(f.acct.ID, ref), f.owner.UserID, "sk-for-nothing")
	if status != http.StatusBadRequest || strings.Contains(body, "sk-for-nothing") {
		t.Fatalf("PUT = %d %s; want 400 without the value", status, body)
	}
	if ok, _ := f.store.Has(f.env.Ctx(), f.acct.ID, ref); ok {
		t.Fatal("a value was stored for a model that takes no credential")
	}
	f.noTrace(t, logs, "sk-for-nothing")
}
