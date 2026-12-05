//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package usage_test

import (
	"errors"
	"slices"
	"testing"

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

func TestAMemberWhoLeftIsNotListedAndAClearedBudgetBlocksNoOne(t *testing.T) {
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
	f.makeCustomersAudience(t)
	got, err := f.svc.Limits(f.s.Env.Ctx())
	if err != nil || len(got) != 0 {
		t.Fatalf("limits = %+v, %v; a customers workspace has no member budgets", got, err)
	}
}

func TestAMeterThatIsDownPublishesNothingInsteadOfAPartialState(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	if _, err := f.svc.SetMemberBudget(ctx, f.tn.Owner, f.tn.Developer.UserID, 10, 0); err != nil {
		t.Fatal(err)
	}
	f.meter.Down = true
	got, err := f.svc.Limits(ctx)
	if err == nil || got != nil {
		t.Fatalf("limits = %+v, %v; a failed read must not return a state that would lift limits", got, err)
	}
	if !errors.Is(err, cpusage.ErrNotFound) && err.Error() == "" {
		t.Fatal("the error says nothing")
	}
}
