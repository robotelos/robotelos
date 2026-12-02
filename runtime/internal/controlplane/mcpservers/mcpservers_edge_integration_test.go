//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpservers_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/mcpservers"
)

// The edges of what the service takes: names at their limits, ids that do not exist, state changes that are repeated,
// a lock that is given in every combination, a context that is cancelled.

func TestAServerNameAtItsLimitsIsStoredAndNeverAnInternalError(t *testing.T) {
	f := newFixture(t)
	for _, name := range []string{"a", strings.Repeat("a", 64), "A1", "a.b_c-d", "0"} {
		if _, err := f.svc.Create(f.env.Ctx(), f.owner, spec(name), &mcpservers.BindingSpec{Environment: "dev", URL: devURL}); err != nil {
			t.Errorf("name %q was refused: %v", name, err)
		}
	}
	for _, name := range []string{"", strings.Repeat("a", 65), "ab\x00", "-a", "a-", "a b", "é", "a/b"} {
		if _, err := f.svc.Create(f.env.Ctx(), f.owner, spec(name), &mcpservers.BindingSpec{Environment: "dev", URL: devURL}); !errors.Is(err, core.ErrInvalid) {
			t.Errorf("name %q = %v, want an invalid argument", name, err)
		}
	}
	m := f.create(t, "keeps")
	if _, err := f.svc.Update(f.env.Ctx(), f.owner, m.ID, func() mcpservers.Spec { in := specOf(m); in.Name = strings.Repeat("a", 65); return in }(), mcpservers.Force()); !errors.Is(err, core.ErrInvalid) {
		t.Errorf("a rename to 65 characters = %v, want an invalid argument", err)
	}
}

func TestStateChangesThatAreRepeatedDoNothingTheSecondTime(t *testing.T) {
	f := newFixture(t)
	m := f.create(t, "weather")
	ctx := f.env.Ctx()
	archived, err := f.svc.Archive(ctx, f.owner, m.ID, mcpservers.Force())
	if err != nil || archived.ArchivedAt == nil {
		t.Fatalf("Archive = %+v, %v", archived, err)
	}
	again, err := f.svc.Archive(ctx, f.owner, m.ID, mcpservers.Force())
	if err != nil || again.ArchivedAt == nil || again.Version != archived.Version {
		t.Fatalf("a repeated Archive = %+v, %v: nothing may move", again, err)
	}
	back, err := f.svc.Unarchive(ctx, f.owner, m.ID, mcpservers.Force())
	if err != nil || back.ArchivedAt != nil || back.Version != archived.Version {
		t.Fatalf("Unarchive = %+v, %v", back, err)
	}
	if same, err := f.svc.Unarchive(ctx, f.owner, m.ID, mcpservers.Force()); err != nil || same.ArchivedAt != nil || same.Version != back.Version {
		t.Fatalf("a repeated Unarchive = %+v, %v", same, err)
	}
	if n := f.versions(m.ID); n != 1 {
		t.Fatalf("%d versions after archiving and unarchiving, want 1", n)
	}
	if err := f.svc.Delete(ctx, f.owner, m.ID, mcpservers.ExpectVersion(1)); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Delete(ctx, f.owner, m.ID, mcpservers.ExpectVersion(1)); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("a repeated Delete = %v, want ErrNotFound", err)
	}
	if _, err := f.svc.Archive(ctx, f.owner, m.ID, mcpservers.Force()); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Archive of a deleted server = %v, want ErrNotFound", err)
	}
}

func TestIdsThatAreNotServersAreNotFoundWhateverTheyLookLike(t *testing.T) {
	f := newFixture(t)
	for _, id := range []string{"", "not-an-id", "00000000-0000-0000-0000-000000000000", strings.Repeat("a", 500), "' OR 1=1 --"} {
		if _, err := f.svc.Get(f.env.Ctx(), f.owner, id); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("Get %q = %v, want ErrNotFound", id, err)
		}
		if _, err := f.svc.Update(f.env.Ctx(), f.owner, id, spec("x"), mcpservers.Force()); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("Update %q = %v, want ErrNotFound", id, err)
		}
		if err := f.svc.Delete(f.env.Ctx(), f.owner, id, mcpservers.Force()); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("Delete %q = %v, want ErrNotFound", id, err)
		}
	}
	m := f.create(t, "weather")
	if _, err := f.svc.Get(f.env.Ctx(), f.outsider, m.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Get of another account's server = %v, want ErrNotFound", err)
	}
}

func TestTheLockInEveryCombination(t *testing.T) {
	f := newFixture(t)
	m := f.create(t, "weather")
	next := specOf(m)
	next.ForwardUserToken = true
	var vc *core.VersionConflict
	for _, stale := range []int32{2, 9} {
		if _, err := f.svc.Update(f.env.Ctx(), f.owner, m.ID, next, mcpservers.ExpectVersion(stale)); !errors.As(err, &vc) {
			t.Errorf("expected_version %d = %v, want a VersionConflict", stale, err)
		}
	}
	// 0 and below are no version: an invalid argument, not a conflict, and nothing is stored.
	for _, bad := range []int32{0, -1} {
		if _, err := f.svc.Update(f.env.Ctx(), f.owner, m.ID, next, mcpservers.ExpectVersion(bad)); !errors.Is(err, core.ErrInvalid) || errors.Is(err, core.ErrConflict) {
			t.Errorf("expected_version %d = %v, want an invalid argument", bad, err)
		}
	}
	if vc.Current != 1 || vc.Attempted != 9 {
		t.Fatalf("the conflict says current %d, attempted %d", vc.Current, vc.Attempted)
	}
	if f.versions(m.ID) != 1 {
		t.Fatal("a refused update stored a version")
	}
	forced, err := f.svc.Update(f.env.Ctx(), f.owner, m.ID, next, mcpservers.ExpectVersion(9), mcpservers.Force())
	if err != nil || forced.Version != 2 {
		t.Fatalf("a forced update = %+v, %v", forced, err)
	}
	same, err := f.svc.Update(f.env.Ctx(), f.owner, m.ID, next, mcpservers.ExpectVersion(2))
	if err != nil || same.Version != 2 || f.versions(m.ID) != 2 {
		t.Fatalf("an unchanged update = %+v, %v, %d versions", same, err, f.versions(m.ID))
	}
}

func TestACancelledContextStoresNothing(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := context.WithCancel(f.env.Ctx())
	cancel()
	if _, err := f.svc.Create(ctx, f.owner, spec("weather"), &mcpservers.BindingSpec{Environment: "dev", URL: devURL}); err == nil {
		t.Fatal("Create with a cancelled context succeeded")
	}
	if n := f.env.Count(`SELECT count(*) FROM mcp_servers WHERE account_id = $1`, f.acct.ID); n != 0 {
		t.Fatalf("%d servers stored by a cancelled request", n)
	}
}

func TestListingHidesArchivedServersUnlessAsked(t *testing.T) {
	f := newFixture(t)
	a, b := f.create(t, "a"), f.create(t, "b")
	if _, err := f.svc.Archive(f.env.Ctx(), f.owner, b.ID, mcpservers.Force()); err != nil {
		t.Fatal(err)
	}
	active, err := f.listServers(f.env.Ctx(), f.reporter, false)
	if err != nil || len(active) != 1 || active[0].ID != a.ID {
		t.Fatalf("the active models = %+v, %v", active, err)
	}
	all, err := f.listServers(f.env.Ctx(), f.reporter, true)
	if err != nil || len(all) != 2 {
		t.Fatalf("all models = %+v, %v", all, err)
	}
	if other, err := f.listServers(f.env.Ctx(), f.outsider, true); err != nil || len(other) != 0 {
		t.Fatalf("the servers of another account = %+v, %v", other, err)
	}
}

func TestNewRefusesAMissingPool(t *testing.T) {
	if _, err := mcpservers.New(nil, nil, nil); err == nil {
		t.Fatal("New(nil) succeeded")
	}
}

func TestBindingEdges(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	m := f.create(t, "weather")
	for name, in := range map[string]mcpservers.BindingSpec{
		"no address":       {Environment: "stg"},
		"an unknown stage": {Environment: "qa", URL: devURL},
		"a long address":   {Environment: "stg", URL: "https://x.test/" + strings.Repeat("a", 2100)},
	} {
		if _, err := f.svc.CreateBinding(ctx, f.owner, m.ID, in); !errors.Is(err, core.ErrInvalid) {
			t.Errorf("%s = %v, want an invalid argument", name, err)
		}
	}
	if _, err := f.svc.CreateBinding(ctx, f.owner, "not-an-id", mcpservers.BindingSpec{Environment: "dev", URL: devURL}); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("a binding of a server that does not exist = %v, want ErrNotFound", err)
	}
	if _, err := f.svc.GetBinding(ctx, f.owner, m.ID, "prod"); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("a binding that does not exist = %v, want ErrNotFound", err)
	}
	if _, err := f.svc.UpdateBinding(ctx, f.owner, m.ID, mcpservers.BindingSpec{Environment: "prod", URL: devURL}, mcpservers.Force()); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("an update of a binding that does not exist = %v, want ErrNotFound", err)
	}
	if got, err := f.svc.GetBinding(ctx, f.owner, m.ID, ""); err != nil || got.Environment != "dev" {
		t.Errorf("an empty environment is dev: %+v, %v", got, err)
	}
	if list, _, err := f.svc.ListBindings(ctx, f.reporter, m.ID); err != nil || len(list) != 1 {
		t.Errorf("a reporter lists the bindings: %+v, %v", list, err)
	}
	if _, _, err := f.svc.ListBindings(ctx, f.reporter, "not-an-id"); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("the bindings of a server that does not exist = %v, want ErrNotFound", err)
	}
}

// listServers reads the first page of the account's servers, the way a caller inside the process does.
func (f *fixture) listServers(ctx context.Context, actor core.Actor, includeArchived bool) ([]mcpservers.Server, error) {
	got, err := f.svc.List(ctx, actor, mcpservers.ListParams{IncludeArchived: includeArchived})
	return got.Servers, err
}

// listTools reads the first page of the tools a server offers.
func (f *fixture) listTools(ctx context.Context, actor core.Actor, serverID string) ([]mcpservers.Tool, error) {
	got, err := f.svc.ListTools(ctx, actor, mcpservers.ToolsParams{ServerID: serverID})
	return got.Tools, err
}
