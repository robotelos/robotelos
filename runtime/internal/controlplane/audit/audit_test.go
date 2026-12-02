//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package audit_test

import (
	"errors"
	"os"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/audit"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/obstest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

type fixture struct {
	s     *stack.Stack
	tn    stack.Tenant
	audit *audit.Service
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	s := stack.New(t)
	svc, err := audit.New(s.Env.App)
	if err != nil {
		t.Fatal(err)
	}
	return fixture{s: s, tn: s.NewTenant(), audit: svc}
}

// history makes the changes a team would make and returns the agent's id and the pending promotion.
func (f fixture) history(t *testing.T) (agentID, promotionID string) {
	t.Helper()
	obstest.Install(t)
	ctx, span := otel.Tracer("test").Start(f.s.Env.Ctx(), "request")
	defer span.End()
	a, _ := f.s.Publish(t, f.tn, "support")
	one := 1
	if _, err := f.s.Deploy.ApplyRollout(ctx, f.tn.Developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{Version: &one}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Deploy.RecordEvaluation(ctx, f.tn.Developer, deploy.EvaluationInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev", Name: "smoke", Passed: true}); err != nil {
		t.Fatal(err)
	}
	r, err := f.s.Deploy.ApplyRollout(ctx, f.tn.Developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "prod", Spec: deploy.RolloutSpec{Version: &one}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Deploy.ApprovePromotion(ctx, f.tn.Maintainer, r.Status.PendingPromotion, "ok"); err != nil {
		t.Fatal(err)
	}
	return a.ID, r.Status.PendingPromotion
}

func actions(events []audit.Event) []string {
	out := make([]string, len(events))
	for i, e := range events {
		out[i] = e.Action
	}
	return out
}

func TestTheAuditTrailShowsWhoDidWhatNewestFirstWithTheTraceOfTheRequest(t *testing.T) {
	f := newFixture(t)
	agentID, promotionID := f.history(t)

	events, _, err := f.audit.List(f.s.Env.Ctx(), f.tn.Maintainer, audit.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(actions(events), " ")
	for _, want := range []string{"agent.create", "agent.version.create", "deployment.deploy", "evaluation.record", "promotion.request", "promotion.approve", "deployment.promotion"} {
		if !strings.Contains(got, want) {
			t.Errorf("the trail has no %q: %s", want, got)
		}
	}
	for i := 1; i < len(events); i++ {
		if events[i].ID >= events[i-1].ID {
			t.Fatalf("the trail is not newest first: %d after %d", events[i].ID, events[i-1].ID)
		}
	}
	var approve *audit.Event
	for i := range events {
		if events[i].Action == "promotion.approve" {
			approve = &events[i]
		}
	}
	if approve == nil || approve.ActorUserID != f.tn.Maintainer.UserID || approve.ResourceType != "promotion" || approve.ResourceID != promotionID || approve.TraceID == "" || approve.CreatedAt.IsZero() {
		t.Fatalf("the approval entry = %+v; want the maintainer, the promotion, a trace id and a time", approve)
	}
	if !strings.Contains(string(approve.Detail), agentID) {
		t.Fatalf("the approval's detail does not name the agent: %s", approve.Detail)
	}
}

func TestTheTrailCanBeNarrowedByAgentActionAndActor(t *testing.T) {
	f := newFixture(t)
	agentID, _ := f.history(t)
	other, _ := f.s.Publish(t, f.tn, "other")
	ctx := f.s.Env.Ctx()

	forAgent, _, err := f.audit.List(ctx, f.tn.Owner, audit.Filter{AgentID: agentID})
	if err != nil {
		t.Fatal(err)
	}
	if len(forAgent) == 0 || !strings.Contains(strings.Join(actions(forAgent), " "), "promotion.approve") {
		t.Fatalf("the agent's trail should include its promotions: %v", actions(forAgent))
	}
	for _, e := range forAgent {
		if e.ResourceType == "agent" && e.ResourceID == other.ID {
			t.Fatalf("another agent's entry in this agent's trail: %+v", e)
		}
	}
	promos, _, _ := f.audit.List(ctx, f.tn.Owner, audit.Filter{Action: "promotion."})
	for _, e := range promos {
		if !strings.HasPrefix(e.Action, "promotion.") {
			t.Fatalf("the action filter returned %s", e.Action)
		}
	}
	if len(promos) < 2 {
		t.Fatalf("%d promotion entries, want at least the request and the approval", len(promos))
	}
	byActor, _, _ := f.audit.List(ctx, f.tn.Owner, audit.Filter{ActorUserID: f.tn.Maintainer.UserID})
	if len(byActor) == 0 {
		t.Fatal("the maintainer approved a promotion but has no entries")
	}
	for _, e := range byActor {
		if e.ActorUserID != f.tn.Maintainer.UserID {
			t.Fatalf("the actor filter returned %s's entry", e.ActorUserID)
		}
	}
}

func TestThePagesOfTheTrailReachEveryEntryOnce(t *testing.T) {
	f := newFixture(t)
	f.history(t)
	all, _, _ := f.audit.List(f.s.Env.Ctx(), f.tn.Owner, audit.Filter{Limit: 200})
	seen := map[int64]bool{}
	var before int64
	pages := 0
	for {
		page, next, err := f.audit.List(f.s.Env.Ctx(), f.tn.Owner, audit.Filter{Limit: 3, Before: before})
		if err != nil {
			t.Fatal(err)
		}
		pages++
		for _, e := range page {
			if seen[e.ID] {
				t.Fatalf("entry %d appears twice", e.ID)
			}
			seen[e.ID] = true
		}
		if next == 0 || pages > 100 {
			break
		}
		before = next
	}
	if len(seen) != len(all) {
		t.Fatalf("paging reached %d entries, the whole trail has %d", len(seen), len(all))
	}
}

func TestOnlyWhoMayReadTheTrailReadsItAndOnlyOwnAccountEntries(t *testing.T) {
	f := newFixture(t)
	f.history(t)
	ctx := f.s.Env.Ctx()
	for name, actor := range map[string]core.Actor{"developer": f.tn.Developer} {
		if _, _, err := f.audit.List(ctx, actor, audit.Filter{}); !errors.Is(err, core.ErrForbidden) || !strings.Contains(err.Error(), "audit.read") {
			t.Errorf("a %s reading the trail = %v, want ErrForbidden naming audit.read", name, err)
		}
	}
	other := f.s.NewTenant()
	if _, _, err := f.audit.List(ctx, core.Actor{UserID: other.Owner.UserID, AccountID: f.tn.Account.ID}, audit.Filter{}); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("another account's owner reading this trail = %v, want ErrForbidden", err)
	}
	mine, _, err := f.audit.List(ctx, other.Owner, audit.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(mine) != 0 {
		t.Fatalf("the other account sees %d entries of this account's work", len(mine))
	}
}

func TestHostileFiltersAreRefusedAsTheCallersMistake(t *testing.T) {
	f := newFixture(t)
	f.history(t)
	for name, filter := range map[string]audit.Filter{
		"an actor that is not a uuid": {ActorUserID: "' OR 1=1 --"},
		"a NUL in the action":         {Action: "promotion\x00"},
		"a NUL in the resource":       {ResourceType: "agent", ResourceID: "a\x00b"},
		"invalid utf-8":               {Action: "\xff\xfe"},
		"a huge action":               {Action: strings.Repeat("a", 5000)},
		"a negative limit":            {Limit: -5},
		"a negative cursor":           {Before: -1},
	} {
		_, _, err := f.audit.List(f.s.Env.Ctx(), f.tn.Owner, filter)
		if !errors.Is(err, core.ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
	// A filter that looks like a pattern is a plain prefix, not a pattern.
	events, _, err := f.audit.List(f.s.Env.Ctx(), f.tn.Owner, audit.Filter{Action: "%"})
	if err != nil || len(events) != 0 {
		t.Fatalf("the action %% matched %d entries (%v): a prefix filter must not be a LIKE pattern", len(events), err)
	}
}

// A personal agent is its owner's: the trail of the account does not show its changes to the members who may read the
// trail, and the owner sees them. The entries of a team agent are shown to everyone who may read the trail, as before.
func TestTheTrailOfAPersonalAgentIsShownToItsOwnerOnly(t *testing.T) {
	f := newFixture(t)
	teamAgent, _ := f.history(t)
	ctx := f.s.Env.Ctx()
	personal, d, err := f.s.Agents.CreateAgent(ctx, f.tn.Developer, agents.CreateAgent{Name: "mine", Scope: agents.ScopePersonal, Spec: agents.Spec{
		ModelVersionID: f.tn.Deps.ModelVersionID, PromptVersionID: f.tn.Deps.PromptVersionID,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Agents.CreateRelease(ctx, f.tn.Developer, personal.ID, d.Revision); err != nil {
		t.Fatal(err)
	}

	mentions := func(e audit.Event, id string) bool {
		return e.ResourceID == id || strings.Contains(string(e.Detail), id)
	}
	for name, actor := range map[string]core.Actor{"owner": f.tn.Owner, "maintainer": f.tn.Maintainer} {
		events, _, err := f.audit.List(ctx, actor, audit.Filter{})
		if err != nil {
			t.Fatal(err)
		}
		var sawTeam bool
		for _, e := range events {
			if mentions(e, personal.ID) {
				t.Errorf("the %s sees %q of a personal agent that is not theirs", name, e.Action)
			}
			if mentions(e, teamAgent) {
				sawTeam = true
			}
		}
		if !sawTeam {
			t.Errorf("the %s sees no entry of the team agent; the team's trail must stay visible", name)
		}
	}
}
