//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package prompts_test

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
	"github.com/robotelos/robotelos/runtime/controlplane/internal/prompts"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

type fixture struct {
	env   *platformtest.Env
	svc   *prompts.Service
	acct  platformtest.Account
	other platformtest.Account
	// one actor per role, in the account; the outsider belongs to the other account only
	owner, maintainer, developer, developer2, reporter, outsider core.Actor
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	env := platformtest.New(t)
	svc, err := prompts.New(env.App)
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

func spec(name string) prompts.Spec {
	return prompts.Spec{
		Name: name, Description: "d", PromptType: "chat", Scope: "team", Content: "Hello {{name}}",
		Args: []map[string]any{{"name": "name", "description": "who", "required": true}},
	}
}

func (f *fixture) versions(promptID string) int64 {
	return f.env.Count(`SELECT count(*) FROM prompt_versions WHERE prompt_id = $1`, promptID)
}

func (f *fixture) create(t *testing.T, actor core.Actor, in prompts.Spec) prompts.Prompt {
	t.Helper()
	saved, err := f.svc.Create(f.env.Ctx(), actor, in)
	if err != nil {
		t.Fatalf("Create %s: %v", in.Name, err)
	}
	return saved.Prompt
}

func (f *fixture) get(t *testing.T, actor core.Actor, id string, version int32) prompts.Prompt {
	t.Helper()
	p, err := f.svc.Get(f.env.Ctx(), actor, id, version)
	if err != nil {
		t.Fatalf("Get %s: %v", id, err)
	}
	return p
}

func TestCreateStoresTheFirstVersionWithEverythingTheSpecStates(t *testing.T) {
	f := newFixture(t)
	strict := false
	in := spec("support-agent")
	in.Messages = []any{map[string]any{"role": "system", "content": []any{map[string]any{"type": "text", "text": "Be kind"}}}}
	in.Features = map[string]any{"hasRequestContext": true}
	in.OutputMode, in.OutputExamples, in.OutputStrict = "enum", []any{"yes"}, &strict
	in.OutputEnumValues = []string{"yes", "no"}
	saved, err := f.svc.Create(f.env.Ctx(), f.owner, in)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	p := saved.Prompt
	if p.ID == "" || p.Version != 1 || p.VersionCount != 1 || p.Name != "support-agent" || p.PromptType != "chat" || p.Scope != "team" || p.OwnerUserID != "" {
		t.Fatalf("created = %+v", p)
	}
	if p.Content != "Hello {{name}}" || len(p.Args) != 1 || p.Args[0]["name"] != "name" || len(p.Messages) != 1 || p.Features["hasRequestContext"] != true ||
		p.OutputMode != "enum" || strings.Join(p.OutputEnumValues, ",") != "yes,no" || p.OutputStrict || len(p.OutputExamples) != 1 {
		t.Fatalf("the version lost something: %+v", p)
	}
	if got := platformtest.Value[string](f.env, `SELECT created_by::text FROM prompts WHERE id = $1`, p.ID); got != f.owner.UserID {
		t.Fatalf("created_by = %s, want the caller", got)
	}
}

func TestCreateWithoutOptionalPartsIsStored(t *testing.T) {
	f := newFixture(t)
	saved, err := f.svc.Create(f.env.Ctx(), f.owner, prompts.Spec{Name: "bare", Content: "x"})
	if err != nil {
		t.Fatalf("Create of a bare prompt: %v", err)
	}
	p := saved.Prompt
	if p.PromptType != "completion" || p.Scope != "team" || p.OutputMode != "text" || !p.OutputStrict || p.Args == nil || p.Features == nil || p.OutputExamples == nil {
		t.Fatalf("defaults missing: %+v", p)
	}
}

func TestCreateRefusesABrokenContractAndStoresNothing(t *testing.T) {
	f := newFixture(t)
	bad := spec("bad-contract")
	bad.OutputMode = "object"
	bad.OutputSchema = map[string]any{"type": "object", "required": []any{"n"}, "properties": map[string]any{"n": map[string]any{"type": "number", "minimum": 5.0, "maximum": 3.0}}}
	_, err := f.svc.Create(f.env.Ctx(), f.owner, bad)
	var contract *prompts.ContractError
	if !errors.As(err, &contract) || !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("Create = %v, want a ContractError that is core.ErrInvalid", err)
	}
	if len(contract.Problems) != 1 || contract.Problems[0].Pointer != "/properties/n" {
		t.Fatalf("problems = %+v, want the node named", contract.Problems)
	}
	if n := f.env.Count(`SELECT count(*) FROM prompts`); n != 0 {
		t.Fatalf("%d prompts stored after a refused create", n)
	}
}

func TestCreateReturnsTheWarningsOfAnAdvisoryContract(t *testing.T) {
	f := newFixture(t)
	advisory := spec("advisory")
	advisory.OutputMode, advisory.OutputStrict = "object", new(false)
	advisory.OutputSchema = map[string]any{"type": "object", "properties": map[string]any{"s": map[string]any{"$ref": "https://example.com/s.json"}}}
	saved, err := f.svc.Create(f.env.Ctx(), f.owner, advisory)
	if err != nil || len(saved.Warnings) != 1 {
		t.Fatalf("Create = %+v, %v; want it stored with one warning", saved, err)
	}
}

func TestCreateEnforcesTheModeRules(t *testing.T) {
	f := newFixture(t)
	for name, in := range map[string]prompts.Spec{
		"enum without values":    {Name: "e1", Content: "x", OutputMode: "enum"},
		"object without schema":  {Name: "e2", Content: "x", OutputMode: "object"},
		"array with object root": {Name: "e3", Content: "x", OutputMode: "array", OutputSchema: map[string]any{"type": "object"}},
	} {
		if _, err := f.svc.Create(f.env.Ctx(), f.owner, in); !errors.Is(err, core.ErrInvalid) {
			t.Errorf("%s: %v, want core.ErrInvalid", name, err)
		}
	}
}

// A prompt name is unique in its account, team and personal alike (#227): a second prompt of a taken name is refused
// with one conflict text, whoever holds the name and in whichever scope, and nothing is written.
func TestNamesAreUniquePerAccount(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	f.create(t, f.owner, spec("shared"))
	_, teamClash := f.svc.Create(ctx, f.developer, spec("shared"))
	if !errors.Is(teamClash, prompts.ErrNameTaken) || !errors.Is(teamClash, core.ErrConflict) {
		t.Fatalf("a second team prompt of that name = %v, want ErrNameTaken, which is a conflict", teamClash)
	}
	personal := spec("shared")
	personal.Scope = "personal"
	if _, err := f.svc.Create(ctx, f.owner, personal); !errors.Is(err, prompts.ErrNameTaken) {
		t.Fatalf("a personal prompt of a team prompt's name = %v, want ErrNameTaken", err)
	}
	// Another member's personal name is taken too, and the refusal reads the same as a team clash.
	notes := spec("notes")
	notes.Scope = "personal"
	f.create(t, f.developer, notes)
	_, personalClash := f.svc.Create(ctx, f.developer2, notes)
	if !errors.Is(personalClash, prompts.ErrNameTaken) {
		t.Fatalf("another member's personal prompt of that name = %v, want ErrNameTaken", personalClash)
	}
	if personalClash.Error() != teamClash.Error() {
		t.Fatalf("the refusal of another member's personal name %q differs from a team clash %q", personalClash, teamClash)
	}
	if _, err := f.svc.Create(ctx, f.owner, spec("notes")); !errors.Is(err, prompts.ErrNameTaken) {
		t.Fatalf("a team prompt of another member's personal name = %v, want ErrNameTaken", err)
	}
	if n := f.env.Count(`SELECT count(*) FROM prompts WHERE account_id = $1`, f.acct.ID); n != 2 {
		t.Fatalf("prompts of the account = %d, want 2: a refused create writes nothing", n)
	}
	// Another account is not affected.
	if _, err := f.svc.Create(ctx, f.outsider, spec("shared")); err != nil {
		t.Fatalf("another account's prompt of that name: %v", err)
	}
	if _, err := f.svc.Create(ctx, f.outsider, notes); err != nil {
		t.Fatalf("another account's personal prompt of that name: %v", err)
	}
}

// A rename or a move between scopes onto a name that another prompt of the account holds is refused, also when the
// holder is another member's personal prompt that the caller cannot see.
func TestUpdateOntoANameTakenInAnotherScopeIsRefused(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	hidden := spec("hidden")
	hidden.Scope = "personal"
	f.create(t, f.developer2, hidden)
	f.create(t, f.owner, spec("alpha"))
	beta := f.create(t, f.developer, spec("beta"))
	if _, err := f.svc.Update(ctx, f.developer, beta.ID, spec("alpha"), prompts.ExpectVersion(1)); !errors.Is(err, prompts.ErrNameTaken) {
		t.Fatalf("a rename onto a team name = %v, want ErrNameTaken", err)
	}
	if _, err := f.svc.Update(ctx, f.developer, beta.ID, spec("hidden"), prompts.ExpectVersion(1)); !errors.Is(err, prompts.ErrNameTaken) {
		t.Fatalf("a rename onto another member's personal name = %v, want ErrNameTaken", err)
	}
	mine := spec("mine")
	mine.Scope = "personal"
	own := f.create(t, f.developer, mine)
	toTeam := spec("alpha")
	if _, err := f.svc.Update(ctx, f.developer, own.ID, toTeam, prompts.ExpectVersion(1)); !errors.Is(err, prompts.ErrNameTaken) {
		t.Fatalf("a move to the team onto a taken name = %v, want ErrNameTaken", err)
	}
	if got := f.get(t, f.developer, beta.ID, 0); got.Name != "beta" || got.Version != 1 {
		t.Fatalf("a refused rename changed the prompt: %+v", got)
	}
	if got := f.get(t, f.developer, own.ID, 0); got.Name != "mine" || got.Scope != "personal" {
		t.Fatalf("a refused move changed the prompt: %+v", got)
	}
}

func TestAPersonalPromptIsSeenByItsOwnerOnly(t *testing.T) {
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
	if _, err := f.svc.Update(ctx, f.developer, mine.ID, personal, prompts.ExpectVersion(1)); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("another member's Update = %v, want core.ErrNotFound", err)
	}
	if err := f.svc.Delete(ctx, f.developer, mine.ID, prompts.ExpectVersion(1)); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("another member's Delete = %v, want core.ErrNotFound", err)
	}
	if _, err := f.svc.Duplicate(ctx, f.developer, mine.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("another member's Duplicate = %v, want core.ErrNotFound", err)
	}
	list, err := f.svc.List(ctx, f.developer, prompts.ListParams{})
	if err != nil || list.Total != 0 {
		t.Fatalf("another member's List = %+v, %v", list, err)
	}
	// The owner of the account is not special: a personal prompt is seen by the person it belongs to.
	if _, err := f.svc.Get(ctx, f.owner, mine.ID, 0); err != nil {
		t.Fatalf("the owner's Get = %v", err)
	}
	theirs := spec("their-notes")
	theirs.Scope = "personal"
	other := f.create(t, f.maintainer, theirs)
	if _, err := f.svc.Get(ctx, f.owner, other.ID, 0); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("the account owner reading a maintainer's personal prompt = %v, want core.ErrNotFound", err)
	}
}

func TestARoleWithoutManageCanReadButNotWrite(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.owner, spec("greeter"))
	id, ctx := created.ID, f.env.Ctx()
	if _, err := f.svc.Create(ctx, f.reporter, spec("other")); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("reporter Create = %v, want core.ErrForbidden", err)
	}
	if _, err := f.svc.Update(ctx, f.reporter, id, spec("greeter"), prompts.ExpectVersion(1)); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("reporter Update = %v, want core.ErrForbidden", err)
	}
	if _, err := f.svc.Duplicate(ctx, f.reporter, id); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("reporter Duplicate = %v, want core.ErrForbidden", err)
	}
	if err := f.svc.Delete(ctx, f.reporter, id, prompts.ExpectVersion(1)); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("reporter Delete = %v, want core.ErrForbidden", err)
	}
	if got := f.get(t, f.reporter, id, 0); got.ID != id {
		t.Fatalf("reporter Get = %+v", got)
	}
	if _, err := f.listVersions(ctx, f.reporter, id); err != nil {
		t.Fatalf("reporter ListVersions = %v", err)
	}
	f.create(t, f.developer, spec("devs-prompt")) // a developer may manage prompts
	if _, err := f.svc.List(ctx, f.outsider, prompts.ListParams{}); err != nil {
		t.Fatalf("an owner of the other account lists its own account: %v", err)
	}
	asOutsider := core.Actor{UserID: f.outsider.UserID, AccountID: f.acct.ID}
	if _, err := f.svc.List(ctx, asOutsider, prompts.ListParams{}); !errors.Is(err, core.ErrForbidden) {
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
	next.Content = "Hi {{name}}"
	saved, err := f.svc.Update(ctx, f.owner, id, next, prompts.ExpectVersion(1))
	if err != nil || saved.Prompt.Version != 2 || saved.Prompt.VersionCount != 2 || saved.Prompt.Content != "Hi {{name}}" {
		t.Fatalf("Update = %+v, %v; want version 2", saved.Prompt, err)
	}
	if got := f.get(t, f.owner, id, 1); got.Content != "Hello {{name}}" || got.Version != 1 {
		t.Fatalf("version 1 changed: %+v", got)
	}
	// What a version holds: the template, its arguments, the messages and the output contract.
	for field, change := range map[string]func(*prompts.Spec){
		"args":       func(s *prompts.Spec) { s.Args = nil },
		"messages":   func(s *prompts.Spec) { s.Messages = []any{map[string]any{"role": "user"}} },
		"examples":   func(s *prompts.Spec) { s.OutputExamples = []any{"x"} },
		"strictness": func(s *prompts.Spec) { s.OutputStrict = new(false) },
		"content":    func(s *prompts.Spec) { s.Content = "changed again" },
	} {
		cur := f.get(t, f.owner, id, 0)
		s := cur.Spec()
		change(&s)
		got, err := f.svc.Update(ctx, f.owner, id, s, prompts.ExpectVersion(cur.Version))
		if err != nil || got.Prompt.Version != cur.Version+1 {
			t.Errorf("changing the %s: version %d, %v; want %d", field, got.Prompt.Version, err, cur.Version+1)
		}
	}
	// The row of the prompt carries the number of its current version: the database keeps it, not the service.
	cur := f.get(t, f.owner, id, 0)
	if got := platformtest.Value[int32](f.env, `SELECT version FROM prompts WHERE id = $1`, id); got != cur.Version {
		t.Fatalf("prompts.version = %d, want the current version %d", got, cur.Version)
	}
}

// What is on the prompt and not in a version (the name, the description, the type, the feature flags, the scope) is
// metadata, as the name, the type and the labels of a model are: a change of it alone is saved and stores no version,
// so the lock number does not move and nothing a release was built from changes.
func TestAChangeOfTheMetadataAloneIsSavedAndStoresNoVersion(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.owner, spec("greeter"))
	id, ctx := created.ID, f.env.Ctx()
	next := spec("greeter")
	next.Content = "Hi {{name}}"
	if _, err := f.svc.Update(ctx, f.owner, id, next, prompts.ExpectVersion(1)); err != nil {
		t.Fatal(err)
	}
	for field, change := range map[string]func(*prompts.Spec){
		"name":        func(s *prompts.Spec) { s.Name = "greeter-renamed" },
		"description": func(s *prompts.Spec) { s.Description = "changed" },
		"type":        func(s *prompts.Spec) { s.PromptType = "completion" },
		"features":    func(s *prompts.Spec) { s.Features = map[string]any{"a": 1.0} },
		"scope":       func(s *prompts.Spec) { s.Scope = "personal" },
	} {
		before := f.get(t, f.owner, id, 0)
		s := before.Spec()
		change(&s)
		audits := len(f.env.AuditActions(f.acct.ID))
		got, err := f.svc.Update(ctx, f.owner, id, s, prompts.ExpectVersion(before.Version))
		if err != nil {
			t.Fatalf("changing the %s: %v", field, err)
		}
		if got.Prompt.Version != before.Version || got.Prompt.VersionCount != before.VersionCount || got.Prompt.VersionID != before.VersionID {
			t.Errorf("changing the %s stored a version: %+v after %+v", field, got.Prompt, before)
		}
		if n := platformtest.Value[int32](f.env, `SELECT version FROM prompts WHERE id = $1`, id); n != before.Version {
			t.Errorf("changing the %s moved prompts.version to %d", field, n)
		}
		// The row is saved all the same, and the change is audited as a change of the prompt without a new version.
		saved := f.get(t, f.owner, id, 0)
		if saved.Name != s.Name || saved.Description != s.Description || saved.PromptType != s.PromptType || saved.Scope != s.Scope || len(saved.Features) != len(s.Features) {
			t.Errorf("changing the %s did not save the row: %+v", field, saved)
		}
		if len(f.env.AuditActions(f.acct.ID)) != audits+1 {
			t.Errorf("changing the %s left no audit event", field)
		}
	}
	if n := f.versions(id); n != 2 {
		t.Fatalf("%d versions after five metadata changes, want 2", n)
	}
	if got := platformtest.Value[bool](f.env, `SELECT newest.created_at < p.updated_at FROM prompts p JOIN prompt_versions newest ON newest.id = p.current_version_id WHERE p.id = $1`, id); !got {
		t.Error("updated_at of the prompt did not move past its newest version")
	}
	// Old versions are still readable under the version that held them, and the template of a version never changes.
	if got := f.get(t, f.owner, id, 1); got.Content != "Hello {{name}}" || got.Version != 1 {
		t.Fatalf("version 1 = %+v", got)
	}
	// A change of the metadata together with the template is one version.
	cur := f.get(t, f.owner, id, 0)
	both := cur.Spec()
	both.Name, both.Content = "both-at-once", "new template"
	if got, err := f.svc.Update(ctx, f.owner, id, both, prompts.ExpectVersion(cur.Version)); err != nil || got.Prompt.Version != cur.Version+1 || got.Prompt.Name != "both-at-once" {
		t.Fatalf("a rename together with the template = %+v, %v; want one new version", got.Prompt, err)
	}
	// A refused rename leaves everything as it was (the prompt is personal by now, so the name is taken in that scope).
	taken := spec("taken")
	taken.Scope = "personal"
	f.create(t, f.owner, taken)
	cur = f.get(t, f.owner, id, 0)
	clash := cur.Spec()
	clash.Name = "taken"
	if _, err := f.svc.Update(ctx, f.owner, id, clash, prompts.ExpectVersion(cur.Version)); !errors.Is(err, prompts.ErrNameTaken) {
		t.Fatalf("a rename onto a taken name = %v", err)
	}
	if after := f.get(t, f.owner, id, 0); after.Name != cur.Name || after.Version != cur.Version {
		t.Fatalf("a refused rename changed the prompt: %+v", after)
	}
}

func TestUpdateWithoutAChangeStoresNothing(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.owner, spec("greeter"))
	id, ctx := created.ID, f.env.Ctx()
	audits, events := len(f.env.AuditActions(f.acct.ID)), len(f.env.OutboxEvents(f.acct.ID))
	saved, err := f.svc.Update(ctx, f.owner, id, spec("greeter"), prompts.ExpectVersion(1))
	if err != nil || saved.Prompt.Version != 1 || saved.Prompt.VersionCount != 1 {
		t.Fatalf("an unchanged save = %+v, %v; want version 1 and no new version", saved.Prompt, err)
	}
	if n := f.versions(id); n != 1 {
		t.Fatalf("%d versions stored by an unchanged save, want 1", n)
	}
	if len(f.env.AuditActions(f.acct.ID)) != audits || len(f.env.OutboxEvents(f.acct.ID)) != events {
		t.Fatal("an unchanged save wrote an audit event or an outbox event: a retry must leave no trace")
	}
	// Key order of a schema is not a change.
	withSchema := spec("schema")
	withSchema.OutputMode = "object"
	withSchema.OutputSchema = map[string]any{"type": "object", "properties": map[string]any{"a": map[string]any{"type": "string"}, "b": map[string]any{"type": "string"}}}
	c2 := f.create(t, f.owner, withSchema)
	again, err := f.svc.Update(ctx, f.owner, c2.ID, withSchema, prompts.ExpectVersion(1))
	if err != nil || again.Prompt.Version != 1 {
		t.Fatalf("the same schema = %+v, %v", again.Prompt, err)
	}
}

func TestUpdateRefusesAStaleVersionUnlessForced(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.owner, spec("greeter"))
	id, ctx := created.ID, f.env.Ctx()
	first := spec("greeter")
	first.Content = "first edit"
	if _, err := f.svc.Update(ctx, f.owner, id, first, prompts.ExpectVersion(1)); err != nil {
		t.Fatal(err)
	}

	second := spec("greeter")
	second.Content = "second edit, built on version 1"
	_, err := f.svc.Update(ctx, f.developer, id, second, prompts.ExpectVersion(1))
	var conflict *core.VersionConflict
	if !errors.As(err, &conflict) || conflict.Current != 2 || conflict.Attempted != 1 || conflict.Resource != "prompt" || !errors.Is(err, core.ErrConflict) {
		t.Fatalf("a stale update = %v, want a VersionConflict of the prompt naming version 2", err)
	}
	if got := f.get(t, f.owner, id, 0); got.Content != "first edit" || got.Version != 2 {
		t.Fatalf("a refused update changed the prompt: %+v", got)
	}

	forced, err := f.svc.Update(ctx, f.developer, id, second, prompts.ExpectVersion(1), prompts.Force())
	if err != nil || forced.Prompt.Version != 3 || forced.Prompt.Content != "second edit, built on version 1" {
		t.Fatalf("a forced update = %+v, %v; want version 3 on top of the current one", forced.Prompt, err)
	}
	// Inside the service a caller may give neither: the change is then built on the prompt as it is.
	third := spec("greeter")
	third.Content = "no expectation"
	if got, err := f.svc.Update(ctx, f.owner, id, third); err != nil || got.Prompt.Version != 4 {
		t.Fatalf("an update that names no version = %+v, %v", got.Prompt, err)
	}
}

func TestAPersonalityKeepsItsTypeAndAnUpdateWithoutATypeKeepsTheStoredOne(t *testing.T) {
	f := newFixture(t)
	persona := spec("friendly-voice")
	persona.PromptType = "personality"
	created := f.create(t, f.owner, persona)
	ctx := f.env.Ctx()
	turn := persona
	turn.PromptType = "chat"
	if _, err := f.svc.Update(ctx, f.owner, created.ID, turn, prompts.ExpectVersion(1)); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("turning a personality into a chat prompt = %v, want core.ErrInvalid", err)
	}
	if got := f.get(t, f.owner, created.ID, 0); got.PromptType != "personality" || got.Version != 1 {
		t.Fatalf("a refused update changed the prompt: %+v", got)
	}

	chat := f.create(t, f.owner, spec("agent-brain"))
	keep := spec("agent-brain")
	keep.PromptType, keep.Content = "", "new content"
	got, err := f.svc.Update(ctx, f.owner, chat.ID, keep, prompts.ExpectVersion(1))
	if err != nil || got.Prompt.PromptType != "chat" || got.Prompt.Version != 2 {
		t.Fatalf("an update that names no type = %+v, %v; want the stored chat type", got.Prompt, err)
	}
	toCompletion := keep
	toCompletion.PromptType = "completion"
	if got, err := f.svc.Update(ctx, f.owner, chat.ID, toCompletion, prompts.ExpectVersion(2)); err != nil || got.Prompt.PromptType != "completion" {
		t.Fatalf("a chat prompt may become a completion prompt: %+v, %v", got.Prompt, err)
	}
}

func TestUpdateChecksTheContractItWritesAndWritesNothingWhenItIsBroken(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.owner, spec("greeter"))
	broken := spec("greeter")
	broken.OutputMode = "enum"
	if _, err := f.svc.Update(f.env.Ctx(), f.owner, created.ID, broken, prompts.ExpectVersion(1)); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("an enum without values = %v, want core.ErrInvalid", err)
	}
	if n := f.versions(created.ID); n != 1 {
		t.Fatalf("%d versions after a refused update, want 1", n)
	}
}

func TestAStoredAdvisoryContractWithAMalformedKeywordCanStillHaveItsContentEdited(t *testing.T) {
	f := newFixture(t)
	// A contract saved before the check existed: advisory, with a keyword the check reads as malformed. A new one
	// would be refused, so the version is written as the database owner.
	promptID, versionID := uuid.NewString(), uuid.NewString()
	f.env.Exec(`INSERT INTO prompts (id, account_id, name, created_by) VALUES ($1, $2, 'tolerant', $3)`, promptID, f.acct.ID, f.owner.UserID)
	f.env.Exec(`INSERT INTO prompt_versions (id, prompt_id, account_id, version, content, output_mode, output_schema, output_strict)
		VALUES ($1, $2, $3, 1, 'x', 'object', $4::jsonb, false)`, versionID, promptID, f.acct.ID,
		`{"type":"object","properties":{"list":{"type":"array","minItems":"two"}}}`)
	ctx := f.env.Ctx()
	stored := f.get(t, f.owner, promptID, 0)
	edit := stored.Spec()
	edit.Content = "edited"
	got, err := f.svc.Update(ctx, f.owner, promptID, edit, prompts.ExpectVersion(1))
	if err != nil || got.Prompt.Version != 2 {
		t.Fatalf("a content only edit = %+v, %v; the contract is unchanged and must not block it", got.Prompt, err)
	}
	changed := edit
	changed.OutputSchema = map[string]any{"type": "object", "properties": map[string]any{"list": map[string]any{"type": "array", "minItems": "three"}}}
	if _, err := f.svc.Update(ctx, f.owner, promptID, changed, prompts.ExpectVersion(2)); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("a changed malformed keyword = %v, want core.ErrInvalid", err)
	}
}

func TestUpdateCanMoveAPromptBetweenScopes(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.developer, spec("notes"))
	ctx := f.env.Ctx()
	toPersonal := spec("notes")
	toPersonal.Scope = "personal"
	got, err := f.svc.Update(ctx, f.developer, created.ID, toPersonal, prompts.ExpectVersion(1))
	if err != nil || got.Prompt.Scope != "personal" || got.Prompt.OwnerUserID != f.developer.UserID {
		t.Fatalf("to personal = %+v, %v", got.Prompt, err)
	}
	if _, err := f.svc.Get(ctx, f.owner, created.ID, 0); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("after the move another member's Get = %v, want core.ErrNotFound", err)
	}
	toTeam := toPersonal
	toTeam.Scope = "team"
	got, err = f.svc.Update(ctx, f.developer, created.ID, toTeam, prompts.ExpectVersion(1))
	if err != nil || got.Prompt.Scope != "team" || got.Prompt.OwnerUserID != "" {
		t.Fatalf("back to team = %+v, %v", got.Prompt, err)
	}
	if _, err := f.svc.Get(ctx, f.owner, created.ID, 0); err != nil {
		t.Fatalf("the team sees it again: %v", err)
	}
}

func TestUpdateOfAMissingPromptAndRenameOntoATakenName(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	if _, err := f.svc.Update(ctx, f.owner, uuid.NewString(), spec("x"), prompts.ExpectVersion(1)); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Update of a missing prompt = %v, want core.ErrNotFound", err)
	}
	if _, err := f.svc.Update(ctx, f.owner, "not-a-uuid", spec("x"), prompts.ExpectVersion(1)); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Update of a malformed id = %v, want core.ErrNotFound", err)
	}
	f.create(t, f.owner, spec("one"))
	two := f.create(t, f.owner, spec("two"))
	if _, err := f.svc.Update(ctx, f.owner, two.ID, spec("one"), prompts.ExpectVersion(1)); !errors.Is(err, prompts.ErrNameTaken) {
		t.Fatalf("a rename onto a taken name = %v, want ErrNameTaken", err)
	}
	if got := f.get(t, f.owner, two.ID, 0); got.Name != "two" || got.Version != 1 {
		t.Fatalf("a refused rename changed the prompt: %+v", got)
	}
}

func TestGetByVersionAndListVersions(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.owner, spec("greeter"))
	id, ctx := created.ID, f.env.Ctx()
	next := spec("greeter")
	next.Content = "v2"
	if _, err := f.svc.Update(ctx, f.owner, id, next, prompts.ExpectVersion(1)); err != nil {
		t.Fatal(err)
	}

	versions, err := f.listVersions(ctx, f.owner, id)
	if err != nil || len(versions) != 2 || versions[0].Version != 2 || !versions[0].IsCurrent || versions[1].Version != 1 || versions[1].IsCurrent {
		t.Fatalf("versions = %+v, %v; want newest first with the current one marked", versions, err)
	}
	if got := f.get(t, f.owner, id, 1); got.Content != "Hello {{name}}" {
		t.Fatalf("Get version 1 = %+v", got)
	}
	if _, err := f.svc.Get(ctx, f.owner, id, 9); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Get of a missing version = %v, want core.ErrNotFound", err)
	}
	if _, err := f.svc.Get(ctx, f.owner, "not-a-uuid", 1); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Get of a malformed id = %v, want core.ErrNotFound", err)
	}
	if _, err := f.listVersions(ctx, f.owner, uuid.NewString()); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("ListVersions of a missing prompt = %v, want core.ErrNotFound", err)
	}
}

func TestListFiltersAndPages(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	for i := range 17 {
		in := spec("paged-" + string(rune('a'+i)))
		if i%2 == 1 {
			in.PromptType = "completion"
		}
		f.create(t, f.owner, in)
	}
	codec := page.RandomCodec()
	request := func(token string) prompts.ListParams {
		q, err := page.Begin(codec, prompts.PageSpec, page.Request{Resource: "prompts", Account: "a", Principal: "u", PageSize: 15, PageToken: token})
		if err != nil {
			t.Fatalf("page.Begin: %v", err)
		}
		return prompts.ListParams{Page: q}
	}
	first, err := f.svc.List(ctx, f.owner, request(""))
	if err != nil || len(first.Prompts) != 15 || first.Total != 17 || first.NextPageToken == "" || first.Prompts[0].Name != "paged-a" {
		t.Fatalf("first page = %d prompts, total %d, token %q, %v", len(first.Prompts), first.Total, first.NextPageToken, err)
	}
	second, err := f.svc.List(ctx, f.owner, request(first.NextPageToken))
	if err != nil || len(second.Prompts) != 2 || second.NextPageToken != "" || second.Prompts[0].Name != "paged-p" {
		t.Fatalf("second page = %d prompts, token %q, %v: want the last two and no token", len(second.Prompts), second.NextPageToken, err)
	}
	if chat, _ := f.svc.List(ctx, f.owner, prompts.ListParams{PromptType: "chat"}); chat.Total != 9 {
		t.Fatalf("chat prompts = %d, want 9", chat.Total)
	}
	if found, _ := f.svc.List(ctx, f.owner, prompts.ListParams{Query: "PAGED-C"}); found.Total != 1 {
		t.Fatalf("a search for PAGED-C = %d, want 1 (case insensitive)", found.Total)
	}
	if literal, _ := f.svc.List(ctx, f.owner, prompts.ListParams{Query: "%"}); literal.Total != 0 {
		t.Fatalf("a search for %% = %d, want 0: the wildcard is a character", literal.Total)
	}
	if empty, _ := f.svc.List(ctx, f.owner, prompts.ListParams{Query: "zzz"}); empty.Total != 0 || len(empty.Prompts) != 0 || empty.NextPageToken != "" {
		t.Fatalf("no match = %+v", empty)
	}
	personal := spec("mine")
	personal.Scope = "personal"
	f.create(t, f.owner, personal)
	if mine, _ := f.svc.List(ctx, f.owner, prompts.ListParams{Scope: "personal"}); mine.Total != 1 {
		t.Fatalf("personal prompts = %d, want 1", mine.Total)
	}
	if team, _ := f.svc.List(ctx, f.owner, prompts.ListParams{Scope: "team"}); team.Total != 17 {
		t.Fatalf("team prompts = %d, want 17", team.Total)
	}
}

func TestDuplicateCopiesTheWholeCurrentVersion(t *testing.T) {
	f := newFixture(t)
	rich := spec("rich")
	rich.Messages = []any{map[string]any{"role": "system"}}
	rich.Features = map[string]any{"a": true}
	rich.OutputMode = "object"
	rich.OutputSchema = map[string]any{"type": "object", "properties": map[string]any{"a": map[string]any{"type": "string"}}}
	rich.OutputExamples = []any{map[string]any{"a": "x"}}
	created := f.create(t, f.owner, rich)
	ctx := f.env.Ctx()
	edit := rich
	edit.Content = "current content"
	if _, err := f.svc.Update(ctx, f.owner, created.ID, edit, prompts.ExpectVersion(1)); err != nil {
		t.Fatal(err)
	}

	copied, err := f.svc.Duplicate(ctx, f.owner, created.ID)
	if err != nil {
		t.Fatalf("Duplicate: %v", err)
	}
	if copied.Name != "rich-2" || copied.Version != 1 || copied.ID == created.ID || copied.Content != "current content" {
		t.Fatalf("copy = %+v", copied)
	}
	// What the prototype lost: arguments, messages, features and the output contract.
	if len(copied.Args) != 1 || len(copied.Messages) != 1 || copied.Features["a"] != true || copied.OutputMode != "object" || copied.OutputSchema == nil || len(copied.OutputExamples) != 1 {
		t.Fatalf("the copy lost parts of the prompt: %+v", copied)
	}
	if third, _ := f.svc.Duplicate(ctx, f.owner, created.ID); third.Name != "rich-3" {
		t.Fatalf("a second copy = %q, want rich-3", third.Name)
	}
	if !slices.Contains(f.env.AuditActions(f.acct.ID), "prompt.duplicate") {
		t.Fatal("a duplicate left no audit event")
	}
}

func TestDuplicateOfAPersonalPromptBelongsToTheCaller(t *testing.T) {
	f := newFixture(t)
	personal := spec("notes")
	personal.Scope = "personal"
	created := f.create(t, f.owner, personal)
	copied, err := f.svc.Duplicate(f.env.Ctx(), f.owner, created.ID)
	if err != nil || copied.Scope != "personal" || copied.OwnerUserID != f.owner.UserID || copied.Name != "notes-2" {
		t.Fatalf("copy = %+v, %v", copied, err)
	}
}

// A copy finds a free name also past a name that another member's personal prompt holds and the caller cannot see.
func TestDuplicateSkipsANameHeldByAPersonalPromptOfAnotherMember(t *testing.T) {
	f := newFixture(t)
	greeter := f.create(t, f.owner, spec("greeter"))
	hidden := spec("greeter-2")
	hidden.Scope = "personal"
	f.create(t, f.developer2, hidden)
	copied, err := f.svc.Duplicate(f.env.Ctx(), f.developer, greeter.ID)
	if err != nil || copied.Name != "greeter-3" || copied.Scope != "team" {
		t.Fatalf("copy = %+v, %v; want the team prompt greeter-3", copied, err)
	}
}

// The search for a free name is bounded: when every name it tries is held by prompts the caller cannot see, the copy is
// refused as a conflict and writes nothing.
func TestDuplicateGivesUpAsAConflictWhenEveryNameItTriesIsTaken(t *testing.T) {
	f := newFixture(t)
	greeter := f.create(t, f.owner, spec("greeter"))
	for i := 2; i <= 21; i++ {
		hidden := spec(fmt.Sprintf("greeter-%d", i))
		hidden.Scope = "personal"
		f.create(t, f.developer2, hidden)
	}
	before := f.env.Count(`SELECT count(*) FROM prompts WHERE account_id = $1`, f.acct.ID)
	if _, err := f.svc.Duplicate(f.env.Ctx(), f.developer, greeter.ID); !errors.Is(err, prompts.ErrNameTaken) || !errors.Is(err, core.ErrConflict) {
		t.Fatalf("a copy with every name taken = %v, want ErrNameTaken, which is a conflict", err)
	}
	if after := f.env.Count(`SELECT count(*) FROM prompts WHERE account_id = $1`, f.acct.ID); after != before {
		t.Fatalf("a refused copy wrote %d prompts", after-before)
	}
}

func TestDeleteRemovesThePromptAndItsVersions(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.owner, spec("greeter"))
	id, ctx := created.ID, f.env.Ctx()
	next := spec("greeter")
	next.Content = "v2"
	if _, err := f.svc.Update(ctx, f.owner, id, next, prompts.ExpectVersion(1)); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Delete(ctx, f.owner, id, prompts.ExpectVersion(2)); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := f.svc.Get(ctx, f.owner, id, 0); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Get after delete = %v, want core.ErrNotFound", err)
	}
	if n := f.versions(id); n != 0 {
		t.Fatalf("%d versions remain after delete", n)
	}
	if err := f.svc.Delete(ctx, f.owner, id, prompts.Force()); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("second Delete = %v, want core.ErrNotFound", err)
	}
	if err := f.svc.Delete(ctx, f.owner, "not-a-uuid", prompts.Force()); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Delete of a malformed id = %v, want core.ErrNotFound", err)
	}
}

func TestDeleteIsLockedLikeAnUpdate(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.owner, spec("greeter"))
	id, ctx := created.ID, f.env.Ctx()
	next := spec("greeter")
	next.Content = "v2"
	if _, err := f.svc.Update(ctx, f.owner, id, next, prompts.ExpectVersion(1)); err != nil {
		t.Fatal(err)
	}
	err := f.svc.Delete(ctx, f.developer, id, prompts.ExpectVersion(1))
	var conflict *core.VersionConflict
	if !errors.As(err, &conflict) || conflict.Current != 2 || conflict.Attempted != 1 {
		t.Fatalf("a delete decided on version 1 of a prompt at version 2 = %v, want a VersionConflict", err)
	}
	if n := f.versions(id); n != 2 {
		t.Fatalf("a refused delete removed versions: %d left", n)
	}
	if err := f.svc.Delete(ctx, f.developer, id, prompts.ExpectVersion(1), prompts.Force()); err != nil {
		t.Fatalf("a forced delete = %v", err)
	}
}

func TestAPromptOfAnotherAccountIsNeverReached(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.owner, spec("greeter"))
	ctx := f.env.Ctx()
	if _, err := f.svc.Get(ctx, f.outsider, created.ID, 0); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("a prompt id of another account through the own account = %v, want core.ErrNotFound", err)
	}
	if err := f.svc.Delete(ctx, f.outsider, created.ID, prompts.Force()); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Delete across accounts = %v, want core.ErrNotFound", err)
	}
	if _, err := f.svc.Update(ctx, f.outsider, created.ID, spec("greeter"), prompts.Force()); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Update across accounts = %v, want core.ErrNotFound", err)
	}
	if list, err := f.svc.List(ctx, f.outsider, prompts.ListParams{}); err != nil || list.Total != 0 {
		t.Fatalf("List of the other account = %+v, %v", list, err)
	}
}

func TestDeleteIsRefusedWhileAnAgentReleasePinsOneOfItsVersions(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.owner, spec("in-use"))
	ctx := f.env.Ctx()
	// An agent whose draft pins version 1 of the prompt.
	modelVersion := f.acct.NewModelVersion("m-"+uuid.NewString()[:6], "openai", "gpt-4.1")
	agentID := uuid.NewString()
	f.env.Exec(`INSERT INTO agents (id, account_id, name) VALUES ($1, $2, 'uses-it')`, agentID, f.acct.ID)
	f.env.Exec(`INSERT INTO agent_versions (agent_id, account_id, ai_model_version_id, prompt_version_id, version, is_working_draft, status)
		VALUES ($1, $2, $3, $4, 0, true, 'draft')`, agentID, f.acct.ID, modelVersion, created.VersionID)
	err := f.svc.Delete(ctx, f.owner, created.ID, prompts.ExpectVersion(1))
	if !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("Delete of a prompt in use = %v, want core.ErrFailedPrecondition", err)
	}
	if got := f.get(t, f.owner, created.ID, 0); got.Version != 1 {
		t.Fatalf("a refused delete changed the prompt: %+v", got)
	}
	if f.versions(created.ID) != 1 || platformtest.Value[bool](f.env, `SELECT current_version_id IS NOT NULL FROM prompts WHERE id = $1`, created.ID) == false {
		t.Fatal("a refused delete left the prompt without its version or its pointer")
	}
}

// The edit form loads an older version into the form, so a version in the list carries its whole contract.
func TestListVersionsCarriesTheWholeContractOfEveryVersion(t *testing.T) {
	f := newFixture(t)
	strict := false
	first := spec("contracts")
	first.OutputMode, first.OutputStrict = "enum", &strict
	first.OutputEnumValues = []string{"yes", "no"}
	first.OutputExamples = []any{"yes"}
	created := f.create(t, f.owner, first)
	ctx := f.env.Ctx()
	second := spec("contracts")
	second.OutputMode = "object"
	second.OutputSchema = map[string]any{"type": "object", "properties": map[string]any{"a": map[string]any{"type": "string"}}}
	if _, err := f.svc.Update(ctx, f.owner, created.ID, second, prompts.ExpectVersion(1)); err != nil {
		t.Fatal(err)
	}
	versions, err := f.listVersions(ctx, f.owner, created.ID)
	if err != nil || len(versions) != 2 {
		t.Fatalf("versions = %+v, %v", versions, err)
	}
	object, enum := versions[0], versions[1]
	if object.Mode != "object" || object.OutputSchema["type"] != "object" || !object.OutputStrict || len(object.OutputEnumValues) != 0 {
		t.Fatalf("version 2 lost its contract: %+v", object)
	}
	if enum.Mode != "enum" || strings.Join(enum.OutputEnumValues, ",") != "yes,no" || len(enum.OutputExamples) != 1 || enum.OutputStrict {
		t.Fatalf("version 1 lost its contract: %+v", enum)
	}
	if enum.CreatedBy != f.owner.UserID {
		t.Fatalf("created_by = %q, want the caller", enum.CreatedBy)
	}
}

func TestEveryChangeLeavesAnAuditEventAndAnOutboxEvent(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.owner, spec("greeter"))
	ctx := f.env.Ctx()
	next := spec("greeter")
	next.Content = "v2"
	if _, err := f.svc.Update(ctx, f.owner, created.ID, next, prompts.ExpectVersion(1)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Duplicate(ctx, f.owner, created.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Delete(ctx, f.owner, created.ID, prompts.ExpectVersion(2)); err != nil {
		t.Fatal(err)
	}
	audits, events := f.env.AuditActions(f.acct.ID), f.env.OutboxEvents(f.acct.ID)
	for _, want := range []string{"prompt.create", "prompt.update", "prompt.duplicate", "prompt.delete"} {
		if !slices.Contains(audits, want) {
			t.Errorf("no audit event %s in %v", want, audits)
		}
	}
	for _, want := range []string{"prompt.created", "prompt.updated", "prompt.deleted"} {
		if !slices.Contains(events, want) {
			t.Errorf("no outbox event %s in %v", want, events)
		}
	}
	// The audit trail names prompts and versions. It does not hold what a prompt says.
	if n := f.env.Count(`SELECT count(*) FROM audit_events WHERE detail::text LIKE '%Hello%' OR detail::text LIKE '%v2%'`); n != 0 {
		t.Fatalf("%d audit events hold prompt content", n)
	}
}

func TestANewPromptWithoutAPermissionLeavesNoTrace(t *testing.T) {
	f := newFixture(t)
	if _, err := f.svc.Create(f.env.Ctx(), f.reporter, spec("denied")); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("reporter Create = %v", err)
	}
	if n := f.env.Count(`SELECT count(*) FROM prompts`) + f.env.Count(`SELECT count(*) FROM audit_events WHERE action LIKE 'prompt.%'`); n != 0 {
		t.Fatalf("a refused create left %d rows", n)
	}
}
