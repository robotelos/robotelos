//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package skills_test

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/core/page"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/skills"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

type fixture struct {
	env   *platformtest.Env
	svc   *skills.Service
	acct  platformtest.Account
	other platformtest.Account
	// one actor per role, in the account; the outsider belongs to the other account only
	owner, maintainer, developer, developer2, reporter, outsider core.Actor
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	env := platformtest.New(t)
	svc, err := skills.New(env.App)
	if err != nil {
		t.Fatal(err)
	}
	acct, other := env.NewAccount(), env.NewAccount()
	as := func(a platformtest.Account, u platformtest.User) core.Actor {
		return core.Actor{UserID: u.ID, AccountID: a.ID}
	}
	return &fixture{
		env: env, svc: svc, acct: acct, other: other,
		owner: as(acct, acct.Owner), maintainer: as(acct, acct.NewMember("maintainer")), developer: as(acct, acct.NewMember("developer")),
		developer2: as(acct, acct.NewMember("developer")), reporter: as(acct, acct.NewMember("reporter")), outsider: as(other, other.Owner),
	}
}

func spec(name string) skills.Spec {
	return skills.Spec{
		Name: name, Description: "d", Scope: "team", Instructions: "Be kind to " + name, Modality: "text", Channels: []string{"web"},
		Examples: []string{"one", "two", "three", "four", "five"},
		Features: map[string]any{"labels": map[string]any{"team": "a"}},
	}
}

func (f *fixture) versions(skillID string) int64 {
	return f.env.Count(`SELECT count(*) FROM skill_versions WHERE skill_id = $1`, skillID)
}

func (f *fixture) create(t *testing.T, actor core.Actor, in skills.Spec) skills.Skill {
	t.Helper()
	s, err := f.svc.Create(f.env.Ctx(), actor, in)
	if err != nil {
		t.Fatalf("Create %s: %v", in.Name, err)
	}
	return s
}

func (f *fixture) get(t *testing.T, actor core.Actor, id string, version int32) skills.Skill {
	t.Helper()
	s, err := f.svc.Get(f.env.Ctx(), actor, id, version)
	if err != nil {
		t.Fatalf("Get %s: %v", id, err)
	}
	return s
}

func TestCreateStoresTheFirstVersionWithEverythingTheSpecStates(t *testing.T) {
	f := newFixture(t)
	got := f.create(t, f.owner, spec("greeter"))
	if got.ID == "" || got.Version != 1 || got.VersionCount != 1 || got.Scope != "team" || got.OwnerUserID != "" || got.Modality != "text" ||
		got.Instructions != "Be kind to greeter" || len(got.Examples) != 5 || got.Channels[0] != "web" || got.Features["labels"] == nil {
		t.Fatalf("Create = %+v", got)
	}
	if by := platformtest.Value[string](f.env, `SELECT created_by::text FROM skills WHERE id = $1`, got.ID); by != f.owner.UserID {
		t.Fatalf("created_by = %s, want the caller", by)
	}
	// The instructions are the content the compiler reads, and what the compiler's metadata holds is left alone.
	if content := platformtest.Value[string](f.env, `SELECT content FROM skill_versions WHERE id = $1`, got.VersionID); content != "Be kind to greeter" {
		t.Fatalf("content = %q", content)
	}
	if meta := platformtest.Value[string](f.env, `SELECT metadata::text FROM skill_versions WHERE id = $1`, got.VersionID); meta != "{}" {
		t.Fatalf("metadata = %s, want it untouched", meta)
	}
}

func TestCreateAppliesTheDefaults(t *testing.T) {
	f := newFixture(t)
	got := f.create(t, f.owner, skills.Spec{Name: "plain", Instructions: "x"})
	if got.Scope != "team" || got.Modality != "text" || len(got.Channels) != 1 || got.Channels[0] != "web" || got.Examples == nil || got.Features == nil {
		t.Fatalf("defaults = %+v", got)
	}
}

// A skill name is unique in its account, team and personal alike (#227): a second skill of a taken name is refused with
// one conflict text, whoever holds the name and in whichever scope, and nothing is written.
func TestNamesAreUniquePerAccount(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	f.create(t, f.owner, spec("shared"))
	_, teamClash := f.svc.Create(ctx, f.developer, spec("shared"))
	if !errors.Is(teamClash, skills.ErrNameTaken) || !errors.Is(teamClash, core.ErrConflict) {
		t.Fatalf("a second team skill of that name = %v, want ErrNameTaken, which is a conflict", teamClash)
	}
	personal := spec("shared")
	personal.Scope = "personal"
	if _, err := f.svc.Create(ctx, f.owner, personal); !errors.Is(err, skills.ErrNameTaken) {
		t.Fatalf("a personal skill of a team skill's name = %v, want ErrNameTaken", err)
	}
	// Another member's personal name is taken too, and the refusal reads the same as a team clash.
	notes := spec("notes")
	notes.Scope = "personal"
	f.create(t, f.developer, notes)
	_, personalClash := f.svc.Create(ctx, f.developer2, notes)
	if !errors.Is(personalClash, skills.ErrNameTaken) {
		t.Fatalf("another member's personal skill of that name = %v, want ErrNameTaken", personalClash)
	}
	if personalClash.Error() != teamClash.Error() {
		t.Fatalf("the refusal of another member's personal name %q differs from a team clash %q", personalClash, teamClash)
	}
	if _, err := f.svc.Create(ctx, f.owner, spec("notes")); !errors.Is(err, skills.ErrNameTaken) {
		t.Fatalf("a team skill of another member's personal name = %v, want ErrNameTaken", err)
	}
	if n := f.env.Count(`SELECT count(*) FROM skills WHERE account_id = $1`, f.acct.ID); n != 2 {
		t.Fatalf("skills of the account = %d, want 2: a refused create writes nothing", n)
	}
	// Another account is not affected.
	if _, err := f.svc.Create(ctx, f.outsider, spec("shared")); err != nil {
		t.Fatalf("another account's skill of that name: %v", err)
	}
	if _, err := f.svc.Create(ctx, f.outsider, notes); err != nil {
		t.Fatalf("another account's personal skill of that name: %v", err)
	}
}

// A rename or a move between scopes onto a name that another skill of the account holds is refused, also when the
// holder is another member's personal skill that the caller cannot see.
func TestUpdateOntoANameTakenInAnotherScopeIsRefused(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	hidden := spec("hidden")
	hidden.Scope = "personal"
	f.create(t, f.developer2, hidden)
	f.create(t, f.owner, spec("alpha"))
	beta := f.create(t, f.developer, spec("beta"))
	if _, err := f.svc.Update(ctx, f.developer, beta.ID, spec("alpha"), skills.ExpectVersion(1)); !errors.Is(err, skills.ErrNameTaken) {
		t.Fatalf("a rename onto a team name = %v, want ErrNameTaken", err)
	}
	if _, err := f.svc.Update(ctx, f.developer, beta.ID, spec("hidden"), skills.ExpectVersion(1)); !errors.Is(err, skills.ErrNameTaken) {
		t.Fatalf("a rename onto another member's personal name = %v, want ErrNameTaken", err)
	}
	mine := spec("mine")
	mine.Scope = "personal"
	own := f.create(t, f.developer, mine)
	if _, err := f.svc.Update(ctx, f.developer, own.ID, spec("alpha"), skills.ExpectVersion(1)); !errors.Is(err, skills.ErrNameTaken) {
		t.Fatalf("a move to the team onto a taken name = %v, want ErrNameTaken", err)
	}
	if got := f.get(t, f.developer, beta.ID, 0); got.Name != "beta" || got.Version != 1 {
		t.Fatalf("a refused rename changed the skill: %+v", got)
	}
	if got := f.get(t, f.developer, own.ID, 0); got.Name != "mine" || got.Scope != "personal" {
		t.Fatalf("a refused move changed the skill: %+v", got)
	}
}

// A copy finds a free name also past a name that another member's personal skill holds and the caller cannot see.
func TestDuplicateSkipsANameHeldByAPersonalSkillOfAnotherMember(t *testing.T) {
	f := newFixture(t)
	greeter := f.create(t, f.owner, spec("greeter"))
	hidden := spec("greeter-2")
	hidden.Scope = "personal"
	f.create(t, f.developer2, hidden)
	copied, err := f.svc.Duplicate(f.env.Ctx(), f.developer, greeter.ID)
	if err != nil || copied.Name != "greeter-3" || copied.Scope != "team" {
		t.Fatalf("copy = %+v, %v; want the team skill greeter-3", copied, err)
	}
}

// The search for a free name is bounded: when every name it tries is held by skills the caller cannot see, the copy is
// refused as a conflict and writes nothing.
func TestDuplicateGivesUpAsAConflictWhenEveryNameItTriesIsTaken(t *testing.T) {
	f := newFixture(t)
	greeter := f.create(t, f.owner, spec("greeter"))
	for i := 2; i <= 21; i++ {
		hidden := spec(fmt.Sprintf("greeter-%d", i))
		hidden.Scope = "personal"
		f.create(t, f.developer2, hidden)
	}
	before := f.env.Count(`SELECT count(*) FROM skills WHERE account_id = $1`, f.acct.ID)
	if _, err := f.svc.Duplicate(f.env.Ctx(), f.developer, greeter.ID); !errors.Is(err, skills.ErrNameTaken) || !errors.Is(err, core.ErrConflict) {
		t.Fatalf("a copy with every name taken = %v, want ErrNameTaken, which is a conflict", err)
	}
	if after := f.env.Count(`SELECT count(*) FROM skills WHERE account_id = $1`, f.acct.ID); after != before {
		t.Fatalf("a refused copy wrote %d skills", after-before)
	}
}

func TestAPersonalSkillIsSeenByItsOwnerOnly(t *testing.T) {
	f := newFixture(t)
	personal := spec("private-notes")
	personal.Scope = "personal"
	mine := f.create(t, f.owner, personal)
	ctx := f.env.Ctx()
	if _, err := f.svc.Get(ctx, f.developer, mine.ID, 0); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("another member's Get = %v, want core.ErrNotFound", err)
	}
	if _, err := f.listVersions(ctx, f.developer, mine.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("another member's ListVersions = %v, want core.ErrNotFound", err)
	}
	if _, err := f.svc.Update(ctx, f.developer, mine.ID, personal, skills.ExpectVersion(1)); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("another member's Update = %v, want core.ErrNotFound", err)
	}
	if err := f.svc.Delete(ctx, f.developer, mine.ID, skills.ExpectVersion(1)); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("another member's Delete = %v, want core.ErrNotFound", err)
	}
	if _, err := f.svc.Duplicate(ctx, f.developer, mine.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("another member's Duplicate = %v, want core.ErrNotFound", err)
	}
	list, err := f.svc.List(ctx, f.developer, skills.ListParams{})
	if err != nil || list.Total != 0 {
		t.Fatalf("another member's List = %+v, %v", list, err)
	}
	// The owner of the account is not special: a personal skill is seen by the person it belongs to.
	if _, err := f.svc.Get(ctx, f.owner, mine.ID, 0); err != nil {
		t.Fatalf("the owner's Get = %v", err)
	}
	theirs := spec("their-notes")
	theirs.Scope = "personal"
	other := f.create(t, f.maintainer, theirs)
	if _, err := f.svc.Get(ctx, f.owner, other.ID, 0); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("the account owner reading a maintainer's personal skill = %v, want core.ErrNotFound", err)
	}
}

func TestARoleWithoutManageCanReadButNotWrite(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.owner, spec("greeter"))
	id, ctx := created.ID, f.env.Ctx()
	if _, err := f.svc.Create(ctx, f.reporter, spec("other")); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("reporter Create = %v, want core.ErrForbidden", err)
	}
	if _, err := f.svc.Update(ctx, f.reporter, id, spec("greeter"), skills.ExpectVersion(1)); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("reporter Update = %v, want core.ErrForbidden", err)
	}
	if _, err := f.svc.Duplicate(ctx, f.reporter, id); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("reporter Duplicate = %v, want core.ErrForbidden", err)
	}
	if err := f.svc.Delete(ctx, f.reporter, id, skills.ExpectVersion(1)); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("reporter Delete = %v, want core.ErrForbidden", err)
	}
	if got := f.get(t, f.reporter, id, 0); got.ID != id {
		t.Fatalf("reporter Get = %+v", got)
	}
	if _, err := f.listVersions(ctx, f.reporter, id); err != nil {
		t.Fatalf("reporter ListVersions = %v", err)
	}
	f.create(t, f.developer, spec("devs-skill")) // a developer may manage skills
	if _, err := f.svc.List(ctx, f.outsider, skills.ListParams{}); err != nil {
		t.Fatalf("an owner of the other account lists its own account: %v", err)
	}
	asOutsider := core.Actor{UserID: f.outsider.UserID, AccountID: f.acct.ID}
	if _, err := f.svc.List(ctx, asOutsider, skills.ListParams{}); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a non-member's List = %v, want core.ErrForbidden", err)
	}
	if _, err := f.svc.Create(ctx, asOutsider, spec("sneaky")); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a non-member's Create = %v, want core.ErrForbidden", err)
	}
}

func TestUpdateStoresANewVersionWhenWhatTheVersionHoldsChanged(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.owner, spec("greeter"))
	id, ctx := created.ID, f.env.Ctx()

	next := spec("greeter")
	next.Instructions = "Be kind to everyone"
	got, err := f.svc.Update(ctx, f.owner, id, next, skills.ExpectVersion(1))
	if err != nil || got.Version != 2 || got.VersionCount != 2 || got.Instructions != "Be kind to everyone" {
		t.Fatalf("Update = %+v, %v; want version 2", got, err)
	}
	if v1 := f.get(t, f.owner, id, 1); v1.Instructions != "Be kind to greeter" || v1.Version != 1 {
		t.Fatalf("version 1 changed: %+v", v1)
	}
	// What a version holds: the instructions, the modality, the channels, the examples and the features.
	for field, change := range map[string]func(*skills.Spec){
		"modality": func(s *skills.Spec) { s.Modality = "both" },
		"channels": func(s *skills.Spec) { s.Channels = []string{"web", "phone"} },
		"examples": func(s *skills.Spec) { s.Examples = []string{"only"} },
		"features": func(s *skills.Spec) { s.Features = map[string]any{"contextDependent": true} },
		"text":     func(s *skills.Spec) { s.Instructions = "changed again" },
	} {
		cur := f.get(t, f.owner, id, 0)
		s := cur.Spec()
		change(&s)
		got, err := f.svc.Update(ctx, f.owner, id, s, skills.ExpectVersion(cur.Version))
		if err != nil || got.Version != cur.Version+1 {
			t.Errorf("changing the %s: version %d, %v; want %d", field, got.Version, err, cur.Version+1)
		}
	}
	// The row of the skill carries the number of its current version: the database keeps it, not the service.
	cur := f.get(t, f.owner, id, 0)
	if n := platformtest.Value[int32](f.env, `SELECT version FROM skills WHERE id = $1`, id); n != cur.Version {
		t.Fatalf("skills.version = %d, want the current version %d", n, cur.Version)
	}
}

// What is on the skill and not in a version (the name, the description, the scope) is metadata, as the name and the
// labels of a model and the name of a prompt are: a change of it alone is saved and stores no version, so the lock
// number does not move and nothing a release was built from changes.
func TestAChangeOfTheMetadataAloneIsSavedAndStoresNoVersion(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.owner, spec("greeter"))
	id, ctx := created.ID, f.env.Ctx()
	next := spec("greeter")
	next.Instructions = "second text"
	if _, err := f.svc.Update(ctx, f.owner, id, next, skills.ExpectVersion(1)); err != nil {
		t.Fatal(err)
	}
	for field, change := range map[string]func(*skills.Spec){
		"name":        func(s *skills.Spec) { s.Name = "greeter-renamed" },
		"description": func(s *skills.Spec) { s.Description = "changed" },
		"scope":       func(s *skills.Spec) { s.Scope = "personal" },
	} {
		before := f.get(t, f.owner, id, 0)
		s := before.Spec()
		change(&s)
		audits := len(f.env.AuditActions(f.acct.ID))
		got, err := f.svc.Update(ctx, f.owner, id, s, skills.ExpectVersion(before.Version))
		if err != nil {
			t.Fatalf("changing the %s: %v", field, err)
		}
		if got.Version != before.Version || got.VersionCount != before.VersionCount || got.VersionID != before.VersionID {
			t.Errorf("changing the %s stored a version: %+v after %+v", field, got, before)
		}
		if n := platformtest.Value[int32](f.env, `SELECT version FROM skills WHERE id = $1`, id); n != before.Version {
			t.Errorf("changing the %s moved skills.version to %d", field, n)
		}
		// The row is saved all the same, and the change is audited as a change of the skill without a new version.
		saved := f.get(t, f.owner, id, 0)
		if saved.Name != s.Name || saved.Description != s.Description || saved.Scope != s.Scope {
			t.Errorf("changing the %s did not save the row: %+v", field, saved)
		}
		if len(f.env.AuditActions(f.acct.ID)) != audits+1 {
			t.Errorf("changing the %s left no audit event", field)
		}
	}
	if n := f.versions(id); n != 2 {
		t.Fatalf("%d versions after three metadata changes, want 2", n)
	}
	if got := platformtest.Value[bool](f.env, `SELECT newest.created_at < s.updated_at FROM skills s JOIN skill_versions newest ON newest.id = s.current_version_id WHERE s.id = $1`, id); !got {
		t.Error("updated_at of the skill did not move past its newest version")
	}
	// Old versions are still readable under the version that held them, and what a version says never changes.
	if got := f.get(t, f.owner, id, 1); got.Instructions != "Be kind to greeter" || got.Version != 1 {
		t.Fatalf("version 1 = %+v", got)
	}
	// A change of the metadata together with the instructions is one version.
	cur := f.get(t, f.owner, id, 0)
	both := cur.Spec()
	both.Name, both.Instructions = "both-at-once", "new instructions"
	if got, err := f.svc.Update(ctx, f.owner, id, both, skills.ExpectVersion(cur.Version)); err != nil || got.Version != cur.Version+1 || got.Name != "both-at-once" {
		t.Fatalf("a rename together with the instructions = %+v, %v; want one new version", got, err)
	}
	// A refused rename leaves everything as it was (the skill is personal by now, so the name is taken in that scope).
	taken := spec("taken")
	taken.Scope = "personal"
	f.create(t, f.owner, taken)
	cur = f.get(t, f.owner, id, 0)
	clash := cur.Spec()
	clash.Name = "taken"
	if _, err := f.svc.Update(ctx, f.owner, id, clash, skills.ExpectVersion(cur.Version)); !errors.Is(err, skills.ErrNameTaken) {
		t.Fatalf("a rename onto a taken name = %v", err)
	}
	if after := f.get(t, f.owner, id, 0); after.Name != cur.Name || after.Version != cur.Version {
		t.Fatalf("a refused rename changed the skill: %+v", after)
	}
}

func TestUpdateWithoutAChangeStoresNothing(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.owner, spec("greeter"))
	id, ctx := created.ID, f.env.Ctx()
	audits, events := len(f.env.AuditActions(f.acct.ID)), len(f.env.OutboxEvents(f.acct.ID))
	got, err := f.svc.Update(ctx, f.owner, id, spec("greeter"), skills.ExpectVersion(1))
	if err != nil || got.Version != 1 || got.VersionCount != 1 {
		t.Fatalf("an unchanged save = %+v, %v; want version 1 and no new version", got, err)
	}
	if n := f.versions(id); n != 1 {
		t.Fatalf("%d versions stored by an unchanged save, want 1", n)
	}
	if len(f.env.AuditActions(f.acct.ID)) != audits || len(f.env.OutboxEvents(f.acct.ID)) != events {
		t.Fatal("an unchanged save wrote an audit event or an outbox event: a retry must leave no trace")
	}
	// A spec that leaves out what has a default states what the defaults store: nothing changes.
	bare := f.create(t, f.owner, skills.Spec{Name: "bare", Instructions: "x"})
	again, err := f.svc.Update(ctx, f.owner, bare.ID, skills.Spec{Name: "bare", Instructions: "x", Modality: "text", Channels: []string{"web"}, Scope: "team"}, skills.ExpectVersion(1))
	if err != nil || again.Version != 1 {
		t.Fatalf("the defaults stated explicitly = %+v, %v", again, err)
	}
	// Key order of the features is not a change.
	withFeatures := spec("features")
	withFeatures.Features = map[string]any{"a": 1.0, "b": map[string]any{"c": 2.0, "d": 3.0}}
	c2 := f.create(t, f.owner, withFeatures)
	withFeatures.Features = map[string]any{"b": map[string]any{"d": 3.0, "c": 2.0}, "a": 1.0}
	if same, err := f.svc.Update(ctx, f.owner, c2.ID, withFeatures, skills.ExpectVersion(1)); err != nil || same.Version != 1 {
		t.Fatalf("the same features in another key order = %+v, %v", same, err)
	}
}

func TestUpdateRefusesAStaleVersionUnlessForced(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.owner, spec("greeter"))
	id, ctx := created.ID, f.env.Ctx()
	first := spec("greeter")
	first.Instructions = "first edit"
	if _, err := f.svc.Update(ctx, f.owner, id, first, skills.ExpectVersion(1)); err != nil {
		t.Fatal(err)
	}

	second := spec("greeter")
	second.Instructions = "second edit, built on version 1"
	_, err := f.svc.Update(ctx, f.developer, id, second, skills.ExpectVersion(1))
	var conflict *core.VersionConflict
	if !errors.As(err, &conflict) || conflict.Current != 2 || conflict.Attempted != 1 || conflict.Resource != "skill" || !errors.Is(err, core.ErrConflict) {
		t.Fatalf("a stale update = %v, want a VersionConflict of the skill naming version 2", err)
	}
	if got := f.get(t, f.owner, id, 0); got.Instructions != "first edit" || got.Version != 2 {
		t.Fatalf("a refused update changed the skill: %+v", got)
	}

	forced, err := f.svc.Update(ctx, f.developer, id, second, skills.ExpectVersion(1), skills.Force())
	if err != nil || forced.Version != 3 || forced.Instructions != "second edit, built on version 1" {
		t.Fatalf("a forced update = %+v, %v; want version 3 on top of the current one", forced, err)
	}
	// Inside the service a caller may give neither: the change is then built on the skill as it is.
	third := spec("greeter")
	third.Instructions = "no expectation"
	if got, err := f.svc.Update(ctx, f.owner, id, third); err != nil || got.Version != 4 {
		t.Fatalf("an update that names no version = %+v, %v", got, err)
	}
}

func TestUpdateKeepsTheStoredScopeWhenTheSpecNamesNone(t *testing.T) {
	f := newFixture(t)
	personal := spec("mine")
	personal.Scope = "personal"
	created := f.create(t, f.developer, personal)
	next := personal
	next.Scope = ""
	next.Instructions = "edited"
	got, err := f.svc.Update(f.env.Ctx(), f.developer, created.ID, next, skills.ExpectVersion(1))
	if err != nil || got.Scope != "personal" || got.OwnerUserID != f.developer.UserID || got.Version != 2 {
		t.Fatalf("an update without a scope = %+v, %v; want the skill to stay personal", got, err)
	}
}

func TestUpdateCanMoveASkillBetweenScopes(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.developer, spec("notes"))
	ctx := f.env.Ctx()
	toPersonal := spec("notes")
	toPersonal.Scope = "personal"
	got, err := f.svc.Update(ctx, f.developer, created.ID, toPersonal, skills.ExpectVersion(1))
	if err != nil || got.Scope != "personal" || got.OwnerUserID != f.developer.UserID {
		t.Fatalf("to personal = %+v, %v", got, err)
	}
	if _, err := f.svc.Get(ctx, f.owner, created.ID, 0); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("after the move another member's Get = %v, want core.ErrNotFound", err)
	}
	toTeam := toPersonal
	toTeam.Scope = "team"
	got, err = f.svc.Update(ctx, f.developer, created.ID, toTeam, skills.ExpectVersion(1))
	if err != nil || got.Scope != "team" || got.OwnerUserID != "" {
		t.Fatalf("back to team = %+v, %v", got, err)
	}
	if _, err := f.svc.Get(ctx, f.owner, created.ID, 0); err != nil {
		t.Fatalf("the team sees it again: %v", err)
	}
}

func TestUpdateOfAMissingSkillAndRenameOntoATakenName(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	if _, err := f.svc.Update(ctx, f.owner, uuid.NewString(), spec("x"), skills.ExpectVersion(1)); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Update of a missing skill = %v, want core.ErrNotFound", err)
	}
	if _, err := f.svc.Update(ctx, f.owner, "not-a-uuid", spec("x"), skills.ExpectVersion(1)); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Update of a malformed id = %v, want core.ErrNotFound", err)
	}
	f.create(t, f.owner, spec("one"))
	two := f.create(t, f.owner, spec("two"))
	if _, err := f.svc.Update(ctx, f.owner, two.ID, spec("one"), skills.ExpectVersion(1)); !errors.Is(err, skills.ErrNameTaken) {
		t.Fatalf("a rename onto a taken name = %v, want ErrNameTaken", err)
	}
	if got := f.get(t, f.owner, two.ID, 0); got.Name != "two" || got.Version != 1 {
		t.Fatalf("a refused rename changed the skill: %+v", got)
	}
}

func TestGetByVersionAndListVersions(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.owner, spec("greeter"))
	id, ctx := created.ID, f.env.Ctx()
	next := spec("greeter")
	next.Instructions = "v2"
	if _, err := f.svc.Update(ctx, f.owner, id, next, skills.ExpectVersion(1)); err != nil {
		t.Fatal(err)
	}

	versions, err := f.listVersions(ctx, f.owner, id)
	if err != nil || len(versions) != 2 || versions[0].Version != 2 || !versions[0].IsCurrent || versions[1].Version != 1 || versions[1].IsCurrent {
		t.Fatalf("versions = %+v, %v; want newest first with the current one marked", versions, err)
	}
	if got := f.get(t, f.owner, id, 1); got.Instructions != "Be kind to greeter" {
		t.Fatalf("Get version 1 = %+v", got)
	}
	if _, err := f.svc.Get(ctx, f.owner, id, 9); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Get of a missing version = %v, want core.ErrNotFound", err)
	}
	if _, err := f.svc.Get(ctx, f.owner, "not-a-uuid", 1); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Get of a malformed id = %v, want core.ErrNotFound", err)
	}
	if _, err := f.listVersions(ctx, f.owner, uuid.NewString()); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("ListVersions of a missing skill = %v, want core.ErrNotFound", err)
	}
}

// The edit form loads an older version into the form, so a version in the list carries everything it holds.
func TestListVersionsCarriesEverythingEveryVersionHolds(t *testing.T) {
	f := newFixture(t)
	first := spec("rich")
	first.Modality, first.Channels = "voice", []string{"phone", "web"}
	first.Examples = []string{"a", "b"}
	first.Features = map[string]any{"contextDependent": true}
	created := f.create(t, f.owner, first)
	second := first
	second.Modality, second.Channels, second.Examples, second.Features = "both", []string{"web"}, []string{"c"}, map[string]any{}
	if _, err := f.svc.Update(f.env.Ctx(), f.owner, created.ID, second, skills.ExpectVersion(1)); err != nil {
		t.Fatal(err)
	}
	versions, err := f.listVersions(f.env.Ctx(), f.owner, created.ID)
	if err != nil || len(versions) != 2 {
		t.Fatalf("versions = %+v, %v", versions, err)
	}
	newer, older := versions[0], versions[1]
	if newer.Modality != "both" || strings.Join(newer.Channels, ",") != "web" || strings.Join(newer.Examples, ",") != "c" || len(newer.Features) != 0 {
		t.Fatalf("version 2 lost something: %+v", newer)
	}
	if older.Modality != "voice" || strings.Join(older.Channels, ",") != "phone,web" || strings.Join(older.Examples, ",") != "a,b" || older.Features["contextDependent"] != true ||
		older.Instructions != "Be kind to rich" {
		t.Fatalf("version 1 lost something: %+v", older)
	}
	if older.CreatedBy != f.owner.UserID {
		t.Fatalf("created_by = %q, want the caller", older.CreatedBy)
	}
}

func TestListFiltersAndPages(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	for i := range 17 {
		f.create(t, f.owner, spec("paged-"+string(rune('a'+i))))
	}
	codec := page.RandomCodec()
	request := func(token string) skills.ListParams {
		q, err := page.Begin(codec, skills.PageSpec, page.Request{Resource: "skills", Account: "a", Principal: "u", PageSize: 15, PageToken: token})
		if err != nil {
			t.Fatalf("page.Begin: %v", err)
		}
		return skills.ListParams{Page: q}
	}
	first, err := f.svc.List(ctx, f.owner, request(""))
	if err != nil || len(first.Skills) != 15 || first.Total != 17 || first.NextPageToken == "" || first.Skills[0].Name != "paged-a" {
		t.Fatalf("first page = %d skills, total %d, token %q, %v", len(first.Skills), first.Total, first.NextPageToken, err)
	}
	second, err := f.svc.List(ctx, f.owner, request(first.NextPageToken))
	if err != nil || len(second.Skills) != 2 || second.NextPageToken != "" || second.Skills[0].Name != "paged-p" {
		t.Fatalf("second page = %d skills, token %q, %v: want the last two and no token", len(second.Skills), second.NextPageToken, err)
	}
	if found, _ := f.svc.List(ctx, f.owner, skills.ListParams{Query: "PAGED-C"}); found.Total != 1 {
		t.Fatalf("a search for PAGED-C = %d, want 1 (case insensitive)", found.Total)
	}
	if literal, _ := f.svc.List(ctx, f.owner, skills.ListParams{Query: "%"}); literal.Total != 0 {
		t.Fatalf("a search for %% = %d, want 0: the wildcard is a character", literal.Total)
	}
	if empty, _ := f.svc.List(ctx, f.owner, skills.ListParams{Query: "zzz"}); empty.Total != 0 || len(empty.Skills) != 0 || empty.NextPageToken != "" {
		t.Fatalf("no match = %+v", empty)
	}
	personal := spec("mine")
	personal.Scope = "personal"
	f.create(t, f.owner, personal)
	if mine, _ := f.svc.List(ctx, f.owner, skills.ListParams{Scope: "personal"}); mine.Total != 1 {
		t.Fatalf("personal skills = %d, want 1", mine.Total)
	}
	if team, _ := f.svc.List(ctx, f.owner, skills.ListParams{Scope: "team"}); team.Total != 17 {
		t.Fatalf("team skills = %d, want 17", team.Total)
	}
}

func TestDuplicateCopiesTheWholeCurrentVersion(t *testing.T) {
	f := newFixture(t)
	rich := spec("rich")
	rich.Modality, rich.Channels = "both", []string{"web", "phone"}
	created := f.create(t, f.owner, rich)
	ctx := f.env.Ctx()
	edit := rich
	edit.Instructions = "current instructions"
	if _, err := f.svc.Update(ctx, f.owner, created.ID, edit, skills.ExpectVersion(1)); err != nil {
		t.Fatal(err)
	}

	copied, err := f.svc.Duplicate(ctx, f.owner, created.ID)
	if err != nil {
		t.Fatalf("Duplicate: %v", err)
	}
	if copied.Name != "rich-2" || copied.Version != 1 || copied.ID == created.ID || copied.Instructions != "current instructions" {
		t.Fatalf("copy = %+v", copied)
	}
	if copied.Modality != "both" || len(copied.Channels) != 2 || len(copied.Examples) != 5 || copied.Features["labels"] == nil {
		t.Fatalf("the copy lost parts of the skill: %+v", copied)
	}
	if third, _ := f.svc.Duplicate(ctx, f.owner, created.ID); third.Name != "rich-3" {
		t.Fatalf("a second copy = %q, want rich-3", third.Name)
	}
	if !slices.Contains(f.env.AuditActions(f.acct.ID), "skill.duplicate") {
		t.Fatal("a duplicate left no audit event")
	}
}

func TestDuplicateOfAPersonalSkillBelongsToTheCaller(t *testing.T) {
	f := newFixture(t)
	personal := spec("notes")
	personal.Scope = "personal"
	created := f.create(t, f.owner, personal)
	copied, err := f.svc.Duplicate(f.env.Ctx(), f.owner, created.ID)
	if err != nil || copied.Scope != "personal" || copied.OwnerUserID != f.owner.UserID || copied.Name != "notes-2" {
		t.Fatalf("copy = %+v, %v", copied, err)
	}
}

func TestDeleteRemovesTheSkillAndItsVersions(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.owner, spec("greeter"))
	id, ctx := created.ID, f.env.Ctx()
	next := spec("greeter")
	next.Instructions = "v2"
	if _, err := f.svc.Update(ctx, f.owner, id, next, skills.ExpectVersion(1)); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Delete(ctx, f.owner, id, skills.ExpectVersion(2)); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := f.svc.Get(ctx, f.owner, id, 0); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Get after delete = %v, want core.ErrNotFound", err)
	}
	if n := f.versions(id); n != 0 {
		t.Fatalf("%d versions remain after delete", n)
	}
	if err := f.svc.Delete(ctx, f.owner, id, skills.Force()); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("second Delete = %v, want core.ErrNotFound", err)
	}
	if err := f.svc.Delete(ctx, f.owner, "not-a-uuid", skills.Force()); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Delete of a malformed id = %v, want core.ErrNotFound", err)
	}
}

func TestDeleteIsLockedLikeAnUpdate(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.owner, spec("greeter"))
	id, ctx := created.ID, f.env.Ctx()
	next := spec("greeter")
	next.Instructions = "v2"
	if _, err := f.svc.Update(ctx, f.owner, id, next, skills.ExpectVersion(1)); err != nil {
		t.Fatal(err)
	}
	err := f.svc.Delete(ctx, f.developer, id, skills.ExpectVersion(1))
	var conflict *core.VersionConflict
	if !errors.As(err, &conflict) || conflict.Current != 2 || conflict.Attempted != 1 {
		t.Fatalf("a delete decided on version 1 of a skill at version 2 = %v, want a VersionConflict", err)
	}
	if n := f.versions(id); n != 2 {
		t.Fatalf("a refused delete removed versions: %d left", n)
	}
	if err := f.svc.Delete(ctx, f.developer, id, skills.ExpectVersion(1), skills.Force()); err != nil {
		t.Fatalf("a forced delete = %v", err)
	}
}

func TestASkillOfAnotherAccountIsNeverReached(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.owner, spec("greeter"))
	ctx := f.env.Ctx()
	if _, err := f.svc.Get(ctx, f.outsider, created.ID, 0); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("a skill id of another account through the own account = %v, want core.ErrNotFound", err)
	}
	if err := f.svc.Delete(ctx, f.outsider, created.ID, skills.Force()); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Delete across accounts = %v, want core.ErrNotFound", err)
	}
	if _, err := f.svc.Update(ctx, f.outsider, created.ID, spec("greeter"), skills.Force()); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Update across accounts = %v, want core.ErrNotFound", err)
	}
	if list, err := f.svc.List(ctx, f.outsider, skills.ListParams{}); err != nil || list.Total != 0 {
		t.Fatalf("List of the other account = %+v, %v", list, err)
	}
}

func TestDeleteIsRefusedWhileAnAgentReleasePinsOneOfItsVersions(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.owner, spec("in-use"))
	ctx := f.env.Ctx()
	// An agent whose draft pins version 1 of the skill.
	modelVersion := f.acct.NewModelVersion("m-"+uuid.NewString()[:6], "openai", "gpt-4.1")
	agentID, draftID := uuid.NewString(), uuid.NewString()
	f.env.Exec(`INSERT INTO agents (id, account_id, name) VALUES ($1, $2, 'uses-it')`, agentID, f.acct.ID)
	f.env.Exec(`INSERT INTO agent_versions (id, agent_id, account_id, ai_model_version_id, version, is_working_draft, status)
		VALUES ($1, $2, $3, $4, 0, true, 'draft')`, draftID, agentID, f.acct.ID, modelVersion)
	f.env.Exec(`INSERT INTO agent_version_skills (agent_version_id, skill_version_id, account_id) VALUES ($1, $2, $3)`, draftID, created.VersionID, f.acct.ID)
	err := f.svc.Delete(ctx, f.owner, created.ID, skills.ExpectVersion(1))
	if !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("Delete of a skill in use = %v, want core.ErrFailedPrecondition", err)
	}
	if got := f.get(t, f.owner, created.ID, 0); got.Version != 1 {
		t.Fatalf("a refused delete changed the skill: %+v", got)
	}
	if f.versions(created.ID) != 1 || !platformtest.Value[bool](f.env, `SELECT current_version_id IS NOT NULL FROM skills WHERE id = $1`, created.ID) {
		t.Fatal("a refused delete left the skill without its version or its pointer")
	}
}

func TestEveryChangeLeavesAnAuditEventAndAnOutboxEvent(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.owner, spec("greeter"))
	ctx := f.env.Ctx()
	next := spec("greeter")
	next.Instructions = "v2 secret instructions"
	if _, err := f.svc.Update(ctx, f.owner, created.ID, next, skills.ExpectVersion(1)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Duplicate(ctx, f.owner, created.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Delete(ctx, f.owner, created.ID, skills.ExpectVersion(2)); err != nil {
		t.Fatal(err)
	}
	audits, events := f.env.AuditActions(f.acct.ID), f.env.OutboxEvents(f.acct.ID)
	for _, want := range []string{"skill.create", "skill.update", "skill.duplicate", "skill.delete"} {
		if !slices.Contains(audits, want) {
			t.Errorf("no audit event %s in %v", want, audits)
		}
	}
	for _, want := range []string{"skill.created", "skill.updated", "skill.deleted"} {
		if !slices.Contains(events, want) {
			t.Errorf("no outbox event %s in %v", want, events)
		}
	}
	// The audit trail names skills and versions. It does not hold what a skill says.
	if n := f.env.Count(`SELECT count(*) FROM audit_events WHERE detail::text LIKE '%kind to%' OR detail::text LIKE '%secret instructions%'`); n != 0 {
		t.Fatalf("%d audit events hold skill content", n)
	}
}

func TestANewSkillWithoutAPermissionLeavesNoTrace(t *testing.T) {
	f := newFixture(t)
	if _, err := f.svc.Create(f.env.Ctx(), f.reporter, spec("denied")); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("reporter Create = %v", err)
	}
	if n := f.env.Count(`SELECT count(*) FROM skills`) + f.env.Count(`SELECT count(*) FROM audit_events WHERE action LIKE 'skill.%'`); n != 0 {
		t.Fatalf("a refused create left %d rows", n)
	}
}
