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
