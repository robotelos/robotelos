//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/usage"
)

// The Usage API end to end: an owner reads, a developer is refused before the meter is asked, a platform administrator sets
// the allowance, the meter being down is UNAVAILABLE and not a stale figure.
func TestTheUsageAPIChecksThePermissionSetsTheAllowanceAndReportsAnOutage(t *testing.T) {
	s := stack.New(t)
	api := s.ServeAPI(t, "")
	tn := s.NewTenant()
	ctx := s.Env.Ctx()
	key := usage.CustomerKey(tn.Account.ID)
	if _, err := s.Meter.EnsureCustomer(ctx, key, key, []string{usage.SubjectKey(tn.Account.ID)}); err != nil {
		t.Fatal(err)
	}
	if err := s.Meter.EnsureEntitlement(ctx, key, usage.FeatureCredits); err != nil {
		t.Fatal(err)
	}
	s.Env.Exec(`INSERT INTO usage_customers (account_id, customer_key, state) VALUES ($1, $2, 'ready')`, tn.Account.ID, key)

	owner, developer, admin := dialAPI(t, api, tn.Owner.UserID), dialAPI(t, api, tn.Developer.UserID), dialAPI(t, api, api.AdminID)

	if _, err := developer.Usage.GetUsage(ctx, &controlplanev1.GetUsageRequest{AccountId: tn.Account.ID}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("a developer reading usage: %v, want permission denied", err)
	}
	if _, err := owner.UsageAdmin.SetUsageAllowance(ctx, &controlplanev1.SetUsageAllowanceRequest{AccountId: tn.Account.ID, Credits: 10}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("an owner setting its own allowance: %v, want permission denied", err)
	}
	a, err := admin.UsageAdmin.SetUsageAllowance(ctx, &controlplanev1.SetUsageAllowanceRequest{AccountId: tn.Account.ID, Credits: 2000})
	if err != nil || a.GetVersion() != 1 {
		t.Fatalf("set = %v, %v", a, err)
	}
	if _, err := admin.UsageAdmin.SetUsageAllowance(ctx, &controlplanev1.SetUsageAllowanceRequest{AccountId: tn.Account.ID, Credits: 3000}); status.Code(err) != codes.Aborted {
		t.Fatalf("a stale version: %v, want aborted", err)
	}
	r, err := owner.Usage.GetUsage(ctx, &controlplanev1.GetUsageRequest{AccountId: tn.Account.ID})
	if err != nil || r.GetUnlimited() || r.GetAllowanceCredits() != 2000 || r.GetBalanceCredits() != 2000 {
		t.Fatalf("report = %v, %v", r, err)
	}
	s.Meter.Down = true
	if _, err := owner.Usage.GetUsage(ctx, &controlplanev1.GetUsageRequest{AccountId: tn.Account.ID}); status.Code(err) != codes.Unavailable {
		t.Fatalf("meter down: %v, want unavailable", err)
	}
}

// Member budgets end to end: only an owner sets one, a maintainer reads, the stale version is ABORTED, a member of another account is
// refused, and the report carries the budget.
func TestTheMemberBudgetAPIIsOwnerManagedAndMaintainerReadable(t *testing.T) {
	s := stack.New(t)
	api := s.ServeAPI(t, "")
	tn := s.NewTenant()
	ctx := s.Env.Ctx()
	key := usage.CustomerKey(tn.Account.ID)
	if _, err := s.Meter.EnsureCustomer(ctx, key, key, []string{usage.SubjectKey(tn.Account.ID)}); err != nil {
		t.Fatal(err)
	}
	if err := s.Meter.EnsureEntitlement(ctx, key, usage.FeatureCredits); err != nil {
		t.Fatal(err)
	}
	s.Env.Exec(`INSERT INTO usage_customers (account_id, customer_key, state) VALUES ($1, $2, 'ready')`, tn.Account.ID, key)
	owner, maintainer, developer := dialAPI(t, api, tn.Owner.UserID), dialAPI(t, api, tn.Maintainer.UserID), dialAPI(t, api, tn.Developer.UserID)
	member := tn.Developer.UserID

	if _, err := maintainer.Usage.SetMemberBudget(ctx, &controlplanev1.SetMemberBudgetRequest{AccountId: tn.Account.ID, Member: member, Credits: 10}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("a maintainer setting a budget: %v, want permission denied", err)
	}
	b, err := owner.Usage.SetMemberBudget(ctx, &controlplanev1.SetMemberBudgetRequest{AccountId: tn.Account.ID, Member: member, Credits: 10})
	if err != nil || b.GetVersion() != 1 || b.GetCredits() != 10 {
		t.Fatalf("set = %v, %v", b, err)
	}
	if _, err := owner.Usage.SetMemberBudget(ctx, &controlplanev1.SetMemberBudgetRequest{AccountId: tn.Account.ID, Member: member, Credits: 20}); status.Code(err) != codes.Aborted {
		t.Fatalf("creating twice: %v, want aborted", err)
	}
	if _, err := owner.Usage.SetMemberBudget(ctx, &controlplanev1.SetMemberBudgetRequest{AccountId: tn.Account.ID, Member: tn.Account.ID, Credits: 20}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("a budget for a non-member: %v, want invalid argument", err)
	}
	if _, err := owner.Usage.SetMemberBudget(ctx, &controlplanev1.SetMemberBudgetRequest{AccountId: tn.Account.ID, Member: member, Credits: -1}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("a negative budget: %v, want invalid argument", err)
	}
	l, err := maintainer.Usage.ListMemberBudgets(ctx, &controlplanev1.ListMemberBudgetsRequest{AccountId: tn.Account.ID})
	if err != nil || len(l.GetBudgets()) != 1 {
		t.Fatalf("a maintainer lists: %v, %v", l, err)
	}
	if _, err := developer.Usage.ListMemberBudgets(ctx, &controlplanev1.ListMemberBudgetsRequest{AccountId: tn.Account.ID}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("a developer lists: %v, want permission denied", err)
	}
	r, err := owner.Usage.GetUsage(ctx, &controlplanev1.GetUsageRequest{AccountId: tn.Account.ID})
	if err != nil || len(r.GetMemberBudgets()) != 1 {
		t.Fatalf("the report carries the budget: %v, %v", r, err)
	}
	if _, err := maintainer.Usage.ClearMemberBudget(ctx, &controlplanev1.ClearMemberBudgetRequest{AccountId: tn.Account.ID, Member: member}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("a maintainer clearing: %v, want permission denied", err)
	}
	if _, err := owner.Usage.ClearMemberBudget(ctx, &controlplanev1.ClearMemberBudgetRequest{AccountId: tn.Account.ID, Member: member}); err != nil {
		t.Fatal(err)
	}
}
