//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/models"
)

// The edges of what the service takes: names at their limits, ids that do not exist, state changes that are repeated,
// a lock that is given in every combination, a context that is cancelled.

func TestAModelNameAtItsLimitsIsStoredAndNeverAnInternalError(t *testing.T) {
	f := newFixture(t)
	for _, name := range []string{"a", strings.Repeat("a", 64), "GPT 4.1 (prod)", "é世界", strings.Repeat("é", 64)} {
		if _, err := f.svc.Create(f.env.Ctx(), f.owner, spec(name)); err != nil {
			t.Errorf("name %q was refused: %v", name, err)
		}
	}
	for _, name := range []string{"", strings.Repeat("a", 65), "ab\x00"} {
		if _, err := f.svc.Create(f.env.Ctx(), f.owner, spec(name)); !errors.Is(err, core.ErrInvalid) && err != nil && !strings.Contains(err.Error(), "invalid") {
			t.Errorf("name %q = %v, want it stored or refused as invalid", name, err)
		}
	}
}

func TestStateChangesThatAreRepeatedDoNothingTheSecondTime(t *testing.T) {
	f := newFixture(t)
	m := f.create(t, "gpt")
	ctx := f.env.Ctx()
	archived, err := f.svc.Archive(ctx, f.owner, m.ID, models.Force())
	if err != nil || archived.IsActive {
		t.Fatalf("Archive = %+v, %v", archived, err)
	}
	again, err := f.svc.Archive(ctx, f.owner, m.ID, models.Force())
	if err != nil || again.IsActive || again.Version != archived.Version {
		t.Fatalf("a repeated Archive = %+v, %v: nothing may move", again, err)
	}
	back, err := f.svc.Unarchive(ctx, f.owner, m.ID, models.Force())
	if err != nil || !back.IsActive || back.Version != archived.Version {
		t.Fatalf("Unarchive = %+v, %v", back, err)
	}
	if same, err := f.svc.Unarchive(ctx, f.owner, m.ID, models.Force()); err != nil || !same.IsActive || same.Version != back.Version {
		t.Fatalf("a repeated Unarchive = %+v, %v", same, err)
	}
	if n := f.versions(m.ID); n != 1 {
		t.Fatalf("%d versions after archiving and unarchiving, want 1", n)
	}
	if err := f.svc.Delete(ctx, f.owner, m.ID, models.ExpectVersion(1)); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Delete(ctx, f.owner, m.ID, models.ExpectVersion(1)); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("a repeated Delete = %v, want ErrNotFound", err)
	}
	if _, err := f.svc.Archive(ctx, f.owner, m.ID, models.Force()); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Archive of a deleted model = %v, want ErrNotFound", err)
	}
}

func TestIdsThatAreNotModelsAreNotFoundWhateverTheyLookLike(t *testing.T) {
	f := newFixture(t)
	for _, id := range []string{"", "not-an-id", "00000000-0000-0000-0000-000000000000", strings.Repeat("a", 500), "' OR 1=1 --"} {
		if _, err := f.svc.Get(f.env.Ctx(), f.owner, id); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("Get %q = %v, want ErrNotFound", id, err)
		}
		if _, err := f.svc.Update(f.env.Ctx(), f.owner, id, spec("x"), models.Force()); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("Update %q = %v, want ErrNotFound", id, err)
		}
		if err := f.svc.Delete(f.env.Ctx(), f.owner, id, models.Force()); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("Delete %q = %v, want ErrNotFound", id, err)
		}
	}
	m := f.create(t, "gpt")
	if _, err := f.svc.Get(f.env.Ctx(), f.outsider, m.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Get of another account's model = %v, want ErrNotFound", err)
	}
}

func TestTheLockInEveryCombination(t *testing.T) {
	f := newFixture(t)
	m := f.create(t, "gpt")
	next := specOf(m)
	next.ProviderModelID = "gpt-5"
	var vc *core.VersionConflict
	for _, stale := range []int32{2, 9} {
		if _, err := f.svc.Update(f.env.Ctx(), f.owner, m.ID, next, models.ExpectVersion(stale)); !errors.As(err, &vc) {
			t.Errorf("expected_version %d = %v, want a VersionConflict", stale, err)
		}
	}
	// 0 and below are no version: an invalid argument, not a conflict, and nothing is stored.
	for _, bad := range []int32{0, -1} {
		if _, err := f.svc.Update(f.env.Ctx(), f.owner, m.ID, next, models.ExpectVersion(bad)); !errors.Is(err, core.ErrInvalid) || errors.Is(err, core.ErrConflict) {
			t.Errorf("expected_version %d = %v, want an invalid argument", bad, err)
		}
	}
	if vc.Current != 1 || vc.Attempted != 9 {
		t.Fatalf("the conflict says current %d, attempted %d", vc.Current, vc.Attempted)
	}
	if f.versions(m.ID) != 1 {
		t.Fatal("a refused update stored a version")
	}
	forced, err := f.svc.Update(f.env.Ctx(), f.owner, m.ID, next, models.ExpectVersion(9), models.Force())
	if err != nil || forced.Version != 2 {
		t.Fatalf("a forced update = %+v, %v", forced, err)
	}
	same, err := f.svc.Update(f.env.Ctx(), f.owner, m.ID, next, models.ExpectVersion(2))
	if err != nil || same.Version != 2 || f.versions(m.ID) != 2 {
		t.Fatalf("an unchanged update = %+v, %v, %d versions", same, err, f.versions(m.ID))
	}
}

func TestACancelledContextStoresNothing(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := context.WithCancel(f.env.Ctx())
	cancel()
	if _, err := f.svc.Create(ctx, f.owner, spec("gpt")); err == nil {
		t.Fatal("Create with a cancelled context succeeded")
	}
	if n := f.env.Count(`SELECT count(*) FROM ai_models WHERE account_id = $1`, f.acct.ID); n != 0 {
		t.Fatalf("%d models stored by a cancelled request", n)
	}
}

func TestListingHidesArchivedModelsUnlessAsked(t *testing.T) {
	f := newFixture(t)
	a, b := f.create(t, "a"), f.create(t, "b")
	if _, err := f.svc.Archive(f.env.Ctx(), f.owner, b.ID, models.Force()); err != nil {
		t.Fatal(err)
	}
	active, err := f.listModels(f.env.Ctx(), f.reporter, false)
	if err != nil || len(active) != 1 || active[0].ID != a.ID {
		t.Fatalf("the active models = %+v, %v", active, err)
	}
	all, err := f.listModels(f.env.Ctx(), f.reporter, true)
	if err != nil || len(all) != 2 {
		t.Fatalf("all models = %+v, %v", all, err)
	}
	if other, err := f.listModels(f.env.Ctx(), f.outsider, true); err != nil || len(other) != 0 {
		t.Fatalf("the models of another account = %+v, %v", other, err)
	}
}

func TestNewRefusesAMissingPool(t *testing.T) {
	if _, err := models.New(nil, nil); err == nil {
		t.Fatal("New(nil) succeeded")
	}
}

// listModels reads the first page of the account's models, the way a caller inside the process does.
func (f *fixture) listModels(ctx context.Context, actor core.Actor, includeArchived bool) ([]models.Model, error) {
	got, err := f.svc.List(ctx, actor, models.ListParams{IncludeArchived: includeArchived})
	return got.Models, err
}
