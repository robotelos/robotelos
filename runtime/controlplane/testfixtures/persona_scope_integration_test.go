//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package testfixtures_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/testfixtures"
)

// #676 acceptance 13: the scope of a stored persona is fixed. An update that names another scope is refused, with or
// without an expected version and with force, the refusal names the stored scope, and the row (scope, owner, version)
// and the audit trail stay as they were. An empty scope or the stored one is accepted.
func TestAnUpdateThatNamesAnotherScopeIsRefused(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	for _, c := range []struct{ stored, other string }{{"team", "personal"}, {"personal", "team"}} {
		spec := personaSpec(c.stored + " caller")
		spec.Scope = c.stored
		created, err := f.svc.CreatePersona(ctx, f.developer, spec)
		if err != nil {
			t.Fatal(err)
		}
		before := personaAudit(t, f, created.ID)
		moved := spec
		moved.Scope = c.other
		moved.Description = "also changes a field, so the save is not a no-op"
		for name, opts := range map[string][]testfixtures.Option{
			"on the current version": {testfixtures.ExpectVersion(1)},
			"without a version":      nil,
			"forced":                 {testfixtures.Force()},
		} {
			_, err := f.svc.UpdatePersona(ctx, f.developer, created.ID, moved, opts...)
			if !errors.Is(err, core.ErrInvalid) || !strings.Contains(err.Error(), "is "+c.stored) {
				t.Errorf("%s persona moved to %s %s = %v, want invalid naming the stored scope %s", c.stored, c.other, name, err, c.stored)
			}
		}
		got, err := f.svc.GetPersona(ctx, f.developer, created.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Scope != created.Scope || got.OwnerUserID != created.OwnerUserID || got.Version != 1 || got.Description != created.Description {
			t.Errorf("%s persona after the refused moves: %+v, want it unchanged", c.stored, got)
		}
		if after := personaAudit(t, f, created.ID); len(after) != len(before) {
			t.Errorf("%s persona: the refused moves wrote audit records: %v, before %v", c.stored, after, before)
		}

		// Positive control: the stored scope and an empty one are accepted and keep the scope and the owner.
		kept := spec
		kept.Description = "kept scope"
		got, err = f.svc.UpdatePersona(ctx, f.developer, created.ID, kept, testfixtures.ExpectVersion(1))
		if err != nil || got.Version != 2 || got.Scope != c.stored || got.OwnerUserID != created.OwnerUserID {
			t.Fatalf("%s persona saved with its own scope = %+v, %v", c.stored, got, err)
		}
		empty := spec
		empty.Scope, empty.Description = "", "empty scope"
		got, err = f.svc.UpdatePersona(ctx, f.developer, created.ID, empty, testfixtures.Force())
		if err != nil || got.Version != 3 || got.Scope != c.stored || got.OwnerUserID != created.OwnerUserID {
			t.Fatalf("%s persona saved with an empty scope = %+v, %v", c.stored, got, err)
		}
	}
}

// The scope refusal comes after the permission check and the visibility of the row: a caller who may not write gets
// forbidden, and a member who cannot see another member's personal persona gets not found, neither learns its scope.
func TestTheScopeRefusalTellsNothingToACallerWithoutAccess(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	spec := personaSpec("private caller")
	spec.Scope = "personal"
	created, err := f.svc.CreatePersona(ctx, f.developer, spec)
	if err != nil {
		t.Fatal(err)
	}
	moved := spec
	moved.Scope = "team"
	if _, err := f.svc.UpdatePersona(ctx, f.reporter, created.ID, moved, testfixtures.Force()); !errors.Is(err, core.ErrForbidden) {
		t.Errorf("reporter moving a personal persona = %v, want forbidden", err)
	}
	other := core.Actor{UserID: f.account.NewMember("developer").ID, AccountID: f.account.ID}
	if _, err := f.svc.UpdatePersona(ctx, other, created.ID, moved, testfixtures.Force()); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("another developer moving a hidden personal persona = %v, want not found", err)
	}
}

// #676 acceptance 7: a delete built on a stale read (expected version 2 while the row is at 3) is refused and the row
// remains.
func TestADeleteOnAStaleVersionIsRefusedAndTheRowRemains(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	spec := personaSpec("stale caller")
	created, err := f.svc.CreatePersona(ctx, f.developer, spec)
	if err != nil {
		t.Fatal(err)
	}
	for _, description := range []string{"second", "third"} {
		spec.Description = description
		if _, err := f.svc.UpdatePersona(ctx, f.developer, created.ID, spec, testfixtures.Force()); err != nil {
			t.Fatal(err)
		}
	}
	err = f.svc.DeletePersona(ctx, f.developer, created.ID, testfixtures.ExpectVersion(2))
	var conflict *core.VersionConflict
	if !errors.Is(err, core.ErrConflict) || !errors.As(err, &conflict) || conflict.Current != 3 {
		t.Fatalf("delete on version 2 of a version 3 persona = %v, want a version conflict naming 3", err)
	}
	if got, err := f.svc.GetPersona(ctx, f.developer, created.ID); err != nil || got.Version != 3 {
		t.Fatalf("after the refused delete: %+v, %v; want the row at version 3", got, err)
	}
}
