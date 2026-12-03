//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models_test

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/models"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/secretstore"
	"github.com/robotelos/robotelos/runtime/internal/credentialseal"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

type fixture struct {
	env     *platformtest.Env
	svc     *models.Service
	secrets *secretstore.File
	acct    platformtest.Account
	other   platformtest.Account
	// one actor per role, in the account; the outsider belongs to the other account only
	owner, maintainer, developer, reporter, outsider core.Actor
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	env := platformtest.New(t)
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(keyPath, []byte(base64.StdEncoding.EncodeToString(key)), 0o600); err != nil {
		t.Fatal(err)
	}
	sealer, err := credentialseal.FromKeyFile(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	secrets, err := secretstore.NewFile(t.TempDir(), sealer, "test")
	if err != nil {
		t.Fatal(err)
	}
	svc, err := models.New(env.App, secrets)
	if err != nil {
		t.Fatal(err)
	}
	acct, other := env.NewAccount(), env.NewAccount()
	as := func(a platformtest.Account, u platformtest.User) core.Actor {
		return core.Actor{UserID: u.ID, AccountID: a.ID}
	}
	return &fixture{
		env: env, svc: svc, secrets: secrets, acct: acct, other: other,
		owner: as(acct, acct.Owner), maintainer: as(acct, acct.NewMember("maintainer")), developer: as(acct, acct.NewMember("developer")),
		reporter: as(acct, acct.NewMember("reporter")), outsider: as(other, other.Owner),
	}
}

func spec(name string) models.Spec {
	w := int32(128000)
	return models.Spec{
		Name: name, Provider: "openai", ProviderModelID: "gpt-4.1", AuthStrategy: "api_key",
		AuthConfig: map[string]any{"baseURL": "https://api.example.test"}, Labels: map[string]string{"team": "a"},
		ContextWindow: &w, Capabilities: []string{"streaming", "vision"},
	}
}

// specOf is what a client sends back after reading a model: its stored state, as a spec.
func specOf(m models.Model) models.Spec {
	return models.Spec{
		Name: m.Name, ModelType: m.ModelType, Provider: m.Provider, ProviderModelID: m.ProviderModelID, AuthStrategy: m.AuthStrategy,
		AuthConfig: m.AuthConfig, Labels: m.Labels, ContextWindow: m.ContextWindow, MaxOutputTokens: m.MaxOutputTokens, Capabilities: m.Capabilities,
	}
}

func (f *fixture) create(t *testing.T, name string) models.Model {
	t.Helper()
	m, err := f.svc.Create(f.env.Ctx(), f.owner, spec(name))
	if err != nil {
		t.Fatalf("Create %s: %v", name, err)
	}
	return m
}

func (f *fixture) versions(modelID string) int64 {
	return f.env.Count(`SELECT count(*) FROM ai_model_versions WHERE ai_model_id = $1`, modelID)
}

func TestCreateAssignsAReferenceAndHoldsNoValue(t *testing.T) {
	f := newFixture(t)
	m := f.create(t, "gpt")
	if m.Version != 1 || !m.IsActive || m.Name != "gpt" || m.ID == "" || m.ModelType != "chat" {
		t.Fatalf("created = %+v", m)
	}
	if want := "secret://models/" + m.ID; m.SecretRef != want {
		t.Fatalf("secret ref = %q, want %q", m.SecretRef, want)
	}
	if m.HasCredential {
		t.Fatal("a model that was never given a credential reports one")
	}
	if got := platformtest.Value[string](f.env, `SELECT secret_ref FROM ai_model_versions WHERE ai_model_id = $1`, m.ID); got != m.SecretRef {
		t.Fatalf("the version stores %q, want the reference %q", got, m.SecretRef)
	}
	// The value arrives at the intake, which writes to the store; the model then says so.
	if err := f.secrets.Put(f.env.Ctx(), f.acct.ID, m.SecretRef, []byte("sk-very-secret")); err != nil {
		t.Fatal(err)
	}
	got, err := f.svc.Get(f.env.Ctx(), f.reporter, m.ID)
	if err != nil || !got.HasCredential {
		t.Fatalf("Get = %+v, %v; want a stored credential", got, err)
	}
	// Nothing of the value is in the control database, in any column of any model table, or in what the service says.
	for _, q := range []string{
		`SELECT count(*) FROM ai_models WHERE ai_models::text LIKE '%sk-very-secret%'`,
		`SELECT count(*) FROM ai_model_versions WHERE ai_model_versions::text LIKE '%sk-very-secret%'`,
		`SELECT count(*) FROM audit_events WHERE detail::text LIKE '%sk-very-secret%'`,
		`SELECT count(*) FROM outbox_events WHERE payload::text LIKE '%sk-very-secret%'`,
	} {
		if n := f.env.Count(q); n != 0 {
			t.Errorf("%s: %d rows hold the value", q, n)
		}
	}
}

func TestCreateRefusesADuplicateName(t *testing.T) {
	f := newFixture(t)
	f.create(t, "gpt")
	_, err := f.svc.Create(f.env.Ctx(), f.owner, spec("gpt"))
	if !errors.Is(err, core.ErrConflict) || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("duplicate = %v, want a conflict that says the name exists", err)
	}
	var vc *core.VersionConflict
	if errors.As(err, &vc) {
		t.Fatal("a taken name is not a stale version")
	}
}

func TestARoleWithoutManageCanReadButNotWrite(t *testing.T) {
	f := newFixture(t)
	m := f.create(t, "gpt")
	for name, actor := range map[string]core.Actor{"reporter": f.reporter, "developer": f.developer} {
		ctx := f.env.Ctx()
		if _, err := f.svc.Create(ctx, actor, spec("other")); !errors.Is(err, core.ErrForbidden) {
			t.Errorf("%s Create = %v, want ErrForbidden", name, err)
		}
		if _, err := f.svc.Update(ctx, actor, m.ID, spec("gpt"), models.Force()); !errors.Is(err, core.ErrForbidden) {
			t.Errorf("%s Update = %v, want ErrForbidden", name, err)
		}
		if _, err := f.svc.Archive(ctx, actor, m.ID, models.Force()); !errors.Is(err, core.ErrForbidden) {
			t.Errorf("%s Archive = %v, want ErrForbidden", name, err)
		}
		if err := f.svc.Delete(ctx, actor, m.ID, models.Force()); !errors.Is(err, core.ErrForbidden) {
			t.Errorf("%s Delete = %v, want ErrForbidden", name, err)
		}
		got, err := f.svc.Get(ctx, actor, m.ID)
		if err != nil || got.ID != m.ID {
			t.Errorf("%s Get = %+v, %v", name, got, err)
		}
	}
	if _, err := f.svc.Create(f.env.Ctx(), f.maintainer, spec("by-maintainer")); err != nil {
		t.Fatalf("a maintainer manages models: %v", err)
	}
}

// The service checks first for a clear error, the database decides in the end: the same refusals, whichever speaks.
func TestTheDatabaseRefusesWhatTheServiceRefuses(t *testing.T) {
	f := newFixture(t)
	m := f.create(t, "gpt")
	tx, err := f.env.App.Begin(f.env.Ctx())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(f.env.Ctx()) }()
	if _, err := tx.Exec(f.env.Ctx(), `SELECT set_config('robotelos.account_id', $1, true), set_config('robotelos.user_id', $2, true)`, f.acct.ID, f.reporter.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(f.env.Ctx(), `INSERT INTO ai_models (account_id, name) VALUES ($1, 'sneaky')`, f.acct.ID); platformtest.ErrorCode(err) != "42501" {
		t.Fatalf("a reporter's insert straight into the table = %v, want 42501", err)
	}
	if err := tx.Rollback(f.env.Ctx()); err != nil {
		t.Fatal(err)
	}
	tx, err = f.env.App.Begin(f.env.Ctx())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(f.env.Ctx()) }()
	if _, err := tx.Exec(f.env.Ctx(), `SELECT set_config('robotelos.account_id', $1, true), set_config('robotelos.user_id', $2, true)`, f.acct.ID, f.reporter.UserID); err != nil {
		t.Fatal(err)
	}
	tag, err := tx.Exec(f.env.Ctx(), `UPDATE ai_models SET name = 'hijacked' WHERE id = $1`, m.ID)
	if err != nil || tag.RowsAffected() != 0 {
		t.Fatalf("a reporter's update straight into the table changed %d rows (%v)", tag.RowsAffected(), err)
	}
}

func TestAnAccountOutsiderSeesNothing(t *testing.T) {
	f := newFixture(t)
	m := f.create(t, "gpt")
	ctx := f.env.Ctx()
	foreign := core.Actor{UserID: f.outsider.UserID, AccountID: f.acct.ID}
	if _, err := f.listModels(ctx, foreign, false); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("an outsider naming a foreign account: List = %v, want ErrForbidden", err)
	}
	if _, err := f.svc.Create(ctx, foreign, spec("x")); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("an outsider naming a foreign account: Create = %v, want ErrForbidden", err)
	}
	// Through the own account, a model id of another account does not exist.
	if _, err := f.svc.Get(ctx, f.outsider, m.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("a model id of another account through the own account = %v, want ErrNotFound", err)
	}
	if err := f.svc.Delete(ctx, f.outsider, m.ID, models.Force()); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Delete across accounts = %v, want ErrNotFound", err)
	}
	if _, err := f.svc.Update(ctx, f.outsider, m.ID, spec("gpt"), models.Force()); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Update across accounts = %v, want ErrNotFound", err)
	}
	if list, err := f.listModels(ctx, f.outsider, true); err != nil || len(list) != 0 {
		t.Fatalf("the outsider's own list = %v, %v; want empty", list, err)
	}
}

func TestUpdateStoresANewVersionAndRotationDoesNot(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	m := f.create(t, "gpt")
	_ = f.secrets.Put(ctx, f.acct.ID, m.SecretRef, []byte("sk-old"))

	s := spec("gpt")
	s.ProviderModelID = "gpt-5"
	u, err := f.svc.Update(ctx, f.owner, m.ID, s, models.ExpectVersion(m.Version))
	if err != nil || u.Version != 2 || u.ProviderModelID != "gpt-5" || !u.HasCredential || u.SecretRef != m.SecretRef {
		t.Fatalf("Update = %+v, %v; want version 2 with the same reference and its credential", u, err)
	}
	if got := platformtest.Value[string](f.env, `SELECT secret_ref FROM ai_model_versions WHERE ai_model_id = $1 AND version = 2`, m.ID); got != m.SecretRef {
		t.Fatalf("version 2 stores %q, want the reference of version 1", got)
	}
	// A rotation is a new value at the same reference: the model, its version and so every release stay as they are.
	if err := f.secrets.Put(ctx, f.acct.ID, m.SecretRef, []byte("sk-rotated")); err != nil {
		t.Fatal(err)
	}
	after, _ := f.svc.Get(ctx, f.owner, m.ID)
	if after.Version != 2 || after.VersionID != u.VersionID || f.versions(m.ID) != 2 {
		t.Fatalf("a rotation changed the model: %+v", after)
	}
	if _, err := f.svc.Update(ctx, f.owner, uuid.NewString(), s, models.Force()); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Update of a missing model = %v, want ErrNotFound", err)
	}
	if _, err := f.svc.Update(ctx, f.owner, "not-an-id", s, models.Force()); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Update of an id that is no id = %v, want ErrNotFound", err)
	}
}

func TestUpdateRefusesARenameToATakenName(t *testing.T) {
	f := newFixture(t)
	f.create(t, "one")
	two := f.create(t, "two")
	if _, err := f.svc.Update(f.env.Ctx(), f.owner, two.ID, spec("one"), models.ExpectVersion(two.Version)); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("rename onto a taken name = %v, want a conflict", err)
	}
}

func TestArchiveHidesAModelFromTheDefaultListAndUnarchiveRestoresIt(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	m := f.create(t, "gpt")
	a, err := f.svc.Archive(ctx, f.owner, m.ID, models.ExpectVersion(m.Version))
	if err != nil || a.IsActive {
		t.Fatalf("Archive = %+v, %v", a, err)
	}
	if list, _ := f.listModels(ctx, f.owner, false); len(list) != 0 {
		t.Fatalf("default list holds %d models after archive, want 0", len(list))
	}
	if list, _ := f.listModels(ctx, f.owner, true); len(list) != 1 {
		t.Fatalf("list with archived holds %d models, want 1", len(list))
	}
	u, err := f.svc.Unarchive(ctx, f.owner, m.ID, models.ExpectVersion(m.Version))
	if err != nil || !u.IsActive || u.Version != m.Version {
		t.Fatalf("Unarchive = %+v, %v", u, err)
	}
	if _, err := f.svc.Archive(ctx, f.owner, uuid.NewString(), models.Force()); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Archive of a missing model = %v, want ErrNotFound", err)
	}
}

func TestDeleteRemovesTheModelItsVersionsAndItsCredential(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	m := f.create(t, "gpt")
	_ = f.secrets.Put(ctx, f.acct.ID, m.SecretRef, []byte("sk-x"))
	next := spec("gpt")
	next.ProviderModelID = "gpt-5"
	m, err := f.svc.Update(ctx, f.owner, m.ID, next, models.ExpectVersion(m.Version))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Delete(ctx, f.owner, m.ID, models.ExpectVersion(m.Version)); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := f.svc.Get(ctx, f.owner, m.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Get after delete = %v, want ErrNotFound", err)
	}
	if n := f.versions(m.ID); n != 0 {
		t.Fatalf("%d versions remain after delete", n)
	}
	if ok, _ := f.secrets.Has(ctx, f.acct.ID, m.SecretRef); ok {
		t.Fatal("the credential outlived its model")
	}
	if err := f.svc.Delete(ctx, f.owner, m.ID, models.Force()); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("second Delete = %v, want ErrNotFound", err)
	}
}

func TestListIsOrderedByNameAndCarriesTheDeclaredMetadata(t *testing.T) {
	f := newFixture(t)
	f.create(t, "b")
	f.create(t, "a")
	list, err := f.listModels(f.env.Ctx(), f.reporter, false)
	if err != nil || len(list) != 2 || list[0].Name != "a" {
		t.Fatalf("List = %+v, %v; want a then b", list, err)
	}
	if list[0].ContextWindow == nil || *list[0].ContextWindow != 128000 || len(list[0].Capabilities) != 2 || list[0].Labels["team"] != "a" || list[0].AuthConfig["baseURL"] == nil {
		t.Fatalf("metadata lost: %+v", list[0])
	}
}

func TestUpdateStoresANewVersionOnlyWhenTheConfigurationChanges(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	m := f.create(t, "gpt")

	renamed := spec("gpt-renamed")
	renamed.Labels = map[string]string{"team": "b"}
	r, err := f.svc.Update(ctx, f.owner, m.ID, renamed, models.ExpectVersion(1))
	if err != nil || r.Version != 1 || r.Name != "gpt-renamed" || r.Labels["team"] != "b" {
		t.Fatalf("a rename must keep version 1, got %+v, %v", r, err)
	}
	if n := f.versions(m.ID); n != 1 {
		t.Fatalf("a rename stored %d versions, want 1", n)
	}
	// Sending what is stored changes nothing at all.
	same, err := f.svc.Update(ctx, f.owner, m.ID, specOf(r), models.ExpectVersion(1))
	if err != nil || same.Version != 1 || !same.UpdatedAt.Equal(r.UpdatedAt) {
		t.Fatalf("an update that states what is stored = %+v, %v; want no change, not even of updated_at", same, err)
	}

	for name, change := range map[string]func(*models.Spec){
		"model id":      func(s *models.Spec) { s.ProviderModelID = "gpt-5" },
		"provider":      func(s *models.Spec) { s.Provider = "anthropic" },
		"auth config":   func(s *models.Spec) { s.AuthConfig = map[string]any{"baseURL": "https://other.test"} },
		"context size":  func(s *models.Spec) { w := int32(1); s.ContextWindow = &w },
		"output limit":  func(s *models.Spec) { w := int32(9); s.MaxOutputTokens = &w },
		"capabilities":  func(s *models.Spec) { s.Capabilities = []string{"pdf"} },
		"auth strategy": func(s *models.Spec) { s.AuthStrategy = "oauth" },
	} {
		before := f.versions(m.ID)
		stored, err := f.svc.Get(ctx, f.owner, m.ID)
		if err != nil {
			t.Fatal(err)
		}
		base := specOf(stored)
		change(&base)
		if _, err := f.svc.Update(ctx, f.owner, m.ID, base, models.ExpectVersion(stored.Version)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if after := f.versions(m.ID); after != before+1 {
			t.Errorf("changing the %s stored %d new versions, want 1", name, after-before)
		}
	}
}

func TestUpdateWithoutAModelTypeKeepsTheStoredType(t *testing.T) {
	f := newFixture(t)
	image := spec("painter")
	image.ModelType = "image"
	m, err := f.svc.Create(f.env.Ctx(), f.owner, image)
	if err != nil || m.ModelType != "image" {
		t.Fatalf("Create = %+v, %v", m, err)
	}
	renamed := image
	renamed.Name, renamed.ModelType = "painter-2", ""
	u, err := f.svc.Update(f.env.Ctx(), f.owner, m.ID, renamed, models.ExpectVersion(m.Version))
	if err != nil || u.ModelType != "image" {
		t.Fatalf("an update that does not mention the type turned an image model into %q (%v)", u.ModelType, err)
	}
}

func TestUpdateIsCheckedAgainstTheNewTypeAndProviderTogether(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	chat := spec("claude")
	chat.Provider, chat.ProviderModelID = "anthropic", "claude-sonnet-5-5"
	m, err := f.svc.Create(ctx, f.owner, chat)
	if err != nil {
		t.Fatal(err)
	}
	toImage := chat
	toImage.ModelType = "image"
	if _, err := f.svc.Update(ctx, f.owner, m.ID, toImage, models.ExpectVersion(1)); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("turning an anthropic model into an image model = %v, want ErrInvalid", err)
	}
	img := spec("painter")
	img.ModelType = "image"
	p, err := f.svc.Create(ctx, f.owner, img)
	if err != nil {
		t.Fatal(err)
	}
	toAnthropic := img
	toAnthropic.Provider, toAnthropic.ModelType = "anthropic", ""
	if _, err := f.svc.Update(ctx, f.owner, p.ID, toAnthropic, models.ExpectVersion(1)); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("moving an image model to anthropic without naming the type = %v, want ErrInvalid (the stored type applies)", err)
	}
	got, _ := f.svc.Get(ctx, f.owner, p.ID)
	if got.Provider != "openai" || got.Version != 1 {
		t.Fatalf("a refused update changed the model: %+v", got)
	}
	back := toImage
	back.ModelType = "chat"
	if _, err := f.svc.Update(ctx, f.owner, m.ID, back, models.ExpectVersion(1)); err != nil {
		t.Fatalf("an anthropic chat model must stay valid: %v", err)
	}
}

func TestTwoModelsMayShareAProviderAndModelIDAndKeepTheirOwnCredentials(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	a, b := f.create(t, "gpt-for-support"), f.create(t, "gpt-for-sales")
	if a.SecretRef == b.SecretRef {
		t.Fatal("two models share one secret reference")
	}
	_ = f.secrets.Put(ctx, f.acct.ID, a.SecretRef, []byte("sk-support-only"))
	if got, _ := f.svc.Get(ctx, f.owner, b.ID); got.HasCredential {
		t.Fatal("a credential written for one model shows on another")
	}
}

func TestAModelRefusedByValidationIsNeverStored(t *testing.T) {
	f := newFixture(t)
	bad := spec("azure")
	bad.Provider = "azure"
	if _, err := f.svc.Create(f.env.Ctx(), f.owner, bad); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("an azure model without endpoint and deployment = %v, want ErrInvalid", err)
	}
	if n := f.env.Count(`SELECT count(*) FROM ai_models`); n != 0 {
		t.Fatalf("%d models stored after a refused create", n)
	}
	if n := f.env.Count(`SELECT count(*) FROM audit_events WHERE action LIKE 'model.%'`); n != 0 {
		t.Fatalf("a refused create was audited %d times", n)
	}
}

// Found by the browser tests against the real stack: the first create without capabilities failed with a
// NOT NULL violation, because every earlier test sent some.
func TestAModelWithoutCapabilitiesLimitsOrLabelsIsStored(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	bare := models.Spec{Name: "bare", Provider: "openai", ProviderModelID: "gpt-4.1", AuthStrategy: "api_key"}
	m, err := f.svc.Create(ctx, f.owner, bare)
	if err != nil {
		t.Fatalf("Create without capabilities, limits or labels: %v", err)
	}
	if m.Capabilities == nil || len(m.Capabilities) != 0 || m.ContextWindow != nil || m.MaxOutputTokens != nil || len(m.Labels) != 0 {
		t.Fatalf("a bare model = %+v", m)
	}
	if _, err := f.svc.Update(ctx, f.owner, m.ID, bare, models.ExpectVersion(1)); err != nil {
		t.Fatalf("Update of a bare model: %v", err)
	}
	if _, err := f.svc.Update(ctx, f.owner, m.ID, models.Spec{Name: "bare", Provider: "openai", ProviderModelID: "gpt-5", AuthStrategy: "api_key"}, models.ExpectVersion(1)); err != nil {
		t.Fatalf("Update that changes the model of a bare one: %v", err)
	}
}

func (f *fixture) pin(t *testing.T, m models.Model) {
	t.Helper()
	prompt, agent := f.acct.NewPromptVersion("greeting-"+uuid.NewString()[:6], "Hello"), uuid.NewString()
	f.env.Exec(`INSERT INTO agents (id, account_id, name) VALUES ($1, $2, $3)`, agent, f.acct.ID, "greeter-"+agent[:6])
	f.env.Exec(`INSERT INTO agent_versions (account_id, agent_id, ai_model_version_id, prompt_version_id, version, is_working_draft, status) VALUES ($1, $2, $3, $4, 0, true, 'draft')`,
		f.acct.ID, agent, m.VersionID, prompt)
}

func TestDeleteIsRefusedWhileAnAgentReleasePinsTheModel(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	m := f.create(t, "gpt")
	_ = f.secrets.Put(ctx, f.acct.ID, m.SecretRef, []byte("sk-x"))
	f.pin(t, m)
	err := f.svc.Delete(ctx, f.owner, m.ID, models.ExpectVersion(m.Version))
	if !errors.Is(err, core.ErrFailedPrecondition) || !strings.Contains(err.Error(), "archive") {
		t.Fatalf("Delete of a pinned model = %v, want a failed precondition that suggests archiving", err)
	}
	if _, err := f.svc.Get(ctx, f.owner, m.ID); err != nil {
		t.Fatalf("the model must still be there: %v", err)
	}
	if ok, _ := f.secrets.Has(ctx, f.acct.ID, m.SecretRef); !ok {
		t.Fatal("a refused delete removed the credential")
	}
	if n := f.versions(m.ID); n != 1 {
		t.Fatalf("a refused delete left %d versions", n)
	}
	if _, err := f.svc.Archive(ctx, f.owner, m.ID, models.ExpectVersion(m.Version)); err != nil {
		t.Fatalf("a used model can be archived instead: %v", err)
	}
}

func TestTheModelCarriesTheIdOfItsCurrentVersion(t *testing.T) {
	f := newFixture(t)
	m := f.create(t, "gpt")
	if current := platformtest.Value[string](f.env, `SELECT current_version_id::text FROM ai_models WHERE id = $1`, m.ID); m.VersionID == "" || m.VersionID != current {
		t.Fatalf("version id = %q, want %q", m.VersionID, current)
	}
	next := spec("gpt")
	next.ProviderModelID = "gpt-4.1-mini"
	u, err := f.svc.Update(f.env.Ctx(), f.owner, m.ID, next, models.ExpectVersion(1))
	if err != nil || u.Version != 2 || u.VersionID == m.VersionID {
		t.Fatalf("after a new version = %+v, %v (the id must move with the version)", u, err)
	}
}

// Optimistic locking: a change names the version it was built on.

func TestAStaleUpdateIsRefusedAsAVersionConflictAndChangesNothing(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	m := f.create(t, "gpt")
	// Someone else moves the model to version 2.
	theirs := spec("gpt")
	theirs.ProviderModelID = "gpt-theirs"
	if _, err := f.svc.Update(ctx, f.owner, m.ID, theirs, models.ExpectVersion(1)); err != nil {
		t.Fatal(err)
	}
	mine := spec("gpt")
	mine.ProviderModelID = "gpt-mine"
	_, err := f.svc.Update(ctx, f.maintainer, m.ID, mine, models.ExpectVersion(1))
	var vc *core.VersionConflict
	if !errors.Is(err, core.ErrConflict) || !errors.As(err, &vc) || vc.Current != 2 || vc.Attempted != 1 {
		t.Fatalf("stale update = %v; want a VersionConflict at 2 for an attempt on 1", err)
	}
	got, _ := f.svc.Get(ctx, f.owner, m.ID)
	if got.ProviderModelID != "gpt-theirs" || got.Version != 2 || f.versions(m.ID) != 2 {
		t.Fatalf("a refused update changed the model: %+v", got)
	}
	// Archive, unarchive and delete name their version too.
	if _, err := f.svc.Archive(ctx, f.maintainer, m.ID, models.ExpectVersion(1)); !errors.As(err, &vc) {
		t.Fatalf("stale archive = %v", err)
	}
	if err := f.svc.Delete(ctx, f.maintainer, m.ID, models.ExpectVersion(1)); !errors.As(err, &vc) {
		t.Fatalf("stale delete = %v", err)
	}
	if _, err := f.svc.Unarchive(ctx, f.maintainer, m.ID, models.ExpectVersion(1)); !errors.As(err, &vc) {
		t.Fatalf("stale unarchive = %v", err)
	}
	if _, err := f.svc.Get(ctx, f.owner, m.ID); err != nil {
		t.Fatalf("a refused delete removed the model: %v", err)
	}
	// Force stores the change on top of what is there.
	forced, err := f.svc.Update(ctx, f.maintainer, m.ID, mine, models.ExpectVersion(1), models.Force())
	if err != nil || forced.Version != 3 || forced.ProviderModelID != "gpt-mine" {
		t.Fatalf("forced update = %+v, %v; want version 3", forced, err)
	}
}

func TestEveryChangeIsAuditedAndAnnouncedWithoutAnyValue(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	m := f.create(t, "gpt")
	next := spec("gpt")
	next.ProviderModelID = "gpt-5"
	m, _ = f.svc.Update(ctx, f.owner, m.ID, next, models.ExpectVersion(1))
	m, _ = f.svc.Archive(ctx, f.owner, m.ID, models.ExpectVersion(m.Version))
	m, _ = f.svc.Unarchive(ctx, f.owner, m.ID, models.ExpectVersion(m.Version))
	if err := f.svc.Delete(ctx, f.owner, m.ID, models.ExpectVersion(m.Version)); err != nil {
		t.Fatal(err)
	}
	want := []string{"model.create", "model.update", "model.archive", "model.unarchive", "model.delete"}
	if got := f.env.AuditActions(f.acct.ID); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("audit = %v, want %v", got, want)
	}
	wantEvents := []string{"model.created", "model.updated", "model.archived", "model.unarchived", "model.deleted"}
	if got := f.env.OutboxEvents(f.acct.ID); strings.Join(got, ",") != strings.Join(wantEvents, ",") {
		t.Fatalf("outbox = %v, want %v", got, wantEvents)
	}
	// A read, a refused change and a rename that changes nothing leave no trace.
	g := f.create(t, "again")
	before := len(f.env.AuditActions(f.acct.ID))
	_, _ = f.svc.Get(ctx, f.owner, g.ID)
	_, _ = f.svc.Update(ctx, f.owner, g.ID, specOf(g), models.ExpectVersion(1))
	if after := len(f.env.AuditActions(f.acct.ID)); after != before {
		t.Fatalf("a read and an update that states what is stored wrote %d audit events", after-before)
	}
}

func TestAReadWithoutCredentialsConfiguredReportsNone(t *testing.T) {
	env := platformtest.New(t)
	svc, err := models.New(env.App, nil)
	if err != nil {
		t.Fatal(err)
	}
	acct := env.NewAccount()
	actor := core.Actor{UserID: acct.Owner.ID, AccountID: acct.ID}
	m, err := svc.Create(env.Ctx(), actor, spec("gpt"))
	if err != nil || m.HasCredential {
		t.Fatalf("Create = %+v, %v", m, err)
	}
	if err := svc.Delete(env.Ctx(), actor, m.ID, models.Force()); err != nil {
		t.Fatalf("Delete without a store: %v", err)
	}
}

func TestNewRequiresAPool(t *testing.T) {
	if _, err := models.New(nil, nil); err == nil {
		t.Fatal("New accepted no pool")
	}
}

func ollamaSpec(name string) models.Spec {
	return models.Spec{Name: name, Provider: "ollama", ProviderModelID: "llama3", AuthStrategy: "none"}
}

func TestAnOllamaModelWithNoCredentialHoldsNoReference(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	m, err := f.svc.Create(ctx, f.owner, ollamaSpec("local"))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if m.SecretRef != "" || m.HasCredential || m.Provider != "ollama" || m.AuthStrategy != "none" {
		t.Fatalf("created = %+v, want no secret reference and no credential", m)
	}
	if n := f.env.Count(`SELECT count(*) FROM ai_model_versions WHERE ai_model_id = $1 AND secret_ref IS NULL`, m.ID); n != 1 {
		t.Fatalf("%d versions store a NULL secret_ref, want 1", n)
	}
	got, err := f.svc.Get(ctx, f.reporter, m.ID)
	if err != nil || got.SecretRef != "" || got.HasCredential {
		t.Fatalf("Get = %+v, %v; want no secret reference", got, err)
	}
	// Saving what is stored makes no new version.
	same, err := f.svc.Update(ctx, f.owner, m.ID, specOf(got), models.ExpectVersion(got.Version))
	if err != nil || same.Version != got.Version || !same.UpdatedAt.Equal(got.UpdatedAt) {
		t.Fatalf("an unchanged save = %+v, %v; want no change", same, err)
	}
	if n := f.versions(m.ID); n != 1 {
		t.Fatalf("an unchanged save left %d versions, want 1", n)
	}
	// A pairing the service refuses is refused before the database sees it.
	bad := ollamaSpec("bad")
	bad.AuthStrategy = "api_key"
	if _, err := f.svc.Create(ctx, f.owner, bad); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("ollama with api_key = %v, want ErrInvalid", err)
	}
	if err := f.svc.Delete(ctx, f.owner, m.ID, models.Force()); err != nil {
		t.Fatalf("Delete of a none model: %v", err)
	}
}

func TestMovingAModelFromApiKeyToNoneAndDeletingItLeavesNoSecret(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	m := f.create(t, "gpt")
	if err := f.secrets.Put(ctx, f.acct.ID, m.SecretRef, []byte("sk-x")); err != nil {
		t.Fatal(err)
	}
	ref := m.SecretRef
	moved, err := f.svc.Update(ctx, f.owner, m.ID, ollamaSpec("gpt"), models.ExpectVersion(m.Version))
	if err != nil {
		t.Fatalf("Update to none: %v", err)
	}
	if moved.Version != 2 || moved.SecretRef != "" || moved.HasCredential {
		t.Fatalf("moved = %+v, want version 2 without a reference", moved)
	}
	if err := f.svc.Delete(ctx, f.owner, m.ID, models.ExpectVersion(moved.Version)); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if ok, _ := f.secrets.Has(ctx, f.acct.ID, ref); ok {
		t.Fatal("the credential of the earlier api_key version outlived the model")
	}
}
