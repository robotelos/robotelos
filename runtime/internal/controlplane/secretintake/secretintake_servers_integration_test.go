//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package secretintake_test

import (
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/mcpservers"
)

// The intake serves the references of the bindings of MCP servers by the same rules as those of models: the permission of the server's
// own role (mcp.manage), the account, the shape of the value, a link that is spent once.

func (f *fixture) newServer(t *testing.T, name, authType string, cfg map[string]string) mcpservers.Server {
	t.Helper()
	s, err := f.servers.Create(f.env.Ctx(), f.owner, mcpservers.Spec{
		Name: name, Transport: "streamable_http", AuthType: authType, AuthConfig: cfg,
	}, &mcpservers.BindingSpec{Environment: "dev", URL: "https://mcp.example.test/mcp"})
	if err != nil {
		t.Fatalf("Create server %s: %v", name, err)
	}
	return s
}

// ref is the reference of the credential of the server's binding in dev.
func (f *fixture) ref(t *testing.T, s mcpservers.Server) string {
	t.Helper()
	b, err := f.servers.GetBinding(f.env.Ctx(), f.owner, s.ID, "dev")
	if err != nil {
		t.Fatal(err)
	}
	return b.SecretRef
}

func (f *fixture) serverValue(t *testing.T, s mcpservers.Server) (string, bool) {
	t.Helper()
	v, err := f.store.Get(f.env.Ctx(), f.acct.ID, f.ref(t, s))
	if err != nil {
		return "", false
	}
	return string(v), true
}

func TestTheCredentialOfAnMCPServerIsSetBySomeoneWhoMayManageServersAndNoOneElse(t *testing.T) {
	f, logs := newFixture(t)
	s := f.newServer(t, "weather", "api_key", map[string]string{"header": "X-Key"})
	p := path(f.acct.ID, f.ref(t, s))
	const value = "mcp-key-1234567890"

	if status, _, _ := f.do(t, http.MethodPut, p, f.reporter.UserID, value); status != http.StatusForbidden {
		t.Fatalf("a reporter's PUT = %d, want 403", status)
	}
	if status, _, _ := f.do(t, http.MethodPut, p, f.otherOwner.UserID, value); status != http.StatusForbidden && status != http.StatusNotFound {
		t.Fatalf("the PUT of another account's owner = %d, want 403 or 404", status)
	}
	if _, ok := f.serverValue(t, s); ok {
		t.Fatal("a refused request stored a value")
	}
	status, body, _ := f.do(t, http.MethodPut, p, f.owner.UserID, value)
	if status != http.StatusOK || strings.Contains(body, value) {
		t.Fatalf("the owner's PUT = %d %q", status, body)
	}
	if got, ok := f.serverValue(t, s); !ok || got != value {
		t.Fatalf("the store holds %q (%v)", got, ok)
	}
	f.noTrace(t, logs, value)
	if status, _, _ := f.do(t, http.MethodDelete, p, f.owner.UserID, ""); status != http.StatusOK && status != http.StatusNoContent {
		t.Fatalf("DELETE = %d", status)
	}
	if _, ok := f.serverValue(t, s); ok {
		t.Fatal("the value is still there after DELETE")
	}
}

func TestAServerThatDoesNotAuthenticateTakesNoCredentialAndAValueIsOneLine(t *testing.T) {
	f, _ := newFixture(t)
	open := f.newServer(t, "open", "none", nil)
	if status, _, _ := f.do(t, http.MethodPut, path(f.acct.ID, f.ref(t, open)), f.owner.UserID, "a-key"); status < 400 || status >= 500 {
		t.Fatalf("PUT for a server that does not authenticate = %d, want a 4xx", status)
	}
	keyed := f.newServer(t, "keyed", "api_key", nil)
	for name, bad := range map[string]string{"empty": "", "two lines": "a\nb", "not text": "a\x00b"} {
		if status, _, _ := f.do(t, http.MethodPut, path(f.acct.ID, f.ref(t, keyed)), f.owner.UserID, bad); status != http.StatusBadRequest {
			t.Fatalf("%s: PUT = %d, want 400", name, status)
		}
	}
	if _, ok := f.serverValue(t, keyed); ok {
		t.Fatal("a refused value was stored")
	}
}

func TestTwoSubmissionsAtOnceToTheLinkOfAServerStoreExactlyOneValue(t *testing.T) {
	f, _ := newFixture(t)
	s := f.newServer(t, "weather", "basic_auth", map[string]string{"username": "bob"})
	link, err := f.intake.Issue(f.env.Ctx(), f.owner, f.ref(t, s))
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	p := f.pathOf(t, link)
	var wg sync.WaitGroup
	statuses := make(chan int, 8)
	for i := range 8 {
		wg.Go(func() {
			status, _, _ := f.submit(t, p, "password-"+string(rune('a'+i)))
			statuses <- status
		})
	}
	wg.Wait()
	close(statuses)
	ok := 0
	for st := range statuses {
		if st == http.StatusOK {
			ok++
		} else if st != http.StatusGone {
			t.Errorf("a submission = %d, want 200 or 410", st)
		}
	}
	if ok != 1 {
		t.Fatalf("%d submissions succeeded, want exactly 1", ok)
	}
	if got, has := f.serverValue(t, s); !has || !strings.HasPrefix(got, "password-") {
		t.Fatalf("the store holds %q (%v)", got, has)
	}
	if n := f.env.Count(`SELECT count(*) FROM audit_events WHERE action = 'credential.set'`); n != 1 {
		t.Fatalf("%d credential.set audit events, want 1", n)
	}
}

func TestALinkOfAServerIsRefusedForAMemberWhoMayNotManageServers(t *testing.T) {
	f, _ := newFixture(t)
	s := f.newServer(t, "weather", "api_key", nil)
	if _, err := f.intake.Issue(f.env.Ctx(), f.reporter, f.ref(t, s)); err == nil {
		t.Fatal("a reporter was given a link to set a server's credential")
	}
}

func TestEachBindingOfAServerHasItsOwnCredential(t *testing.T) {
	f, _ := newFixture(t)
	s := f.newServer(t, "weather", "api_key", nil)
	stg, err := f.servers.CreateBinding(f.env.Ctx(), f.owner, s.ID, mcpservers.BindingSpec{Environment: "stg", URL: "https://mcp.stg.example.test/mcp"})
	if err != nil {
		t.Fatal(err)
	}
	if stg.SecretRef == f.ref(t, s) {
		t.Fatal("two bindings share a reference")
	}
	if status, _, _ := f.do(t, http.MethodPut, path(f.acct.ID, f.ref(t, s)), f.owner.UserID, "dev-key"); status != http.StatusOK {
		t.Fatalf("the PUT for dev = %d", status)
	}
	if status, _, _ := f.do(t, http.MethodPut, path(f.acct.ID, stg.SecretRef), f.owner.UserID, "stg-key"); status != http.StatusOK {
		t.Fatalf("the PUT for stg = %d", status)
	}
	if got, _ := f.serverValue(t, s); got != "dev-key" {
		t.Fatalf("dev holds %q", got)
	}
	if v, err := f.store.Get(f.env.Ctx(), f.acct.ID, stg.SecretRef); err != nil || string(v) != "stg-key" {
		t.Fatalf("stg holds %q, %v", v, err)
	}
	// A rotation is a new value at the same reference and no new version of the binding.
	if status, _, _ := f.do(t, http.MethodPut, path(f.acct.ID, f.ref(t, s)), f.owner.UserID, "dev-key-2"); status != http.StatusOK {
		t.Fatalf("the rotation = %d", status)
	}
	if b, _ := f.servers.GetBinding(f.env.Ctx(), f.owner, s.ID, "dev"); b.Version != 1 {
		t.Fatalf("a rotation made binding version %d", b.Version)
	}
	// The old reference of a server is not one of the intake's any more.
	if status, _, _ := f.do(t, http.MethodPut, path(f.acct.ID, "secret://mcp-servers/"+s.ID), f.owner.UserID, "x"); status < 400 {
		t.Fatalf("the PUT for a server reference = %d, want an error", status)
	}
}
