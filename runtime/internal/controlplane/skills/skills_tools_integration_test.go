//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package skills_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/skills"
)

// server stores an MCP server of the account with a version; tool stores a tool of it.
func (f *fixture) server(account platformtest.Account, name string) string {
	id := uuid.NewString()
	f.env.Exec(`INSERT INTO mcp_servers (id, account_id, name) VALUES ($1, $2, $3)`, id, account.ID, name)
	f.env.Exec(`INSERT INTO mcp_server_versions (server_id, account_id, version) VALUES ($1, $2, 1)`, id, account.ID)
	return id
}

func (f *fixture) tool(account platformtest.Account, serverID, name string) string {
	id := uuid.NewString()
	f.env.Exec(`INSERT INTO mcp_tools (id, account_id, server_id, name) VALUES ($1, $2, $3, $4)`, id, account.ID, serverID, name)
	f.env.Exec(`INSERT INTO mcp_tool_versions (mcp_tool_id, account_id, version, definition, definition_hash) VALUES ($1, $2, 1, '{"name": "x"}', $3)`, id, account.ID, "hash-"+id)
	return id
}

func withTools(in skills.Spec, tools ...string) skills.Spec {
	in.ToolIDs = tools
	return in
}

func TestAVersionAllowsTheToolsOfTheAccountAndSaysWhichInEveryReadOfIt(t *testing.T) {
	f := newFixture(t)
	server := f.server(f.acct, "weather")
	forecast, alert := f.tool(f.acct, server, "forecast"), f.tool(f.acct, server, "alert")
	created := f.create(t, f.owner, withTools(spec("greeter"), forecast, alert))
	want := []string{forecast, alert}
	slices.Sort(want)
	if !slices.Equal(created.ToolIDs, want) {
		t.Fatalf("Create = %v, want the allowed tools %v", created.ToolIDs, want)
	}
	if got := f.get(t, f.owner, created.ID, 0); !slices.Equal(got.ToolIDs, want) {
		t.Fatalf("Get = %v", got.ToolIDs)
	}
	list, err := f.svc.List(f.env.Ctx(), f.reporter, skills.ListParams{})
	if err != nil || len(list.Skills) != 1 || !slices.Equal(list.Skills[0].ToolIDs, want) {
		t.Fatalf("List = %+v, %v", list, err)
	}
	versions, err := f.listVersions(f.env.Ctx(), f.reporter, created.ID)
	if err != nil || len(versions) != 1 || !slices.Equal(versions[0].ToolIDs, want) {
		t.Fatalf("ListVersions = %+v, %v", versions, err)
	}
	// A skill that allows nothing says so with an empty list, not a missing one.
	if bare := f.create(t, f.owner, spec("bare")); bare.ToolIDs == nil || len(bare.ToolIDs) != 0 {
		t.Fatalf("a skill without tools = %#v", bare.ToolIDs)
	}
}

func TestAChangeOfTheAllowedToolsIsANewVersionAndTheSameSetStoresNothing(t *testing.T) {
	f := newFixture(t)
	server := f.server(f.acct, "weather")
	a, b := f.tool(f.acct, server, "a"), f.tool(f.acct, server, "b")
	created := f.create(t, f.owner, withTools(spec("greeter"), a))

	same, err := f.svc.Update(f.env.Ctx(), f.owner, created.ID, withTools(spec("greeter"), a, a), skills.ExpectVersion(1))
	if err != nil || same.Version != 1 || f.versions(created.ID) != 1 {
		t.Fatalf("the same set = %+v, %v; want nothing stored", same, err)
	}
	other, err := f.svc.Update(f.env.Ctx(), f.owner, created.ID, withTools(spec("greeter"), b, a), skills.ExpectVersion(1))
	if err != nil || other.Version != 2 || !slices.Equal(other.ToolIDs, sorted(a, b)) {
		t.Fatalf("another set = %+v, %v; want version 2", other, err)
	}
	none, err := f.svc.Update(f.env.Ctx(), f.owner, created.ID, spec("greeter"), skills.ExpectVersion(2))
	if err != nil || none.Version != 3 || len(none.ToolIDs) != 0 {
		t.Fatalf("no tools = %+v, %v; want version 3 that allows none", none, err)
	}
	// An old version keeps what it allowed.
	if v1 := f.get(t, f.owner, created.ID, 1); !slices.Equal(v1.ToolIDs, []string{a}) {
		t.Fatalf("version 1 allows %v, want %v", v1.ToolIDs, []string{a})
	}
	if v2 := f.get(t, f.owner, created.ID, 2); !slices.Equal(v2.ToolIDs, sorted(a, b)) {
		t.Fatalf("version 2 allows %v", v2.ToolIDs)
	}
}

func sorted(ids ...string) []string {
	out := slices.Clone(ids)
	slices.Sort(out)
	return out
}

func TestOnlyAToolOfTheAccountThatItsServerStillOffersCanBeAllowed(t *testing.T) {
	f := newFixture(t)
	server := f.server(f.acct, "weather")
	tool := f.tool(f.acct, server, "forecast")
	foreign := f.tool(f.other, f.server(f.other, "theirs"), "secret")
	gone := f.tool(f.acct, server, "gone")
	f.env.Exec(`UPDATE mcp_tools SET removed_at = now() WHERE id = $1`, gone)
	archivedServer := f.server(f.acct, "old")
	ofArchived := f.tool(f.acct, archivedServer, "stale")
	f.env.Exec(`UPDATE mcp_servers SET archived_at = now() WHERE id = $1`, archivedServer)

	for name, ids := range map[string][]string{
		"a tool of another account":               {foreign},
		"a tool that does not exist":              {uuid.NewString()},
		"a tool its server no longer offers":      {gone},
		"a tool of an archived server":            {ofArchived},
		"a good tool next to one that is no good": {tool, gone},
		"a value that is no id":                   {"not-an-id"},
		"more tools than a version may allow":     manyIDs(101),
	} {
		_, err := f.svc.Create(f.env.Ctx(), f.owner, withTools(spec("s-"+uuid.NewString()[:6]), ids...))
		if !errors.Is(err, core.ErrInvalid) {
			t.Errorf("%s: Create = %v, want ErrInvalid", name, err)
		}
	}
	if n := f.env.Count(`SELECT count(*) FROM skills WHERE account_id = $1`, f.acct.ID); n != 0 {
		t.Fatalf("%d skills stored by refused saves", n)
	}
	if n := f.env.Count(`SELECT count(*) FROM skill_version_tools WHERE account_id = $1`, f.acct.ID); n != 0 {
		t.Fatalf("%d tool links stored by refused saves", n)
	}
}

func manyIDs(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = uuid.NewString()
	}
	return out
}

// What a version allowed stays allowed when its server stops offering the tool: the skill keeps working, and a save that
// states the same tools is not refused for it. A tool that was not allowed before cannot be added once it is gone.
func TestAToolThatWasAllowedStaysAllowedAfterItsServerStoppedOfferingIt(t *testing.T) {
	f := newFixture(t)
	server := f.server(f.acct, "weather")
	a, b := f.tool(f.acct, server, "a"), f.tool(f.acct, server, "b")
	created := f.create(t, f.owner, withTools(spec("greeter"), a, b))
	f.env.Exec(`UPDATE mcp_tools SET removed_at = now() WHERE id = $1`, a)
	f.env.Exec(`UPDATE mcp_servers SET archived_at = now() WHERE id = $1`, server)

	changed := withTools(spec("greeter"), a, b)
	changed.Instructions = "Be kinder"
	u, err := f.svc.Update(f.env.Ctx(), f.owner, created.ID, changed, skills.ExpectVersion(1))
	if err != nil || u.Version != 2 || !slices.Equal(u.ToolIDs, sorted(a, b)) {
		t.Fatalf("Update that keeps the tools = %+v, %v; want version 2 that still allows both", u, err)
	}
	fresh := f.tool(f.acct, server, "c")
	if _, err := f.svc.Update(f.env.Ctx(), f.owner, created.ID, withTools(changed, a, b, fresh), skills.ExpectVersion(2)); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("adding a tool of an archived server = %v, want ErrInvalid", err)
	}
	// A copy takes the whole version, with the tools it allows.
	dup, err := f.svc.Duplicate(f.env.Ctx(), f.owner, created.ID)
	if err != nil || !slices.Equal(dup.ToolIDs, sorted(a, b)) {
		t.Fatalf("Duplicate = %+v, %v; want the same tools", dup, err)
	}
}

func TestTheToolsOfAPersonalSkillAreItsOwnersAndGoWithTheSkill(t *testing.T) {
	f := newFixture(t)
	server := f.server(f.acct, "weather")
	tool := f.tool(f.acct, server, "forecast")
	personal := spec("notes")
	personal.Scope = "personal"
	created := f.create(t, f.developer, withTools(personal, tool))
	if _, err := f.svc.Get(f.env.Ctx(), f.developer2, created.ID, 0); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("another member reads a personal skill = %v, want ErrNotFound", err)
	}
	if n := f.env.Count(`SELECT count(*) FROM skill_version_tools WHERE skill_version_id = $1`, created.VersionID); n != 1 {
		t.Fatalf("links = %d, want 1", n)
	}
	if err := f.svc.Delete(f.env.Ctx(), f.developer, created.ID, skills.ExpectVersion(1)); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if n := f.env.Count(`SELECT count(*) FROM skill_version_tools WHERE account_id = $1`, f.acct.ID); n != 0 {
		t.Fatalf("%d tool links outlived the skill", n)
	}
	if n := f.env.Count(`SELECT count(*) FROM mcp_tools WHERE id = $1`, tool); n != 1 {
		t.Fatal("deleting a skill deleted a tool")
	}
}
