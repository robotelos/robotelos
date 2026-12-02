//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetevents_test

import (
	"errors"
	"os"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/fleetevents"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/fleets"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/fleetsync"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

const adminID = "00000000-0000-0000-0000-00000000ad01"

// A fleet that serves two accounts reports on both. Each account reads the transitions of its own releases and nothing
// else; the platform's administrators read everything the fleet reported, including what concerns the fleet itself.
func TestAnAccountSeesOnlyTheEventsOfItsOwnReleasesAndTheAdministratorSeesTheFleet(t *testing.T) {
	s := stack.New(t)
	tnA, tnB := s.NewTenant(), s.NewTenant()
	fl := s.Env.NewFleet("nonprod", tnA.Account, tnB.Account)
	ctx := s.Env.Ctx()
	svc, err := fleetevents.New(s.Env.App)
	if err != nil {
		t.Fatal(err)
	}
	fleetSvc, err := fleets.New(s.Env.Control, func(userID string) bool { return userID == adminID })
	if err != nil {
		t.Fatal(err)
	}

	type release struct {
		agent, digest string
	}
	deployed := map[string]release{}
	for name, tn := range map[string]stack.Tenant{"a": tnA, "b": tnB} {
		a, v := s.Publish(t, tn, "support-"+name)
		if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
			t.Fatal(err)
		}
		deployed[name] = release{a.ID, v.Digest}
	}
	var seq int64
	report := func(tn stack.Tenant, r release, phase string) {
		seq++
		if _, err := s.Coordinator.ReportStatusSeq(ctx, fl.ID, "epoch-1", seq, []fleetsync.StatusReport{{AccountID: tn.Account.ID, AgentID: r.agent, Environment: "dev", Generation: 1, Phase: phase, Digest: r.digest}}); err != nil {
			t.Fatal(err)
		}
	}
	report(tnA, deployed["a"], "Applied")
	report(tnA, deployed["a"], "Ready")
	report(tnB, deployed["b"], "Degraded")

	events, next, err := svc.List(ctx, tnA.Reporter, fleetevents.Filter{})
	if err != nil || next != 0 {
		t.Fatalf("List = %d events, next %d, %v", len(events), next, err)
	}
	if len(events) != 2 || events[0].Phase != "Ready" || events[1].Phase != "Applied" {
		t.Fatalf("account A sees %+v, want its Ready and Applied events, newest first", events)
	}
	for _, e := range events {
		if e.AgentID != deployed["a"].agent || e.Kind != "release.phase" {
			t.Fatalf("account A sees an event that is not about its own release: %+v", e)
		}
	}
	if b, _, err := svc.List(ctx, tnB.Reporter, fleetevents.Filter{}); err != nil || len(b) != 1 || b[0].Phase != "Degraded" {
		t.Fatalf("account B sees %+v, %v, want only its Degraded event", b, err)
	}

	// Filters and pages.
	if got, _, err := svc.List(ctx, tnA.Reporter, fleetevents.Filter{AgentID: deployed["b"].agent}); err != nil || len(got) != 0 {
		t.Fatalf("another account's agent: %+v, %v, want nothing", got, err)
	}
	if got, _, err := svc.List(ctx, tnA.Reporter, fleetevents.Filter{Environment: "prod"}); err != nil || len(got) != 0 {
		t.Fatalf("another environment: %+v, %v, want nothing", got, err)
	}
	first, cursor, err := svc.List(ctx, tnA.Reporter, fleetevents.Filter{Limit: 1})
	if err != nil || len(first) != 1 || cursor != first[0].ID {
		t.Fatalf("first page = %+v, cursor %d, %v", first, cursor, err)
	}
	if rest, end, err := svc.List(ctx, tnA.Reporter, fleetevents.Filter{Limit: 1, Before: cursor}); err != nil || len(rest) != 1 || end != 0 || rest[0].Phase != "Applied" {
		t.Fatalf("second page = %+v, cursor %d, %v", rest, end, err)
	}
	for name, f := range map[string]fleetevents.Filter{
		"an agent that is not an id": {AgentID: "x"}, "an unknown environment": {Environment: "beta"}, "a negative page": {Limit: -1}, "a negative cursor": {Before: -1},
	} {
		if _, _, err := svc.List(ctx, tnA.Reporter, f); !errors.Is(err, core.ErrInvalid) {
			t.Errorf("%s: err = %v, want invalid", name, err)
		}
	}

	// The platform sees the whole fleet: both accounts' events, and the event of the session that began.
	all, _, err := fleetSvc.ListEvents(ctx, fleets.Admin{UserID: adminID}, fl.ID, 0, 0)
	if err != nil || len(all) != 4 {
		t.Fatalf("the administrator sees %d events, %v, want 3 releases and 1 session", len(all), err)
	}
	var session int
	for _, e := range all {
		if e.Kind == "fleet.session" && e.AccountID == "" {
			session++
		}
	}
	if session != 1 {
		t.Fatalf("%d fleet-level events, want 1", session)
	}
	if _, _, err := fleetSvc.ListEvents(ctx, fleets.Admin{UserID: tnA.Owner.UserID}, fl.ID, 0, 0); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a tenant owner reading a fleet's events = %v, want ErrForbidden", err)
	}
	if _, _, err := fleetSvc.ListEvents(ctx, fleets.Admin{UserID: adminID}, "not-an-id", 0, 0); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("a fleet id that is not an id = %v, want ErrNotFound", err)
	}
}

func TestTheEventsOfAFleetThatIsDeletedGoWithIt(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	fl := s.Env.NewFleet("nonprod", tn.Account)
	a, v := s.Publish(t, tn, "support")
	ctx := s.Env.Ctx()
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Coordinator.ReportStatusSeq(ctx, fl.ID, "e", 1, []fleetsync.StatusReport{{AccountID: tn.Account.ID, AgentID: a.ID, Environment: "dev", Generation: 1, Phase: "Ready", Digest: v.Digest}}); err != nil {
		t.Fatal(err)
	}
	s.Env.Exec(`DELETE FROM fleets WHERE id = $1`, fl.ID)
	if n := s.Env.Count(`SELECT count(*) FROM fleet_events WHERE fleet_id = $1`, fl.ID); n != 0 {
		t.Fatalf("%d events outlived their fleet", n)
	}
}
