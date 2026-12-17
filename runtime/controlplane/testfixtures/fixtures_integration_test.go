//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package testfixtures_test

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/core/page"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/audit"
	"github.com/robotelos/robotelos/runtime/controlplane/testfixtures"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

type fixture struct {
	env                                    *platformtest.Env
	svc                                    *testfixtures.Service
	audit                                  *audit.Service
	account, other                         platformtest.Account
	owner, developer, reporter, otherOwner core.Actor
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	env := platformtest.New(t)
	svc, err := testfixtures.New(env.App)
	if err != nil {
		t.Fatal(err)
	}
	auditSvc, err := audit.New(env.App)
	if err != nil {
		t.Fatal(err)
	}
	a, b := env.NewAccount(), env.NewAccount()
	actor := func(a platformtest.Account, u platformtest.User) core.Actor {
		return core.Actor{UserID: u.ID, AccountID: a.ID}
	}
	return &fixture{env: env, svc: svc, audit: auditSvc, account: a, other: b, owner: actor(a, a.Owner), developer: actor(a, a.NewMember("developer")), reporter: actor(a, a.NewMember("reporter")), otherOwner: actor(b, b.Owner)}
}

func personaSpec(name string) testfixtures.PersonaSpec {
	return testfixtures.PersonaSpec{Name: name, Tone: "Professional", KnowledgeLevel: "Intermediate", EmotionalState: "Neutral", BehaviorModifiers: []string{"asks questions"}}
}

func mockUserSpec(name, userID string) testfixtures.MockUserSpec {
	return testfixtures.MockUserSpec{Name: name, UserID: userID, ActorKind: "customer"}
}

func TestPersonaCRUDVersionScopeAndAccountIsolation(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	created, err := f.svc.CreatePersona(ctx, f.developer, personaSpec("billing caller"))
	if err != nil {
		t.Fatal(err)
	}
	if created.Version != 1 || created.Scope != "team" || created.Language != "English" || created.OwnerUserID != "" || len(created.BehaviorModifiers) != 1 {
		t.Fatalf("created persona defaults/fields: %+v", created)
	}
	got, err := f.svc.GetPersona(ctx, f.owner, created.ID)
	if err != nil || got.ID != created.ID {
		t.Fatalf("team read: %+v, %v", got, err)
	}
	updatedSpec := personaSpec("billing caller revised")
	updatedSpec.Tone = "Direct"
	updated, err := f.svc.UpdatePersona(ctx, f.developer, created.ID, updatedSpec, testfixtures.ExpectVersion(1))
	if err != nil {
		t.Fatal(err)
	}
	if updated.Version != 2 || updated.Tone != "Direct" {
		t.Fatalf("updated persona: %+v", updated)
	}
	if _, err = f.svc.UpdatePersona(ctx, f.developer, created.ID, personaSpec("stale"), testfixtures.ExpectVersion(1)); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("stale update error = %v, want conflict", err)
	}
	var conflict *core.VersionConflict
	if !errors.As(err, &conflict) || conflict.Current != 2 {
		t.Fatalf("stale update did not report current version 2: %v", err)
	}
	forced, err := f.svc.UpdatePersona(ctx, f.developer, created.ID, personaSpec("forced"), testfixtures.ExpectVersion(1), testfixtures.Force())
	if err != nil || forced.Version != 3 {
		t.Fatalf("forced update: %+v, %v", forced, err)
	}
	copy, err := f.svc.DuplicatePersona(ctx, f.developer, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if copy.ID == created.ID || copy.Name != "forced-copy" || copy.Tone != "Professional" || copy.Version != 1 {
		t.Fatalf("duplicate did not copy the current fixture into a new resource: %+v", copy)
	}
	if _, err = f.svc.GetPersona(ctx, f.otherOwner, created.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("cross-account get = %v, want not found", err)
	}
	page, err := f.svc.ListPersonas(ctx, f.otherOwner, testfixtures.PersonaListParams{})
	if err != nil || len(page.Personas) != 0 {
		t.Fatalf("cross-account list = %+v, %v", page, err)
	}
	if err = f.svc.DeletePersona(ctx, f.developer, created.ID, testfixtures.ExpectVersion(2)); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("stale delete = %v, want conflict", err)
	}
	if err = f.svc.DeletePersona(ctx, f.developer, created.ID, testfixtures.ExpectVersion(3)); err != nil {
		t.Fatal(err)
	}
	if _, err = f.svc.GetPersona(ctx, f.developer, created.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("deleted persona remains visible: %v", err)
	}
}

func TestPersonaPersonalScopeAndPermissionBoundaries(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	spec := personaSpec("private persona")
	spec.Scope = "personal"
	created, err := f.svc.CreatePersona(ctx, f.developer, spec)
	if err != nil {
		t.Fatal(err)
	}
	if created.OwnerUserID != f.developer.UserID {
		t.Fatalf("personal persona owner = %q, want %q", created.OwnerUserID, f.developer.UserID)
	}
	if _, err = f.svc.GetPersona(ctx, f.reporter, created.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("another member read personal persona: %v", err)
	}
	listed, err := f.svc.ListPersonas(ctx, f.reporter, testfixtures.PersonaListParams{})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range listed.Personas {
		if p.ID == created.ID {
			t.Fatal("another member's list included personal persona")
		}
	}
	if _, err = f.svc.UpdatePersona(ctx, f.reporter, created.ID, personaSpec("blocked"), testfixtures.ExpectVersion(1)); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("reporter update = %v, want forbidden", err)
	}
	if err = f.svc.DeletePersona(ctx, f.reporter, created.ID, testfixtures.ExpectVersion(1)); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("reporter delete = %v, want forbidden", err)
	}
	if err = f.svc.DeletePersona(ctx, f.developer, created.ID, testfixtures.ExpectVersion(1)); err != nil {
		t.Fatal(err)
	}
}

func TestMockUserCRUDLinkedPrincipalScopeAndIsolation(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	linked := f.account.Owner.ID
	spec := mockUserSpec("fake customer", "customer-100")
	spec.LinkedAuthUserID = linked
	created, err := f.svc.CreateMockUser(ctx, f.developer, spec)
	if err != nil {
		t.Fatal(err)
	}
	if created.Version != 1 || created.ActorKind != "customer" || created.Scope != "team" || created.LinkedAuthUserID != linked {
		t.Fatalf("created mock user: %+v", created)
	}
	got, err := f.svc.GetMockUser(ctx, f.owner, created.ID)
	if err != nil || got.UserID != "customer-100" {
		t.Fatalf("team mock user read: %+v, %v", got, err)
	}
	updatedSpec := mockUserSpec("renamed customer", "customer-101")
	updated, err := f.svc.UpdateMockUser(ctx, f.developer, created.ID, updatedSpec, testfixtures.ExpectVersion(1))
	if err != nil {
		t.Fatal(err)
	}
	if updated.Version != 2 || updated.UserID != "customer-101" {
		t.Fatalf("updated mock user: %+v", updated)
	}
	if _, err = f.svc.UpdateMockUser(ctx, f.developer, created.ID, mockUserSpec("stale", "customer-102"), testfixtures.ExpectVersion(1)); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("stale mock user update = %v, want conflict", err)
	}
	copy, err := f.svc.DuplicateMockUser(ctx, f.developer, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if copy.ID == created.ID || copy.Name != "renamed customer-copy" || copy.UserID != "customer-101-copy" || copy.LinkedAuthUserID != "" {
		t.Fatalf("mock user duplicate semantics: %+v", copy)
	}
	if _, err = f.svc.GetMockUser(ctx, f.otherOwner, created.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("cross-account mock user get = %v, want not found", err)
	}
	listed, err := f.svc.ListMockUsers(ctx, f.otherOwner, testfixtures.MockUserListParams{})
	if err != nil || len(listed.MockUsers) != 0 {
		t.Fatalf("cross-account mock user list = %+v, %v", listed, err)
	}
	if err = f.svc.DeleteMockUser(ctx, f.developer, created.ID, testfixtures.ExpectVersion(2)); err != nil {
		t.Fatal(err)
	}
	if _, err = f.svc.GetMockUser(ctx, f.developer, created.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("deleted mock user remains visible: %v", err)
	}
}

func TestSavingAnUnchangedMockUserCreatesNoVersion(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	spec := mockUserSpec("unchanged customer", "unchanged-1")
	spec.Scope = "team"
	spec.LinkedAuthUserID = f.account.Owner.ID
	created, err := f.svc.CreateMockUser(ctx, f.developer, spec)
	if err != nil {
		t.Fatal(err)
	}
	auditCount := func() int {
		t.Helper()
		events, _, err := f.audit.List(ctx, f.owner, audit.Filter{ResourceType: "mock_user", ResourceID: created.ID})
		if err != nil {
			t.Fatal(err)
		}
		return len(events)
	}
	before := auditCount()

	upper := spec
	upper.LinkedAuthUserID = strings.ToUpper(spec.LinkedAuthUserID)
	defaulted := spec
	defaulted.Scope = "" // an empty scope keeps the stored one
	for _, save := range []struct {
		name string
		spec testfixtures.MockUserSpec
		opt  testfixtures.Option
	}{
		{"expected version", spec, testfixtures.ExpectVersion(1)},
		{"force", spec, testfixtures.Force()},
		{"stale expected version", spec, testfixtures.ExpectVersion(7)},
		{"upper-case linked user", upper, testfixtures.ExpectVersion(1)},
		{"empty scope", defaulted, testfixtures.ExpectVersion(1)},
	} {
		got, err := f.svc.UpdateMockUser(ctx, f.developer, created.ID, save.spec, save.opt)
		if err != nil {
			t.Errorf("%s: unchanged save: %v", save.name, err)
			continue
		}
		if got.Version != created.Version || !got.UpdatedAt.Equal(created.UpdatedAt) || got.LinkedAuthUserID != created.LinkedAuthUserID {
			t.Errorf("%s: unchanged save returned version %d updated_at %s, want %d %s", save.name, got.Version, got.UpdatedAt, created.Version, created.UpdatedAt)
		}
	}
	stored, err := f.svc.GetMockUser(ctx, f.developer, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Version != created.Version || !stored.UpdatedAt.Equal(created.UpdatedAt) {
		t.Errorf("stored after unchanged saves: version %d updated_at %s, want %d %s", stored.Version, stored.UpdatedAt, created.Version, created.UpdatedAt)
	}
	if got := auditCount(); got != before {
		t.Errorf("unchanged saves wrote %d audit records, want none", got-before)
	}

	changed := spec
	changed.Description = "now different"
	updated, err := f.svc.UpdateMockUser(ctx, f.developer, created.ID, changed, testfixtures.ExpectVersion(stored.Version))
	if err != nil {
		t.Fatal(err)
	}
	if updated.Version != stored.Version+1 {
		t.Fatalf("changed save: version %d, want %d", updated.Version, stored.Version+1)
	}
	changed.Description = "different again"
	if _, err = f.svc.UpdateMockUser(ctx, f.developer, created.ID, changed, testfixtures.ExpectVersion(stored.Version)); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("stale changed save = %v, want conflict", err)
	}
}

func TestMockUserRejectsLinkedPrincipalOutsideAccount(t *testing.T) {
	f := newFixture(t)
	spec := mockUserSpec("bad link", "other-customer")
	spec.LinkedAuthUserID = f.other.Owner.ID
	if _, err := f.svc.CreateMockUser(f.env.Ctx(), f.developer, spec); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("foreign linked principal = %v, want invalid argument", err)
	}
	if _, err := f.svc.CreateMockUser(f.env.Ctx(), f.developer, mockUserSpec("duplicate identity", "same")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreateMockUser(f.env.Ctx(), f.developer, mockUserSpec("duplicate identity again", "same")); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("duplicate team user ID = %v, want conflict", err)
	}
}

func TestMockUserPersonalScopeIsPrivate(t *testing.T) {
	f := newFixture(t)
	spec := mockUserSpec("private mock user", "private-1")
	spec.Scope = "personal"
	created, err := f.svc.CreateMockUser(f.env.Ctx(), f.developer, spec)
	if err != nil {
		t.Fatal(err)
	}
	if created.OwnerUserID != f.developer.UserID {
		t.Fatalf("personal mock user owner = %q", created.OwnerUserID)
	}
	if _, err = f.svc.GetMockUser(f.env.Ctx(), f.reporter, created.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("another member read personal mock user: %v", err)
	}
	if _, err = f.svc.UpdateMockUser(f.env.Ctx(), f.reporter, created.ID, mockUserSpec("forbidden", "x"), testfixtures.ExpectVersion(1)); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("reporter update = %v, want forbidden", err)
	}
	if err = f.svc.DeleteMockUser(f.env.Ctx(), f.developer, created.ID, testfixtures.ExpectVersion(1)); err != nil {
		t.Fatal(err)
	}
}

func TestPersonalMockUserLinksDoNotConflictAcrossHiddenScopesOrOwners(t *testing.T) {
	f := newFixture(t)
	linked := f.account.Owner.ID

	private := mockUserSpec("private linked identity", "private-linked")
	private.Scope = "personal"
	private.LinkedAuthUserID = linked
	if _, err := f.svc.CreateMockUser(f.env.Ctx(), f.developer, private); err != nil {
		t.Fatal(err)
	}

	team := mockUserSpec("team linked identity", "team-linked")
	team.LinkedAuthUserID = linked
	if _, err := f.svc.CreateMockUser(f.env.Ctx(), f.owner, team); err != nil {
		t.Fatalf("team create conflicted with another member's hidden personal link: %v", err)
	}

	otherPrivate := mockUserSpec("other private linked identity", "other-private-linked")
	otherPrivate.Scope = "personal"
	otherPrivate.LinkedAuthUserID = linked
	secondDeveloper := core.Actor{UserID: f.account.NewMember("developer").ID, AccountID: f.account.ID}
	if _, err := f.svc.CreateMockUser(f.env.Ctx(), secondDeveloper, otherPrivate); err != nil {
		t.Fatalf("personal create conflicted with another owner's hidden personal link: %v", err)
	}

	if _, err := f.svc.CreateMockUser(f.env.Ctx(), f.developer, private); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("same owner's duplicate personal link = %v, want conflict", err)
	}
}

func TestPersonalFixtureAuditIsPrivateBeforeAndAfterDeletion(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	persona := personaSpec("private audit persona")
	persona.Scope = "personal"
	createdPersona, err := f.svc.CreatePersona(ctx, f.developer, persona)
	if err != nil {
		t.Fatal(err)
	}
	if events, _, listErr := f.audit.List(ctx, f.owner, audit.Filter{ResourceType: "persona", ResourceID: createdPersona.ID}); listErr != nil || len(events) != 0 {
		t.Fatalf("another member saw personal persona audit before deletion: %d events, %v", len(events), listErr)
	}
	persona.Description = "changed by its owner"
	updatedPersona, err := f.svc.UpdatePersona(ctx, f.developer, createdPersona.ID, persona, testfixtures.ExpectVersion(1))
	if err != nil {
		t.Fatal(err)
	}
	if updatedPersona.Version != 2 {
		t.Fatalf("version after update = %d, want 2", updatedPersona.Version)
	}
	if err = f.svc.DeletePersona(ctx, f.developer, createdPersona.ID, testfixtures.ExpectVersion(2)); err != nil {
		t.Fatal(err)
	}
	if events, _, err := f.audit.List(ctx, f.owner, audit.Filter{ResourceType: "persona", ResourceID: createdPersona.ID}); err != nil || len(events) != 0 {
		t.Fatalf("another member saw personal persona audit after deletion: %d events, %v", len(events), err)
	}

	mockUser := mockUserSpec("private audit mock user", "private-audit-user")
	mockUser.Scope = "personal"
	createdUser, err := f.svc.CreateMockUser(ctx, f.developer, mockUser)
	if err != nil {
		t.Fatal(err)
	}
	if events, _, err := f.audit.List(ctx, f.owner, audit.Filter{ResourceType: "mock_user", ResourceID: createdUser.ID}); err != nil || len(events) != 0 {
		t.Fatalf("another member saw personal mock-user audit before deletion: %d events, %v", len(events), err)
	}
	if err = f.svc.DeleteMockUser(ctx, f.developer, createdUser.ID, testfixtures.ExpectVersion(1)); err != nil {
		t.Fatal(err)
	}
	if events, _, err := f.audit.List(ctx, f.owner, audit.Filter{ResourceType: "mock_user", ResourceID: createdUser.ID}); err != nil || len(events) != 0 {
		t.Fatalf("another member saw personal mock-user audit after deletion: %d events, %v", len(events), err)
	}
}

// A mock user can still move from personal to team; a persona cannot (#676), so only the mock user is published here.
func TestPersonalFixtureAuditStaysPrivateWhenPublished(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	user := mockUserSpec("published private mock user", "published-private-user")
	user.Scope = "personal"
	createdUser, err := f.svc.CreateMockUser(ctx, f.developer, user)
	if err != nil {
		t.Fatal(err)
	}
	user.Scope = "team"
	if _, err = f.svc.UpdateMockUser(ctx, f.developer, createdUser.ID, user, testfixtures.ExpectVersion(1)); err != nil {
		t.Fatal(err)
	}
	if events, _, err := f.audit.List(ctx, f.owner, audit.Filter{ResourceType: "mock_user", ResourceID: createdUser.ID}); err != nil || len(events) != 0 {
		t.Fatalf("another auditor saw private mock-user history after publication: %d events, %v", len(events), err)
	}
	if err = f.svc.DeleteMockUser(ctx, f.developer, createdUser.ID, testfixtures.ExpectVersion(2)); err != nil {
		t.Fatal(err)
	}
	if events, _, err := f.audit.List(ctx, f.owner, audit.Filter{ResourceType: "mock_user", ResourceID: createdUser.ID}); err != nil || len(events) != 1 || events[0].Action != "mock_user.delete" {
		t.Fatalf("auditor after publication/delete saw %v, %v; want only the public delete event", actions(events), err)
	}
}

func actions(events []audit.Event) []string {
	got := make([]string, len(events))
	for i := range events {
		got[i] = events[i].Action
	}
	return got
}

// A persona name is unique in its account, team and personal alike (#675); mock users keep their own rules.
func TestFixtureNamesAreUniquePerAccount(t *testing.T) {
	f := newFixture(t)
	p := personaSpec("same name")
	if _, err := f.svc.CreatePersona(f.env.Ctx(), f.developer, p); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreatePersona(f.env.Ctx(), f.developer, p); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("duplicate persona name = %v", err)
	}
	private := p
	private.Scope = "personal"
	private.Name = "same name"
	if _, err := f.svc.CreatePersona(f.env.Ctx(), f.developer, private); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("same name in personal scope = %v, want conflict", err)
	}
	if _, err := f.svc.CreateMockUser(f.env.Ctx(), f.developer, mockUserSpec("name one", "identity one")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreateMockUser(f.env.Ctx(), f.developer, mockUserSpec("name two", "identity one")); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("duplicate mock-user identity = %v", err)
	}
}

func TestListPersonaFilters(t *testing.T) {
	f := newFixture(t)
	for i, tone := range []string{"Professional", "Direct"} {
		s := personaSpec(fmt.Sprintf("filter-%d", i))
		s.Tone = tone
		if _, err := f.svc.CreatePersona(f.env.Ctx(), f.developer, s); err != nil {
			t.Fatal(err)
		}
	}
	got, err := f.svc.ListPersonas(f.env.Ctx(), f.reporter, testfixtures.PersonaListParams{Query: "filter", Tone: "Direct"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 1 || len(got.Personas) != 1 || got.Personas[0].Tone != "Direct" {
		t.Fatalf("persona filtered list = %+v", got)
	}
	users, err := f.svc.ListMockUsers(f.env.Ctx(), f.reporter, testfixtures.MockUserListParams{Query: "absent"})
	if err != nil || users.Total != 0 {
		t.Fatalf("empty mock-user filter = %+v, %v", users, err)
	}
}

func TestPersonaListUsesStableCursorPages(t *testing.T) {
	f := newFixture(t)
	for _, name := range []string{"page-a", "page-b", "page-c"} {
		if _, err := f.svc.CreatePersona(f.env.Ctx(), f.developer, personaSpec(name)); err != nil {
			t.Fatal(err)
		}
	}
	codec := page.RandomCodec()
	request := func(actor core.Actor, token string) testfixtures.PersonaListParams {
		t.Helper()
		q, err := page.Begin(codec, testfixtures.PersonaPageSpec, page.Request{Resource: "personas", Account: actor.AccountID, Principal: actor.UserID, PageSize: 2, PageToken: token})
		if err != nil {
			t.Fatalf("begin persona page: %v", err)
		}
		return testfixtures.PersonaListParams{Page: q}
	}
	first, err := f.svc.ListPersonas(f.env.Ctx(), f.developer, request(f.developer, ""))
	if err != nil || first.Total != 3 || len(first.Personas) != 2 || first.Personas[0].Name != "page-a" || first.NextPageToken == "" {
		t.Fatalf("first page = %+v, %v", first, err)
	}
	second, err := f.svc.ListPersonas(f.env.Ctx(), f.developer, request(f.developer, first.NextPageToken))
	if err != nil || len(second.Personas) != 1 || second.Personas[0].Name != "page-c" || second.NextPageToken != "" {
		t.Fatalf("second page = %+v, %v", second, err)
	}
	if _, err := page.Begin(codec, testfixtures.PersonaPageSpec, page.Request{Resource: "personas", Account: f.otherOwner.AccountID, Principal: f.otherOwner.UserID, PageSize: 2, PageToken: first.NextPageToken}); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("token reused by another account = %v, want invalid argument", err)
	}
}

// personaNamed counts the personas named name in the account, read as the account owner and as member, so that
// personal rows of either are counted.
func personaNamed(t *testing.T, f *fixture, name string, readers ...core.Actor) int {
	t.Helper()
	ids := map[string]bool{}
	for _, r := range append([]core.Actor{f.owner}, readers...) {
		got, err := f.svc.ListPersonas(f.env.Ctx(), r, testfixtures.PersonaListParams{Query: name})
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range got.Personas {
			if p.Name == name {
				ids[p.ID] = true
			}
		}
	}
	return len(ids)
}

// #675 acceptance 2: a personal persona cannot take the name of a team persona, and no row is written.
func TestAPersonalPersonaCannotTakeATeamName(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	if _, err := f.svc.CreatePersona(ctx, f.owner, personaSpec("caller")); err != nil {
		t.Fatal(err)
	}
	private := personaSpec("caller")
	private.Scope = "personal"
	if _, err := f.svc.CreatePersona(ctx, f.developer, private); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("personal persona with a team name = %v, want conflict", err)
	}
	if n := personaNamed(t, f, "caller", f.developer); n != 1 {
		t.Fatalf("%d personas named caller, want 1", n)
	}
}

// #675 acceptance 3: another member's personal name is refused with the same text as a team clash, naming neither the
// owner nor the scope.
func TestAnotherMembersPersonalNameIsRefusedWithTheSameText(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	x := core.Actor{UserID: f.account.NewMember("developer").ID, AccountID: f.account.ID}
	private := personaSpec("notes")
	private.Scope = "personal"
	if _, err := f.svc.CreatePersona(ctx, x, private); err != nil {
		t.Fatal(err)
	}
	_, hidden := f.svc.CreatePersona(ctx, f.developer, personaSpec("notes"))
	if !errors.Is(hidden, core.ErrConflict) {
		t.Fatalf("team persona with another member's personal name = %v, want conflict", hidden)
	}
	if _, err := f.svc.CreatePersona(ctx, f.developer, personaSpec("team-notes")); err != nil {
		t.Fatal(err)
	}
	_, team := f.svc.CreatePersona(ctx, f.developer, personaSpec("team-notes"))
	if team == nil || hidden.Error() != team.Error() {
		t.Fatalf("the refusal must read as a team clash does: %v vs %v", hidden, team)
	}
	for _, leak := range []string{x.UserID, "personal", "team"} {
		if strings.Contains(hidden.Error(), leak) {
			t.Errorf("the refusal names %q: %v", leak, hidden)
		}
	}
	if n := personaNamed(t, f, "notes", x); n != 1 {
		t.Fatalf("%d personas named notes, want 1", n)
	}
}

// #675 acceptance 4: another account may use the name.
func TestAnotherAccountMayUseAPersonaName(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	if _, err := f.svc.CreatePersona(ctx, f.owner, personaSpec("caller")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreatePersona(ctx, f.otherOwner, personaSpec("caller")); err != nil {
		t.Fatalf("another account's caller: %v", err)
	}
}

// #675 acceptance 5: a rename onto a taken name is refused and the persona keeps its name.
func TestARenameOntoATakenPersonaNameIsRefused(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	if _, err := f.svc.CreatePersona(ctx, f.developer, personaSpec("alpha")); err != nil {
		t.Fatal(err)
	}
	beta, err := f.svc.CreatePersona(ctx, f.developer, personaSpec("beta"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.UpdatePersona(ctx, f.developer, beta.ID, personaSpec("alpha"), testfixtures.ExpectVersion(1)); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("rename onto alpha = %v, want conflict", err)
	}
	if got, err := f.svc.GetPersona(ctx, f.developer, beta.ID); err != nil || got.Name != "beta" || got.Version != 1 {
		t.Fatalf("beta after the refused rename: %+v, %v", got, err)
	}
}

// #675 acceptance 6, changed by #676: the scope of a persona is fixed, so a move to another scope is refused and the
// persona keeps its name, scope and version. Moving it is a delete and a create, which may take the same name.
func TestAScopeChangeIsRefusedAndTheNameStaysFree(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	private := personaSpec("caller")
	private.Scope = "personal"
	p, err := f.svc.CreatePersona(ctx, f.developer, private)
	if err != nil {
		t.Fatal(err)
	}
	team := personaSpec("caller")
	team.Scope = "team"
	if _, err := f.svc.UpdatePersona(ctx, f.developer, p.ID, team, testfixtures.ExpectVersion(1)); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("scope change = %v, want invalid", err)
	}
	if got, err := f.svc.GetPersona(ctx, f.developer, p.ID); err != nil || got.Name != "caller" || got.Scope != "personal" || got.Version != 1 {
		t.Fatalf("after the refused scope change: %+v, %v", got, err)
	}
	if err := f.svc.DeletePersona(ctx, f.developer, p.ID, testfixtures.ExpectVersion(1)); err != nil {
		t.Fatal(err)
	}
	moved, err := f.svc.CreatePersona(ctx, f.developer, team)
	if err != nil || moved.Name != "caller" || moved.Scope != "team" || moved.ID == p.ID {
		t.Fatalf("create in the other scope after the delete: %+v, %v", moved, err)
	}
}

// #675 acceptance 7: a duplicate skips a name held by another member's personal persona, which the caller cannot see.
func TestADuplicatePersonaSkipsAHiddenTakenName(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	orig, err := f.svc.CreatePersona(ctx, f.owner, personaSpec("caller"))
	if err != nil {
		t.Fatal(err)
	}
	x := core.Actor{UserID: f.account.NewMember("developer").ID, AccountID: f.account.ID}
	hidden := personaSpec("caller-copy")
	hidden.Scope = "personal"
	if _, err := f.svc.CreatePersona(ctx, x, hidden); err != nil {
		t.Fatal(err)
	}
	copied, err := f.svc.DuplicatePersona(ctx, f.developer, orig.ID)
	if err != nil || copied.Name != "caller-copy-2" {
		t.Fatalf("duplicate: %+v, %v; want caller-copy-2", copied, err)
	}
}

// #675 acceptance 9: a name shaped like an id is refused on create and rename, and no row is written; a name that only
// comes near it is stored.
func TestAPersonaNameShapedLikeAnIdIsRefused(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	const id = "3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9b"
	if _, err := f.svc.CreatePersona(ctx, f.developer, personaSpec(id)); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("create named like an id = %v, want invalid", err)
	}
	if n := personaNamed(t, f, id); n != 0 {
		t.Fatalf("%d personas named like an id were written", n)
	}
	p, err := f.svc.CreatePersona(ctx, f.developer, personaSpec("a1b2c3"))
	if err != nil {
		t.Fatalf("create a1b2c3: %v", err)
	}
	if _, err := f.svc.UpdatePersona(ctx, f.developer, p.ID, personaSpec(strings.ToUpper(id)), testfixtures.ExpectVersion(1)); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("rename to an id = %v, want invalid", err)
	}
	if got, err := f.svc.GetPersona(ctx, f.developer, p.ID); err != nil || got.Name != "a1b2c3" {
		t.Fatalf("after the refused rename: %+v, %v", got, err)
	}
}
