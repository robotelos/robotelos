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

	"github.com/robotelos/robotelos/runtime/internal/controlplane/audit"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core/page"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/testfixtures"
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
	if err = f.svc.DeletePersona(ctx, f.developer, createdPersona.ID, testfixtures.ExpectVersion(1)); err != nil {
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

func TestPersonalFixtureAuditStaysPrivateWhenPublished(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	persona := personaSpec("published private persona")
	persona.Scope = "personal"
	createdPersona, err := f.svc.CreatePersona(ctx, f.developer, persona)
	if err != nil {
		t.Fatal(err)
	}
	persona.Scope = "team"
	if _, err = f.svc.UpdatePersona(ctx, f.developer, createdPersona.ID, persona, testfixtures.ExpectVersion(1)); err != nil {
		t.Fatal(err)
	}
	if events, _, err := f.audit.List(ctx, f.owner, audit.Filter{ResourceType: "persona", ResourceID: createdPersona.ID}); err != nil || len(events) != 0 {
		t.Fatalf("another auditor saw private persona history after publication: %d events, %v", len(events), err)
	}
	if err = f.svc.DeletePersona(ctx, f.developer, createdPersona.ID, testfixtures.ExpectVersion(2)); err != nil {
		t.Fatal(err)
	}
	if events, _, err := f.audit.List(ctx, f.owner, audit.Filter{ResourceType: "persona", ResourceID: createdPersona.ID}); err != nil || len(events) != 1 || events[0].Action != "persona.delete" {
		t.Fatalf("auditor after publication/delete saw %v, %v; want only the public delete event", actions(events), err)
	}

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

func TestFixtureNamesAreUniqueWithinScope(t *testing.T) {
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
	if _, err := f.svc.CreatePersona(f.env.Ctx(), f.developer, private); err != nil {
		t.Fatalf("same name in personal scope: %v", err)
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
