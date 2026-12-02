//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package agents_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core/page"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/releases"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

type fixture struct {
	env   *platformtest.Env
	svc   *agents.Service
	acct  platformtest.Account
	deps  platformtest.Dependencies
	actor core.Actor
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	env := platformtest.New(t)
	svc, err := agents.New(env.App)
	if err != nil {
		t.Fatal(err)
	}
	acct := env.NewAccount()
	return fixture{
		env: env, svc: svc, acct: acct, deps: acct.NewDependencies(),
		actor: core.Actor{UserID: acct.Owner.ID, AccountID: acct.ID},
	}
}

func (f fixture) spec() agents.Spec {
	return agents.Spec{
		ModelVersionID:  f.deps.ModelVersionID,
		PromptVersionID: f.deps.PromptVersionID,
		SkillVersionIDs: []string{f.deps.SkillVersionID},
		Servers:         []agents.ServerPin{{ServerID: f.deps.ServerID, ServerVersionID: f.deps.ServerVersionID, Tools: []string{f.deps.ToolName}}},
	}
}

func (f fixture) create(t *testing.T, name string) (agents.Agent, agents.Draft) {
	t.Helper()
	a, d, err := f.svc.CreateAgent(f.env.Ctx(), f.actor, agents.CreateAgent{Name: name, Description: "d", Spec: f.spec()})
	if err != nil {
		t.Fatalf("CreateAgent(%q): %v", name, err)
	}
	return a, d
}

func TestCreateAgentCreatesTheAgentAndItsWorkingDraft(t *testing.T) {
	f := newFixture(t)
	agent, draft := f.create(t, "support")

	if agent.Name != "support" || agent.ID == "" || agent.CurrentReleaseID != "" {
		t.Fatalf("agent = %+v", agent)
	}
	if draft.AgentID != agent.ID || draft.Spec.ModelVersionID != f.deps.ModelVersionID {
		t.Fatalf("draft = %+v", draft)
	}
	if len(draft.Spec.SkillVersionIDs) != 1 || len(draft.Spec.Servers) != 1 || len(draft.Spec.Servers[0].Tools) != 1 {
		t.Fatalf("draft links = %+v", draft.Spec)
	}
	if !draft.ChangedSinceVersion {
		t.Fatal("a draft that no version holds must report that it changed")
	}
	got := f.env.OutboxEvents(f.acct.ID)
	if len(got) != 1 || got[0] != "agent.created" {
		t.Fatalf("outbox = %v", got)
	}
	if audit := f.env.AuditActions(f.acct.ID); len(audit) != 1 || audit[0] != "agent.create" {
		t.Fatalf("audit = %v", audit)
	}
}

func TestCreateAgentRefusesInvalidInputWithoutAnyWrite(t *testing.T) {
	f := newFixture(t)
	other := f.env.NewAccount().NewDependencies()

	cases := map[string]agents.CreateAgent{
		"upper case name":          {Name: "Support", Spec: f.spec()},
		"empty name":               {Name: "", Spec: f.spec()},
		"consecutive hyphens":      {Name: "a--b", Spec: f.spec()},
		"no model":                 {Name: "ok", Spec: agents.Spec{}},
		"another account's model":  {Name: "ok", Spec: agents.Spec{ModelVersionID: other.ModelVersionID}},
		"unknown skill":            {Name: "ok", Spec: agents.Spec{ModelVersionID: f.deps.ModelVersionID, SkillVersionIDs: []string{"00000000-0000-0000-0000-000000000000"}}},
		"another account's server": {Name: "ok", Spec: agents.Spec{ModelVersionID: f.deps.ModelVersionID, Servers: []agents.ServerPin{{ServerID: other.ServerID}}}},
		"a tool the catalog lacks": {Name: "ok", Spec: agents.Spec{ModelVersionID: f.deps.ModelVersionID, Servers: []agents.ServerPin{{ServerID: f.deps.ServerID, Tools: []string{"nope"}}}}},
		"malformed id":             {Name: "ok", Spec: agents.Spec{ModelVersionID: "not-a-uuid"}},
	}
	for name, in := range cases {
		if _, _, err := f.svc.CreateAgent(f.env.Ctx(), f.actor, in); !errors.Is(err, core.ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
	if n := f.env.Count(`SELECT count(*) FROM agents`); n != 0 {
		t.Fatalf("%d agents were written by refused requests", n)
	}
	if n := f.env.Count(`SELECT count(*) FROM outbox_events`); n != 0 {
		t.Fatalf("%d outbox events were written by refused requests", n)
	}
}

func TestAgentNamesAreUniquePerAccountNotGlobally(t *testing.T) {
	f := newFixture(t)
	f.create(t, "support")
	if _, _, err := f.svc.CreateAgent(f.env.Ctx(), f.actor, agents.CreateAgent{Name: "support", Spec: f.spec()}); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("duplicate name: err = %v, want ErrConflict", err)
	}

	otherAcct := f.env.NewAccount()
	otherDeps := otherAcct.NewDependencies()
	otherActor := core.Actor{UserID: otherAcct.Owner.ID, AccountID: otherAcct.ID}
	if _, _, err := f.svc.CreateAgent(f.env.Ctx(), otherActor, agents.CreateAgent{Name: "support", Spec: agents.Spec{ModelVersionID: otherDeps.ModelVersionID}}); err != nil {
		t.Fatalf("the same name in another account: %v", err)
	}
}

func TestAnAccountCannotSeeAnotherAccountsAgents(t *testing.T) {
	f := newFixture(t)
	agent, _ := f.create(t, "support")

	otherAcct := f.env.NewAccount()
	otherActor := core.Actor{UserID: otherAcct.Owner.ID, AccountID: otherAcct.ID}
	if _, err := f.svc.GetAgent(f.env.Ctx(), otherActor, agent.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("GetAgent from another account = %v, want ErrNotFound", err)
	}
	if _, err := f.svc.GetDraft(f.env.Ctx(), otherActor, agent.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("GetDraft from another account = %v, want ErrNotFound", err)
	}
	list, err := f.listAgents(f.env.Ctx(), otherActor, agents.ListParams{Page: page.First(agents.PageSpec, 10)})
	if err != nil || len(list) != 0 {
		t.Fatalf("ListAgents from another account = %v, %v", list, err)
	}
	// A member of one account cannot act in another by naming it.
	forged := core.Actor{UserID: otherAcct.Owner.ID, AccountID: f.acct.ID}
	if _, err := f.svc.GetAgent(f.env.Ctx(), forged, agent.ID); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a non-member naming the account = %v, want ErrForbidden", err)
	}
}

func TestRolesDecideWhoMayEdit(t *testing.T) {
	f := newFixture(t)
	agent, draft := f.create(t, "support")
	reporter := core.Actor{UserID: f.acct.NewMember("reporter").ID, AccountID: f.acct.ID}
	developer := core.Actor{UserID: f.acct.NewMember("developer").ID, AccountID: f.acct.ID}

	if _, err := f.svc.GetAgent(f.env.Ctx(), reporter, agent.ID); err != nil {
		t.Fatalf("a reporter may read: %v", err)
	}
	spec := draft.Spec
	spec.Temperature = ptr(0.3)
	if _, err := f.svc.UpdateDraft(f.env.Ctx(), reporter, agent.ID, draft.Revision, spec); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a reporter editing = %v, want ErrForbidden", err)
	}
	if _, err := f.svc.UpdateDraft(f.env.Ctx(), developer, agent.ID, draft.Revision, spec); err != nil {
		t.Fatalf("a developer may edit: %v", err)
	}
}

func TestUpdateDraftIsCheckedAgainstTheRevisionTheCallerSaw(t *testing.T) {
	f := newFixture(t)
	agent, draft := f.create(t, "support")

	spec := draft.Spec
	spec.Temperature = ptr(0.2)
	updated, err := f.svc.UpdateDraft(f.env.Ctx(), f.actor, agent.ID, draft.Revision, spec)
	if err != nil {
		t.Fatalf("UpdateDraft: %v", err)
	}
	if updated.Revision <= draft.Revision {
		t.Fatalf("revision did not advance: %d -> %d", draft.Revision, updated.Revision)
	}
	if updated.Spec.Temperature == nil || *updated.Spec.Temperature != 0.2 {
		t.Fatalf("temperature = %v", updated.Spec.Temperature)
	}

	// A second writer who still holds the old revision is refused: no lost update.
	spec.Temperature = ptr(0.9)
	if _, err := f.svc.UpdateDraft(f.env.Ctx(), f.actor, agent.ID, draft.Revision, spec); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("stale update = %v, want ErrConflict", err)
	}
	got, _ := f.svc.GetDraft(f.env.Ctx(), f.actor, agent.ID)
	if got.Spec.Temperature == nil || *got.Spec.Temperature != 0.2 {
		t.Fatalf("the stale update changed the draft: %v", got.Spec.Temperature)
	}
}

func TestApplyingTheSameDraftTwiceChangesNothing(t *testing.T) {
	f := newFixture(t)
	agent, draft := f.create(t, "support")
	outboxBefore := len(f.env.OutboxEvents(f.acct.ID))

	again, err := f.svc.UpdateDraft(f.env.Ctx(), f.actor, agent.ID, draft.Revision, draft.Spec)
	if err != nil {
		t.Fatalf("UpdateDraft with the same spec: %v", err)
	}
	if again.Revision != draft.Revision {
		t.Fatalf("an identical apply advanced the revision: %d -> %d", draft.Revision, again.Revision)
	}
	if got := len(f.env.OutboxEvents(f.acct.ID)); got != outboxBefore {
		t.Fatalf("an identical apply wrote %d outbox events", got-outboxBefore)
	}
}

func TestUpdateDraftReplacesLinksAtomically(t *testing.T) {
	f := newFixture(t)
	agent, draft := f.create(t, "support")
	extra := f.acct.NewSkillVersion("extra", "more")

	spec := draft.Spec
	spec.SkillVersionIDs = []string{extra}
	spec.Servers = nil
	updated, err := f.svc.UpdateDraft(f.env.Ctx(), f.actor, agent.ID, draft.Revision, spec)
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.Spec.SkillVersionIDs) != 1 || updated.Spec.SkillVersionIDs[0] != extra || len(updated.Spec.Servers) != 0 {
		t.Fatalf("links = %+v", updated.Spec)
	}

	// A bad link in the same request leaves the draft exactly as it was.
	bad := updated.Spec
	bad.Temperature = ptr(1.5)
	bad.SkillVersionIDs = []string{"00000000-0000-0000-0000-000000000000"}
	if _, err := f.svc.UpdateDraft(f.env.Ctx(), f.actor, agent.ID, updated.Revision, bad); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("bad link = %v, want ErrInvalid", err)
	}
	after, _ := f.svc.GetDraft(f.env.Ctx(), f.actor, agent.ID)
	if after.Revision != updated.Revision || after.Spec.Temperature != nil && *after.Spec.Temperature == 1.5 || len(after.Spec.SkillVersionIDs) != 1 {
		t.Fatalf("a refused update changed the draft: %+v", after)
	}
}

func TestCreateVersionPublishesAnImmutableCompiledRelease(t *testing.T) {
	f := newFixture(t)
	agent, draft := f.create(t, "support")

	v, err := f.svc.CreateRelease(f.env.Ctx(), f.actor, agent.ID, draft.Revision)
	if err != nil {
		t.Fatalf("CreateVersion: %v", err)
	}
	if v.Number != 1 || v.Status != "published" || v.RowID == "" || !releases.ValidDigest(v.Digest) {
		t.Fatalf("version = %+v", v)
	}

	rel, err := f.svc.GetRelease(f.env.Ctx(), f.actor, agent.ID, 1)
	if err != nil {
		t.Fatalf("GetRelease: %v", err)
	}
	if err := releases.Verify([]byte(rel.Artifact), rel.Digest); err != nil {
		t.Fatalf("the stored artifact does not verify against its digest: %v", err)
	}
	for _, want := range []string{"You are a helpful assistant.", "Answer in the customer's language.", `"name":"lookup"`} {
		if !strings.Contains(rel.Artifact, want) {
			t.Errorf("the flat artifact lacks %q", want)
		}
	}
	if rel.SchemaVersion != releases.SchemaVersion {
		t.Errorf("schema version = %d", rel.SchemaVersion)
	}

	events := f.env.OutboxEvents(f.acct.ID)
	if events[len(events)-1] != "agent.version.created" {
		t.Fatalf("outbox = %v", events)
	}
	after, _ := f.svc.GetAgent(f.env.Ctx(), f.actor, agent.ID)
	if after.CurrentReleaseID != v.ID {
		t.Fatalf("current version = %q, want %q", after.CurrentReleaseID, v.ID)
	}
	d, _ := f.svc.GetDraft(f.env.Ctx(), f.actor, agent.ID)
	if d.ChangedSinceVersion {
		t.Fatal("the draft was just released but reports changes")
	}
}

func TestCreateVersionIsIdempotentWhileTheDraftIsUnchanged(t *testing.T) {
	f := newFixture(t)
	agent, draft := f.create(t, "support")
	first, err := f.svc.CreateRelease(f.env.Ctx(), f.actor, agent.ID, draft.Revision)
	if err != nil {
		t.Fatal(err)
	}
	again, err := f.svc.CreateRelease(f.env.Ctx(), f.actor, agent.ID, draft.Revision)
	if err != nil {
		t.Fatalf("second CreateVersion: %v", err)
	}
	if again.ID != first.ID || again.Number != 1 {
		t.Fatalf("a repeat created %+v, want the existing version %+v", again, first)
	}
	if n := f.env.Count(`SELECT count(*) FROM agent_versions WHERE NOT is_working_draft`); n != 1 {
		t.Fatalf("%d versions, want 1", n)
	}
	if n := f.env.Count(`SELECT count(*) FROM agent_releases`); n != 1 {
		t.Fatalf("%d releases, want 1", n)
	}
}

func TestCreateVersionRefusesAStaleRevision(t *testing.T) {
	f := newFixture(t)
	agent, draft := f.create(t, "support")
	spec := draft.Spec
	spec.Temperature = ptr(0.1)
	if _, err := f.svc.UpdateDraft(f.env.Ctx(), f.actor, agent.ID, draft.Revision, spec); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreateRelease(f.env.Ctx(), f.actor, agent.ID, draft.Revision); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("CreateVersion on a stale revision = %v, want ErrConflict", err)
	}
	if n := f.env.Count(`SELECT count(*) FROM agent_releases`); n != 0 {
		t.Fatalf("%d releases from a refused publish", n)
	}
}

func TestDigestIdentifiesContentNotVersionNumber(t *testing.T) {
	f := newFixture(t)
	agent, draft := f.create(t, "support")
	v1, _ := f.svc.CreateRelease(f.env.Ctx(), f.actor, agent.ID, draft.Revision)

	changed := draft.Spec
	changed.Temperature = ptr(0.1)
	d2, err := f.svc.UpdateDraft(f.env.Ctx(), f.actor, agent.ID, draft.Revision, changed)
	if err != nil {
		t.Fatal(err)
	}
	v2, err := f.svc.CreateRelease(f.env.Ctx(), f.actor, agent.ID, d2.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if v2.Number != 2 || v2.Digest == v1.Digest {
		t.Fatalf("v2 = %+v, v1 digest %s", v2, v1.Digest)
	}

	// Edit back to the first content: a new version, the very same digest.
	d3, err := f.svc.UpdateDraft(f.env.Ctx(), f.actor, agent.ID, d2.Revision, draft.Spec)
	if err != nil {
		t.Fatal(err)
	}
	v3, err := f.svc.CreateRelease(f.env.Ctx(), f.actor, agent.ID, d3.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if v3.Number != 3 || v3.Digest != v1.Digest {
		t.Fatalf("v3 = %+v, want number 3 and digest %s", v3, v1.Digest)
	}
	versions, _ := f.listReleases(f.env.Ctx(), f.actor, agent.ID)
	if len(versions) != 3 || versions[0].Number != 1 || versions[2].Number != 3 {
		t.Fatalf("versions = %+v", versions)
	}
}

func TestAPublishedVersionCannotBeChangedByAnyWriter(t *testing.T) {
	f := newFixture(t)
	agent, draft := f.create(t, "support")
	v, _ := f.svc.CreateRelease(f.env.Ctx(), f.actor, agent.ID, draft.Revision)

	ctx := f.env.Ctx()
	tx, err := f.env.App.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// As the owner, who holds every permission: it is the guards of the tables that refuse, not the row level security.
	if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.account_id', $1, true), set_config('robotelos.user_id', $2, true)`, f.acct.ID, f.acct.Owner.ID); err != nil {
		t.Fatal(err)
	}
	for name, stmt := range map[string]string{
		"edit the version":   `UPDATE agent_versions SET temperature = 1.9 WHERE id = $1`,
		"delete the version": `DELETE FROM agent_versions WHERE id = $1`,
		"edit the release":   `UPDATE agent_releases SET artifact = '{}' WHERE agent_version_id = $1`,
		"delete the release": `DELETE FROM agent_releases WHERE agent_version_id = $1`,
		"add a skill link":   `INSERT INTO agent_version_skills (agent_version_id, skill_version_id, account_id) SELECT $1, skill_version_id, account_id FROM agent_version_skills LIMIT 1`,
	} {
		if _, err := tx.Exec(ctx, `SAVEPOINT s`); err != nil {
			t.Fatal(err)
		}
		// A row the policy does not show is not touched and raises nothing: the statement must change no row.
		tag, err := tx.Exec(ctx, stmt, v.ID)
		if err == nil && tag.RowsAffected() > 0 {
			t.Errorf("%s was allowed on a published version", name)
		}
		if _, err := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT s`); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSubAgentsArePinnedToTheirReleaseDigest(t *testing.T) {
	f := newFixture(t)
	child, childDraft := f.create(t, "billing")
	childV, err := f.svc.CreateRelease(f.env.Ctx(), f.actor, child.ID, childDraft.Revision)
	if err != nil {
		t.Fatal(err)
	}
	parentSpec := f.spec()
	parentSpec.SubAgentReleaseIDs = []string{childV.ID}
	parent, parentDraft, err := f.svc.CreateAgent(f.env.Ctx(), f.actor, agents.CreateAgent{Name: "concierge", Spec: parentSpec})
	if err != nil {
		t.Fatalf("a parent that links a created version: %v", err)
	}
	pv, err := f.svc.CreateRelease(f.env.Ctx(), f.actor, parent.ID, parentDraft.Revision)
	if err != nil {
		t.Fatal(err)
	}
	rel, _ := f.svc.GetRelease(f.env.Ctx(), f.actor, parent.ID, pv.Number)
	if !strings.Contains(rel.Artifact, childV.Digest) {
		t.Fatalf("the parent release does not pin the child's digest %s", childV.Digest)
	}

	// A working draft cannot be a sub-agent: only created versions can be pinned.
	childDraftRow, _ := f.svc.GetDraft(f.env.Ctx(), f.actor, child.ID)
	_ = childDraftRow
	draftID := platformtest.Value[string](f.env, `SELECT id::text FROM agent_versions WHERE agent_id = $1 AND is_working_draft`, child.ID)
	bad := f.spec()
	bad.SubAgentReleaseIDs = []string{draftID}
	if _, _, err := f.svc.CreateAgent(f.env.Ctx(), f.actor, agents.CreateAgent{Name: "other", Spec: bad}); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("linking a working draft as a sub-agent = %v, want ErrInvalid", err)
	}
}

func TestCreateVersionRefusesASecretValueAndWritesNothing(t *testing.T) {
	f := newFixture(t)
	agent, draft := f.create(t, "support")
	spec := draft.Spec
	spec.RuntimeBehavior = map[string]any{"client_secret": "plaintext"}
	d2, err := f.svc.UpdateDraft(f.env.Ctx(), f.actor, agent.ID, draft.Revision, spec)
	if err != nil {
		t.Fatalf("a draft may hold work in progress: %v", err)
	}
	outbox := len(f.env.OutboxEvents(f.acct.ID))
	if _, err := f.svc.CreateRelease(f.env.Ctx(), f.actor, agent.ID, d2.Revision); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("CreateVersion with a secret value = %v, want ErrInvalid", err)
	}
	if n := f.env.Count(`SELECT count(*) FROM agent_versions WHERE NOT is_working_draft`); n != 0 {
		t.Fatalf("%d versions after a refused publish", n)
	}
	if got := len(f.env.OutboxEvents(f.acct.ID)); got != outbox {
		t.Fatal("a refused publish left an outbox event")
	}
}

func TestConcurrentEditsOfOneRevisionLetExactlyOneWin(t *testing.T) {
	f := newFixture(t)
	agent, draft := f.create(t, "support")

	const writers = 8
	var wg sync.WaitGroup
	results := make([]error, writers)
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			spec := draft.Spec
			spec.MaxSteps = ptr(10 + i)
			_, results[i] = f.svc.UpdateDraft(context.Background(), f.actor, agent.ID, draft.Revision, spec)
		}()
	}
	wg.Wait()
	wins, conflicts := 0, 0
	for _, err := range results {
		switch {
		case err == nil:
			wins++
		case errors.Is(err, core.ErrConflict):
			conflicts++
		default:
			t.Errorf("unexpected error: %v", err)
		}
	}
	if wins != 1 || conflicts != writers-1 {
		t.Fatalf("wins = %d, conflicts = %d, want 1 and %d", wins, conflicts, writers-1)
	}
}

func TestConcurrentPublishesOfOneRevisionCreateOneVersion(t *testing.T) {
	f := newFixture(t)
	agent, draft := f.create(t, "support")

	const callers = 8
	var wg sync.WaitGroup
	versions := make([]agents.Release, callers)
	errs := make([]error, callers)
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			versions[i], errs[i] = f.svc.CreateRelease(context.Background(), f.actor, agent.ID, draft.Revision)
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("caller %d: %v", i, err)
		}
		if versions[i].ID != versions[0].ID {
			t.Fatalf("callers got different versions: %v and %v", versions[i].ID, versions[0].ID)
		}
	}
	if n := f.env.Count(`SELECT count(*) FROM agent_releases`); n != 1 {
		t.Fatalf("%d releases from %d identical publishes, want 1", n, callers)
	}
}

func ptr[T any](v T) *T { return &v }

func TestAForcedSaveIsStoredOnTopOfWhatWasSavedMeanwhile(t *testing.T) {
	f := newFixture(t)
	agent, draft := f.create(t, "support")
	first := draft.Spec
	first.Temperature = ptr(0.2)
	moved, err := f.svc.UpdateDraft(f.env.Ctx(), f.actor, agent.ID, draft.Revision, first)
	if err != nil {
		t.Fatal(err)
	}
	second := draft.Spec
	second.Temperature = ptr(0.9)
	if _, err := f.svc.UpdateDraft(f.env.Ctx(), f.actor, agent.ID, draft.Revision, second); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("a stale save without force = %v, want ErrConflict", err)
	}
	forced, err := f.svc.UpdateDraft(f.env.Ctx(), f.actor, agent.ID, draft.Revision, second, agents.Force())
	if err != nil {
		t.Fatalf("a forced save: %v", err)
	}
	if forced.Revision <= moved.Revision || forced.Spec.Temperature == nil || *forced.Spec.Temperature != 0.9 {
		t.Fatalf("forced = revision %d (was %d), temperature %v", forced.Revision, moved.Revision, forced.Spec.Temperature)
	}
	// A forced save of content the draft already has still changes nothing.
	again, err := f.svc.UpdateDraft(f.env.Ctx(), f.actor, agent.ID, 0, second, agents.Force())
	if err != nil || again.Revision != forced.Revision {
		t.Fatalf("a forced save of the same content = revision %d, %v; want %d", again.Revision, err, forced.Revision)
	}
}
