//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package usage_test

import (
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/metering/meteringtest"
	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/platformtest/stack"
	"github.com/robotelos/robotelos/runtime/controlplane/usage"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

type svcFixture struct {
	s     *stack.Stack
	tn    stack.Tenant
	meter *meteringtest.Meter
	svc   *usage.Service
	admin string
}

func newSvc(t *testing.T) *svcFixture {
	t.Helper()
	s := stack.New(t)
	tn := s.NewTenant()
	admin := s.Env.NewAccount().Owner.ID
	m := meteringtest.NewMeter()
	svc, err := usage.NewService(s.Env.App, s.Env.Control, m, func(id string) bool { return id == admin })
	if err != nil {
		t.Fatal(err)
	}
	return &svcFixture{s: s, tn: tn, meter: m, svc: svc, admin: admin}
}

// ready sets up the account's customer in the meter and the control database, as the usage role does.
func (f *svcFixture) ready(t *testing.T) {
	t.Helper()
	ctx := f.s.Env.Ctx()
	key := usage.CustomerKey(f.tn.Account.ID)
	if _, err := f.meter.EnsureCustomer(ctx, key, key, []string{usage.SubjectKey(f.tn.Account.ID)}); err != nil {
		t.Fatal(err)
	}
	if err := f.meter.EnsureEntitlement(ctx, key, usage.FeatureCredits); err != nil {
		t.Fatal(err)
	}
	f.s.Env.Exec(`INSERT INTO usage_customers (account_id, customer_key, state) VALUES ($1, $2, 'ready')`, f.tn.Account.ID, key)
}

func kind(err error, target error) bool { return errors.Is(err, target) }

func TestOnlyOwnersAndMaintainersReadUsage(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	for name, actor := range map[string]core.Actor{"owner": f.tn.Owner, "maintainer": f.tn.Maintainer} {
		if _, err := f.svc.GetUsage(ctx, actor); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, actor := range map[string]core.Actor{"developer": f.tn.Developer, "reporter": f.tn.Reporter} {
		before := f.meter.Calls["Value"]
		if _, err := f.svc.GetUsage(ctx, actor); !kind(err, core.ErrForbidden) {
			t.Errorf("%s: err = %v, want forbidden", name, err)
		}
		if f.meter.Calls["Value"] != before {
			t.Errorf("%s: the meter was asked before the permission was checked", name)
		}
	}
}

func TestAnAccountCannotReadAnotherAccountsUsage(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	other := f.s.NewTenant()
	// The caller is an owner of its own account and names the other account: the actor's membership of that account is checked.
	forged := core.Actor{UserID: other.Owner.UserID, AccountID: f.tn.Account.ID}
	if _, err := f.svc.GetUsage(f.s.Env.Ctx(), forged); err == nil {
		t.Fatal("a user read the usage of an account it is not a member of")
	}
}

func TestAnAccountWithoutAnAllowanceIsUnlimitedAndShowsItsUsage(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	r, err := f.svc.GetUsage(ctx, f.tn.Owner)
	if err != nil || !r.Unlimited || r.Provisioning {
		t.Fatalf("report = %+v, %v; want unlimited and provisioned", r, err)
	}
}

func TestAnAccountWithoutACustomerIsProvisioningNotAnError(t *testing.T) {
	f := newSvc(t)
	r, err := f.svc.GetUsage(f.s.Env.Ctx(), f.tn.Owner)
	if err != nil || !r.Provisioning {
		t.Fatalf("report = %+v, %v; want provisioning", r, err)
	}
}

func TestAMeterThatIsDownIsAnErrorNotAStaleFigure(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	f.meter.Down = true
	if _, err := f.svc.GetUsage(f.s.Env.Ctx(), f.tn.Owner); !errors.Is(err, usage.ErrUnavailable) {
		t.Fatalf("err = %v, want the meter to be unavailable", err)
	}
}

func TestSettingAnAllowanceGrantsCreditsAndTheReportShowsThem(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	a, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, 1000, 0)
	if err != nil || a.Version != 1 || a.Credits != 1000 {
		t.Fatalf("set = %+v, %v", a, err)
	}
	a, err = f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, 1500, 1) // an increase grants the difference
	if err != nil || a.Version != 2 {
		t.Fatalf("increase = %+v, %v", a, err)
	}
	r, _ := f.svc.GetUsage(ctx, f.tn.Owner)
	if r.Unlimited || r.Allowance != 1500 || r.Balance != 1500 {
		t.Fatalf("report = %+v, want 1500 allowed and 1500 left (1000 + 500 granted)", r)
	}
}

func TestAnAllowanceChangeNeedsAnAdministratorTheRightVersionAndAndALowerAmountReplacesTheGrants(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	if _, err := f.svc.SetAllowance(ctx, f.tn.Owner.UserID, f.tn.Account.ID, 10, 0); !kind(err, core.ErrForbidden) {
		t.Fatalf("an account owner set its own allowance: %v", err)
	}
	if _, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, 100, 3); !kind(err, core.ErrConflict) {
		t.Fatalf("a wrong version gave %v, want conflict", err)
	}
	if _, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, 100, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, 100, 0); !kind(err, core.ErrConflict) {
		t.Fatalf("a second create gave %v, want conflict", err)
	}
	if _, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, 50, 1); err != nil {
		t.Fatalf("lowering gave %v, want it accepted", err)
	}
	if _, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, -1, 1); !kind(err, core.ErrInvalid) {
		t.Fatalf("negative gave %v", err)
	}
}

// A meter that is down no longer undoes the save (robotelos/robotelos#764): the row stands and waits; nothing is granted yet.
func TestAMeterThatIsDownKeepsTheSaveAndGrantsNothingYet(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	f.meter.Down = true
	a, err := f.svc.SetAllowance(f.s.Env.Ctx(), f.admin, f.tn.Account.ID, 100, 0)
	if err != nil || a.MeterState != usage.AllowanceWaiting {
		t.Fatalf("set = %+v, %v; want saved and waiting", a, err)
	}
	if n := f.s.Env.Count(`SELECT count(*) FROM usage_allowances WHERE applied_seq < apply_seq`); n != 1 {
		t.Fatalf("%d waiting rows, want the saved one", n)
	}
}

func TestAnAllowanceWaitsForTheCustomer(t *testing.T) {
	f := newSvc(t)
	if _, err := f.svc.SetAllowance(f.s.Env.Ctx(), f.admin, f.tn.Account.ID, 100, 0); !kind(err, core.ErrFailedPrecondition) {
		t.Fatalf("err = %v, want failed precondition", err)
	}
}

func TestSuspensionIsItsOwnStateWithAReason(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	if a, err := f.svc.Suspend(ctx, f.admin, f.tn.Account.ID, true, "abuse"); err != nil || !a.Suspended {
		t.Fatalf("an account without an allowance can be suspended: %+v, %v", a, err)
	}
	if a, err := f.svc.Suspend(ctx, f.admin, f.tn.Account.ID, false, ""); err != nil || a.Suspended {
		t.Fatalf("and the suspension can be lifted again: %+v, %v", a, err)
	}
	if _, err := f.svc.Suspend(ctx, f.admin, uuid.NewString(), true, "abuse"); !kind(err, core.ErrNotFound) {
		t.Fatalf("an account the usage service does not know gave %v", err)
	}
	if _, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, 100, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Suspend(ctx, f.admin, f.tn.Account.ID, true, ""); !kind(err, core.ErrInvalid) {
		t.Fatalf("a suspension without a reason gave %v", err)
	}
	if _, err := f.svc.Suspend(ctx, f.admin, f.tn.Account.ID, true, "abuse"); err != nil {
		t.Fatal(err)
	}
	r, _ := f.svc.GetUsage(ctx, f.tn.Owner)
	if !r.Suspended || r.SuspendedReason != "abuse" {
		t.Fatalf("report = %+v, want suspended with the reason", r)
	}
	if _, err := f.svc.Suspend(ctx, f.admin, f.tn.Account.ID, false, "ignored"); err != nil {
		t.Fatal(err)
	}
	if r, _ = f.svc.GetUsage(ctx, f.tn.Owner); r.Suspended || r.SuspendedReason != "" {
		t.Fatalf("report = %+v, want the suspension lifted", r)
	}
}

func TestTheReportBreaksUsageDownByClassAndMemberAndNamesTheRenewal(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	ev := func(id, class, member string, credits int64) usage.Event {
		return usage.Event{ID: id, Subject: usage.SubjectKey(f.tn.Account.ID), Time: time.Now().UTC(), Data: map[string]any{"credits": credits, "traffic_class": class, "member": member}}
	}
	if err := f.meter.Ingest(ctx, []usage.Event{ev("a", "live", "u1", 10), ev("b", "live", "u1", 5), ev("c", "evaluation", "", 40)}); err != nil {
		t.Fatal(err)
	}
	r, err := f.svc.GetUsage(ctx, f.tn.Owner)
	if err != nil || r.Used != 55 {
		t.Fatalf("report = %+v, %v", r, err)
	}
	want := []usage.BreakdownRow{{TrafficClass: "evaluation", Credits: 40}, {TrafficClass: "live", Member: "u1", Credits: 15}}
	if len(r.Breakdown) != 2 || r.Breakdown[0] != want[0] || r.Breakdown[1] != want[1] {
		t.Fatalf("breakdown = %+v, want %+v (largest first)", r.Breakdown, want)
	}
	if r.PeriodEnd.IsZero() {
		t.Fatal("the report names no renewal")
	}
}

// The report also splits the period's credits by the environment and by the fleet the calls ran in, largest first; an event
// without an environment (one from before it was reported) counts as unknown.
func TestTheReportSplitsUsageByEnvironmentAndFleet(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	ev := func(id, env, fl string, credits int64) usage.Event {
		return usage.Event{ID: id, Subject: usage.SubjectKey(f.tn.Account.ID), Time: time.Now().UTC(), Data: map[string]any{"credits": credits, "traffic_class": "live", "environment": env, "fleet": fl}}
	}
	if err := f.meter.Ingest(ctx, []usage.Event{ev("a", "prod", "prod-eu", 30), ev("b", "dev", "np-1", 5), ev("c", "stg", "np-1", 7), ev("d", "", "np-1", 2), ev("e", "prod", "prod-eu", 20)}); err != nil {
		t.Fatal(err)
	}
	r, err := f.svc.GetUsage(ctx, f.tn.Owner)
	if err != nil {
		t.Fatal(err)
	}
	wantEnv := []usage.SplitRow{{Name: "prod", Credits: 50}, {Name: "stg", Credits: 7}, {Name: "dev", Credits: 5}, {Name: "unknown", Credits: 2}}
	wantFleet := []usage.SplitRow{{Name: "prod-eu", Credits: 50}, {Name: "np-1", Credits: 14}}
	if !slices.Equal(r.ByEnvironment, wantEnv) || !slices.Equal(r.ByFleet, wantFleet) {
		t.Fatalf("by environment %+v and by fleet %+v, want %+v and %+v", r.ByEnvironment, r.ByFleet, wantEnv, wantFleet)
	}
}

// The report names the voice minutes of the period; a voice call is not credits and changes none of the credit figures.
func TestTheReportCountsTheVoiceMinutesOfThePeriodApartFromTheCredits(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	subject := usage.SubjectKey(f.tn.Account.ID)
	if err := f.meter.Ingest(ctx, []usage.Event{
		{ID: "call/1", Type: usage.EventTypeVoice, Subject: subject, Time: time.Now().UTC(), Data: map[string]any{"minutes": 2.5, "seconds": int64(150)}},
		{ID: "call/2", Type: usage.EventTypeVoice, Subject: subject, Time: time.Now().UTC(), Data: map[string]any{"minutes": 0.5, "seconds": int64(30)}},
		{ID: "t/1", Subject: subject, Time: time.Now().UTC(), Data: map[string]any{"credits": int64(9), "traffic_class": "live"}},
	}); err != nil {
		t.Fatal(err)
	}
	r, err := f.svc.GetUsage(ctx, f.tn.Owner)
	if err != nil || r.VoiceMinutes != 3 || r.Used != 9 {
		t.Fatalf("report = %+v, %v; want 3 voice minutes and 9 credits", r, err)
	}
}

// A decrease keeps what the period has used: the balance is the new amount less the usage.
func TestALowerAllowanceKeepsTheUsageAndReplacesTheGrants(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	if _, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, 1000, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, 1500, 1); err != nil { // two grants: 1000 and 500
		t.Fatal(err)
	}
	if err := f.meter.Ingest(ctx, []usage.Event{{ID: "a", Subject: usage.SubjectKey(f.tn.Account.ID), Time: time.Now().UTC(), Data: map[string]any{"credits": int64(100)}}}); err != nil {
		t.Fatal(err)
	}
	a, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, 400, 2)
	if err != nil || a.Credits != 400 || a.Version != 3 {
		t.Fatalf("lower = %+v, %v", a, err)
	}
	r, _ := f.svc.GetUsage(ctx, f.tn.Owner)
	if r.Allowance != 400 || r.Used != 100 || r.Balance != 300 {
		t.Fatalf("report = %+v, want 400 allowed, 100 used and 300 left", r)
	}
	if _, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, 0, 3); err != nil { // to zero: every grant ends
		t.Fatal(err)
	}
	r, _ = f.svc.GetUsage(ctx, f.tn.Owner)
	if r.Unlimited || r.Allowance != 0 || r.Balance != 0 {
		t.Fatalf("an allowance of zero reads %+v", r)
	}
}

// When the meter created the grant and the answer was lost, the save stands and waits; the next attempt finds the grant and issues
// no second one.
func TestARetryAfterALostAnswerIssuesNoSecondGrant(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	f.meter.LoseGrantAnswer = true
	a, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, 1000, 0)
	if err != nil || a.Version != 1 || a.MeterState != usage.AllowanceWaiting {
		t.Fatalf("a lost answer = %+v, %v; want saved and waiting", a, err)
	}
	f.due()
	f.drain(t)
	if got := f.state(t); got != usage.AllowanceApplied {
		t.Fatalf("state = %q, want applied", got)
	}
	r, _ := f.svc.GetUsage(ctx, f.tn.Owner)
	if r.Balance != 1000 || f.meter.Calls["CreateGrant"] != 1 {
		t.Fatalf("balance = %v after %d grants, want 1000 from one grant", r.Balance, f.meter.Calls["CreateGrant"])
	}
}

func TestAnAccountOnAPlanCannotHaveItsAllowanceSet(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	f.meter.ManageByPlan(usage.CustomerKey(f.tn.Account.ID), 1000)
	_, err := f.svc.SetAllowance(f.s.Env.Ctx(), f.admin, f.tn.Account.ID, 500, 0)
	if !kind(err, core.ErrFailedPrecondition) {
		t.Fatalf("SetAllowance on a plan = %v, want failed precondition", err)
	}
	if _, err := f.svc.GetAllowance(f.s.Env.Ctx(), f.admin, f.tn.Account.ID); !kind(err, core.ErrNotFound) {
		t.Fatalf("the refused change left an allowance row: %v", err)
	}
	// The same amount as the plan's must not slip through: the plan's grant is not ours to add up.
	if _, err := f.svc.SetAllowance(f.s.Env.Ctx(), f.admin, f.tn.Account.ID, 1000, 0); !kind(err, core.ErrFailedPrecondition) {
		t.Fatalf("SetAllowance equal to the plan's credits = %v, want failed precondition", err)
	}
	if _, err := f.svc.GetAllowance(f.s.Env.Ctx(), f.admin, f.tn.Account.ID); !kind(err, core.ErrNotFound) {
		t.Fatalf("the refused change left an allowance row: %v", err)
	}
}

func TestThePlansCreditsAreTheAllowanceOfAnAccountWithoutAnAllowanceRow(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	f.meter.ManageByPlan(usage.CustomerKey(f.tn.Account.ID), 1000)
	r, err := f.svc.GetUsage(f.s.Env.Ctx(), f.tn.Owner)
	if err != nil {
		t.Fatal(err)
	}
	if r.Unlimited || r.Allowance != 1000 || r.Balance != 1000 {
		t.Fatalf("report = %+v, want an allowance of 1000 from the plan", r)
	}
}

func TestAnAccountWhoseEntitlementIsGoneIsShownAsUnlimitedNotAsAnError(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	f.meter.DropEntitlement(usage.CustomerKey(f.tn.Account.ID))
	r, err := f.svc.GetUsage(f.s.Env.Ctx(), f.tn.Owner)
	if err != nil {
		t.Fatalf("GetUsage = %v, want a report", err)
	}
	if !r.Unlimited || r.Used != 0 {
		t.Fatalf("report = %+v, want unlimited with no figures", r)
	}
}

func TestClearAllowanceRemovesTheRowAndIsIdempotent(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	if _, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, 700, 0); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := f.svc.ClearAllowance(ctx, f.tn.Account.ID); err != nil {
			t.Fatalf("ClearAllowance pass %d: %v", i+1, err)
		}
	}
	if _, err := f.svc.GetAllowance(ctx, f.admin, f.tn.Account.ID); !kind(err, core.ErrNotFound) {
		t.Fatalf("the allowance row is still there: %v", err)
	}
	if err := f.svc.ClearAllowance(ctx, "not-a-uuid"); !kind(err, core.ErrInvalid) {
		t.Fatalf("ClearAllowance(invalid) = %v", err)
	}
}

func TestReapplyAllowanceIssuesTheCreditsAgainAfterTheEntitlementWasRecreated(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	key := usage.CustomerKey(f.tn.Account.ID)
	if _, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, 700, 0); err != nil {
		t.Fatal(err)
	}
	// A failed subscription released the entitlement with its grants and created a bare one.
	f.meter.DropEntitlement(key)
	if err := f.meter.EnsureEntitlement(ctx, key, usage.FeatureCredits); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ { // repeating it issues no second grant
		if err := f.svc.ReapplyAllowance(ctx, f.tn.Account.ID); err != nil {
			t.Fatalf("pass %d: %v", i+1, err)
		}
	}
	if v, _ := f.meter.Value(ctx, key, usage.FeatureCredits); v.Granted != 700 {
		t.Fatalf("granted = %v, want 700 exactly once", v.Granted)
	}
}

func TestReapplyAllowanceWithoutAnAllowanceDoesNothing(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	if err := f.svc.ReapplyAllowance(f.s.Env.Ctx(), f.tn.Account.ID); err != nil {
		t.Fatal(err)
	}
	if f.meter.Calls["CreateGrant"] != 0 {
		t.Fatal("a grant was issued for an account without an allowance")
	}
	if err := f.svc.ReapplyAllowance(f.s.Env.Ctx(), "bad"); !kind(err, core.ErrInvalid) {
		t.Fatalf("invalid id = %v", err)
	}
}

// A call whose answer was lost leaves its grant in the meter and no row in the database. The retry with another amount must bring
// the grants to that amount, not add it on top of the orphan.
func TestARetryWithAnotherAmountAfterALostAnswerLeavesTheMeterAtThatAmount(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	if _, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, 100, 0); err != nil {
		t.Fatal(err)
	}
	f.s.Env.Exec(`DELETE FROM usage_allowances WHERE account_id = $1`, f.tn.Account.ID) // the commit that was lost
	if _, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, 150, 0); err != nil {
		t.Fatal(err)
	}
	grants, err := f.meter.ListGrants(ctx, usage.CustomerKey(f.tn.Account.ID), usage.FeatureCredits)
	if err != nil {
		t.Fatal(err)
	}
	var live float64
	for _, g := range grants {
		if !g.Voided {
			live += g.Amount
		}
	}
	if live != 150 {
		t.Fatalf("the meter holds %v credits, want 150", live)
	}
	if _, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, 150, 1); err != nil { // a repeat adds nothing
		t.Fatal(err)
	}
}

// The history of suspensions survives the lift, and an account that was just created (no customer in the meter yet) can be suspended.
func TestEverySuspensionAndLiftIsLoggedWithItsActor(t *testing.T) {
	f := newSvc(t) // no f.ready: the account has no customer in the meter yet
	ctx := f.s.Env.Ctx()
	if _, err := f.svc.Suspend(ctx, f.admin, f.tn.Account.ID, true, "abuse"); err != nil {
		t.Fatalf("an account without a customer can be suspended: %v", err)
	}
	if _, err := f.svc.Suspend(ctx, f.admin, f.tn.Account.ID, false, "ignored"); err != nil {
		t.Fatal(err)
	}
	if n := f.s.Env.Count(`SELECT count(*) FROM usage_suspension_log WHERE account_id = $1`, f.tn.Account.ID); n != 2 {
		t.Fatalf("the log has %d rows, want the suspension and the lift", n)
	}
	if n := f.s.Env.Count(`SELECT count(*) FROM usage_suspension_log WHERE account_id = $1 AND suspended AND reason = 'abuse' AND actor = $2::uuid`, f.tn.Account.ID, f.admin); n != 1 {
		t.Fatalf("the suspension is not logged with its reason and actor")
	}
	if n := f.s.Env.Count(`SELECT count(*) FROM usage_suspension_log WHERE account_id = $1 AND NOT suspended AND reason = '' AND actor = $2::uuid`, f.tn.Account.ID, f.admin); n != 1 {
		t.Fatalf("the lift is not logged without a reason and with its actor")
	}
}
