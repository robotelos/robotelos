//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package skills_test

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/skills"
)

// Many callers at once, on the real database: what the lock and the unique names promise holds whoever is first. These
// tests are meant to run under -race (make test-race-control).

const racers = 8

func TestConcurrentUpdatesOnOneVersionLetExactlyOneWin(t *testing.T) {
	f := newFixture(t)
	p := f.create(t, f.owner, spec("greeter"))
	errs := make([]error, racers)
	var wg sync.WaitGroup
	for i := range racers {
		wg.Go(func() {
			in := spec("greeter")
			in.Instructions = fmt.Sprintf("instructions of writer %d", i)
			_, errs[i] = f.svc.Update(f.env.Ctx(), f.owner, p.ID, in, skills.ExpectVersion(1))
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
	if won != 1 || f.versions(p.ID) != 2 {
		t.Fatalf("%d updates won and %d versions exist, want 1 and 2", won, f.versions(p.ID))
	}
	if got := f.get(t, f.owner, p.ID, 0); got.Version != 2 {
		t.Fatalf("current version = %d, want 2", got.Version)
	}
}

func TestConcurrentCreatesOfOneNameStoreOneAndRefuseTheRest(t *testing.T) {
	f := newFixture(t)
	errs := make([]error, racers)
	var wg sync.WaitGroup
	for i := range racers {
		wg.Go(func() { _, errs[i] = f.svc.Create(f.env.Ctx(), f.owner, spec("greeter")) })
	}
	wg.Wait()
	stored := 0
	for _, err := range errs {
		switch {
		case err == nil:
			stored++
		case !errors.Is(err, skills.ErrNameTaken):
			t.Fatalf("a loser must get ErrNameTaken: %v", err)
		}
	}
	if n := f.env.Count(`SELECT count(*) FROM skills WHERE account_id = $1 AND name = 'greeter'`, f.acct.ID); stored != 1 || n != 1 {
		t.Fatalf("%d creates succeeded and %d skills exist, want 1 and 1", stored, n)
	}
}

func TestConcurrentDuplicatesTakeDistinctNames(t *testing.T) {
	f := newFixture(t)
	p := f.create(t, f.owner, spec("greeter"))
	names := make([]string, racers)
	errs := make([]error, racers)
	var wg sync.WaitGroup
	for i := range racers {
		wg.Go(func() {
			c, err := f.svc.Duplicate(f.env.Ctx(), f.owner, p.ID)
			names[i], errs[i] = c.Name, err
		})
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatalf("a duplicate must find a free name, not fail: %v", err)
		}
	}
	slices.Sort(names)
	if len(slices.Compact(slices.Clone(names))) != racers {
		t.Fatalf("copies share a name: %v", names)
	}
	if n := f.env.Count(`SELECT count(*) FROM skills WHERE account_id = $1`, f.acct.ID); n != racers+1 {
		t.Fatalf("%d skills exist, want %d", n, racers+1)
	}
}

// A delete and an update that both built on version 1: exactly one of them is the first, and the other is told so: the
// update that lost finds no skill, the delete that lost finds a version that moved.
func TestAConcurrentDeleteAndUpdateLeaveOneConsistentEnd(t *testing.T) {
	f := newFixture(t)
	for round := range 12 {
		p := f.create(t, f.owner, spec(fmt.Sprintf("greeter-%d", round)))
		var updateErr, deleteErr error
		var wg sync.WaitGroup
		wg.Go(func() {
			in := spec(p.Name)
			in.Instructions = "changed"
			_, updateErr = f.svc.Update(f.env.Ctx(), f.owner, p.ID, in, skills.ExpectVersion(1))
		})
		wg.Go(func() { deleteErr = f.svc.Delete(f.env.Ctx(), f.owner, p.ID, skills.ExpectVersion(1)) })
		wg.Wait()

		var vc *core.VersionConflict
		exists := f.env.Count(`SELECT count(*) FROM skills WHERE id = $1`, p.ID) == 1
		switch {
		case updateErr == nil && deleteErr != nil:
			if !exists || !errors.As(deleteErr, &vc) {
				t.Fatalf("round %d: the update won; the delete = %v, skill exists %v", round, deleteErr, exists)
			}
		case deleteErr == nil && updateErr != nil:
			if exists || !errors.Is(updateErr, core.ErrNotFound) {
				t.Fatalf("round %d: the delete won; the update = %v, skill exists %v", round, updateErr, exists)
			}
			if n := f.versions(p.ID); n != 0 {
				t.Fatalf("round %d: %d versions of a deleted skill remain", round, n)
			}
		default:
			t.Fatalf("round %d: update = %v, delete = %v: exactly one must win", round, updateErr, deleteErr)
		}
	}
}
