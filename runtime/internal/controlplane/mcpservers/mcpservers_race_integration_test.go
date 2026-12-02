//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpservers_test

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/mcpservers"
)

// Many callers at once, on the real database: what the lock and the unique names promise holds whoever is first. These
// tests are meant to run under -race (make test-race-control).

const racers = 8

func TestConcurrentUpdatesOnOneVersionLetExactlyOneWin(t *testing.T) {
	f := newFixture(t)
	m := f.create(t, "weather")
	errs := make([]error, racers)
	var wg sync.WaitGroup
	for i := range racers {
		wg.Go(func() {
			in := specOf(m)
			in.AuthConfig = map[string]string{"header": fmt.Sprintf("X-Writer-%d", i)}
			_, errs[i] = f.svc.Update(f.env.Ctx(), f.owner, m.ID, in, mcpservers.ExpectVersion(1))
		})
	}
	wg.Wait()
	won := 0
	for _, err := range errs {
		var vc *core.VersionConflict
		switch {
		case err == nil:
			won++
		case !errors.As(err, &vc):
			t.Fatalf("a loser must get a VersionConflict: %v", err)
		}
	}
	if won != 1 || f.versions(m.ID) != 2 {
		t.Fatalf("%d updates won and %d versions exist, want 1 and 2", won, f.versions(m.ID))
	}
}

func TestConcurrentCreatesOfOneNameStoreOneAndRefuseTheRest(t *testing.T) {
	f := newFixture(t)
	errs := make([]error, racers)
	var wg sync.WaitGroup
	for i := range racers {
		wg.Go(func() {
			_, errs[i] = f.svc.Create(f.env.Ctx(), f.owner, spec("weather"), &mcpservers.BindingSpec{Environment: "dev", URL: devURL})
		})
	}
	wg.Wait()
	stored := 0
	for _, err := range errs {
		switch {
		case err == nil:
			stored++
		case !errors.Is(err, core.ErrConflict):
			t.Fatalf("a loser must get a conflict: %v", err)
		}
	}
	if n := f.env.Count(`SELECT count(*) FROM mcp_servers WHERE account_id = $1 AND name = 'weather'`, f.acct.ID); stored != 1 || n != 1 {
		t.Fatalf("%d creates succeeded and %d rows exist, want 1 and 1", stored, n)
	}
}

// A delete and an update that both built on version 1: exactly one of them is the first, and the other is told so: the
// update that lost finds nothing, the delete that lost finds a version that moved.
func TestAConcurrentDeleteAndUpdateLeaveOneConsistentEnd(t *testing.T) {
	f := newFixture(t)
	for round := range 12 {
		m := f.create(t, fmt.Sprintf("weather-%d", round))
		var updateErr, deleteErr error
		var wg sync.WaitGroup
		wg.Go(func() {
			in := specOf(m)
			in.ForwardUserToken = true
			_, updateErr = f.svc.Update(f.env.Ctx(), f.owner, m.ID, in, mcpservers.ExpectVersion(1))
		})
		wg.Go(func() { deleteErr = f.svc.Delete(f.env.Ctx(), f.owner, m.ID, mcpservers.ExpectVersion(1)) })
		wg.Wait()

		var vc *core.VersionConflict
		exists := f.env.Count(`SELECT count(*) FROM mcp_servers WHERE id = $1`, m.ID) == 1
		switch {
		case updateErr == nil && deleteErr != nil:
			if !exists || !errors.As(deleteErr, &vc) {
				t.Fatalf("round %d: the update won; the delete = %v, row exists %v", round, deleteErr, exists)
			}
		case deleteErr == nil && updateErr != nil:
			if exists || !errors.Is(updateErr, core.ErrNotFound) {
				t.Fatalf("round %d: the delete won; the update = %v, row exists %v", round, updateErr, exists)
			}
			if n := f.versions(m.ID); n != 0 {
				t.Fatalf("round %d: %d versions of a deleted row remain", round, n)
			}
		default:
			t.Fatalf("round %d: update = %v, delete = %v: exactly one must win", round, updateErr, deleteErr)
		}
	}
}

// N writers that built on the same version of a binding: exactly one stores the next version, and the others are told the
// binding moved.
func TestConcurrentChangesOfOneBindingLetExactlyOneWin(t *testing.T) {
	f := newFixture(t)
	m := f.create(t, "weather")
	b := f.binding(t, m.ID, "dev")
	errs := make([]error, racers)
	var wg sync.WaitGroup
	for i := range racers {
		wg.Go(func() {
			_, errs[i] = f.svc.UpdateBinding(f.env.Ctx(), f.owner, m.ID,
				mcpservers.BindingSpec{Environment: "dev", URL: fmt.Sprintf("https://writer-%d.example.test/mcp", i)}, mcpservers.ExpectVersion(b.Version))
		})
	}
	wg.Wait()
	won := 0
	for _, err := range errs {
		var vc *core.VersionConflict
		switch {
		case err == nil:
			won++
		case !errors.As(err, &vc) || vc.Current != 2:
			t.Fatalf("a loser must get a VersionConflict at 2: %v", err)
		}
	}
	if n := f.env.Count(`SELECT count(*) FROM mcp_server_binding_versions WHERE binding_id = $1`, b.ID); won != 1 || n != 2 {
		t.Fatalf("%d changes won and %d binding versions exist, want 1 and 2", won, n)
	}
}

// Two environments are changed independently: writers on different bindings of one server do not block each other's
// numbers.
func TestChangesOfDifferentBindingsDoNotConflict(t *testing.T) {
	f := newFixture(t)
	m := f.create(t, "weather")
	if _, err := f.svc.CreateBinding(f.env.Ctx(), f.owner, m.ID, mcpservers.BindingSpec{Environment: "stg", URL: devURL}); err != nil {
		t.Fatal(err)
	}
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i, env := range []string{"dev", "stg"} {
		wg.Go(func() {
			_, errs[i] = f.svc.UpdateBinding(f.env.Ctx(), f.owner, m.ID, mcpservers.BindingSpec{Environment: env, URL: "https://" + env + ".moved.example.test"}, mcpservers.ExpectVersion(1))
		})
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("the change of binding %d: %v", i, err)
		}
	}
}

// A binding deleted while its address is changed: one of them is first, and the other finds that out.
func TestAConcurrentDeleteAndUpdateOfABindingLeaveOneConsistentEnd(t *testing.T) {
	f := newFixture(t)
	for round := range 8 {
		m := f.create(t, fmt.Sprintf("weather-%d", round))
		var updateErr, deleteErr error
		var wg sync.WaitGroup
		wg.Go(func() {
			_, updateErr = f.svc.UpdateBinding(f.env.Ctx(), f.owner, m.ID, mcpservers.BindingSpec{Environment: "dev", URL: "https://changed.example.test/mcp"}, mcpservers.ExpectVersion(1))
		})
		wg.Go(func() {
			deleteErr = f.svc.DeleteBinding(f.env.Ctx(), f.owner, m.ID, "dev", mcpservers.ExpectVersion(1))
		})
		wg.Wait()
		var vc *core.VersionConflict
		exists := f.env.Count(`SELECT count(*) FROM mcp_server_bindings WHERE server_id = $1`, m.ID) == 1
		switch {
		case updateErr == nil && deleteErr != nil:
			if !exists || !errors.As(deleteErr, &vc) {
				t.Fatalf("round %d: the update won; the delete = %v, binding exists %v", round, deleteErr, exists)
			}
		case deleteErr == nil && updateErr != nil:
			if exists || !errors.Is(updateErr, core.ErrNotFound) {
				t.Fatalf("round %d: the delete won; the update = %v, binding exists %v", round, updateErr, exists)
			}
		default:
			t.Fatalf("round %d: update = %v, delete = %v: exactly one must win", round, updateErr, deleteErr)
		}
	}
}

// Syncs through two environments at once store a version only once for the same catalog.
func TestConcurrentSyncsOfOneCatalogStoreOneVersion(t *testing.T) {
	f := newFixture(t)
	m := f.create(t, "weather")
	f.setCredential(t, m, "k")
	f.client.discovery = syncedTools()
	errs := make([]error, racers)
	var wg sync.WaitGroup
	for i := range racers {
		wg.Go(func() { _, errs[i] = f.svc.SyncTools(f.env.Ctx(), f.owner, m.ID, "dev") })
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil && !errors.Is(err, core.ErrFailedPrecondition) {
			t.Fatalf("a sync that lost must ask to sync again, not fail otherwise: %v", err)
		}
	}
	if n := f.versions(m.ID); n != 2 {
		t.Fatalf("%d server versions after concurrent syncs of one catalog, want 2", n)
	}
	if n := f.env.Count(`SELECT count(*) FROM mcp_tools WHERE server_id = $1`, m.ID); n != 2 {
		t.Fatalf("%d tools stored, want 2", n)
	}
}
