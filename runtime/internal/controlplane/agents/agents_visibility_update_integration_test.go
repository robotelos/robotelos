//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package agents_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

func TestANewAgentIsInternal(t *testing.T) {
	f := newFixture(t)
	agent, _ := f.create(t, "fresh")
	if agent.Visibility != agents.VisibilityInternal {
		t.Fatalf("visibility of a new agent = %q, want internal", agent.Visibility)
	}
}

func TestVisibilityIsChangedWithoutMovingTheVersion(t *testing.T) {
	f := newFixture(t)
	agent, _ := f.create(t, "invoice-extractor")

	public, err := f.svc.UpdateAgent(f.env.Ctx(), f.actor, agent.ID,
		agents.Metadata{Name: agent.Name, Description: agent.Description, Visibility: agents.VisibilityPublic}, agents.ExpectVersion(int32(agent.Version)))
	if err != nil {
		t.Fatal(err)
	}
	if public.Visibility != agents.VisibilityPublic || public.Version != agent.Version {
		t.Fatalf("after making it public = %+v, want public at version %d", public, agent.Version)
	}
	read, err := f.svc.GetAgent(f.env.Ctx(), f.actor, agent.ID)
	if err != nil || read.Visibility != agents.VisibilityPublic {
		t.Fatalf("GetAgent = %+v, %v; want public", read, err)
	}
	list, err := f.listAgents(f.env.Ctx(), f.actor, agents.ListParams{})
	if err != nil || len(list) != 1 || list[0].Visibility != agents.VisibilityPublic {
		t.Fatalf("ListAgents = %+v, %v; want the agent listed as public", list, err)
	}
}

func TestAnUpdateWithoutVisibilityKeepsIt(t *testing.T) {
	f := newFixture(t)
	agent, _ := f.create(t, "keeps-it")
	if _, err := f.svc.UpdateAgent(f.env.Ctx(), f.actor, agent.ID, agents.Metadata{Name: "keeps-it", Visibility: agents.VisibilityPublic}, agents.Force()); err != nil {
		t.Fatal(err)
	}
	renamed, err := f.svc.UpdateAgent(f.env.Ctx(), f.actor, agent.ID, agents.Metadata{Name: "keeps-it", Description: "described"}, agents.Force())
	if err != nil {
		t.Fatal(err)
	}
	if renamed.Visibility != agents.VisibilityPublic {
		t.Fatalf("an update that names no visibility changed it to %q", renamed.Visibility)
	}
}

func TestAnUnknownVisibilityIsRefused(t *testing.T) {
	f := newFixture(t)
	agent, _ := f.create(t, "odd")
	for _, v := range []string{"secret", "PUBLIC", "private", " public"} {
		_, err := f.svc.UpdateAgent(f.env.Ctx(), f.actor, agent.ID, agents.Metadata{Name: "odd", Visibility: v}, agents.Force())
		if !errors.Is(err, core.ErrInvalid) {
			t.Errorf("visibility %q = %v, want ErrInvalid", v, err)
		}
	}
	read, err := f.svc.GetAgent(f.env.Ctx(), f.actor, agent.ID)
	if err != nil || read.Visibility != agents.VisibilityInternal {
		t.Fatalf("after refused updates = %+v, %v; want internal", read, err)
	}
}

func TestAPersonalAgentCannotBePublic(t *testing.T) {
	f := newFixture(t)
	owner := f.member("developer")
	mine, _, err := f.svc.CreateAgent(f.env.Ctx(), owner, agents.CreateAgent{Name: "mine", Scope: "personal", Spec: f.spec()})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.UpdateAgent(f.env.Ctx(), owner, mine.ID, agents.Metadata{Name: "mine", Visibility: agents.VisibilityPublic}, agents.Force())
	if !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("a personal agent made public = %v, want ErrInvalid", err)
	}
}

func TestOnlyAMemberWhoMayUpdateAgentsChangesVisibility(t *testing.T) {
	f := newFixture(t)
	agent, _ := f.create(t, "guarded")
	_, err := f.svc.UpdateAgent(f.env.Ctx(), f.member("reporter"), agent.ID, agents.Metadata{Name: "guarded", Visibility: agents.VisibilityPublic}, agents.Force())
	if !errors.Is(err, core.ErrForbidden) && !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("a reporter changing visibility = %v, want forbidden or not found", err)
	}
	read, err := f.svc.GetAgent(f.env.Ctx(), f.actor, agent.ID)
	if err != nil || read.Visibility != agents.VisibilityInternal {
		t.Fatalf("visibility after a refused change = %+v, %v", read, err)
	}
}

func TestAVisibilityChangeIsAuditedOnceAndARepeatWritesNothing(t *testing.T) {
	f := newFixture(t)
	agent, _ := f.create(t, "audited")
	in := agents.Metadata{Name: "audited", Description: agent.Description, Visibility: agents.VisibilityPublic}
	before := len(f.env.AuditActions(f.acct.ID))
	if _, err := f.svc.UpdateAgent(f.env.Ctx(), f.actor, agent.ID, in, agents.Force()); err != nil {
		t.Fatal(err)
	}
	if got := len(f.env.AuditActions(f.acct.ID)) - before; got != 1 {
		t.Fatalf("a visibility change wrote %d audit events, want 1", got)
	}
	if _, err := f.svc.UpdateAgent(f.env.Ctx(), f.actor, agent.ID, in, agents.Force()); err != nil {
		t.Fatal(err)
	}
	if got := len(f.env.AuditActions(f.acct.ID)) - before; got != 1 {
		t.Fatalf("repeating it wrote %d audit events in all, want 1", got)
	}
	var visibility, from string
	if err := f.env.Admin.QueryRow(f.env.Ctx(), `SELECT detail->>'visibility', detail->>'visibilityFrom' FROM audit_events
		WHERE account_id = $1 AND action = 'agent.update' AND resource_id = $2`, f.acct.ID, agent.ID).Scan(&visibility, &from); err != nil {
		t.Fatal(err)
	}
	if visibility != agents.VisibilityPublic || from != agents.VisibilityInternal {
		t.Errorf("audit detail visibility %q from %q, want public from internal", visibility, from)
	}
}

// A repeat is not an update: the row, its version, its timestamp and the outbox stay as they were.
func TestARepeatedVisibilityTouchesNeitherTheRowNorTheOutbox(t *testing.T) {
	f := newFixture(t)
	agent, _ := f.create(t, "repeat")
	in := agents.Metadata{Name: "repeat", Description: agent.Description, Visibility: agents.VisibilityPublic}
	if _, err := f.svc.UpdateAgent(f.env.Ctx(), f.actor, agent.ID, in, agents.Force()); err != nil {
		t.Fatal(err)
	}
	stamp := func() (int64, string) {
		var v int64
		var at string
		if err := f.env.Admin.QueryRow(f.env.Ctx(), `SELECT version, updated_at::text FROM agents WHERE id = $1`, agent.ID).Scan(&v, &at); err != nil {
			t.Fatal(err)
		}
		return v, at
	}
	v1, at1 := stamp()
	events := len(f.env.OutboxEvents(f.acct.ID))
	if _, err := f.svc.UpdateAgent(f.env.Ctx(), f.actor, agent.ID, in, agents.Force()); err != nil {
		t.Fatal(err)
	}
	if v2, at2 := stamp(); v2 != v1 || at2 != at1 {
		t.Errorf("a repeat changed the row: version %d to %d, updated_at %s to %s", v1, v2, at1, at2)
	}
	if got := len(f.env.OutboxEvents(f.acct.ID)); got != events {
		t.Errorf("a repeat wrote %d outbox events", got-events)
	}
}

func TestChangingVisibilityMakesTheNextReleaseNewAndWithdrawalToo(t *testing.T) {
	f := newFixture(t)
	agent, draft := f.create(t, "lifecycle")
	set := func(v string) {
		t.Helper()
		if _, err := f.svc.UpdateAgent(f.env.Ctx(), f.actor, agent.ID, agents.Metadata{Name: "lifecycle", Description: "d", Visibility: v}, agents.Force()); err != nil {
			t.Fatal(err)
		}
	}
	release := func() int {
		t.Helper()
		r, err := f.svc.CreateRelease(f.env.Ctx(), f.actor, agent.ID, draft.Revision)
		if err != nil {
			t.Fatal(err)
		}
		return r.Number
	}
	first := release()
	set(agents.VisibilityPublic)
	second := release()
	set(agents.VisibilityInternal)
	third := release()
	if first == second || second == third || first == third {
		t.Fatalf("releases %d, %d, %d: each visibility change must reach its own release", first, second, third)
	}
	if again := release(); again != third {
		t.Errorf("a release with nothing changed made number %d, want the reuse of %d", again, third)
	}
	states := map[int]bool{first: false, second: true, third: false}
	for number, public := range states {
		r, err := f.svc.GetRelease(f.env.Ctx(), f.actor, agent.ID, number)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(r.Artifact, `"visibility":"public"`); got != public {
			t.Errorf("release %d: public in artifact = %v, want %v", number, got, public)
		}
	}
}
