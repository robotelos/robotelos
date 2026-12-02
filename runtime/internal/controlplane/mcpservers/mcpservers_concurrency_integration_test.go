//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpservers_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/mcpservers"
)

// These tests run against the real database. Changes to one server are serialized by a row lock; they pin that a
// writer who waited for the lock is judged against what the writer before it stored, instead of being told the
// server does not exist or numbering its version twice.

func (f *fixture) waitUntilBlocked(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if f.env.Count(`SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`) > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("no backend ever waited for the row lock")
}

// holdWithNewVersion plays another writer that has locked the server and stored version 2, and has not committed yet.
func (f *fixture) holdWithNewVersion(t *testing.T, serverID string) pgx.Tx {
	t.Helper()
	ctx := f.env.Ctx()
	holder, err := f.env.Admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Rollback(context.Background()) })
	if _, err := holder.Exec(ctx, `SELECT 1 FROM mcp_servers WHERE id = $1 FOR UPDATE`, serverID); err != nil {
		t.Fatal(err)
	}
	if _, err := holder.Exec(ctx, `
		INSERT INTO mcp_server_versions (account_id, server_id, version, transport_type, auth_type, auth_config, forward_user_token)
		SELECT account_id, server_id, 2, transport_type, auth_type, auth_config, forward_user_token
		FROM mcp_server_versions WHERE server_id = $1 AND version = 1`, serverID); err != nil {
		t.Fatal(err)
	}
	return holder
}

// A forced change that waits for the row lock while another writer stores a version goes on afterwards and stores the
// next version on top.
func TestAForcedChangeThatWaitsForTheRowLockBuildsOnTheVersionStoredMeanwhile(t *testing.T) {
	f := newFixture(t)
	s := f.create(t, "weather")
	holder := f.holdWithNewVersion(t, s.ID)

	late := specOf(s)
	late.ForwardUserToken = true
	type outcome struct {
		server mcpservers.Server
		err    error
	}
	result := make(chan outcome, 1)
	go func() {
		got, err := f.svc.Update(f.env.Ctx(), f.owner, s.ID, late, mcpservers.ExpectVersion(1), mcpservers.Force())
		result <- outcome{got, err}
	}()

	f.waitUntilBlocked(t)
	select {
	case got := <-result:
		t.Fatalf("the change finished while the row was locked: %+v, %v", got.server, got.err)
	default:
	}
	if err := holder.Commit(f.env.Ctx()); err != nil {
		t.Fatal(err)
	}
	got := <-result
	if got.err != nil || got.server.Version != 3 || !got.server.ForwardUserToken {
		t.Fatalf("the waiting change = %+v, %v; want version 3 on top of the stored version 2", got.server, got.err)
	}
	if n := f.versions(s.ID); n != 3 {
		t.Fatalf("versions = %d, want 3", n)
	}
}

// The same wait without force is a conflict: the writer built on version 1 and version 2 was stored meanwhile. The same
// holds for archive and delete, which also name the version.
func TestAChangeThatWaitsForTheRowLockIsAVersionConflictWhenTheVersionMoved(t *testing.T) {
	changes := map[string]func(f *fixture, id string) error{
		"update": func(f *fixture, id string) error {
			s := specOf(mcpservers.Server{Name: "weather", Title: "Weather", ForwardUserToken: true, Transport: "streamable_http", AuthType: "api_key", AuthConfig: map[string]string{"header": "X-Key"}})
			_, err := f.svc.Update(f.env.Ctx(), f.owner, id, s, mcpservers.ExpectVersion(1))
			return err
		},
		"archive": func(f *fixture, id string) error {
			_, err := f.svc.Archive(f.env.Ctx(), f.owner, id, mcpservers.ExpectVersion(1))
			return err
		},
		"delete": func(f *fixture, id string) error {
			return f.svc.Delete(f.env.Ctx(), f.owner, id, mcpservers.ExpectVersion(1))
		},
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			s := f.create(t, "weather")
			holder := f.holdWithNewVersion(t, s.ID)
			result := make(chan error, 1)
			go func() { result <- change(f, s.ID) }()
			f.waitUntilBlocked(t)
			if err := holder.Commit(f.env.Ctx()); err != nil {
				t.Fatal(err)
			}
			err := <-result
			var vc *core.VersionConflict
			if !errors.As(err, &vc) || vc.Current != 2 || vc.Attempted != 1 {
				t.Fatalf("the waiting %s = %v; want a VersionConflict at 2", name, err)
			}
			if n := f.versions(s.ID); n != 2 {
				t.Fatalf("versions = %d, want 2", n)
			}
			if _, err := f.svc.Get(f.env.Ctx(), f.owner, s.ID); err != nil {
				t.Fatalf("a refused %s changed the server: %v", name, err)
			}
		})
	}
}

// A sync that discovered the tools of a server while somebody changed its contract does not store them: they were
// discovered against an older version.
func TestASyncThatDiscoveredAgainstAnOlderVersionStoresNothing(t *testing.T) {
	f := newFixture(t)
	s := f.create(t, "weather")
	f.setCredential(t, s, "k")
	f.client.discovery = syncedTools()
	f.client.onDiscover = func() {
		moved := specOf(s)
		moved.ForwardUserToken = true
		if _, err := f.svc.Update(f.env.Ctx(), f.owner, s.ID, moved, mcpservers.ExpectVersion(1)); err != nil {
			t.Error(err)
		}
	}
	if _, err := f.svc.SyncTools(f.env.Ctx(), f.owner, s.ID, "dev"); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("SyncTools = %v, want a failed precondition that asks to sync again", err)
	}
	if n := f.env.Count(`SELECT count(*) FROM mcp_tools WHERE server_id = $1`, s.ID); n != 0 {
		t.Fatalf("%d tools stored from a stale discovery", n)
	}
}

// A writer of a binding that does not take the lock of the server (a health check recomputes the status of a binding under
// the row lock of the binding alone) may hold the binding. A change of the binding waits for it and is then judged against
// the version stored meanwhile: the lock of the binding is not made redundant by the lock of the server.
func TestAChangeOfABindingWaitsForTheRowLockOfTheBindingAndIsJudgedAgainstWhatWasStoredMeanwhile(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	s := f.create(t, "weather")
	b := f.binding(t, s.ID, "dev")
	holder, err := f.env.Admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Rollback(context.Background()) })
	if _, err := holder.Exec(ctx, `SELECT 1 FROM mcp_server_bindings WHERE id = $1 FOR UPDATE`, b.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := holder.Exec(ctx, `
		INSERT INTO mcp_server_binding_versions (account_id, binding_id, version, url, secret_ref)
		SELECT account_id, binding_id, 2, 'https://stored-meanwhile.example.test/mcp', secret_ref FROM mcp_server_binding_versions WHERE binding_id = $1 AND version = 1`, b.ID); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		_, err := f.svc.UpdateBinding(f.env.Ctx(), f.owner, s.ID, mcpservers.BindingSpec{Environment: "dev", URL: "https://built-on-version-1.example.test/mcp"}, mcpservers.ExpectVersion(1))
		result <- err
	}()
	f.waitUntilBlocked(t)
	select {
	case err := <-result:
		t.Fatalf("the change finished while the binding was locked: %v", err)
	default:
	}
	if err := holder.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var vc *core.VersionConflict
	if err := <-result; !errors.As(err, &vc) || vc.Current != 2 || vc.Attempted != 1 {
		t.Fatalf("the waiting change = %v; want a VersionConflict at 2", err)
	}
	if n := f.env.Count(`SELECT count(*) FROM mcp_server_binding_versions WHERE binding_id = $1`, b.ID); n != 2 {
		t.Fatalf("%d binding versions, want 2", n)
	}
}
