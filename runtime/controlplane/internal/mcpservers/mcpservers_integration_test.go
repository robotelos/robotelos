//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpservers_test

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/runtime/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/credentialseal"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/mcpservers"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/secretstore"
	"github.com/robotelos/robotelos/runtime/controlplane/mcpclient"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

// fakeClient stands in for the network only; the database and the secret store are real.
type fakeClient struct {
	mu        sync.Mutex
	discovery mcpclient.Discovery
	callErr   error
	callRes   mcpclient.CallResult
	healthErr error
	targets   []mcpclient.Target
	calls     int
	// onCall runs when a call reaches the server, to look at what is stored at that moment.
	onCall func()
	// onDiscover runs while the tools are being asked for, to change the server meanwhile.
	onDiscover func()
}

func (c *fakeClient) Discover(_ context.Context, t mcpclient.Target) (mcpclient.Discovery, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.targets = append(c.targets, t)
	if c.onDiscover != nil {
		c.onDiscover()
	}
	return c.discovery, nil
}

func (c *fakeClient) CheckHealth(_ context.Context, t mcpclient.Target) (time.Duration, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.targets = append(c.targets, t)
	return 5 * time.Millisecond, c.healthErr
}

func (c *fakeClient) CallTool(_ context.Context, t mcpclient.Target, _ string, _ map[string]any) (mcpclient.CallResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.targets = append(c.targets, t)
	c.calls++
	if c.onCall != nil {
		c.onCall()
	}
	return c.callRes, c.callErr
}

func (c *fakeClient) lastTarget() mcpclient.Target {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.targets[len(c.targets)-1]
}

type fixture struct {
	env     *platformtest.Env
	svc     *mcpservers.Service
	client  *fakeClient
	secrets *secretstore.File
	acct    platformtest.Account
	other   platformtest.Account
	// one actor per role, in the account; the outsider belongs to the other account only
	owner, maintainer, developer, reporter, outsider core.Actor
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	env := platformtest.New(t)
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(keyPath, []byte(base64.StdEncoding.EncodeToString(key)), 0o600); err != nil {
		t.Fatal(err)
	}
	sealer, err := credentialseal.FromKeyFile(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	secrets, err := secretstore.NewFile(t.TempDir(), sealer, "test")
	if err != nil {
		t.Fatal(err)
	}
	client := &fakeClient{}
	svc, err := mcpservers.New(env.App, secrets, client)
	if err != nil {
		t.Fatal(err)
	}
	acct, other := env.NewAccount(), env.NewAccount()
	as := func(a platformtest.Account, u platformtest.User) core.Actor {
		return core.Actor{UserID: u.ID, AccountID: a.ID}
	}
	return &fixture{
		env: env, svc: svc, client: client, secrets: secrets, acct: acct, other: other,
		owner: as(acct, acct.Owner), maintainer: as(acct, acct.NewMember("maintainer")), developer: as(acct, acct.NewMember("developer")),
		reporter: as(acct, acct.NewMember("reporter")), outsider: as(other, other.Owner),
	}
}

const devURL = "https://mcp.dev.example.test/mcp"

func spec(name string) mcpservers.Spec {
	return mcpservers.Spec{
		Name: name, Title: "Weather", Transport: "streamable_http",
		AuthType: "api_key", AuthConfig: map[string]string{"header": "X-Key"},
	}
}

// specOf is what a client sends back after reading a server: its stored state, as a spec.
func specOf(s mcpservers.Server) mcpservers.Spec {
	return mcpservers.Spec{
		Name: s.Name, Title: s.Title, Description: s.Description, Transport: s.Transport, AuthType: s.AuthType,
		AuthConfig: s.AuthConfig, ForwardUserToken: s.ForwardUserToken,
	}
}

// create stores a server that authenticates, bound in dev.
func (f *fixture) create(t *testing.T, name string) mcpservers.Server {
	t.Helper()
	s, err := f.svc.Create(f.env.Ctx(), f.owner, spec(name), &mcpservers.BindingSpec{Environment: "dev", URL: devURL})
	if err != nil {
		t.Fatalf("Create %s: %v", name, err)
	}
	return s
}

func (f *fixture) versions(serverID string) int64 {
	return f.env.Count(`SELECT count(*) FROM mcp_server_versions WHERE server_id = $1`, serverID)
}

func (f *fixture) binding(t *testing.T, serverID, environment string) mcpservers.Binding {
	t.Helper()
	b, err := f.svc.GetBinding(f.env.Ctx(), f.owner, serverID, environment)
	if err != nil {
		t.Fatalf("GetBinding %s: %v", environment, err)
	}
	return b
}

// setCredential stores a value for the binding of the server in dev, as the intake does.
func (f *fixture) setCredential(t *testing.T, s mcpservers.Server, value string) {
	t.Helper()
	f.setCredentialIn(t, s, "dev", value)
}

func (f *fixture) setCredentialIn(t *testing.T, s mcpservers.Server, environment, value string) {
	t.Helper()
	b := f.binding(t, s.ID, environment)
	if err := f.secrets.Put(f.env.Ctx(), f.acct.ID, b.SecretRef, []byte(value)); err != nil {
		t.Fatal(err)
	}
}

func syncedTools() mcpclient.Discovery {
	return mcpclient.Discovery{Tools: []mcpclient.Tool{
		{Name: "forecast", Description: "Forecast", InputSchema: map[string]any{"type": "object"}, ReadOnly: true},
		{Name: "set-alert", Description: "Sets an alert", InputSchema: map[string]any{"type": "object"}},
	}}
}

// synced is a server with a credential and two synced tools: the read only forecast and the set-alert that needs
// approval. The sync made the second version of the server: the first one had an empty catalog.
func (f *fixture) synced(t *testing.T) (mcpservers.Server, mcpservers.Tool, mcpservers.Tool) {
	t.Helper()
	s := f.create(t, "weather")
	f.setCredential(t, s, "super-secret-key")
	f.client.discovery = syncedTools()
	tools, err := f.svc.SyncTools(f.env.Ctx(), f.owner, s.ID, "dev")
	if err != nil {
		t.Fatalf("SyncTools: %v", err)
	}
	s, err = f.svc.Get(f.env.Ctx(), f.owner, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if tools[0].Name == "forecast" {
		return s, tools[0], tools[1]
	}
	return s, tools[1], tools[0]
}

func TestCreateStoresTheContractAndBindsTheFirstEnvironment(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	s := f.create(t, "weather")
	if s.Version != 1 || s.VersionID == "" || s.Transport != "streamable_http" || s.AuthType != "api_key" || s.AuthConfig["header"] != "X-Key" {
		t.Fatalf("created = %+v", s)
	}
	if len(s.Environments) != 1 || s.Environments[0] != "dev" || s.ToolCount != 0 {
		t.Fatalf("a server bound in dev has no tools until it is synced: %+v", s)
	}
	b := f.binding(t, s.ID, "dev")
	if b.URL != devURL || b.Version != 1 || b.Status != "unknown" || b.HasCredential || b.SecretRef != mcpservers.SecretRefOf(b.ID) {
		t.Fatalf("binding = %+v", b)
	}
	if n := f.env.Count(`SELECT count(*) FROM mcp_server_version_tools WHERE server_version_id = $1`, s.VersionID); n != 0 {
		t.Fatalf("the first version has a catalog of %d tools", n)
	}
	// A server is created with its first binding: without one it is refused, and nothing is stored.
	if _, err := f.svc.Create(ctx, f.owner, spec("bare"), nil); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("a server without a first binding = %v, want ErrInvalid", err)
	}
	if n := f.env.Count(`SELECT count(*) FROM mcp_servers WHERE account_id = $1 AND name = 'bare'`, f.acct.ID); n != 0 {
		t.Fatalf("a refused create stored %d servers", n)
	}
	// There is no default environment for a binding: the empty one is refused.
	if _, err := f.svc.Create(ctx, f.owner, spec("unnamed"), &mcpservers.BindingSpec{URL: devURL}); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("a first binding without an environment = %v, want ErrInvalid", err)
	}
	// The first binding names its environment; an unknown one is refused.
	if _, err := f.svc.Create(ctx, f.owner, spec("prod-first"), &mcpservers.BindingSpec{Environment: "prod", URL: devURL}); err != nil {
		t.Fatalf("a first binding in prod: %v", err)
	}
	if _, err := f.svc.Create(ctx, f.owner, spec("odd"), &mcpservers.BindingSpec{Environment: "qa", URL: devURL}); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("an unknown environment = %v, want ErrInvalid", err)
	}
}

func TestAServerWithoutAuthenticationNeedsNoCredential(t *testing.T) {
	f := newFixture(t)
	open := spec("open")
	open.AuthType, open.AuthConfig = "none", nil
	s, err := f.svc.Create(f.env.Ctx(), f.owner, open, &mcpservers.BindingSpec{Environment: "dev", URL: devURL})
	if err != nil {
		t.Fatal(err)
	}
	f.client.discovery = syncedTools()
	if _, err := f.svc.SyncTools(f.env.Ctx(), f.owner, s.ID, ""); err != nil {
		t.Fatalf("a server without authentication is called without a credential: %v", err)
	}
	if len(f.client.lastTarget().Headers) != 0 {
		t.Fatalf("headers of a server without authentication: %v", f.client.lastTarget().Headers)
	}
}

func TestRolesAndAccounts(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	s := f.create(t, "weather")
	for _, who := range []struct {
		name  string
		actor core.Actor
		write bool
	}{{"owner", f.owner, true}, {"maintainer", f.maintainer, true}, {"developer", f.developer, true}, {"reporter", f.reporter, false}} {
		if _, err := f.svc.Get(ctx, who.actor, s.ID); err != nil {
			t.Errorf("%s reads a server: %v", who.name, err)
		}
		if _, err := f.svc.GetBinding(ctx, who.actor, s.ID, "dev"); err != nil {
			t.Errorf("%s reads a binding: %v", who.name, err)
		}
		_, err := f.svc.UpdateBinding(ctx, who.actor, s.ID, mcpservers.BindingSpec{Environment: "dev", URL: devURL}, mcpservers.Force())
		if who.write && err != nil {
			t.Errorf("%s changes a binding: %v", who.name, err)
		}
		if !who.write && !errors.Is(err, core.ErrForbidden) {
			t.Errorf("%s changes a binding = %v, want ErrForbidden", who.name, err)
		}
	}
	if _, err := f.svc.Get(ctx, f.outsider, s.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("another account reads the server = %v, want ErrNotFound", err)
	}
	if _, err := f.svc.GetBinding(ctx, f.outsider, s.ID, "dev"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("another account reads the binding = %v, want ErrNotFound", err)
	}
	if _, err := f.svc.CreateBinding(ctx, f.outsider, s.ID, mcpservers.BindingSpec{Environment: "stg", URL: devURL}); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("another account binds the server = %v, want ErrNotFound", err)
	}
}

func TestUpdateStoresAVersionOnlyWhenTheContractChanged(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	s := f.create(t, "weather")
	renamed := specOf(s)
	renamed.Name, renamed.Title, renamed.Description = "weather-eu", "EU", "now described"
	r, err := f.svc.Update(ctx, f.owner, s.ID, renamed, mcpservers.ExpectVersion(s.Version))
	if err != nil || r.Version != s.Version || r.VersionID != s.VersionID || r.Name != "weather-eu" || f.versions(s.ID) != 1 {
		t.Fatalf("a rename stores no version: %+v, %v, %d versions", r, err, f.versions(s.ID))
	}
	if again, err := f.svc.Update(ctx, f.owner, s.ID, renamed, mcpservers.ExpectVersion(r.Version)); err != nil || again.Version != r.Version || f.versions(s.ID) != 1 {
		t.Fatalf("stating what is stored stores nothing: %+v, %v", again, err)
	}
	moved := specOf(r)
	moved.Transport = "sse"
	moved.ForwardUserToken = true
	m, err := f.svc.Update(ctx, f.owner, s.ID, moved, mcpservers.ExpectVersion(r.Version))
	if err != nil || m.Version != 2 || m.VersionID == r.VersionID || m.Transport != "sse" || !m.ForwardUserToken || f.versions(s.ID) != 2 {
		t.Fatalf("a change of the contract is the next version: %+v, %v", m, err)
	}
	// A change of an address is the binding's: the server stays where it is.
	if _, err := f.svc.UpdateBinding(ctx, f.owner, s.ID, mcpservers.BindingSpec{Environment: "dev", URL: "https://moved.example.test/mcp"}, mcpservers.Force()); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.svc.Get(ctx, f.owner, s.ID); got.Version != 2 || f.versions(s.ID) != 2 {
		t.Fatalf("an address moved the server's version: %+v", got)
	}
}

func TestAContractChangeKeepsTheCatalog(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	s, _, _ := f.synced(t)
	if n := f.env.Count(`SELECT count(*) FROM mcp_server_version_tools WHERE server_version_id = $1`, s.VersionID); n != 2 {
		t.Fatalf("the synced version holds %d tools, want 2", n)
	}
	changed := specOf(s)
	changed.ForwardUserToken = true
	next, err := f.svc.Update(ctx, f.owner, s.ID, changed, mcpservers.ExpectVersion(s.Version))
	if err != nil {
		t.Fatal(err)
	}
	if n := f.env.Count(`SELECT count(*) FROM mcp_server_version_tools WHERE server_version_id = $1`, next.VersionID); n != 2 {
		t.Fatalf("the new version holds %d tools, want the 2 of the catalog", n)
	}
	if n := f.env.Count(`SELECT count(*) FROM mcp_server_version_tools WHERE server_version_id = $1`, s.VersionID); n != 2 {
		t.Fatalf("the old version lost its catalog: %d tools", n)
	}
}

func TestUpdateRefusesARenameToATakenName(t *testing.T) {
	f := newFixture(t)
	a, b := f.create(t, "alpha"), f.create(t, "beta")
	taken := specOf(b)
	taken.Name = a.Name
	if _, err := f.svc.Update(f.env.Ctx(), f.owner, b.ID, taken, mcpservers.ExpectVersion(b.Version)); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("a taken name = %v, want ErrConflict", err)
	}
}

func TestAStaleVersionIsRefusedAndForceOverwrites(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	s := f.create(t, "weather")
	first := specOf(s)
	first.ForwardUserToken = true
	if _, err := f.svc.Update(ctx, f.owner, s.ID, first, mcpservers.ExpectVersion(s.Version)); err != nil {
		t.Fatal(err)
	}
	second := specOf(s)
	second.Transport = "sse"
	_, err := f.svc.Update(ctx, f.owner, s.ID, second, mcpservers.ExpectVersion(s.Version))
	var vc *core.VersionConflict
	if !errors.As(err, &vc) || vc.Current != 2 || vc.Attempted != int64(s.Version) {
		t.Fatalf("a stale change = %v, want a VersionConflict at 2", err)
	}
	if got, _ := f.svc.Get(ctx, f.owner, s.ID); got.Transport != "streamable_http" || !got.ForwardUserToken {
		t.Fatalf("a refused change stored something: %+v", got)
	}
	if forced, err := f.svc.Update(ctx, f.owner, s.ID, second, mcpservers.Force()); err != nil || forced.Transport != "sse" || forced.Version != 3 {
		t.Fatalf("force = %+v, %v", forced, err)
	}
	// Zero is no version: it is refused whatever the caller meant.
	if _, err := f.svc.Update(ctx, f.owner, s.ID, second, mcpservers.ExpectVersion(0)); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("version 0 = %v, want ErrInvalid", err)
	}
}

func TestBindingsAreOnePerEnvironmentWithTheirOwnVersions(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	s := f.create(t, "weather")
	dev := f.binding(t, s.ID, "dev")
	stg, err := f.svc.CreateBinding(ctx, f.owner, s.ID, mcpservers.BindingSpec{Environment: "stg", URL: "https://mcp.stg.example.test/mcp"})
	if err != nil || stg.Environment != "stg" || stg.Version != 1 || stg.ID == dev.ID || stg.SecretRef == dev.SecretRef {
		t.Fatalf("stg binding = %+v, %v", stg, err)
	}
	if _, err := f.svc.CreateBinding(ctx, f.owner, s.ID, mcpservers.BindingSpec{Environment: "stg", URL: devURL}); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("a second binding in stg = %v, want ErrConflict", err)
	}
	list, _, err := f.svc.ListBindings(ctx, f.owner, s.ID)
	if err != nil || len(list) != 2 || list[0].Environment != "dev" || list[1].Environment != "stg" {
		t.Fatalf("bindings = %+v, %v", list, err)
	}
	if got, _ := f.svc.Get(ctx, f.owner, s.ID); len(got.Environments) != 2 {
		t.Fatalf("the server lists %v", got.Environments)
	}
	// A new address is the next version of that binding only; the other environment and the server are untouched.
	moved, err := f.svc.UpdateBinding(ctx, f.owner, s.ID, mcpservers.BindingSpec{Environment: "stg", URL: "https://moved.stg.example.test/mcp"}, mcpservers.ExpectVersion(stg.Version))
	if err != nil || moved.Version != 2 || moved.VersionID == stg.VersionID || moved.URL != "https://moved.stg.example.test/mcp" || moved.SecretRef != stg.SecretRef {
		t.Fatalf("a new address = %+v, %v", moved, err)
	}
	if n := f.env.Count(`SELECT count(*) FROM mcp_server_binding_versions WHERE binding_id = $1`, stg.ID); n != 2 {
		t.Fatalf("stg has %d binding versions, want 2: the first one is kept", n)
	}
	if got := f.binding(t, s.ID, "dev"); got.Version != 1 || got.VersionID != dev.VersionID || got.URL != devURL {
		t.Fatalf("the change reached dev: %+v", got)
	}
	// Stating the stored address stores nothing.
	if same, err := f.svc.UpdateBinding(ctx, f.owner, s.ID, mcpservers.BindingSpec{Environment: "stg", URL: moved.URL}, mcpservers.ExpectVersion(moved.Version)); err != nil || same.Version != 2 {
		t.Fatalf("the same address = %+v, %v", same, err)
	}
}

func TestABindingIsLockedLikeEveryOtherResource(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	s := f.create(t, "weather")
	b := f.binding(t, s.ID, "dev")
	if _, err := f.svc.UpdateBinding(ctx, f.owner, s.ID, mcpservers.BindingSpec{Environment: "dev", URL: "https://one.example.test"}, mcpservers.ExpectVersion(b.Version)); err != nil {
		t.Fatal(err)
	}
	_, err := f.svc.UpdateBinding(ctx, f.owner, s.ID, mcpservers.BindingSpec{Environment: "dev", URL: "https://two.example.test"}, mcpservers.ExpectVersion(b.Version))
	var vc *core.VersionConflict
	if !errors.As(err, &vc) || vc.Current != 2 || vc.Resource != "MCP server binding" {
		t.Fatalf("a stale change of a binding = %v, want a VersionConflict at 2", err)
	}
	if _, err := f.svc.UpdateBinding(ctx, f.owner, s.ID, mcpservers.BindingSpec{Environment: "dev", URL: "https://two.example.test"}, mcpservers.ExpectVersion(0)); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("version 0 = %v, want ErrInvalid", err)
	}
	if forced, err := f.svc.UpdateBinding(ctx, f.owner, s.ID, mcpservers.BindingSpec{Environment: "dev", URL: "https://two.example.test"}, mcpservers.Force()); err != nil || forced.Version != 3 {
		t.Fatalf("force = %+v, %v", forced, err)
	}
	if err := f.svc.DeleteBinding(ctx, f.owner, s.ID, "dev", mcpservers.ExpectVersion(1)); !errors.As(err, &vc) {
		t.Fatalf("a stale delete of a binding = %v, want a VersionConflict", err)
	}
}

func TestDeletingABindingRemovesItsVersionsChecksAndCredential(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	s := f.create(t, "weather")
	f.setCredentialIn(t, s, "dev", "a-key")
	b := f.binding(t, s.ID, "dev")
	if _, err := f.svc.CheckHealth(ctx, f.owner, s.ID, "dev"); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.DeleteBinding(ctx, f.owner, s.ID, "dev", mcpservers.ExpectVersion(b.Version)); err != nil {
		t.Fatalf("DeleteBinding: %v", err)
	}
	for _, q := range []string{
		`SELECT count(*) FROM mcp_server_bindings WHERE id = $1`,
		`SELECT count(*) FROM mcp_server_binding_versions WHERE binding_id = $1`,
		`SELECT count(*) FROM mcp_server_health_checks WHERE binding_id = $1`,
	} {
		if n := f.env.Count(q, b.ID); n != 0 {
			t.Errorf("%s: %d rows remain", q, n)
		}
	}
	if ok, _ := f.secrets.Has(ctx, f.acct.ID, b.SecretRef); ok {
		t.Fatal("the credential outlived its binding")
	}
	if got, err := f.svc.Get(ctx, f.owner, s.ID); err != nil || len(got.Environments) != 0 {
		t.Fatalf("the server after its binding was deleted = %+v, %v", got, err)
	}
	if err := f.svc.DeleteBinding(ctx, f.owner, s.ID, "dev", mcpservers.Force()); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("a second delete = %v, want ErrNotFound", err)
	}
}

func TestSyncStoresANewServerVersionOnlyWhenTheCatalogChanged(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	s, read, write := f.synced(t)
	if s.Version != 2 || s.ToolCount != 2 || f.versions(s.ID) != 2 {
		t.Fatalf("the first sync made version %d with %d tools (%d versions)", s.Version, s.ToolCount, f.versions(s.ID))
	}
	// Nothing changed: no tool version and no server version.
	if _, err := f.svc.SyncTools(ctx, f.owner, s.ID, "dev"); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.svc.Get(ctx, f.owner, s.ID); got.Version != 2 || f.versions(s.ID) != 2 || got.LastSyncedAt == nil {
		t.Fatalf("a sync that found nothing new stored a version: %+v", got)
	}
	if n := f.env.Count(`SELECT count(*) FROM mcp_tool_versions WHERE mcp_tool_id = $1`, read.ID); n != 1 {
		t.Fatalf("an unchanged tool has %d versions", n)
	}
	// A changed definition is a new tool version and a new server version.
	changed := syncedTools()
	changed.Tools[0].Description = "A better forecast"
	f.client.discovery = changed
	tools, err := f.svc.SyncTools(ctx, f.owner, s.ID, "dev")
	if err != nil || len(tools) != 2 {
		t.Fatalf("sync = %v, %v", tools, err)
	}
	got, _ := f.svc.Get(ctx, f.owner, s.ID)
	if got.Version != 3 || f.versions(s.ID) != 3 {
		t.Fatalf("a changed definition: version %d, %d versions", got.Version, f.versions(s.ID))
	}
	if n := f.env.Count(`SELECT count(*) FROM mcp_server_version_tools WHERE server_version_id = $1 AND tool_id = $2 AND tool_version_id <> $3`, got.VersionID, read.ID, read.VersionID); n != 1 {
		t.Fatal("the new server version does not hold the new version of the tool")
	}
	// The old server version still holds the old catalog: what an agent pinned does not move.
	if n := f.env.Count(`SELECT count(*) FROM mcp_server_version_tools WHERE server_version_id = $1 AND tool_version_id = $2`, s.VersionID, read.VersionID); n != 1 {
		t.Fatal("the old server version lost the old tool version")
	}
	// A tool the server stops offering is marked and stays: skills and agent versions that use it stay valid.
	f.client.discovery = mcpclient.Discovery{Tools: changed.Tools[:1]}
	tools, err = f.svc.SyncTools(ctx, f.owner, s.ID, "dev")
	if err != nil || len(tools) != 1 || tools[0].Name != "forecast" {
		t.Fatalf("sync after a removal = %v, %v", tools, err)
	}
	if got, _ = f.svc.Get(ctx, f.owner, s.ID); got.Version != 4 || got.ToolCount != 1 {
		t.Fatalf("a removed tool: %+v", got)
	}
	gone, err := f.svc.GetTool(ctx, f.owner, write.ID)
	if err != nil || gone.RemovedAt == nil {
		t.Fatalf("a removed tool is kept and marked: %+v, %v", gone, err)
	}
	// It comes back with the same definition: the tool is restored, in a new server version.
	f.client.discovery = changed
	if _, err := f.svc.SyncTools(ctx, f.owner, s.ID, "dev"); err != nil {
		t.Fatal(err)
	}
	if got, _ = f.svc.Get(ctx, f.owner, s.ID); got.Version != 5 || got.ToolCount != 2 {
		t.Fatalf("a restored tool: %+v", got)
	}
}

func TestASyncThroughAnotherEnvironmentAsksThatBinding(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	s := f.create(t, "weather")
	if _, err := f.svc.CreateBinding(ctx, f.owner, s.ID, mcpservers.BindingSpec{Environment: "stg", URL: "https://mcp.stg.example.test/mcp"}); err != nil {
		t.Fatal(err)
	}
	f.setCredentialIn(t, s, "dev", "dev-key")
	f.setCredentialIn(t, s, "stg", "stg-key")
	f.client.discovery = syncedTools()
	if _, err := f.svc.SyncTools(ctx, f.owner, s.ID, "stg"); err != nil {
		t.Fatal(err)
	}
	if got := f.client.lastTarget(); got.URL != "https://mcp.stg.example.test/mcp" || got.Headers["X-Key"] != "stg-key" {
		t.Fatalf("the sync went to %q with %v: the binding of stg and its own credential are used", got.URL, got.Headers)
	}
	if _, err := f.svc.SyncTools(ctx, f.owner, s.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got := f.client.lastTarget(); got.URL != devURL || got.Headers["X-Key"] != "dev-key" {
		t.Fatalf("the default environment is dev: %q, %v", got.URL, got.Headers)
	}
	if _, err := f.svc.SyncTools(ctx, f.owner, s.ID, "prod"); !errors.Is(err, core.ErrFailedPrecondition) || !strings.Contains(err.Error(), "prod") {
		t.Fatalf("a sync through an environment without a binding and without a default = %v, want a failed precondition that names prod", err)
	}
}

func TestACallIsAuthenticatedWithTheCredentialOfTheBinding(t *testing.T) {
	f := newFixture(t)
	_, read, _ := f.synced(t)
	f.client.callRes = mcpclient.CallResult{Text: "sunny"}
	att, err := f.svc.CallTool(f.env.Ctx(), f.owner, read.ID, "dev", map[string]any{"city": "Berlin"}, false)
	if err != nil || att.Status != "SUCCEEDED" {
		t.Fatalf("call = %+v, %v", att, err)
	}
	if got := f.client.lastTarget(); got.Headers["X-Key"] != "super-secret-key" || got.URL != devURL {
		t.Fatalf("target = %q %v", got.URL, got.Headers)
	}
	if att.Environment != "dev" || att.ServerVersionID == "" || att.BindingVersionID == "" {
		t.Fatalf("the attempt does not say what it was made against: %+v", att)
	}
	if n := f.env.Count(`SELECT count(*) FROM mcp_tool_call_attempts WHERE id = $1 AND environment = 'dev' AND server_version_id IS NOT NULL AND binding_version_id IS NOT NULL`, att.ID); n != 1 {
		t.Fatalf("the stored attempt lacks the versions or the environment")
	}
}

func TestAServerThatAuthenticatesIsNotCalledWithoutACredentialOfTheBinding(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	s := f.create(t, "weather")
	f.client.discovery = syncedTools()
	if _, err := f.svc.SyncTools(ctx, f.owner, s.ID, "dev"); !errors.Is(err, core.ErrFailedPrecondition) || !strings.Contains(err.Error(), "credential") {
		t.Fatalf("a sync without a credential = %v, want a failed precondition that names the credential", err)
	}
	if len(f.client.targets) != 0 {
		t.Fatal("the server was called without its credential")
	}
	// The credential of another environment does not help.
	if _, err := f.svc.CreateBinding(ctx, f.owner, s.ID, mcpservers.BindingSpec{Environment: "stg", URL: devURL}); err != nil {
		t.Fatal(err)
	}
	f.setCredentialIn(t, s, "stg", "stg-key")
	if _, err := f.svc.SyncTools(ctx, f.owner, s.ID, "dev"); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("the credential of stg used for dev = %v, want a failed precondition", err)
	}
}

func TestWithoutASecretStoreAServerThatAuthenticatesCannotBeCalled(t *testing.T) {
	f := newFixture(t)
	bare, err := mcpservers.New(f.env.App, nil, f.client)
	if err != nil {
		t.Fatal(err)
	}
	s := f.create(t, "weather")
	if _, err := bare.SyncTools(f.env.Ctx(), f.owner, s.ID, "dev"); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("without a secret store = %v, want a failed precondition", err)
	}
	if b, err := bare.GetBinding(f.env.Ctx(), f.owner, s.ID, "dev"); err != nil || b.HasCredential {
		t.Fatalf("a binding read without a store = %+v, %v", b, err)
	}
}

func TestCheckHealthRecordsTheCheckOnTheBinding(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	s := f.create(t, "weather")
	f.setCredential(t, s, "k")
	b, err := f.svc.CheckHealth(ctx, f.owner, s.ID, "dev")
	if err != nil || b.Status != "healthy" || b.HealthPercentage == nil || *b.HealthPercentage != 100 {
		t.Fatalf("a healthy check = %+v, %v", b, err)
	}
	f.client.healthErr = errors.New("connection refused")
	b, err = f.svc.CheckHealth(ctx, f.owner, s.ID, "dev")
	if err != nil || b.Status != "degraded" || *b.HealthPercentage != 50 {
		t.Fatalf("one failure in two = %+v, %v", b, err)
	}
	if n := f.env.Count(`SELECT count(*) FROM mcp_server_health_checks WHERE binding_id = $1 AND server_version_id = $2 AND binding_version_id = $3`, b.ID, s.VersionID, b.VersionID); n != 2 {
		t.Fatalf("%d checks name the binding version and the server version, want 2", n)
	}
	if got, _ := f.svc.Get(ctx, f.owner, s.ID); got.Version != s.Version {
		t.Fatal("a health check moved the version of the server")
	}
	if b.Version != 1 {
		t.Fatalf("a health check moved the version of the binding: %d", b.Version)
	}
}

func TestCallToolStoresTheAttemptBeforeTheServerIsCalled(t *testing.T) {
	f := newFixture(t)
	_, read, _ := f.synced(t)
	var seen int64
	f.client.onCall = func() {
		seen = f.env.Count(`SELECT count(*) FROM mcp_tool_call_attempts WHERE tool_id = $1 AND status = 'PENDING'`, read.ID)
	}
	f.client.callRes = mcpclient.CallResult{Text: "ok"}
	if _, err := f.svc.CallTool(f.env.Ctx(), f.owner, read.ID, "dev", nil, false); err != nil {
		t.Fatal(err)
	}
	if seen != 1 {
		t.Fatalf("%d pending attempts were on record when the server was called, want 1", seen)
	}
	if n := f.env.Count(`SELECT count(*) FROM mcp_tool_call_attempts WHERE tool_id = $1 AND status = 'SUCCEEDED' AND finished_at IS NOT NULL`, read.ID); n != 1 {
		t.Fatalf("the attempt was not finished: %d", n)
	}
}

func TestCallToolNeedingApprovalIsNotRunWithoutConfirmation(t *testing.T) {
	f := newFixture(t)
	_, _, write := f.synced(t)
	if _, err := f.svc.CallTool(f.env.Ctx(), f.owner, write.ID, "dev", nil, false); !errors.Is(err, mcpservers.ErrApprovalRequired) {
		t.Fatalf("an unconfirmed call = %v, want ErrApprovalRequired", err)
	}
	if f.client.calls != 0 {
		t.Fatal("the tool ran without confirmation")
	}
	f.client.callRes = mcpclient.CallResult{Text: "ok"}
	if att, err := f.svc.CallTool(f.env.Ctx(), f.owner, write.ID, "dev", nil, true); err != nil || !att.Approved {
		t.Fatalf("a confirmed call = %+v, %v", att, err)
	}
}

func TestCallToolOutcomes(t *testing.T) {
	f := newFixture(t)
	_, read, _ := f.synced(t)
	for name, tc := range map[string]struct {
		res  mcpclient.CallResult
		err  error
		want string
	}{
		"success":       {res: mcpclient.CallResult{Text: "ok"}, want: "SUCCEEDED"},
		"tool error":    {res: mcpclient.CallResult{IsError: true, Text: "bad input"}, want: "FAILED"},
		"refused":       {err: mcpclient.ErrRefused, want: "FAILED"},
		"unauthorized":  {err: mcpclient.ErrUnauthorized, want: "FAILED"},
		"timeout":       {err: mcpclient.ErrTimeout, want: "UNKNOWN"},
		"unreachable":   {err: mcpclient.ErrUnreachable, want: "UNKNOWN"},
		"outcome lost":  {err: mcpclient.ErrOutcomeUnknown, want: "UNKNOWN"},
		"anything else": {err: errors.New("boom"), want: "UNKNOWN"},
	} {
		f.client.callRes, f.client.callErr = tc.res, tc.err
		att, err := f.svc.CallTool(f.env.Ctx(), f.owner, read.ID, "dev", nil, false)
		if err != nil || att.Status != tc.want {
			t.Errorf("%s: status %q, err %v, want %q", name, att.Status, err, tc.want)
		}
	}
}

func TestArchiveStopsTheCallsAndKeepsTheServer(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	s, read, _ := f.synced(t)
	a, err := f.svc.Archive(ctx, f.owner, s.ID, mcpservers.ExpectVersion(s.Version))
	if err != nil || a.ArchivedAt == nil || a.Version != s.Version {
		t.Fatalf("archive = %+v, %v", a, err)
	}
	if list, _ := f.listServers(ctx, f.owner, false); len(list) != 0 {
		t.Fatalf("archived servers must be left out: %d", len(list))
	}
	if list, _ := f.listServers(ctx, f.owner, true); len(list) != 1 {
		t.Fatalf("includeArchived: %d", len(list))
	}
	if _, err := f.svc.SyncTools(ctx, f.owner, s.ID, "dev"); !errors.Is(err, mcpservers.ErrArchived) {
		t.Fatalf("sync of an archived server = %v, want ErrArchived", err)
	}
	if _, err := f.svc.CallTool(ctx, f.owner, read.ID, "dev", nil, false); !errors.Is(err, mcpservers.ErrArchived) {
		t.Fatalf("call of a tool of an archived server = %v, want ErrArchived", err)
	}
	if _, err := f.svc.CreateBinding(ctx, f.owner, s.ID, mcpservers.BindingSpec{Environment: "stg", URL: devURL}); !errors.Is(err, mcpservers.ErrArchived) {
		t.Fatalf("a new binding of an archived server = %v, want ErrArchived", err)
	}
	if again, err := f.svc.Archive(ctx, f.owner, s.ID, mcpservers.ExpectVersion(s.Version)); err != nil || again.ArchivedAt == nil || !again.ArchivedAt.Equal(*a.ArchivedAt) {
		t.Fatalf("archiving an archived server = %+v, %v; want it unchanged", again, err)
	}
	if u, err := f.svc.Unarchive(ctx, f.owner, s.ID, mcpservers.ExpectVersion(s.Version)); err != nil || u.ArchivedAt != nil {
		t.Fatalf("unarchive = %+v, %v", u, err)
	}
	if _, err := f.svc.Archive(ctx, f.owner, uuid.NewString(), mcpservers.Force()); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Archive of a missing server = %v, want ErrNotFound", err)
	}
}

func TestDeleteIsRefusedWhileASkillAllowsOrAnAgentPinsAToolOfTheServer(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	s, read, write := f.synced(t)
	b := f.binding(t, s.ID, "dev")

	sv := f.acct.NewSkillVersion("greeter", "Greet")
	f.env.Exec(`INSERT INTO skill_version_tools (account_id, skill_version_id, tool_id) VALUES ($1, $2, $3)`, f.acct.ID, sv, read.ID)
	if err := f.svc.Delete(ctx, f.owner, s.ID, mcpservers.ExpectVersion(s.Version)); !errors.Is(err, core.ErrFailedPrecondition) || !strings.Contains(err.Error(), "skill") {
		t.Fatalf("Delete of a server whose tool a skill allows = %v, want a failed precondition that names skills", err)
	}
	f.env.Exec(`DELETE FROM skill_version_tools`)

	as, err := agents.New(f.env.App)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := as.CreateAgent(ctx, f.owner, agents.CreateAgent{Name: "support", Spec: agents.Spec{
		ModelVersionID: f.acct.NewModelVersion("m", "openai", "gpt-4.1"), PromptVersionID: f.acct.NewPromptVersion("p", "Hi"),
		Servers: []agents.ServerPin{{ServerID: s.ID, Tools: []string{write.Name}}},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Delete(ctx, f.owner, s.ID, mcpservers.ExpectVersion(s.Version)); !errors.Is(err, core.ErrFailedPrecondition) || !strings.Contains(err.Error(), "agent") {
		t.Fatalf("Delete of a server whose tool an agent pins = %v, want a failed precondition that names agents", err)
	}
	if got, err := f.svc.Get(ctx, f.owner, s.ID); err != nil || got.ToolCount != 2 || len(got.Environments) != 1 {
		t.Fatalf("a refused delete changed the server: %+v, %v", got, err)
	}
	if got := f.binding(t, s.ID, "dev"); got.Version != b.Version {
		t.Fatal("a refused delete changed the binding")
	}
	if ok, _ := f.secrets.Has(ctx, f.acct.ID, b.SecretRef); !ok {
		t.Fatal("a refused delete removed the credential")
	}
}

func TestDeleteRemovesTheServerItsBindingsToolsRecordsAndCredentials(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	s, read, _ := f.synced(t)
	if _, err := f.svc.CreateBinding(ctx, f.owner, s.ID, mcpservers.BindingSpec{Environment: "stg", URL: "https://mcp.stg.example.test/mcp"}); err != nil {
		t.Fatal(err)
	}
	f.setCredentialIn(t, s, "stg", "stg-key")
	refs := []string{f.binding(t, s.ID, "dev").SecretRef, f.binding(t, s.ID, "stg").SecretRef}
	f.client.callRes = mcpclient.CallResult{Text: "ok"}
	if _, err := f.svc.CallTool(ctx, f.owner, read.ID, "dev", nil, false); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CheckHealth(ctx, f.owner, s.ID, "dev"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.UpdateBinding(ctx, f.owner, s.ID, mcpservers.BindingSpec{Environment: "dev", URL: "https://moved.example.test/mcp"}, mcpservers.Force()); err != nil {
		t.Fatal(err)
	}
	s, _ = f.svc.Get(ctx, f.owner, s.ID)
	if err := f.svc.Delete(ctx, f.owner, s.ID, mcpservers.ExpectVersion(s.Version)); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := f.svc.Get(ctx, f.owner, s.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Get after delete = %v, want ErrNotFound", err)
	}
	for _, q := range []string{
		`SELECT count(*) FROM mcp_server_versions WHERE server_id = $1`,
		`SELECT count(*) FROM mcp_server_bindings WHERE server_id = $1`,
		`SELECT count(*) FROM mcp_tools WHERE server_id = $1`,
	} {
		if n := f.env.Count(q, s.ID); n != 0 {
			t.Errorf("%s: %d rows remain", q, n)
		}
	}
	for _, q := range []string{
		`SELECT count(*) FROM mcp_server_binding_versions WHERE account_id = $1`,
		`SELECT count(*) FROM mcp_server_health_checks WHERE account_id = $1`,
		`SELECT count(*) FROM mcp_tool_call_attempts WHERE account_id = $1`,
		`SELECT count(*) FROM mcp_server_version_tools WHERE account_id = $1`,
	} {
		if n := f.env.Count(q, f.acct.ID); n != 0 {
			t.Errorf("%s: %d rows of a deleted server remain", q, n)
		}
	}
	for _, ref := range refs {
		if ok, _ := f.secrets.Has(ctx, f.acct.ID, ref); ok {
			t.Fatalf("the credential %s outlived its server", ref)
		}
	}
	if err := f.svc.Delete(ctx, f.owner, s.ID, mcpservers.Force()); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("second Delete = %v, want ErrNotFound", err)
	}
}

func TestAToolCarriesTheIdOfItsCurrentVersion(t *testing.T) {
	f := newFixture(t)
	_, read, _ := f.synced(t)
	current := platformtest.Value[string](f.env, `SELECT current_version_id::text FROM mcp_tools WHERE id = $1`, read.ID)
	if read.VersionID == "" || read.VersionID != current {
		t.Fatalf("version id = %q, want %q", read.VersionID, current)
	}
	got, err := f.svc.GetTool(f.env.Ctx(), f.reporter, read.ID)
	if err != nil || got.VersionID != current {
		t.Fatalf("GetTool = %+v, %v", got, err)
	}
	if _, err := f.svc.GetTool(f.env.Ctx(), f.outsider, read.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("GetTool across accounts = %v, want ErrNotFound", err)
	}
}

func TestEveryChangeIsAudited(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	s, _, _ := f.synced(t)
	if _, err := f.svc.CreateBinding(ctx, f.owner, s.ID, mcpservers.BindingSpec{Environment: "stg", URL: devURL}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.UpdateBinding(ctx, f.owner, s.ID, mcpservers.BindingSpec{Environment: "stg", URL: "https://moved.example.test"}, mcpservers.Force()); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.DeleteBinding(ctx, f.owner, s.ID, "stg", mcpservers.Force()); err != nil {
		t.Fatal(err)
	}
	moved := specOf(s)
	moved.ForwardUserToken = true
	s, _ = f.svc.Update(ctx, f.owner, s.ID, moved, mcpservers.ExpectVersion(s.Version))
	s, _ = f.svc.Archive(ctx, f.owner, s.ID, mcpservers.ExpectVersion(s.Version))
	if err := f.svc.Delete(ctx, f.owner, s.ID, mcpservers.ExpectVersion(s.Version)); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(f.env.AuditActions(f.acct.ID), " ")
	for _, want := range []string{"mcp_server.create", "mcp_server.sync_tools", "mcp_binding.create", "mcp_binding.update", "mcp_binding.delete", "mcp_server.update", "mcp_server.archive", "mcp_server.delete"} {
		if !strings.Contains(got, want) {
			t.Errorf("audit actions %q lack %s", got, want)
		}
	}
	events := strings.Join(f.env.OutboxEvents(f.acct.ID), " ")
	for _, want := range []string{"mcp_server.created", "mcp_server.catalog_changed", "mcp_binding.created", "mcp_binding.updated", "mcp_binding.deleted", "mcp_server.updated", "mcp_server.archived", "mcp_server.deleted"} {
		if !strings.Contains(events, want) {
			t.Errorf("outbox events %q lack %s", events, want)
		}
	}
}

func TestTheCredentialKindJudgesWhatTheIntakeBrings(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	s := f.create(t, "weather")
	open := spec("open")
	open.AuthType, open.AuthConfig = "none", nil
	plain, err := f.svc.Create(ctx, f.owner, open, &mcpservers.BindingSpec{Environment: "dev", URL: devURL})
	if err != nil {
		t.Fatal(err)
	}
	ref, plainRef := f.binding(t, s.ID, "dev").SecretRef, f.binding(t, plain.ID, "dev").SecretRef
	check := func(accountID, ref string, value []byte) error {
		tx, err := f.env.App.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.account_id', $1, true), set_config('robotelos.user_id', $2, true)`, accountID, f.owner.UserID); err != nil {
			t.Fatal(err)
		}
		return mcpservers.CredentialKind{}.Check(ctx, tx, accountID, ref, value)
	}
	if err := check(f.acct.ID, ref, []byte("a-key")); err != nil {
		t.Fatalf("a key for a binding of a server that authenticates = %v", err)
	}
	if err := check(f.acct.ID, ref, nil); err != nil {
		t.Fatalf("deleting a credential = %v", err)
	}
	if err := check(f.acct.ID, ref, []byte("two\nlines")); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("a value of two lines = %v, want ErrInvalid", err)
	}
	if err := check(f.acct.ID, plainRef, []byte("a-key")); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("a credential for a server without authentication = %v, want a failed precondition", err)
	}
	if err := check(f.acct.ID, mcpservers.SecretRefOf(uuid.NewString()), []byte("a-key")); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("a reference of no binding = %v, want ErrNotFound", err)
	}
	if err := check(f.other.ID, ref, []byte("a-key")); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("a reference of another account's binding = %v, want ErrNotFound", err)
	}
	if err := check(f.acct.ID, "secret://mcp-bindings/not-an-id", []byte("a-key")); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("a reference with no id = %v, want ErrNotFound", err)
	}
	if err := check(f.acct.ID, "secret://mcp-servers/"+s.ID, []byte("a-key")); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("the old reference of a server = %v, want ErrNotFound", err)
	}
}

func TestTheDefaultBindingAppliesToEveryEnvironmentWithoutABindingOfItsOwn(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	s, err := f.svc.Create(ctx, f.owner, spec("weather"), &mcpservers.BindingSpec{Environment: "all", URL: "https://mcp.default.example.test/mcp"})
	if err != nil || len(s.Environments) != 1 || s.Environments[0] != "all" {
		t.Fatalf("a server created with the default binding = %+v, %v", s, err)
	}
	def := f.binding(t, s.ID, "all")
	if def.Environment != "all" || def.URL != "https://mcp.default.example.test/mcp" || def.SecretRef != mcpservers.SecretRefOf(def.ID) {
		t.Fatalf("default binding = %+v", def)
	}
	if err := f.secrets.Put(ctx, f.acct.ID, def.SecretRef, []byte("one-key-for-all")); err != nil {
		t.Fatal(err)
	}
	f.client.discovery = syncedTools()
	// No environment has a binding of its own: every one of them is reached through the default binding, with its one credential.
	for _, env := range []string{"dev", "stg", "prod"} {
		if _, err := f.svc.SyncTools(ctx, f.owner, s.ID, env); err != nil {
			t.Fatalf("sync through %s: %v", env, err)
		}
		if got := f.client.lastTarget(); got.URL != "https://mcp.default.example.test/mcp" || got.Headers["X-Key"] != "one-key-for-all" {
			t.Fatalf("%s went to %q with %v, want the default binding and its credential", env, got.URL, got.Headers)
		}
	}
	// A binding of prod wins in prod, with its own address and its own credential; the others stay on the default.
	prod, err := f.svc.CreateBinding(ctx, f.owner, s.ID, mcpservers.BindingSpec{Environment: "prod", URL: "https://mcp.prod.example.test/mcp"})
	if err != nil || prod.SecretRef == def.SecretRef {
		t.Fatalf("prod binding = %+v, %v", prod, err)
	}
	if err := f.secrets.Put(ctx, f.acct.ID, prod.SecretRef, []byte("prod-key")); err != nil {
		t.Fatal(err)
	}
	for env, want := range map[string]struct{ url, key string }{
		"prod": {"https://mcp.prod.example.test/mcp", "prod-key"}, "dev": {"https://mcp.default.example.test/mcp", "one-key-for-all"}, "stg": {"https://mcp.default.example.test/mcp", "one-key-for-all"},
	} {
		if _, err := f.svc.SyncTools(ctx, f.owner, s.ID, env); err != nil {
			t.Fatalf("sync through %s: %v", env, err)
		}
		if got := f.client.lastTarget(); got.URL != want.url || got.Headers["X-Key"] != want.key {
			t.Fatalf("%s went to %q with %v, want %q", env, got.URL, got.Headers, want.url)
		}
	}
	// The list says which binding applies to which environment.
	list, resolutions, err := f.svc.ListBindings(ctx, f.owner, s.ID)
	if err != nil || len(list) != 2 || list[0].Environment != "all" || list[1].Environment != "prod" {
		t.Fatalf("bindings = %+v, %v; want the default binding first", list, err)
	}
	want := map[string][2]string{"dev": {"default", def.ID}, "stg": {"default", def.ID}, "prod": {"specific", prod.ID}}
	if len(resolutions) != 3 {
		t.Fatalf("resolutions = %+v", resolutions)
	}
	for _, r := range resolutions {
		if r.Via != want[r.Environment][0] || r.BindingID != want[r.Environment][1] || r.BindingVersion != 1 || r.BindingVersionID == "" {
			t.Errorf("resolution of %s = %+v, want %v", r.Environment, r, want[r.Environment])
		}
	}
	// The attempt of a call says the version of the binding that applied and the environment it was called in.
	tools, _ := f.listTools(ctx, f.owner, s.ID)
	f.client.callRes = mcpclient.CallResult{Text: "ok"}
	att, err := f.svc.CallTool(ctx, f.owner, tools[0].ID, "stg", nil, true)
	if err != nil || att.Environment != "stg" || att.BindingVersionID != resolutions[1].BindingVersionID {
		t.Fatalf("call = %+v, %v; want stg through the default binding", att, err)
	}
	// Removing the binding of prod gives prod back to the default.
	if err := f.svc.DeleteBinding(ctx, f.owner, s.ID, "prod", mcpservers.Force()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SyncTools(ctx, f.owner, s.ID, "prod"); err != nil {
		t.Fatal(err)
	}
	if got := f.client.lastTarget(); got.URL != "https://mcp.default.example.test/mcp" {
		t.Fatalf("prod went to %q after its binding was deleted", got.URL)
	}
}

func TestAServerHasOneDefaultBindingAndItIsLockedAndDeletedLikeAnyOther(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	s := f.create(t, "weather")
	def, err := f.svc.CreateBinding(ctx, f.owner, s.ID, mcpservers.BindingSpec{Environment: "all", URL: "https://mcp.default.example.test/mcp"})
	if err != nil || def.Environment != "all" || def.Version != 1 {
		t.Fatalf("default binding = %+v, %v", def, err)
	}
	if _, err := f.svc.CreateBinding(ctx, f.owner, s.ID, mcpservers.BindingSpec{Environment: "all", URL: devURL}); !errors.Is(err, core.ErrConflict) || !strings.Contains(err.Error(), "default") {
		t.Fatalf("a second default binding = %v, want a conflict that names the default", err)
	}
	if _, err := f.svc.UpdateBinding(ctx, f.owner, s.ID, mcpservers.BindingSpec{Environment: "all", URL: "https://one.example.test"}, mcpservers.ExpectVersion(1)); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.UpdateBinding(ctx, f.owner, s.ID, mcpservers.BindingSpec{Environment: "all", URL: "https://two.example.test"}, mcpservers.ExpectVersion(1))
	var vc *core.VersionConflict
	if !errors.As(err, &vc) || vc.Current != 2 {
		t.Fatalf("a stale change of the default binding = %v, want a VersionConflict at 2", err)
	}
	if err := f.svc.DeleteBinding(ctx, f.owner, s.ID, "all", mcpservers.ExpectVersion(1)); !errors.As(err, &vc) {
		t.Fatalf("a stale delete of the default binding = %v, want a VersionConflict", err)
	}
	if err := f.svc.DeleteBinding(ctx, f.owner, s.ID, "all", mcpservers.ExpectVersion(2)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.GetBinding(ctx, f.owner, s.ID, "all"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("the default binding after its delete = %v, want ErrNotFound", err)
	}
	// stg has neither a binding nor a default now: a call says so and names the environment.
	f.setCredential(t, s, "k")
	_, err = f.svc.SyncTools(ctx, f.owner, s.ID, "stg")
	if !errors.Is(err, core.ErrFailedPrecondition) || !strings.Contains(err.Error(), "stg") {
		t.Fatalf("a sync through an environment with no binding and no default = %v, want a failed precondition that names stg", err)
	}
	if _, err := f.svc.SyncTools(ctx, f.owner, s.ID, "all"); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("a call made in all = %v, want ErrInvalid: the default binding is not an environment", err)
	}
}

// A result that cannot be stored leaves the attempt as it was and says so: the attempt stays PENDING, an unknown
// outcome is never made a success afterwards.
func TestAnOutcomeThatCouldNotBeRecordedLeavesThePendingAttempt(t *testing.T) {
	f := newFixture(t)
	_, read, _ := f.synced(t)
	f.client.callRes = mcpclient.CallResult{Text: "ok"}
	// While the server is being called, somebody finishes the attempt: the service can no longer record its outcome.
	f.client.onCall = func() {
		f.env.Exec(`UPDATE mcp_tool_call_attempts SET status = 'UNKNOWN', error = 'lost', finished_at = now() WHERE tool_id = $1`, read.ID)
	}
	att, err := f.svc.CallTool(f.env.Ctx(), f.owner, read.ID, "dev", nil, false)
	if err == nil || !strings.Contains(err.Error(), "the attempt stays as it is") {
		t.Fatalf("a call whose outcome could not be recorded = %+v, %v; want an error that says the attempt stays as it is", att, err)
	}
	if n := f.env.Count(`SELECT count(*) FROM mcp_tool_call_attempts WHERE tool_id = $1 AND status = 'SUCCEEDED'`, read.ID); n != 0 {
		t.Fatalf("%d attempts became a success after an unknown outcome", n)
	}
	if n := f.env.Count(`SELECT count(*) FROM mcp_tool_call_attempts WHERE tool_id = $1 AND status = 'UNKNOWN'`, read.ID); n != 1 {
		t.Fatalf("the attempt is not as the other writer left it: %d", n)
	}
}
