//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models_test

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/models"
)

// Many callers at once, on the real database: what the lock and the unique names promise holds whoever is first. These
// tests are meant to run under -race (make test-race-control).

const racers = 8

func TestConcurrentUpdatesOnOneVersionLetExactlyOneWin(t *testing.T) {
	f := newFixture(t)
	m := f.create(t, "gpt")
	errs := make([]error, racers)
	var wg sync.WaitGroup
	for i := range racers {
		wg.Go(func() {
			in := specOf(m)
			in.ProviderModelID = fmt.Sprintf("model-of-writer-%d", i)
			_, errs[i] = f.svc.Update(f.env.Ctx(), f.owner, m.ID, in, models.ExpectVersion(1))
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
		wg.Go(func() { _, errs[i] = f.svc.Create(f.env.Ctx(), f.owner, spec("gpt")) })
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
	if n := f.env.Count(`SELECT count(*) FROM ai_models WHERE account_id = $1 AND name = 'gpt'`, f.acct.ID); stored != 1 || n != 1 {
		t.Fatalf("%d creates succeeded and %d rows exist, want 1 and 1", stored, n)
	}
}

// A delete and an update that both built on version 1: exactly one of them is the first, and the other is told so: the
// update that lost finds nothing, the delete that lost finds a version that moved.
func TestAConcurrentDeleteAndUpdateLeaveOneConsistentEnd(t *testing.T) {
	f := newFixture(t)
	for round := range 12 {
		m := f.create(t, fmt.Sprintf("gpt-%d", round))
		var updateErr, deleteErr error
		var wg sync.WaitGroup
		wg.Go(func() {
			in := specOf(m)
			in.ProviderModelID = "changed-model"
			_, updateErr = f.svc.Update(f.env.Ctx(), f.owner, m.ID, in, models.ExpectVersion(1))
		})
		wg.Go(func() { deleteErr = f.svc.Delete(f.env.Ctx(), f.owner, m.ID, models.ExpectVersion(1)) })
		wg.Wait()

		var vc *core.VersionConflict
		exists := f.env.Count(`SELECT count(*) FROM ai_models WHERE id = $1`, m.ID) == 1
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
