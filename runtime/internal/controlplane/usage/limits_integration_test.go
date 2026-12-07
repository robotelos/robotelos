//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package usage_test

import (
	"context"
	"slices"
	"testing"

	"github.com/robotelos/robotelos/metering"
	"github.com/robotelos/robotelos/metering/meteringtest"
	"github.com/robotelos/robotelos/protocol/usage"
	cpusage "github.com/robotelos/robotelos/runtime/internal/controlplane/usage"
)

func limitOf(list []cpusage.AccountLimit, account string) (cpusage.AccountLimit, bool) {
	for _, l := range list {
		if l.AccountID == account {
			return l, true
		}
	}
	return cpusage.AccountLimit{}, false
}

func TestNoLimitsWhenNothingIsSuspendedOrOverBudget(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	got, err := f.svc.Limits(f.s.Env.Ctx())
	if err != nil || len(got) != 0 {
		t.Fatalf("limits = %+v, %v", got, err)
	}
}

func TestASuspendedAccountIsBlockedWithTheSuspendedReasonAndALiftedOneIsNot(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	if _, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, 100, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Suspend(ctx, f.admin, f.tn.Account.ID, true, "abuse"); err != nil {
		t.Fatal(err)
	}
	got, err := f.svc.Limits(ctx)
	l, ok := limitOf(got, f.tn.Account.ID)
	if err != nil || !ok || l.Reason != usage.ReasonSuspended {
		t.Fatalf("limits = %+v, %v", got, err)
	}
	if _, err := f.svc.Suspend(ctx, f.admin, f.tn.Account.ID, false, ""); err != nil {
		t.Fatal(err)
	}
	if got, _ = f.svc.Limits(ctx); len(got) != 0 {
		t.Fatalf("a lifted suspension still blocks: %+v", got)
	}
}

func TestAMemberAtTheBudgetIsBlockedAndOthersAreNot(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	over, within := f.tn.Developer.UserID, f.tn.Maintainer.UserID
	for member, credits := range map[string]int64{over: 50, within: 50} {
		if _, err := f.svc.SetMemberBudget(ctx, f.tn.Owner, member, credits, 0); err != nil {
			t.Fatal(err)
		}
	}
	f.spend(t, "e1", "live", over, 30)
	f.spend(t, "e2", "test_playground", over, 20) // test traffic counts: the budget is used up exactly
	f.spend(t, "e3", "live", within, 49)
	got, err := f.svc.Limits(ctx)
	l, ok := limitOf(got, f.tn.Account.ID)
	if err != nil || !ok || l.Reason != "" || !slices.Equal(l.BlockedMembers, []string{over}) {
		t.Fatalf("limits = %+v, %v; want only %s blocked", got, err, over)
	}
}

func TestABudgetOfZeroBlocksTheMemberBeforeAnyUse(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	if _, err := f.svc.SetMemberBudget(ctx, f.tn.Owner, f.tn.Developer.UserID, 0, 0); err != nil {
		t.Fatal(err)
	}
	got, _ := f.svc.Limits(ctx)
	if l, ok := limitOf(got, f.tn.Account.ID); !ok || !slices.Equal(l.BlockedMembers, []string{f.tn.Developer.UserID}) {
		t.Fatalf("limits = %+v", got)
	}
}

func TestAClearedBudgetBlocksNoOne(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	member := f.tn.Developer.UserID
	if _, err := f.svc.SetMemberBudget(ctx, f.tn.Owner, member, 0, 0); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.ClearMemberBudget(ctx, f.tn.Owner, member); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.svc.Limits(ctx); len(got) != 0 {
		t.Fatalf("a cleared budget blocks: %+v", got)
	}
}

func TestAnAccountWithBudgetsButNoCustomerYetBlocksNobody(t *testing.T) {
	f := newSvc(t)
	// No f.ready: the account's customer is not set up, so nothing was metered. A budget row exists (set by an owner earlier).
	f.s.Env.Exec(`INSERT INTO usage_member_budgets (account_id, member_id, credits) VALUES ($1, $2, 0)`, f.tn.Account.ID, f.tn.Developer.UserID)
	got, err := f.svc.Limits(f.s.Env.Ctx())
	if err != nil {
		t.Fatal(err)
	}
	// A budget of zero blocks by itself; the account has no meter figure to read, and zero credits are used: it is still blocked.
	if l, ok := limitOf(got, f.tn.Account.ID); !ok || len(l.BlockedMembers) != 1 {
		t.Fatalf("limits = %+v; a zero budget blocks without a meter", got)
	}
}

func TestACustomersWorkspaceHasNoMemberLimits(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	f.s.Env.Exec(`INSERT INTO usage_member_budgets (account_id, member_id, credits) VALUES ($1, $2, 0)`, f.tn.Account.ID, f.tn.Developer.UserID)
	f.makeCustomersKind(t)
	got, err := f.svc.Limits(f.s.Env.Ctx())
	if err != nil || len(got) != 0 {
		t.Fatalf("limits = %+v, %v; a customers workspace has no member budgets", got, err)
	}
}

// A meter that is down must neither lift a suspension nor unblock a member: the suspension is still computed, and the account whose
// members could not be checked says so, so that the publisher keeps what it published for it.
func TestAMeterThatIsDownStillReportsSuspensionsAndMarksTheAccountWhoseMembersAreUnknown(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	if _, err := f.svc.SetMemberBudget(ctx, f.tn.Owner, f.tn.Developer.UserID, 10, 0); err != nil {
		t.Fatal(err)
	}
	other := f.s.NewTenant()
	f.s.Env.Exec(`INSERT INTO usage_suspensions (account_id, reason) VALUES ($1, 'abuse')`, other.Account.ID)
	f.meter.Down = true
	got, err := f.svc.Limits(ctx)
	if err != nil {
		t.Fatalf("a meter that is down must not fail the whole state: %v", err)
	}
	if l, ok := limitOf(got, other.Account.ID); !ok || l.Reason != usage.ReasonSuspended || l.MembersUnknown {
		t.Fatalf("the suspension of the other account = %+v (found %v)", l, ok)
	}
	if l, ok := limitOf(got, f.tn.Account.ID); !ok || !l.MembersUnknown || len(l.BlockedMembers) != 0 {
		t.Fatalf("the account with budgets = %+v (found %v), want its members unknown", l, ok)
	}
}

// A plan takes the allowance over by clearing the allowance row; a suspension is not part of that row and stays in force, or an
// owner could lift an administrator's suspension by subscribing.
func TestASuspensionSurvivesTheAllowanceBeingCleared(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	if _, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, 100, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Suspend(ctx, f.admin, f.tn.Account.ID, true, "fraud"); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.ClearAllowance(ctx, f.tn.Account.ID); err != nil {
		t.Fatal(err)
	}
	got, err := f.svc.Limits(ctx)
	if l, ok := limitOf(got, f.tn.Account.ID); err != nil || !ok || l.Reason != usage.ReasonSuspended {
		t.Fatalf("limits = %+v, %v; the suspension must outlive the allowance", got, err)
	}
	r, err := f.svc.GetUsage(ctx, f.tn.Owner)
	if err != nil || !r.Suspended || r.SuspendedReason != "fraud" {
		t.Fatalf("report = %+v, %v; want suspended", r, err)
	}
	if a, err := f.svc.GetAllowance(ctx, f.admin, f.tn.Account.ID); err != nil || !a.Suspended || a.Version != 0 {
		t.Fatalf("the administrator sees %+v, %v", a, err)
	}
}

// A budget row outlives the membership (it is not deleted when someone leaves); it must not block anyone and must not be listed.
func TestAMemberWhoLeftTheAccountIsNotBlockedByTheBudgetTheyLeftBehind(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	member := f.tn.Developer.UserID
	if _, err := f.svc.SetMemberBudget(ctx, f.tn.Owner, member, 0, 0); err != nil {
		t.Fatal(err)
	}
	f.s.Env.Exec(`DELETE FROM accounts_memberships WHERE account_id = $1 AND user_id = $2`, f.tn.Account.ID, member)
	if got, err := f.svc.Limits(ctx); err != nil || len(got) != 0 {
		t.Fatalf("limits = %+v, %v; someone who left must not stay blocked", got, err)
	}
	if list, err := f.svc.ListMemberBudgets(ctx, f.tn.Owner); err != nil || len(list) != 0 {
		t.Fatalf("budgets = %+v, %v; someone who left is not listed", list, err)
	}
}

// A meter that hangs must not be asked once per account: after the first failure the others are marked unknown without a call.
func TestAFailingMeterIsAskedOnceAndNotOncePerAccount(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	if _, err := f.svc.SetMemberBudget(ctx, f.tn.Owner, f.tn.Developer.UserID, 10, 0); err != nil {
		t.Fatal(err)
	}
	other := f.s.NewTenant()
	f.s.Env.Exec(`INSERT INTO usage_customers (account_id, customer_key, state) VALUES ($1, $2, 'ready')`, other.Account.ID, cpusage.CustomerKey(other.Account.ID))
	f.s.Env.Exec(`INSERT INTO usage_member_budgets (account_id, member_id, credits) VALUES ($1, $2, 10)`, other.Account.ID, other.Developer.UserID)
	f.meter.Down = true
	before := f.meter.Calls["Value"]
	got, err := f.svc.Limits(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if calls := f.meter.Calls["Value"] - before; calls != 1 {
		t.Fatalf("the meter was asked %d times, want once", calls)
	}
	for _, id := range []string{f.tn.Account.ID, other.Account.ID} {
		if l, ok := limitOf(got, id); !ok || !l.MembersUnknown {
			t.Fatalf("account %s = %+v (found %v), want its members unknown", id, l, ok)
		}
	}
}

// A subscription that ended takes the entitlement with it. The budgets of its members must keep working: the entitlement is made
// again and the member who used up the budget is blocked, not let through.
func TestAMemberBudgetStillBlocksAfterTheEntitlementWasDropped(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	over := f.tn.Developer.UserID
	if _, err := f.svc.SetMemberBudget(ctx, f.tn.Owner, over, 10, 0); err != nil {
		t.Fatal(err)
	}
	f.spend(t, "e1", "live", over, 20)
	f.meter.DropEntitlement(cpusage.CustomerKey(f.tn.Account.ID))
	got, err := f.svc.Limits(ctx)
	if l, ok := limitOf(got, f.tn.Account.ID); err != nil || !ok || !slices.Equal(l.BlockedMembers, []string{over}) {
		t.Fatalf("limits = %+v, %v; the member must stay blocked", got, err)
	}
	f.meter.DropEntitlement(cpusage.CustomerKey(f.tn.Account.ID))
	if _, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, 50, 0); err != nil {
		t.Fatalf("an allowance can be set after the entitlement was dropped: %v", err)
	}
}

// noEntitlementMeter is a meter whose account has no credit entitlement that the platform could make: a plan manages it and it is not there.
type noEntitlementMeter struct{ *meteringtest.Meter }

func (noEntitlementMeter) Value(context.Context, string, string) (metering.Value, error) {
	return metering.Value{}, metering.ErrNotFound
}

func (noEntitlementMeter) EnsureEntitlement(context.Context, string, string) error {
	return metering.ErrManagedByPlan
}

// A member budget needs no entitlement: without one, the budget counts the calendar month in UTC (issue 19).
func TestAMemberBudgetBlocksOnAnAccountWithoutAnEntitlementOverTheCalendarMonth(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	svc, err := cpusage.NewService(f.s.Env.App, f.s.Env.Control, noEntitlementMeter{f.meter}, func(id string) bool { return id == f.admin })
	if err != nil {
		t.Fatal(err)
	}
	over, under := f.tn.Developer.UserID, f.tn.Owner.UserID
	for member, budget := range map[string]int64{over: 100, under: 1000} {
		f.s.Env.Exec(`INSERT INTO usage_member_budgets (account_id, member_id, credits) VALUES ($1, $2, $3)`, f.tn.Account.ID, member, budget)
	}
	f.spend(t, "e1", "live", over, 150)
	f.spend(t, "e2", "live", under, 150)
	got, err := svc.Limits(ctx)
	if l, ok := limitOf(got, f.tn.Account.ID); err != nil || !ok || !slices.Equal(l.BlockedMembers, []string{over}) {
		t.Fatalf("limits = %+v, %v; only the member over the budget is blocked", got, err)
	}
	if l, _ := limitOf(got, f.tn.Account.ID); l.MembersUnknown {
		t.Fatal("the members are known: the meter answered")
	}
}
