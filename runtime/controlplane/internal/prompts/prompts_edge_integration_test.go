//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package prompts_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/core/page"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/prompts"
)

// The edges of what the service takes: names at their limits, scopes and members, versions that do not exist, a context
// that is cancelled, a request that is repeated.

func TestNamesAtTheirLimitsAreStoredOrRefusedAsInvalidAndNeverAsAnInternalError(t *testing.T) {
	f := newFixture(t)
	for name, ok := range map[string]bool{
		"a": true, strings.Repeat("a", 64): true, "a-b-c": true, "0": true,
		"": false, strings.Repeat("a", 65): false, "A": false, "a--b": false, "-a": false, "a-": false, "é": false, "a b": false,
		"a_b": false, "ab\x00": false, "a/b": false, "a\nb": false,
	} {
		_, err := f.svc.Create(f.env.Ctx(), f.owner, spec(name))
		switch {
		case ok && err != nil:
			t.Errorf("name %q was refused: %v", name, err)
		case !ok && !errors.Is(err, core.ErrInvalid):
			t.Errorf("name %q = %v, want an invalid argument", name, err)
		}
	}
}

func TestScopesShareOneSpaceOfNamesAndKeepTheirOwnersApart(t *testing.T) {
	f := newFixture(t)
	team := f.create(t, f.owner, spec("greeter"))
	mine := spec("greeter")
	mine.Scope = "personal"
	// The name of a team prompt is taken for every personal prompt of the account (#227).
	if _, err := f.svc.Create(f.env.Ctx(), f.developer, mine); !errors.Is(err, prompts.ErrNameTaken) {
		t.Fatalf("a personal prompt of a team prompt's name = %v, want ErrNameTaken", err)
	}
	mine.Name = "my-greeter"
	own := f.create(t, f.developer, mine)
	if _, err := f.svc.Create(f.env.Ctx(), f.developer2, mine); !errors.Is(err, prompts.ErrNameTaken) {
		t.Fatalf("another member's personal prompt of that name = %v, want ErrNameTaken", err)
	}
	mine.Name = "their-greeter"
	other := f.create(t, f.developer2, mine)
	if _, err := f.svc.Create(f.env.Ctx(), f.developer2, mine); !errors.Is(err, prompts.ErrNameTaken) {
		t.Fatalf("a second personal prompt of that name of the same member = %v, want ErrNameTaken", err)
	}
	if own.OwnerUserID != f.developer.UserID || other.OwnerUserID != f.developer2.UserID || team.OwnerUserID != "" {
		t.Fatalf("owners: team %q, own %q, other %q", team.OwnerUserID, own.OwnerUserID, other.OwnerUserID)
	}
	// A personal prompt does not exist for anyone else, not even the owner of the account.
	for _, actor := range []core.Actor{f.owner, f.maintainer, f.developer2, f.outsider} {
		if _, err := f.svc.Get(f.env.Ctx(), actor, own.ID, 0); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("Get of a personal prompt by %s = %v, want ErrNotFound", actor.UserID, err)
		}
		if err := f.svc.Delete(f.env.Ctx(), actor, own.ID, prompts.Force()); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("Delete of a personal prompt by %s = %v, want ErrNotFound", actor.UserID, err)
		}
	}
	list, err := f.svc.List(f.env.Ctx(), f.owner, prompts.ListParams{})
	if err != nil || list.Total != 1 {
		t.Fatalf("the owner's list = %+v, %v: only the team prompt", list, err)
	}
	if list, err = f.svc.List(f.env.Ctx(), f.developer, prompts.ListParams{}); err != nil || list.Total != 2 {
		t.Fatalf("the developer's list = %+v, %v: the team prompt and their own", list, err)
	}
}

func TestVersionsThatDoNotExistAreNotFoundAndARepeatedDeleteIsToo(t *testing.T) {
	f := newFixture(t)
	p := f.create(t, f.owner, spec("greeter"))
	for _, v := range []int32{-1, 2, 99} {
		if _, err := f.svc.Get(f.env.Ctx(), f.owner, p.ID, v); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("Get version %d = %v, want ErrNotFound", v, err)
		}
	}
	for _, id := range []string{"", "not-an-id", "00000000-0000-0000-0000-000000000000", strings.Repeat("a", 500)} {
		if _, err := f.svc.Get(f.env.Ctx(), f.owner, id, 0); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("Get %q = %v, want ErrNotFound", id, err)
		}
	}
	if err := f.svc.Delete(f.env.Ctx(), f.owner, p.ID, prompts.ExpectVersion(1)); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Delete(f.env.Ctx(), f.owner, p.ID, prompts.ExpectVersion(1)); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("a repeated Delete = %v, want ErrNotFound", err)
	}
}

func TestTheLockNamesTheVersionAndForceOverridesIt(t *testing.T) {
	f := newFixture(t)
	p := f.create(t, f.owner, spec("greeter"))
	next := spec("greeter")
	next.Content = "second"
	var vc *core.VersionConflict
	for _, bad := range []int32{2, 7} {
		if _, err := f.svc.Update(f.env.Ctx(), f.owner, p.ID, next, prompts.ExpectVersion(bad)); !errors.As(err, &vc) {
			t.Errorf("expected_version %d = %v, want a VersionConflict", bad, err)
		}
	}
	// 0 and below are no version: an invalid argument, not a conflict.
	for _, bad := range []int32{0, -3} {
		if _, err := f.svc.Update(f.env.Ctx(), f.owner, p.ID, next, prompts.ExpectVersion(bad)); !errors.Is(err, core.ErrInvalid) || errors.Is(err, core.ErrConflict) {
			t.Errorf("expected_version %d = %v, want an invalid argument", bad, err)
		}
	}
	if f.versions(p.ID) != 1 {
		t.Fatal("a refused update stored a version")
	}
	// Both given: the force wins, as the API's own rule is "a version or force".
	saved, err := f.svc.Update(f.env.Ctx(), f.owner, p.ID, next, prompts.ExpectVersion(9), prompts.Force())
	if err != nil || saved.Prompt.Version != 2 {
		t.Fatalf("a forced update = %+v, %v", saved, err)
	}
	// The same spec again, on the version it produced, stores nothing and moves nothing.
	again, err := f.svc.Update(f.env.Ctx(), f.owner, p.ID, next, prompts.ExpectVersion(2))
	if err != nil || again.Prompt.Version != 2 || f.versions(p.ID) != 2 {
		t.Fatalf("an unchanged update = %+v, %v, %d versions", again, err, f.versions(p.ID))
	}
}

func TestACancelledContextStoresNothing(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := context.WithCancel(f.env.Ctx())
	cancel()
	if _, err := f.svc.Create(ctx, f.owner, spec("greeter")); err == nil {
		t.Fatal("Create with a cancelled context succeeded")
	}
	if n := f.env.Count(`SELECT count(*) FROM prompts WHERE account_id = $1`, f.acct.ID); n != 0 {
		t.Fatalf("%d prompts stored by a cancelled request", n)
	}
	p := f.create(t, f.owner, spec("greeter"))
	if err := f.svc.Delete(ctx, f.owner, p.ID, prompts.Force()); err == nil || f.env.Count(`SELECT count(*) FROM prompts WHERE id = $1`, p.ID) != 1 {
		t.Fatalf("Delete with a cancelled context = %v: the prompt must stay", err)
	}
}

func TestListingAtItsEdges(t *testing.T) {
	f := newFixture(t)
	for _, n := range []string{"a", "b", "c", "d", "e"} {
		f.create(t, f.owner, spec(n))
	}
	// A list called inside the process without a page reads the first page in the default order; the token, the sizes
	// and the order_by of a request are the business of package page and are walked through the REST gateway.
	for name, tc := range map[string]struct {
		params prompts.ListParams
		wantIn int
	}{
		"the defaults":              {prompts.ListParams{}, 5},
		"a page of one":             {prompts.ListParams{Page: page.First(prompts.PageSpec, 1)}, 1},
		"a page of zero":            {prompts.ListParams{Page: page.First(prompts.PageSpec, 0)}, 1},
		"a huge page":               {prompts.ListParams{Page: page.First(prompts.PageSpec, 1<<30)}, 5},
		"a query that matches none": {prompts.ListParams{Query: "zzz"}, 0},
		"a query of wildcards":      {prompts.ListParams{Query: "%_\\"}, 0},
	} {
		got, err := f.svc.List(f.env.Ctx(), f.owner, tc.params)
		if err != nil || len(got.Prompts) != tc.wantIn {
			t.Errorf("%s: %d prompts, %v; want %d", name, len(got.Prompts), err, tc.wantIn)
		}
	}
}

func TestNewRefusesAMissingPool(t *testing.T) {
	if _, err := prompts.New(nil); err == nil {
		t.Fatal("New(nil) succeeded")
	}
}

// listVersions reads all the versions of one prompt, the newest first, the way a caller inside the process does.
func (f *fixture) listVersions(ctx context.Context, actor core.Actor, id string) ([]prompts.Version, error) {
	got, err := f.svc.ListVersions(ctx, actor, id, page.First(prompts.VersionPageSpec, 100))
	return got.Versions, err
}
