//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package worker_test

import (
	"errors"
	"testing"

	"github.com/robotelos/robotelos/runtime/controlplane/usage"
)

// Allowances saved while the meter was down wait; a pass while it is still down tries one and stops (the second is not claimed),
// and the pass after the meter is back applies both.
func TestThePassAppliesWaitingAllowancesOneAtATimeAndStopsWhileTheMeterIsDown(t *testing.T) {
	f := newFixture(t)
	other := f.s.NewTenant()
	f.ready(t)
	admin := f.s.Env.NewAccount().Owner.ID
	svc, err := usage.NewService(f.s.Env.App, f.s.Env.Control, f.meter, func(id string) bool { return id == admin })
	if err != nil {
		t.Fatal(err)
	}
	ctx := f.s.Env.Ctx()
	f.meter.Down = true
	for credits, account := range map[int64]string{100: f.tn.Account.ID, 200: other.Account.ID} {
		if a, err := svc.SetAllowance(ctx, admin, account, credits, 0); err != nil || a.MeterState != usage.AllowanceWaiting {
			t.Fatalf("set = %+v, %v; want saved and waiting", a, err)
		}
	}
	f.s.Env.Exec(`UPDATE usage_allowances SET next_attempt_at = now(), attempts = 0`)
	if _, err := f.w.ApplyAllowances(ctx); !errors.Is(err, usage.ErrUnavailable) {
		t.Fatalf("pass with the meter down = %v, want the meter unavailable", err)
	}
	if n := f.s.Env.Count(`SELECT count(*) FROM usage_allowances WHERE attempts = 1 AND claim_token IS NULL`); n != 1 {
		t.Fatalf("%d rows were tried, want one: the pass stops at the first sign that the meter is down", n)
	}
	if n := f.s.Env.Count(`SELECT count(*) FROM usage_allowances WHERE attempts = 0 AND claim_token IS NULL`); n != 1 {
		t.Fatal("the second row was claimed or tried")
	}
	f.meter.Down = false
	f.s.Env.Exec(`UPDATE usage_allowances SET next_attempt_at = now()`)
	if err := f.w.Once(ctx); err != nil {
		t.Fatal(err)
	}
	for credits, account := range map[int64]string{100: f.tn.Account.ID, 200: other.Account.ID} {
		a, err := svc.GetAllowance(ctx, admin, account)
		if err != nil || a.MeterState != usage.AllowanceApplied {
			t.Fatalf("after the meter is back = %+v, %v; want applied", a, err)
		}
		v, err := f.meter.Value(ctx, usage.CustomerKey(account), usage.FeatureCredits)
		if err != nil || v.Granted != float64(credits) {
			t.Fatalf("granted = %v, %v; want %d", v.Granted, err, credits)
		}
	}
}

// A row refused by the plan is marked so by the pass and not tried again.
func TestThePassMarksAPlanRefusalAndDoesNotRetryIt(t *testing.T) {
	f := newFixture(t)
	f.ready(t)
	admin := f.s.Env.NewAccount().Owner.ID
	svc, err := usage.NewService(f.s.Env.App, f.s.Env.Control, f.meter, func(id string) bool { return id == admin })
	if err != nil {
		t.Fatal(err)
	}
	ctx := f.s.Env.Ctx()
	f.meter.Down = true
	if _, err := svc.SetAllowance(ctx, admin, f.tn.Account.ID, 100, 0); err != nil {
		t.Fatal(err)
	}
	f.meter.Down = false
	f.meter.ManageByPlan(usage.CustomerKey(f.tn.Account.ID), 1000)
	f.s.Env.Exec(`UPDATE usage_allowances SET next_attempt_at = now()`)
	for range 2 {
		if _, err := f.w.ApplyAllowances(ctx); err != nil {
			t.Fatal(err)
		}
	}
	a, err := svc.GetAllowance(ctx, admin, f.tn.Account.ID)
	if err != nil || a.MeterState != usage.AllowanceRefusedByPlan {
		t.Fatalf("allowance = %+v, %v; want refused by the plan", a, err)
	}
	if f.meter.Calls["CreateGrant"] != 1 {
		t.Fatalf("%d grant attempts, want one: a refused row is not retried", f.meter.Calls["CreateGrant"])
	}
}
