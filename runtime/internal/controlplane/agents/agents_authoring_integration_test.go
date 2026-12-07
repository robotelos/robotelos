//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package agents_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core/page"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

// member returns an actor of the fixture's account with the given role.
func (f fixture) member(role string) core.Actor {
	return core.Actor{UserID: f.acct.NewMember(role).ID, AccountID: f.acct.ID}
}

// personalPrompt creates a personal prompt of a member and returns the id of its version.
func (f fixture) personalPrompt(owner core.Actor, name string) string {
	id, version := uuid.NewString(), uuid.NewString()
	f.env.Exec(`INSERT INTO prompts (id, account_id, name, scope, owner_user_id) VALUES ($1, $2, $3, 'personal', $4)`, id, f.acct.ID, name, owner.UserID)
	f.env.Exec(`INSERT INTO prompt_versions (id, prompt_id, account_id, version, content) VALUES ($1, $2, $3, 1, 'mine')`, version, id, f.acct.ID)
	return version
}

// personalSkill creates a personal skill of a member and returns the id of its version.
func (f fixture) personalSkill(owner core.Actor, name string) string {
	id, version := uuid.NewString(), uuid.NewString()
	f.env.Exec(`INSERT INTO skills (id, account_id, name, scope, owner_user_id) VALUES ($1, $2, $3, 'personal', $4)`, id, f.acct.ID, name, owner.UserID)
	f.env.Exec(`INSERT INTO skill_versions (id, skill_id, account_id, version, content) VALUES ($1, $2, $3, 1, 'mine')`, version, id, f.acct.ID)
	return version
}

// newServerVersion adds the next version of a server whose catalog holds the given tools (by their ids and tool versions),
// and returns its id. The database makes it the current version of the server.
func (f fixture) newServerVersion(serverID string, number int, tools ...platformtest.Tool) string {
	id := uuid.NewString()
	f.env.Exec(`INSERT INTO mcp_server_versions (id, server_id, account_id, version) VALUES ($1, $2, $3, $4)`, id, serverID, f.acct.ID, number)
	for _, t := range tools {
		f.env.Exec(`INSERT INTO mcp_server_version_tools (account_id, server_version_id, tool_id, tool_version_id) VALUES ($1, $2, $3, $4)`,
			f.acct.ID, id, t.ToolID, t.ToolVersionID)
	}
	return id
}

func (f fixture) pin(serverID, versionID string, tools ...string) agents.ServerPin {
	return agents.ServerPin{ServerID: serverID, ServerVersionID: versionID, Tools: tools}
}

func TestCreateAgentStoresCategoryScopeAndTheOwnerOfAPersonalAgent(t *testing.T) {
	f := newFixture(t)
	team, _, err := f.svc.CreateAgent(f.env.Ctx(), f.actor, agents.CreateAgent{Name: "support", Description: "d", Category: "service", Spec: f.spec()})
	if err != nil {
		t.Fatal(err)
	}
	if team.Scope != "team" || team.OwnerUserID != "" || team.Category != "service" || team.Version != 1 {
		t.Fatalf("a team agent = %+v", team)
	}
	dev := f.member("developer")
	mine, _, err := f.svc.CreateAgent(f.env.Ctx(), dev, agents.CreateAgent{Name: "mine", Scope: "personal", Spec: f.spec()})
	if err != nil {
		t.Fatal(err)
	}
	if mine.Scope != "personal" || mine.OwnerUserID != dev.UserID {
		t.Fatalf("a personal agent belongs to its creator: %+v", mine)
	}
	for name, in := range map[string]agents.CreateAgent{
		"an unknown scope":     {Name: "x", Scope: "shared", Spec: f.spec()},
		"a long description":   {Name: "x", Description: strings.Repeat("d", 2001), Spec: f.spec()},
		"a long category":      {Name: "x", Category: strings.Repeat("c", 65), Spec: f.spec()},
		"a name over both":     {Name: "mine", Spec: f.spec()},
		"a duplicate team one": {Name: "support", Spec: f.spec()},
	} {
		_, _, err := f.svc.CreateAgent(f.env.Ctx(), dev, in)
		if err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if _, _, err := f.svc.CreateAgent(f.env.Ctx(), f.member("reporter"), agents.CreateAgent{Name: "nope", Spec: f.spec()}); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a reporter creates an agent: %v", err)
	}
}

func TestAPersonalAgentIsSeenByItsOwnerOnly(t *testing.T) {
	f := newFixture(t)
	owner, other := f.member("developer"), f.member("developer")
	mine, draft, err := f.svc.CreateAgent(f.env.Ctx(), owner, agents.CreateAgent{Name: "mine", Scope: "personal", Spec: f.spec()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreateRelease(f.env.Ctx(), owner, mine.ID, draft.Revision); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.CreateAgent(f.env.Ctx(), f.actor, agents.CreateAgent{Name: "shared", Spec: f.spec()}); err != nil {
		t.Fatal(err)
	}
	for name, call := range map[string]func() error{
		"get":      func() error { _, err := f.svc.GetAgent(f.env.Ctx(), other, mine.ID); return err },
		"draft":    func() error { _, err := f.svc.GetDraft(f.env.Ctx(), other, mine.ID); return err },
		"versions": func() error { _, err := f.listReleases(f.env.Ctx(), other, mine.ID); return err },
		"release":  func() error { _, err := f.svc.GetRelease(f.env.Ctx(), other, mine.ID, 1); return err },
		"update": func() error {
			_, err := f.svc.UpdateAgent(f.env.Ctx(), other, mine.ID, agents.Metadata{Name: "taken"}, agents.Force())
			return err
		},
		"duplicate": func() error {
			_, _, err := f.svc.Duplicate(f.env.Ctx(), other, mine.ID, false)
			return err
		},
		"delete": func() error { return f.svc.Delete(f.env.Ctx(), f.actor, mine.ID, agents.Force()) },
	} {
		if err := call(); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("%s of another member's personal agent = %v, want ErrNotFound", name, err)
		}
	}
	for who, actor := range map[string]core.Actor{"the owner of the account": f.actor, "another developer": other} {
		list, err := f.listAgents(f.env.Ctx(), actor, agents.ListParams{})
		if err != nil {
			t.Fatal(err)
		}
		if len(list) != 1 || list[0].Name != "shared" {
			t.Errorf("%s sees %+v, want the team agent only", who, list)
		}
	}
	if list, err := f.listAgents(f.env.Ctx(), owner, agents.ListParams{}); err != nil || len(list) != 2 {
		t.Fatalf("the owner of a personal agent sees the team's and its own: %+v, %v", list, err)
	}
	if list, err := f.listAgents(f.env.Ctx(), owner, agents.ListParams{Scope: "personal"}); err != nil || len(list) != 1 || list[0].Name != "mine" {
		t.Fatalf("the scope filter: %+v, %v", list, err)
	}
}

func TestATeamAgentPinsTeamPromptsAndSkillsOnly(t *testing.T) {
	f := newFixture(t)
	dev := f.member("developer")
	prompt, skill := f.personalPrompt(dev, "mine"), f.personalSkill(dev, "my-skill")

	spec := f.spec()
	spec.PromptVersionID = prompt
	if _, _, err := f.svc.CreateAgent(f.env.Ctx(), dev, agents.CreateAgent{Name: "team-bad-prompt", Spec: spec}); !errors.Is(err, core.ErrInvalid) || !strings.Contains(err.Error(), "team") {
		t.Fatalf("a team agent pinning a personal prompt = %v, want ErrInvalid naming the team rule", err)
	}
	spec = f.spec()
	spec.PersonalityVersionID = prompt
	if _, _, err := f.svc.CreateAgent(f.env.Ctx(), dev, agents.CreateAgent{Name: "team-bad-personality", Spec: spec}); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("a team agent pinning a personal personality = %v", err)
	}
	spec = f.spec()
	spec.SkillVersionIDs = []string{skill}
	if _, _, err := f.svc.CreateAgent(f.env.Ctx(), dev, agents.CreateAgent{Name: "team-bad-skill", Spec: spec}); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("a team agent pinning a personal skill = %v", err)
	}

	// A personal agent pins its owner's own, and the team's.
	spec = f.spec()
	spec.PromptVersionID, spec.SkillVersionIDs = prompt, []string{skill, f.deps.SkillVersionID}
	if _, _, err := f.svc.CreateAgent(f.env.Ctx(), dev, agents.CreateAgent{Name: "mine", Scope: "personal", Spec: spec}); err != nil {
		t.Fatalf("a personal agent pinning its owner's own items = %v", err)
	}
	// Another member's personal prompt is invisible: it does not exist for the caller.
	other := f.member("developer")
	if _, _, err := f.svc.CreateAgent(f.env.Ctx(), other, agents.CreateAgent{Name: "theirs", Scope: "personal", Spec: spec}); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("a personal agent pinning another member's personal prompt = %v, want ErrInvalid", err)
	}
	if n := f.env.Count(`SELECT count(*) FROM agents WHERE name IN ('team-bad-prompt', 'team-bad-personality', 'team-bad-skill', 'theirs')`); n != 0 {
		t.Fatalf("%d refused agents were written", n)
	}
}

func TestAServerPinTakesTheCurrentVersionAndKeepsItWhenTheServerMovesOn(t *testing.T) {
	f := newFixture(t)
	_, draft := f.create(t, "support")
	first := draft.Spec.Servers
	if len(first) != 1 || first[0].ServerVersionID != f.deps.ServerVersionID || first[0].ServerVersion != 1 || first[0].ServerName == "" {
		t.Fatalf("the pin of the draft = %+v", first)
	}

	// The server gets a second version with a second tool. A pin that names no version keeps the one the draft holds: the
	// draft does not move under the author.
	extra := f.acct.NewTool("extra", `{"name":"extra"}`)
	f.env.Exec(`UPDATE mcp_tools SET server_id = $1 WHERE id = $2`, f.deps.ServerID, extra.ToolID)
	second := f.newServerVersion(f.deps.ServerID, 2, platformtest.Tool{ToolID: f.deps.ToolID, ToolVersionID: f.deps.ToolVersionID}, extra)
	spec := draft.Spec
	spec.Servers = []agents.ServerPin{f.pin(f.deps.ServerID, "", f.deps.ToolName)}
	same, err := f.svc.UpdateDraft(f.env.Ctx(), f.actor, draft.AgentID, draft.Revision, spec)
	if err != nil {
		t.Fatal(err)
	}
	if same.Revision != draft.Revision || same.Spec.Servers[0].ServerVersionID != f.deps.ServerVersionID {
		t.Fatalf("a pin without a version moved the draft: revision %d, pin %+v", same.Revision, same.Spec.Servers)
	}

	// Naming the new version moves the pin, and the tools are taken from its catalog.
	spec.Servers = []agents.ServerPin{f.pin(f.deps.ServerID, second, f.deps.ToolName, "extra")}
	moved, err := f.svc.UpdateDraft(f.env.Ctx(), f.actor, draft.AgentID, draft.Revision, spec)
	if err != nil {
		t.Fatal(err)
	}
	if got := moved.Spec.Servers[0]; got.ServerVersionID != second || got.ServerVersion != 2 || len(got.Tools) != 2 {
		t.Fatalf("the moved pin = %+v", got)
	}
}

func TestAToolMustBeInTheCatalogOfThePinnedServerVersion(t *testing.T) {
	f := newFixture(t)
	extra := f.acct.NewTool("extra", `{"name":"extra"}`)
	f.env.Exec(`UPDATE mcp_tools SET server_id = $1 WHERE id = $2`, f.deps.ServerID, extra.ToolID)
	second := f.newServerVersion(f.deps.ServerID, 2, extra)

	spec := f.spec()
	spec.Servers = []agents.ServerPin{f.pin(f.deps.ServerID, f.deps.ServerVersionID, "extra")}
	_, _, err := f.svc.CreateAgent(f.env.Ctx(), f.actor, agents.CreateAgent{Name: "bad-tool", Spec: spec})
	if !errors.Is(err, core.ErrInvalid) || !strings.Contains(err.Error(), `"extra"`) || !strings.Contains(err.Error(), "version 1") {
		t.Fatalf("a tool that the pinned version does not offer = %v, want ErrInvalid naming the tool and the version", err)
	}
	spec.Servers = []agents.ServerPin{f.pin(f.deps.ServerID, second, "extra")}
	if _, _, err := f.svc.CreateAgent(f.env.Ctx(), f.actor, agents.CreateAgent{Name: "good-tool", Spec: spec}); err != nil {
		t.Fatalf("a tool of the pinned version = %v", err)
	}
	spec.Servers = []agents.ServerPin{f.pin(f.deps.ServerID, uuid.NewString(), "extra")}
	if _, _, err := f.svc.CreateAgent(f.env.Ctx(), f.actor, agents.CreateAgent{Name: "bad-version", Spec: spec}); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("a version that does not exist = %v", err)
	}
	spec.Servers = []agents.ServerPin{f.pin(f.deps.ServerID, "", "extra"), f.pin(f.deps.ServerID, "", "lookup")}
	if _, _, err := f.svc.CreateAgent(f.env.Ctx(), f.actor, agents.CreateAgent{Name: "twice", Spec: spec}); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("one server pinned twice = %v", err)
	}
}

func TestASkillThatAllowsToolsPinsTheServerOfThemAndTheToolMustBeInItsCatalog(t *testing.T) {
	f := newFixture(t)
	other := f.acct.NewTool("search", `{"name":"search"}`)
	f.env.Exec(`INSERT INTO skill_version_tools (account_id, skill_version_id, tool_id) VALUES ($1, $2, $3)`, f.acct.ID, f.deps.SkillVersionID, other.ToolID)

	// The spec names no server for the tool the skill allows: the agent pins its server, with no tool of its own.
	spec := agents.Spec{ModelVersionID: f.deps.ModelVersionID, SkillVersionIDs: []string{f.deps.SkillVersionID}}
	_, draft, err := f.svc.CreateAgent(f.env.Ctx(), f.actor, agents.CreateAgent{Name: "skilled", Spec: spec})
	if err != nil {
		t.Fatal(err)
	}
	if len(draft.Spec.Servers) != 1 || draft.Spec.Servers[0].ServerID != other.ServerID || len(draft.Spec.Servers[0].Tools) != 0 {
		t.Fatalf("the pins of an agent whose skill allows a tool = %+v", draft.Spec.Servers)
	}

	// A server version whose catalog lacks the tool cannot be pinned by an agent whose skill allows it.
	older := f.newServerVersion(other.ServerID, 2) // an empty catalog, and now the current version
	spec.Servers = []agents.ServerPin{f.pin(other.ServerID, older)}
	if _, _, err := f.svc.CreateAgent(f.env.Ctx(), f.actor, agents.CreateAgent{Name: "skilled-bad", Spec: spec}); !errors.Is(err, core.ErrInvalid) || !strings.Contains(err.Error(), `"search"`) {
		t.Fatalf("a pinned version without the tool a skill allows = %v, want ErrInvalid naming the tool", err)
	}
}

func TestAnArchivedServerIsNotPinnedAnyMore(t *testing.T) {
	f := newFixture(t)
	gone := f.acct.NewTool("gone", `{"name":"gone"}`)
	f.env.Exec(`UPDATE mcp_servers SET archived_at = now() WHERE id = $1`, gone.ServerID)
	spec := f.spec()
	spec.Servers = []agents.ServerPin{f.pin(gone.ServerID, "", "gone")}
	if _, _, err := f.svc.CreateAgent(f.env.Ctx(), f.actor, agents.CreateAgent{Name: "uses-gone", Spec: spec}); !errors.Is(err, core.ErrInvalid) || !strings.Contains(err.Error(), "archived") {
		t.Fatalf("an archived server = %v, want ErrInvalid saying so", err)
	}
}

func TestAnAgentKeepsItsNameAndAMetadataUpdateStoresNoVersionAndOnlyAStaleVersionConflicts(t *testing.T) {
	f := newFixture(t)
	agent, draft := f.create(t, "support")

	updated, err := f.svc.UpdateAgent(f.env.Ctx(), f.actor, agent.ID, agents.Metadata{Name: "support", Description: "new", Category: "ops"}, agents.ExpectVersion(int32(agent.Version)))
	if err != nil {
		t.Fatal(err)
	}
	if updated.Version != agent.Version || updated.Name != "support" || updated.Category != "ops" {
		t.Fatalf("an update = %+v, want the same version %d", updated, agent.Version)
	}
	// Two updates built on the same version both go through: the later one wins, nobody is refused.
	if _, err := f.svc.UpdateAgent(f.env.Ctx(), f.actor, agent.ID, agents.Metadata{Name: "support", Description: "newer"}, agents.ExpectVersion(int32(agent.Version))); err != nil {
		t.Fatalf("a second update on the same version = %v", err)
	}
	// An identical update writes nothing.
	audits := len(f.env.AuditActions(f.acct.ID))
	if _, err := f.svc.UpdateAgent(f.env.Ctx(), f.actor, agent.ID, agents.Metadata{Name: "support", Description: "newer"}, agents.ExpectVersion(int32(agent.Version))); err != nil {
		t.Fatal(err)
	}
	if got := len(f.env.AuditActions(f.acct.ID)); got != audits {
		t.Fatalf("an update that changes nothing wrote %d audit events", got-audits)
	}

	// A change of the draft moves the number; a change built on the old one is refused, unless forced.
	spec := draft.Spec
	spec.Temperature = ptr(0.3)
	if _, err := f.svc.UpdateDraft(f.env.Ctx(), f.actor, agent.ID, draft.Revision, spec); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.UpdateAgent(f.env.Ctx(), f.actor, agent.ID, agents.Metadata{Name: "support", Description: "again"}, agents.ExpectVersion(int32(agent.Version)))
	var conflict *core.VersionConflict
	if !errors.As(err, &conflict) {
		t.Fatalf("an update built on a version the agent has left = %v, want a version conflict", err)
	}
	if _, err := f.svc.UpdateAgent(f.env.Ctx(), f.actor, agent.ID, agents.Metadata{Name: "support", Description: "again"}, agents.Force()); err != nil {
		t.Fatalf("a forced update = %v", err)
	}
	for _, v := range []int32{0, -1} {
		if _, err := f.svc.UpdateAgent(f.env.Ctx(), f.actor, agent.ID, agents.Metadata{Name: "x"}, agents.ExpectVersion(v)); !errors.Is(err, core.ErrInvalid) {
			t.Errorf("a version of %d = %v, want ErrInvalid", v, err)
		}
	}
	if _, err := f.svc.UpdateAgent(f.env.Ctx(), f.actor, agent.ID, agents.Metadata{Name: "Bad Name"}, agents.Force()); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("an invalid name = %v", err)
	}
}

func TestDuplicateCopiesTheDraftUnderTheNextFreeName(t *testing.T) {
	f := newFixture(t)
	agent, draft := f.create(t, "support")
	if _, err := f.svc.CreateRelease(f.env.Ctx(), f.actor, agent.ID, draft.Revision); err != nil {
		t.Fatal(err)
	}
	spec := draft.Spec
	spec.Temperature = ptr(0.4)
	edited, err := f.svc.UpdateDraft(f.env.Ctx(), f.actor, agent.ID, draft.Revision, spec)
	if err != nil {
		t.Fatal(err)
	}

	copied, copiedDraft, err := f.svc.Duplicate(f.env.Ctx(), f.actor, agent.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if copied.Name != "support-2" || copied.Scope != "team" || copied.CurrentReleaseID != "" || copied.ID == agent.ID {
		t.Fatalf("the copy = %+v", copied)
	}
	if !sameServers(copiedDraft.Spec.Servers, edited.Spec.Servers) || copiedDraft.Spec.Temperature == nil || *copiedDraft.Spec.Temperature != 0.4 {
		t.Fatalf("the copy holds the draft as it was being worked on: %+v, want %+v", copiedDraft.Spec, edited.Spec)
	}
	if again, _, err := f.svc.Duplicate(f.env.Ctx(), f.actor, agent.ID, false); err != nil || again.Name != "support-3" {
		t.Fatalf("the second copy = %+v, %v", again, err)
	}
	versions, _ := f.listReleases(f.env.Ctx(), f.actor, copied.ID)
	if len(versions) != 0 {
		t.Fatalf("a copy has no version: %+v", versions)
	}

	// A personal copy is the caller's own; a team agent can be copied from a personal one that pins only team items.
	dev := f.member("developer")
	mine, _, err := f.svc.Duplicate(f.env.Ctx(), dev, agent.ID, true)
	if err != nil || mine.Scope != "personal" || mine.OwnerUserID != dev.UserID {
		t.Fatalf("a personal copy = %+v, %v", mine, err)
	}
	shared, _, err := f.svc.Duplicate(f.env.Ctx(), dev, mine.ID, false)
	if err != nil || shared.Scope != "team" {
		t.Fatalf("a team copy of a personal agent = %+v, %v", shared, err)
	}
	// With a personal prompt pinned it cannot be shared.
	pinned := edited.Spec
	pinned.PromptVersionID = f.personalPrompt(dev, "mine")
	if _, err := f.svc.UpdateDraft(f.env.Ctx(), dev, mine.ID, 0, pinned, agents.Force()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.Duplicate(f.env.Ctx(), dev, mine.ID, false); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("sharing a personal agent that pins a personal prompt = %v, want ErrInvalid", err)
	}
	if _, _, err := f.svc.Duplicate(f.env.Ctx(), f.member("reporter"), agent.ID, false); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a reporter copies an agent: %v", err)
	}
}

func sameServers(a, b []agents.ServerPin) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ServerID != b[i].ServerID || a[i].ServerVersionID != b[i].ServerVersionID || fmt.Sprint(a[i].Tools) != fmt.Sprint(b[i].Tools) {
			return false
		}
	}
	return true
}

func TestDeleteRemovesTheAgentWithItsVersionsAndIsLockedAndPermitted(t *testing.T) {
	f := newFixture(t)
	agent, draft := f.create(t, "support")
	v, err := f.svc.CreateRelease(f.env.Ctx(), f.actor, agent.ID, draft.Revision)
	if err != nil {
		t.Fatal(err)
	}
	agent, _ = f.svc.GetAgent(f.env.Ctx(), f.actor, agent.ID)

	if err := f.svc.Delete(f.env.Ctx(), f.member("reporter"), agent.ID, agents.Force()); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a reporter deletes an agent: %v, want ErrForbidden (deleting needs agents.update, which a reporter lacks)", err)
	}
	var conflict *core.VersionConflict
	if err := f.svc.Delete(f.env.Ctx(), f.actor, agent.ID, agents.ExpectVersion(int32(agent.Version)-1)); !errors.As(err, &conflict) {
		t.Fatalf("a delete built on a stale version = %v", err)
	}
	if err := f.svc.Delete(f.env.Ctx(), f.actor, agent.ID, agents.ExpectVersion(0)); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("a delete on version 0 = %v", err)
	}
	if err := f.svc.Delete(f.env.Ctx(), f.member("maintainer"), agent.ID, agents.ExpectVersion(int32(agent.Version))); err != nil {
		t.Fatalf("a maintainer deletes: %v", err)
	}
	for table, query := range map[string]string{
		"agents":         `SELECT count(*) FROM agents WHERE id = $1`,
		"agent_versions": `SELECT count(*) FROM agent_versions WHERE agent_id = $1`,
		"agent_releases": `SELECT count(*) FROM agent_releases WHERE agent_id = $1`,
		"server pins":    `SELECT count(*) FROM agent_version_servers WHERE agent_version_id IN (SELECT id FROM agent_versions WHERE agent_id = $1)`,
	} {
		if n := f.env.Count(query, agent.ID); n != 0 {
			t.Errorf("%s: %d rows left after the delete", table, n)
		}
	}
	if n := f.env.Count(`SELECT count(*) FROM mcp_server_versions WHERE id = $1`, f.deps.ServerVersionID); n != 1 {
		t.Fatalf("the server version the agent pinned was deleted with it")
	}
	if err := f.svc.Delete(f.env.Ctx(), f.actor, agent.ID, agents.Force()); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("a second delete = %v, want ErrNotFound", err)
	}
	_ = v
}

func TestDeleteIsRefusedWhileAnotherAgentUsesAVersionAsASubAgent(t *testing.T) {
	f := newFixture(t)
	child, childDraft := f.create(t, "child")
	childVersion, err := f.svc.CreateRelease(f.env.Ctx(), f.actor, child.ID, childDraft.Revision)
	if err != nil {
		t.Fatal(err)
	}
	spec := f.spec()
	spec.SubAgentReleaseIDs = []string{childVersion.ID}
	if _, _, err := f.svc.CreateAgent(f.env.Ctx(), f.actor, agents.CreateAgent{Name: "parent", Spec: spec}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Delete(f.env.Ctx(), f.actor, child.ID, agents.Force()); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("deleting an agent whose version is a sub-agent = %v, want ErrFailedPrecondition", err)
	}
	if n := f.env.Count(`SELECT count(*) FROM agent_versions WHERE agent_id = $1`, child.ID); n != 2 {
		t.Fatalf("a refused delete left %d versions of the agent, want its draft and its version", n)
	}
}

func TestAnAgentIsListedWithFiltersAndPages(t *testing.T) {
	f := newFixture(t)
	for _, c := range []struct{ name, desc, category string }{
		{"alpha", "Billing questions", "service"}, {"beta", "Weather", "ops"}, {"gamma", "Billing for partners", "service"}, {"delta", "", ""},
	} {
		if _, _, err := f.svc.CreateAgent(f.env.Ctx(), f.actor, agents.CreateAgent{Name: c.name, Description: c.desc, Category: c.category, Spec: f.spec()}); err != nil {
			t.Fatal(err)
		}
	}
	names := func(p agents.ListParams) string {
		list, err := f.listAgents(f.env.Ctx(), f.actor, p)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, a := range list {
			out = append(out, a.Name)
		}
		return strings.Join(out, ",")
	}
	for name, c := range map[string]struct {
		params agents.ListParams
		want   string
	}{
		"all, by name":         {agents.ListParams{}, "alpha,beta,delta,gamma"},
		"a query on the name":  {agents.ListParams{Query: "ALP"}, "alpha"},
		"a query on the text":  {agents.ListParams{Query: "billing"}, "alpha,gamma"},
		"a wildcard is a char": {agents.ListParams{Query: "%"}, ""},
		"a category":           {agents.ListParams{Category: "service"}, "alpha,gamma"},
		"a scope":              {agents.ListParams{Scope: "personal"}, ""},
		"a page of two":        {agents.ListParams{Page: page.First(agents.PageSpec, 2)}, "alpha,beta"},
	} {
		if got := names(c.params); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestConcurrentDuplicatesTakeDistinctNames(t *testing.T) {
	f := newFixture(t)
	agent, _ := f.create(t, "support")
	const n = 8
	names := make([]string, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			a, _, err := f.svc.Duplicate(f.env.Ctx(), f.actor, agent.ID, false)
			names[i], errs[i] = a.Name, err
		}()
	}
	wg.Wait()
	seen := map[string]bool{}
	for i := range n {
		if errs[i] != nil {
			t.Fatalf("copy %d: %v", i, errs[i])
		}
		if seen[names[i]] {
			t.Fatalf("two copies are named %q: %v", names[i], names)
		}
		seen[names[i]] = true
	}
}

func TestADeleteAndAnUpdateOfTheSameAgentLeaveOneConsistentEnd(t *testing.T) {
	f := newFixture(t)
	for round := range 5 {
		agent, draft := f.create(t, fmt.Sprintf("race-%d", round))
		spec := draft.Spec
		spec.Temperature = ptr(0.9)
		var wg sync.WaitGroup
		var updateErr, deleteErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, updateErr = f.svc.UpdateDraft(f.env.Ctx(), f.actor, agent.ID, draft.Revision, spec)
		}()
		go func() {
			defer wg.Done()
			deleteErr = f.svc.Delete(f.env.Ctx(), f.actor, agent.ID, agents.Force())
		}()
		wg.Wait()
		if deleteErr != nil {
			t.Fatalf("round %d: delete: %v", round, deleteErr)
		}
		if updateErr != nil && !errors.Is(updateErr, core.ErrNotFound) {
			t.Fatalf("round %d: update after the delete = %v, want success or ErrNotFound", round, updateErr)
		}
		if n := f.env.Count(`SELECT count(*) FROM agents WHERE id = $1`, agent.ID) + f.env.Count(`SELECT count(*) FROM agent_versions WHERE agent_id = $1`, agent.ID); n != 0 {
			t.Fatalf("round %d: %d rows of a deleted agent are left", round, n)
		}
	}
}

func TestEightConcurrentDraftChangesOnTheSameRevisionLeaveExactlyOne(t *testing.T) {
	f := newFixture(t)
	agent, draft := f.create(t, "support")
	const n = 8
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			spec := draft.Spec
			spec.Temperature = ptr(float64(i+1) / 10)
			_, errs[i] = f.svc.UpdateDraft(f.env.Ctx(), f.actor, agent.ID, draft.Revision, spec)
		}()
	}
	wg.Wait()
	won := 0
	for _, err := range errs {
		var conflict *core.VersionConflict
		switch {
		case err == nil:
			won++
		case errors.As(err, &conflict):
		default:
			t.Fatalf("an update = %v, want success or a version conflict", err)
		}
	}
	if won != 1 {
		t.Fatalf("%d of %d updates built on one revision were stored, want exactly one", won, n)
	}
}

func TestEveryRoleReadsAndOnlyTheRightOnesChange(t *testing.T) {
	f := newFixture(t)
	agent, draft := f.create(t, "support")
	spec := draft.Spec
	spec.Temperature = ptr(0.1)
	for _, c := range []struct {
		role                                         string
		read, update, rename, duplicate, deleteAgent bool
	}{
		{"owner", true, true, true, true, true},
		{"maintainer", true, true, true, true, true},
		{"developer", true, true, true, true, true},
		{"reporter", true, false, false, false, false},
		{"operator", true, false, false, false, false},
	} {
		actor := f.member(c.role)
		check := func(what string, allowed bool, err error) {
			t.Helper()
			if allowed && errors.Is(err, core.ErrForbidden) {
				t.Errorf("%s may %s but was refused: %v", c.role, what, err)
			}
			if !allowed && !errors.Is(err, core.ErrForbidden) {
				t.Errorf("%s may not %s but got %v", c.role, what, err)
			}
		}
		_, err := f.svc.GetAgent(f.env.Ctx(), actor, agent.ID)
		check("read", c.read, err)
		_, err = f.svc.UpdateDraft(f.env.Ctx(), actor, agent.ID, 0, spec, agents.Force())
		check("edit the draft", c.update, err)
		_, err = f.svc.UpdateAgent(f.env.Ctx(), actor, agent.ID, agents.Metadata{Name: "support"}, agents.Force())
		check("rename", c.rename, err)
		_, _, err = f.svc.Duplicate(f.env.Ctx(), actor, agent.ID, false)
		check("duplicate", c.duplicate, err)
		check("delete", c.deleteAgent, f.svc.Delete(f.env.Ctx(), actor, uuid.NewString(), agents.Force()))
	}
}

func TestEightConcurrentDeletesOfOneAgentSucceedOnce(t *testing.T) {
	f := newFixture(t)
	agent, _ := f.create(t, "support")
	const n = 8
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = f.svc.Delete(f.env.Ctx(), f.actor, agent.ID, agents.ExpectVersion(int32(agent.Version)))
		}()
	}
	wg.Wait()
	deleted := 0
	for _, err := range errs {
		switch {
		case err == nil:
			deleted++
		case errors.Is(err, core.ErrNotFound):
		default:
			t.Fatalf("a delete = %v, want success or ErrNotFound", err)
		}
	}
	if deleted != 1 {
		t.Fatalf("%d of %d deletes of one agent succeeded, want exactly one", deleted, n)
	}
}

// listAgents reads the first page of the agents the actor sees, the way a caller inside the process does.
func (f *fixture) listAgents(ctx context.Context, actor core.Actor, params agents.ListParams) ([]agents.Agent, error) {
	got, err := f.svc.ListAgents(ctx, actor, params)
	return got.Agents, err
}

// listReleases reads the releases of an agent, the oldest first.
func (f *fixture) listReleases(ctx context.Context, actor core.Actor, agentID string) ([]agents.Release, error) {
	got, err := f.svc.ListReleases(ctx, actor, agentID, page.First(agents.ReleasePageSpec, 100))
	return got.Releases, err
}

// The name is the address of the agent in A2A, as stable as its id.
func TestTheNameOfAnAgentNeverChanges(t *testing.T) {
	f := newFixture(t)
	agent, _ := f.create(t, "stable-name")
	audits := len(f.env.AuditActions(f.acct.ID))
	for _, name := range []string{"other-name", "Stable-Name", "stable-name-2"} {
		_, err := f.svc.UpdateAgent(f.env.Ctx(), f.actor, agent.ID, agents.Metadata{Name: name, Description: "changed"}, agents.Force())
		if !errors.Is(err, core.ErrFailedPrecondition) && !errors.Is(err, core.ErrInvalid) {
			t.Errorf("a rename to %q = %v, want it refused", name, err)
		}
	}
	read, err := f.svc.GetAgent(f.env.Ctx(), f.actor, agent.ID)
	if err != nil || read.Name != "stable-name" || read.Description != "d" {
		t.Fatalf("after refused renames: %+v, %v; the agent must be as it was", read, err)
	}
	if got := len(f.env.AuditActions(f.acct.ID)); got != audits {
		t.Errorf("refused renames wrote %d audit events", got-audits)
	}
	// A rename together with other changes changes none of them.
	if _, err := f.svc.UpdateAgent(f.env.Ctx(), f.actor, agent.ID, agents.Metadata{Name: "stable-name", Description: "kept"}, agents.Force()); err != nil {
		t.Fatalf("the same name with a new description = %v", err)
	}
}
