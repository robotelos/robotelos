//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package usage_test

import (
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/usage"
)

// spend records credits a member used in the current period.
func (f *svcFixture) spend(t *testing.T, id, class, member string, credits int64) {
	t.Helper()
	ev := usage.Event{ID: id, Subject: usage.SubjectKey(f.tn.Account.ID), Time: time.Now().UTC(), Data: map[string]any{"credits": credits, "traffic_class": class, "member": member}}
	if err := f.meter.Ingest(f.s.Env.Ctx(), []usage.Event{ev}); err != nil {
		t.Fatal(err)
	}
}

// makeCustomersAudience switches the workspace audience as the database owner with the trigger off: the audience is immutable for
// every login of the product, so a test cannot reach it any other way.
func (f *svcFixture) makeCustomersAudience(t *testing.T) {
	t.Helper()
	f.s.Env.Exec(`DO $$ BEGIN SET LOCAL session_replication_role = replica; UPDATE accounts SET audience = 'customers' WHERE id = '` + f.tn.Account.ID + `'; END $$`)
}

func TestAWorkspaceIsForMembersUnlessItWasCreatedForCustomers(t *testing.T) {
	f := newSvc(t)
	if got := f.s.Env.Count(`SELECT count(*) FROM accounts WHERE id = $1 AND audience = 'members'`, f.tn.Account.ID); got != 1 {
		t.Fatalf("a new account has audience members: count = %d", got)
	}
}

func TestTheAudienceCannotChangeAfterCreation(t *testing.T) {
	f := newSvc(t)
	if _, err := f.s.Env.Admin.Exec(f.s.Env.Ctx(), `UPDATE accounts SET audience = 'customers' WHERE id = $1`, f.tn.Account.ID); err == nil {
		t.Fatal("the audience changed after creation")
	}
	if _, err := f.s.Env.Admin.Exec(f.s.Env.Ctx(), `UPDATE accounts SET audience = 'everyone' WHERE id = $1`, f.tn.Account.ID); err == nil {
		t.Fatal("an unknown audience was stored")
	}
	// Other columns still change.
	if _, err := f.s.Env.Admin.Exec(f.s.Env.Ctx(), `UPDATE accounts SET name = 'Renamed' WHERE id = $1`, f.tn.Account.ID); err != nil {
		t.Fatalf("a rename failed: %v", err)
	}
}

func TestAnOwnerSetsAReadsAndClearsAMemberBudget(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	member := f.tn.Developer.UserID
	b, err := f.svc.SetMemberBudget(ctx, f.tn.Owner, member, 100, 0)
	if err != nil || b.Credits != 100 || b.Version != 1 || b.Member != member {
		t.Fatalf("set = %+v, %v", b, err)
	}
	f.spend(t, "e1", "live", member, 30)
	list, err := f.svc.ListMemberBudgets(ctx, f.tn.Owner)
	if err != nil || len(list) != 1 || list[0].Used != 30 || list[0].Exhausted {
		t.Fatalf("list = %+v, %v", list, err)
	}
	r, err := f.svc.GetUsage(ctx, f.tn.Owner)
	if err != nil || len(r.MemberBudgets) != 1 || r.MemberBudgets[0].Used != 30 {
		t.Fatalf("the report carries the budgets: %+v, %v", r.MemberBudgets, err)
	}
	if err := f.svc.ClearMemberBudget(ctx, f.tn.Owner, member); err != nil {
		t.Fatal(err)
	}
	if list, _ := f.svc.ListMemberBudgets(ctx, f.tn.Owner); len(list) != 0 {
		t.Fatalf("a cleared budget is listed: %+v", list)
	}
	// Clearing what is not there is not an error.
	if err := f.svc.ClearMemberBudget(ctx, f.tn.Owner, member); err != nil {
		t.Fatalf("a second clear failed: %v", err)
	}
}

func TestAMemberIsExhaustedAtItsBudgetAndTestTrafficCountsLikeLiveTraffic(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	member := f.tn.Developer.UserID
	if _, err := f.svc.SetMemberBudget(ctx, f.tn.Owner, member, 50, 0); err != nil {
		t.Fatal(err)
	}
	f.spend(t, "e1", "live", member, 30)
	list, _ := f.svc.ListMemberBudgets(ctx, f.tn.Owner)
	if len(list) != 1 || list[0].Used != 30 || list[0].Exhausted {
		t.Fatalf("budget after live traffic: %+v", list)
	}
	f.spend(t, "e2", "test", member, 20)
	list, _ = f.svc.ListMemberBudgets(ctx, f.tn.Owner)
	if list[0].Used != 50 || !list[0].Exhausted {
		t.Fatalf("test traffic eats the budget too, and a member at its budget is exhausted: %+v", list)
	}
}

func TestAZeroBudgetIsABudgetOfZero(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	member := f.tn.Developer.UserID
	if _, err := f.svc.SetMemberBudget(ctx, f.tn.Owner, member, 0, 0); err != nil {
		t.Fatal(err)
	}
	list, _ := f.svc.ListMemberBudgets(ctx, f.tn.Owner)
	if len(list) != 1 || !list[0].Exhausted {
		t.Fatalf("a zero budget exhausts the member at once: %+v", list)
	}
}

func TestOnlyAnOwnerManagesBudgetsAndOnlyTheOwnersAndMaintainersRead(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	member := f.tn.Developer.UserID
	for name, actor := range map[string]core.Actor{"maintainer": f.tn.Maintainer, "developer": f.tn.Developer, "reporter": f.tn.Reporter} {
		if _, err := f.svc.SetMemberBudget(ctx, actor, member, 10, 0); !kind(err, core.ErrForbidden) {
			t.Errorf("%s set: err = %v, want forbidden", name, err)
		}
		if err := f.svc.ClearMemberBudget(ctx, actor, member); !kind(err, core.ErrForbidden) {
			t.Errorf("%s clear: err = %v, want forbidden", name, err)
		}
	}
	if _, err := f.svc.ListMemberBudgets(ctx, f.tn.Maintainer); err != nil {
		t.Errorf("a maintainer reads the budgets: %v", err)
	}
	for name, actor := range map[string]core.Actor{"developer": f.tn.Developer, "reporter": f.tn.Reporter} {
		if _, err := f.svc.ListMemberBudgets(ctx, actor); !kind(err, core.ErrForbidden) {
			t.Errorf("%s list: err = %v, want forbidden", name, err)
		}
	}
	if got := f.s.Env.Count(`SELECT count(*) FROM usage_member_budgets`); got != 0 {
		t.Fatalf("a refused call stored %d rows", got)
	}
}

func TestABudgetNeedsAMemberOfTheAccount(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	other := f.s.NewTenant()
	for name, member := range map[string]string{"a member of another account": other.Owner.UserID, "not an id": "not-a-uuid", "empty": ""} {
		if _, err := f.svc.SetMemberBudget(ctx, f.tn.Owner, member, 10, 0); !kind(err, core.ErrInvalid) && !kind(err, core.ErrNotFound) {
			t.Errorf("%s: err = %v, want invalid or not found", name, err)
		}
	}
	if _, err := f.svc.SetMemberBudget(ctx, f.tn.Owner, f.tn.Developer.UserID, -1, 0); !kind(err, core.ErrInvalid) {
		t.Errorf("a negative budget: err = %v, want invalid", err)
	}
	if got := f.s.Env.Count(`SELECT count(*) FROM usage_member_budgets`); got != 0 {
		t.Fatalf("refused calls stored %d rows", got)
	}
}

func TestAnAccountCannotManageAnotherAccountsBudgets(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	other := f.s.NewTenant()
	forged := core.Actor{UserID: other.Owner.UserID, AccountID: f.tn.Account.ID}
	if _, err := f.svc.SetMemberBudget(f.s.Env.Ctx(), forged, f.tn.Developer.UserID, 10, 0); err == nil {
		t.Fatal("a user of another account set a budget")
	}
	if _, err := f.svc.ListMemberBudgets(f.s.Env.Ctx(), forged); err == nil {
		t.Fatal("a user of another account listed budgets")
	}
}

func TestABudgetChangeNamesTheVersionItRead(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	member := f.tn.Developer.UserID
	if _, err := f.svc.SetMemberBudget(ctx, f.tn.Owner, member, 10, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SetMemberBudget(ctx, f.tn.Owner, member, 20, 0); !kind(err, core.ErrConflict) {
		t.Fatalf("creating twice: err = %v, want conflict", err)
	}
	if _, err := f.svc.SetMemberBudget(ctx, f.tn.Owner, member, 20, 7); !kind(err, core.ErrConflict) {
		t.Fatalf("a stale version: err = %v, want conflict", err)
	}
	b, err := f.svc.SetMemberBudget(ctx, f.tn.Owner, member, 20, 1)
	if err != nil || b.Credits != 20 || b.Version != 2 {
		t.Fatalf("update = %+v, %v", b, err)
	}
}

func TestSixteenOwnersCreatingTheSameBudgetGiveOneWinner(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	member := f.tn.Developer.UserID
	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	for i := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := f.svc.SetMemberBudget(f.s.Env.Ctx(), f.tn.Owner, member, int64(10+i), 0); err == nil {
				mu.Lock()
				won++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if won != 1 {
		t.Fatalf("%d callers created the budget, want exactly one", won)
	}
}

func TestAWorkspaceForCustomersHasNoMemberBudgets(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	f.makeCustomersAudience(t)
	ctx := f.s.Env.Ctx()
	if _, err := f.svc.SetMemberBudget(ctx, f.tn.Owner, f.tn.Developer.UserID, 10, 0); !kind(err, core.ErrFailedPrecondition) {
		t.Fatalf("err = %v, want failed precondition", err)
	}
	if list, err := f.svc.ListMemberBudgets(ctx, f.tn.Owner); err != nil || len(list) != 0 {
		t.Fatalf("list = %+v, %v; a customers workspace lists none, without an error", list, err)
	}
}

func TestBudgetsAreRemovedWithTheMemberOrTheAccount(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	if _, err := f.svc.SetMemberBudget(ctx, f.tn.Owner, f.tn.Developer.UserID, 10, 0); err != nil {
		t.Fatal(err)
	}
	f.s.Env.Exec(`DELETE FROM accounts_memberships WHERE account_id = $1 AND user_id = $2`, f.tn.Account.ID, f.tn.Developer.UserID)
	list, err := f.svc.ListMemberBudgets(ctx, f.tn.Owner)
	if err != nil || len(list) != 0 {
		t.Fatalf("a budget of someone who left is listed: %+v, %v", list, err)
	}
}

func TestTheReportSaysWhoMayManageBudgets(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	for name, tc := range map[string]struct {
		actor core.Actor
		want  bool
	}{"owner": {f.tn.Owner, true}, "maintainer": {f.tn.Maintainer, false}} {
		r, err := f.svc.GetUsage(ctx, tc.actor)
		if err != nil || r.CanManageBudgets != tc.want {
			t.Errorf("%s: CanManageBudgets = %v, %v; want %v", name, r.CanManageBudgets, err, tc.want)
		}
	}
	f.makeCustomersAudience(t)
	if r, _ := f.svc.GetUsage(ctx, f.tn.Owner); r.CanManageBudgets {
		t.Error("a workspace for customers has no member budgets to manage")
	}
}
