// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package billing_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/metering"
	"github.com/robotelos/robotelos/metering/meteringtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/billing"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

const (
	acct  = "11111111-1111-1111-1111-111111111111"
	owner = "u-owner"
)

type rig struct {
	svc     *billing.Subscriptions
	plans   *meteringtest.Catalog
	subs    *meteringtest.Subscriptions
	ensured []string
}

// authorize lets owner manage and read, "u-reader" read only, and everybody else nothing.
func authorize(_ context.Context, a core.Actor, perm core.Permission) error {
	switch {
	case a.UserID == owner:
		return nil
	case a.UserID == "u-reader" && perm == core.PermBillingRead:
		return nil
	}
	return core.Errorf(core.ErrForbidden, "no permission %s", perm)
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{plans: meteringtest.NewCatalog(), subs: meteringtest.NewSubscriptions()}
	svc, err := billing.NewSubscriptions(billing.SubscriptionsConfig{
		Plans: r.plans, Store: r.subs, Authorize: authorize,
		EnsureCustomer: func(_ context.Context, id string) error { r.ensured = append(r.ensured, id); return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	r.svc = svc
	return r
}

func (r *rig) publish(t *testing.T, p billing.Plan) billing.Plan {
	t.Helper()
	ctx := context.Background()
	cat, err := billing.NewService(r.plans, func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cat.CreatePlan(ctx, "a", p); err != nil {
		t.Fatal(err)
	}
	out, err := cat.PublishPlan(ctx, "a", p.Key, 1)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func actor(user string) core.Actor { return core.Actor{UserID: user, AccountID: acct} }

func free() billing.Plan {
	return billing.Plan{Key: "free", Name: "Free", Currency: "EUR", BaseFee: "0", IncludedCredits: 1000}
}

func team() billing.Plan {
	return billing.Plan{Key: "team", Name: "Team", Currency: "EUR", BaseFee: "49.90", IncludedCredits: 100000, CreditPrice: "0.0002"}
}

func TestConfigNeedsEveryDependency(t *testing.T) {
	ok := billing.SubscriptionsConfig{Plans: meteringtest.NewCatalog(), Store: meteringtest.NewSubscriptions(), Authorize: authorize, EnsureCustomer: func(context.Context, string) error { return nil }}
	if _, err := billing.NewSubscriptions(ok); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*billing.SubscriptionsConfig){
		"plans": func(c *billing.SubscriptionsConfig) { c.Plans = nil }, "store": func(c *billing.SubscriptionsConfig) { c.Store = nil },
		"authorize": func(c *billing.SubscriptionsConfig) { c.Authorize = nil }, "customer": func(c *billing.SubscriptionsConfig) { c.EnsureCustomer = nil },
	} {
		c := ok
		mutate(&c)
		if _, err := billing.NewSubscriptions(c); err == nil {
			t.Errorf("a config without %s was accepted", name)
		}
	}
}

func TestThePageNeedsTheReadPermissionAndListsOnlyActivePlans(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.publish(t, free())
	// A draft and an archived plan are not offered.
	cat, _ := billing.NewService(r.plans, func(string) bool { return true })
	if _, err := cat.CreatePlan(ctx, "a", billing.Plan{Key: "draft", Name: "D", Currency: "EUR"}); err != nil {
		t.Fatal(err)
	}
	r.publish(t, team())
	if _, err := cat.ArchivePlan(ctx, "a", "team", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Page(ctx, actor("u-nobody")); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("page by a stranger = %v, want forbidden", err)
	}
	page, err := r.svc.Page(ctx, actor("u-reader"))
	if err != nil {
		t.Fatal(err)
	}
	if page.Current != nil || len(page.Options) != 1 || page.Options[0].Plan.Key != "free" {
		t.Fatalf("page = %+v, want no subscription and only the free plan", page)
	}
	if page.CanManage {
		t.Fatal("a reader must not be offered the change")
	}
	own, _ := r.svc.Page(ctx, actor(owner))
	if !own.CanManage {
		t.Fatal("the owner may change the plan")
	}
}

func TestSubscribeCreatesTheCustomerReleasesTheStandaloneAllowanceAndSubscribes(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.publish(t, free())
	r.subs.SetStandalone(acct, true)
	sub, err := r.svc.Subscribe(ctx, actor(owner), "free", 1)
	if err != nil {
		t.Fatal(err)
	}
	if sub.PlanKey != "free" || sub.PlanVersion != 1 || sub.Status != "active" {
		t.Fatalf("subscription = %+v", sub)
	}
	if len(r.ensured) != 1 || r.ensured[0] != acct {
		t.Fatalf("customer ensured = %v", r.ensured)
	}
	if r.subs.Standalone(acct) {
		t.Fatal("the standalone entitlement must be released so that the plan can manage it")
	}
}

func TestSubscribeIsRefusedWithoutThePermissionAndWithoutTouchingAnything(t *testing.T) {
	r := newRig(t)
	r.publish(t, free())
	if _, err := r.svc.Subscribe(context.Background(), actor("u-reader"), "free", 1); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("reader subscribes = %v, want forbidden", err)
	}
	if r.subs.Calls() != 0 || len(r.ensured) != 0 {
		t.Fatal("a refused request reached the meter")
	}
}

func TestSubscribeEdgeCases(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name    string
		prepare func(*testing.T, *rig)
		plan    string
		version int
		want    error
	}{
		{"unknown plan", nil, "ghost", 1, core.ErrNotFound},
		{"version zero", nil, "free", 0, core.ErrInvalid},
		{"negative version", nil, "free", -1, core.ErrInvalid},
		{"bad key", nil, "Free!", 1, core.ErrInvalid},
		{"draft is not offered", func(t *testing.T, r *rig) {
			t.Helper()
			cat, _ := billing.NewService(r.plans, func(string) bool { return true })
			if _, err := cat.CreatePlan(ctx, "a", billing.Plan{Key: "d", Name: "D", Currency: "EUR"}); err != nil {
				t.Fatal(err)
			}
		}, "d", 1, core.ErrFailedPrecondition},
		{"archived is not offered", func(t *testing.T, r *rig) {
			t.Helper()
			r.publish(t, team())
			cat, _ := billing.NewService(r.plans, func(string) bool { return true })
			if _, err := cat.ArchivePlan(ctx, "a", "team", 1); err != nil {
				t.Fatal(err)
			}
		}, "team", 1, core.ErrFailedPrecondition},
		{"already subscribed", func(t *testing.T, r *rig) {
			t.Helper()
			r.publish(t, free())
			if _, err := r.svc.Subscribe(ctx, actor(owner), "free", 1); err != nil {
				t.Fatal(err)
			}
		}, "free", 1, core.ErrFailedPrecondition},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			if c.prepare != nil {
				c.prepare(t, r)
			} else {
				r.publish(t, free())
			}
			if _, err := r.svc.Subscribe(ctx, actor(owner), c.plan, c.version); !errors.Is(err, c.want) {
				t.Fatalf("Subscribe(%q, %d) = %v, want %v", c.plan, c.version, err, c.want)
			}
		})
	}
}

func TestAFailedSubscribeRestoresTheStandaloneAllowance(t *testing.T) {
	r := newRig(t)
	r.publish(t, free())
	r.subs.SetStandalone(acct, true)
	r.subs.FailSubscribe(metering.ErrRejected)
	_, err := r.svc.Subscribe(context.Background(), actor(owner), "free", 1)
	if !errors.Is(err, metering.ErrRejected) {
		t.Fatalf("Subscribe = %v, want the refusal", err)
	}
	if !r.subs.Standalone(acct) {
		t.Fatal("the account lost its allowance although the subscription failed")
	}
	if _, ok, _ := r.subs.Current(context.Background(), "acct:"+acct); ok {
		t.Fatal("a subscription exists after a failure")
	}
}

func TestSubscribeWithoutAStandaloneAllowanceDoesNotRestoreOneOnFailure(t *testing.T) {
	r := newRig(t)
	r.publish(t, free())
	r.subs.FailSubscribe(billing.ErrUnavailable)
	if _, err := r.svc.Subscribe(context.Background(), actor(owner), "free", 1); err == nil {
		t.Fatal("want an error")
	}
	if r.subs.Standalone(acct) {
		t.Fatal("an allowance appeared out of nothing")
	}
}

func TestACustomerThatCannotBeEnsuredStopsSubscribe(t *testing.T) {
	r := newRig(t)
	r.publish(t, free())
	svc, _ := billing.NewSubscriptions(billing.SubscriptionsConfig{
		Plans: r.plans, Store: r.subs, Authorize: authorize,
		EnsureCustomer: func(context.Context, string) error { return billing.ErrUnavailable },
	})
	if _, err := svc.Subscribe(context.Background(), actor(owner), "free", 1); !errors.Is(err, billing.ErrUnavailable) {
		t.Fatalf("Subscribe = %v, want unavailable", err)
	}
	if _, ok, _ := r.subs.Current(context.Background(), "acct:"+acct); ok {
		t.Fatal("a subscription was created although the customer is missing")
	}
}

func subscribed(t *testing.T, r *rig) billing.Subscription {
	t.Helper()
	r.publish(t, free())
	sub, err := r.svc.Subscribe(context.Background(), actor(owner), "free", 1)
	if err != nil {
		t.Fatal(err)
	}
	return sub
}

func TestChangeMovesToAnotherPlanAndReportsTheTiming(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	cur := subscribed(t, r)
	r.publish(t, team())
	for _, timing := range []string{billing.TimingNow, billing.TimingPeriodEnd} {
		sub, err := r.svc.Change(ctx, actor(owner), billing.ChangeRequest{PlanKey: "team", PlanVersion: 1, Timing: timing, BasedOn: cur.ID})
		if err != nil {
			t.Fatalf("change %s: %v", timing, err)
		}
		if sub.PlanKey != "team" && timing == billing.TimingNow {
			t.Fatalf("an immediate change left the plan %q", sub.PlanKey)
		}
		if timing == billing.TimingNow {
			// Back to free so that the next timing is a real change as well.
			if _, err := r.svc.Change(ctx, actor(owner), billing.ChangeRequest{PlanKey: "free", PlanVersion: 1, Timing: timing, BasedOn: sub.ID}); err != nil {
				t.Fatal(err)
			}
			now, _, _ := r.subs.Current(ctx, "acct:"+acct)
			cur = billing.Subscription{ID: now.ID}
		}
	}
}

func TestChangeEdgeCases(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name string
		do   func(t *testing.T, r *rig, cur billing.Subscription) error
		want error
	}{
		{"stale subscription", func(_ *testing.T, r *rig, _ billing.Subscription) error {
			_, err := r.svc.Change(ctx, actor(owner), billing.ChangeRequest{PlanKey: "team", PlanVersion: 1, Timing: billing.TimingNow, BasedOn: "sub-old"})
			return err
		}, core.ErrConflict},
		{"missing basis", func(_ *testing.T, r *rig, _ billing.Subscription) error {
			_, err := r.svc.Change(ctx, actor(owner), billing.ChangeRequest{PlanKey: "team", PlanVersion: 1, Timing: billing.TimingNow})
			return err
		}, core.ErrInvalid},
		{"same plan", func(_ *testing.T, r *rig, cur billing.Subscription) error {
			_, err := r.svc.Change(ctx, actor(owner), billing.ChangeRequest{PlanKey: "free", PlanVersion: 1, Timing: billing.TimingNow, BasedOn: cur.ID})
			return err
		}, core.ErrFailedPrecondition},
		{"bad timing", func(_ *testing.T, r *rig, cur billing.Subscription) error {
			_, err := r.svc.Change(ctx, actor(owner), billing.ChangeRequest{PlanKey: "team", PlanVersion: 1, Timing: "tomorrow", BasedOn: cur.ID})
			return err
		}, core.ErrInvalid},
		{"unknown plan", func(_ *testing.T, r *rig, cur billing.Subscription) error {
			_, err := r.svc.Change(ctx, actor(owner), billing.ChangeRequest{PlanKey: "ghost", PlanVersion: 1, Timing: billing.TimingNow, BasedOn: cur.ID})
			return err
		}, core.ErrNotFound},
		{"other currency", func(t *testing.T, r *rig, cur billing.Subscription) error {
			t.Helper()
			usd := team()
			usd.Key, usd.Currency = "usd", "USD"
			r.publish(t, usd)
			_, err := r.svc.Change(ctx, actor(owner), billing.ChangeRequest{PlanKey: "usd", PlanVersion: 1, Timing: billing.TimingNow, BasedOn: cur.ID})
			return err
		}, core.ErrFailedPrecondition},
		{"reader", func(_ *testing.T, r *rig, cur billing.Subscription) error {
			_, err := r.svc.Change(ctx, actor("u-reader"), billing.ChangeRequest{PlanKey: "team", PlanVersion: 1, Timing: billing.TimingNow, BasedOn: cur.ID})
			return err
		}, core.ErrForbidden},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			cur := subscribed(t, r)
			r.publish(t, team())
			if err := c.do(t, r, cur); !errors.Is(err, c.want) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
		})
	}
}

func TestChangeWithoutASubscriptionIsRefused(t *testing.T) {
	r := newRig(t)
	r.publish(t, team())
	_, err := r.svc.Change(context.Background(), actor(owner), billing.ChangeRequest{PlanKey: "team", PlanVersion: 1, Timing: billing.TimingNow, BasedOn: "x"})
	if !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("Change = %v, want failed precondition (subscribe first)", err)
	}
}

func TestCancelEndsTheSubscriptionAndNeedsTheCurrentOne(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	cur := subscribed(t, r)
	if err := r.svc.Cancel(ctx, actor("u-reader"), billing.TimingNow, cur.ID); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("reader cancels = %v", err)
	}
	if err := r.svc.Cancel(ctx, actor(owner), "never", cur.ID); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("bad timing = %v", err)
	}
	if err := r.svc.Cancel(ctx, actor(owner), billing.TimingNow, "sub-old"); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("stale = %v", err)
	}
	if err := r.svc.Cancel(ctx, actor(owner), billing.TimingNow, cur.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.Cancel(ctx, actor(owner), billing.TimingNow, cur.ID); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("cancel without a subscription = %v, want failed precondition", err)
	}
	page, _ := r.svc.Page(ctx, actor(owner))
	if page.Current != nil {
		t.Fatalf("a cancelled subscription is still current: %+v", page.Current)
	}
}

func TestThePageShowsTheCurrentPlanAndAPreviewOfEachOtherOne(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	subscribed(t, r)
	r.publish(t, team())
	usd := team()
	usd.Key, usd.Currency = "usd", "USD"
	r.publish(t, usd)
	page, err := r.svc.Page(ctx, actor(owner))
	if err != nil {
		t.Fatal(err)
	}
	if page.Current == nil || page.Current.PlanKey != "free" || page.CurrentPlan == nil || page.CurrentPlan.Key != "free" {
		t.Fatalf("current = %+v / %+v", page.Current, page.CurrentPlan)
	}
	by := map[string]billing.PlanOption{}
	for _, o := range page.Options {
		by[o.Plan.Key] = o
	}
	if len(by) != 3 {
		t.Fatalf("options = %d, want 3", len(by))
	}
	if !by["free"].Current || by["free"].Selectable {
		t.Fatalf("the current plan must be marked and not selectable: %+v", by["free"])
	}
	if o := by["team"]; !o.Selectable || o.FeeDelta != "49.9" || o.CreditsDelta != 99000 {
		t.Fatalf("team option = %+v, want fee delta 49.9 and 99000 more credits", o)
	}
	if o := by["usd"]; o.Selectable || o.Reason == "" {
		t.Fatalf("a plan in another currency must be shown with a reason and not selectable: %+v", o)
	}
}

func TestThePreviewOfADowngradeIsNegativeAndExactToTheCent(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.publish(t, team())
	if _, err := r.svc.Subscribe(ctx, actor(owner), "team", 1); err != nil {
		t.Fatal(err)
	}
	r.publish(t, free())
	page, _ := r.svc.Page(ctx, actor(owner))
	for _, o := range page.Options {
		if o.Plan.Key == "free" && (o.FeeDelta != "-49.9" || o.CreditsDelta != -99000) {
			t.Fatalf("free option = %+v", o)
		}
	}
}

func TestANewVersionOfTheCurrentPlanIsOfferedAsAnotherOption(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	subscribed(t, r)
	cat, _ := billing.NewService(r.plans, func(string) bool { return true })
	v2, err := cat.NewVersion(ctx, "a", "free")
	if err != nil {
		t.Fatal(err)
	}
	v2.IncludedCredits = 2000
	if _, err := cat.UpdatePlan(ctx, "a", v2, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := cat.PublishPlan(ctx, "a", "free", 2); err != nil {
		t.Fatal(err)
	}
	page, _ := r.svc.Page(ctx, actor(owner))
	if len(page.Options) != 1 || page.Options[0].Plan.Version != 2 || page.Options[0].Current || !page.Options[0].Selectable || page.Options[0].CreditsDelta != 1000 {
		t.Fatalf("options = %+v, want version 2 selectable with 1000 more credits", page.Options)
	}
	if page.CurrentPlan.Version != 1 {
		t.Fatalf("the current plan must stay the version the account has: %+v", page.CurrentPlan)
	}
}

func TestAnUnavailableCatalogOrStoreIsReportedAndNotGuessed(t *testing.T) {
	r := newRig(t)
	r.plans.Fail(billing.ErrUnavailable)
	if _, err := r.svc.Page(context.Background(), actor(owner)); !errors.Is(err, billing.ErrUnavailable) {
		t.Fatalf("catalog down: %v", err)
	}
	r2 := newRig(t)
	r2.subs.FailRead(billing.ErrUnavailable)
	if _, err := r2.svc.Page(context.Background(), actor(owner)); !errors.Is(err, billing.ErrUnavailable) {
		t.Fatalf("store down: %v", err)
	}
}

func TestAnInvalidAccountIsRefused(t *testing.T) {
	r := newRig(t)
	if _, err := r.svc.Page(context.Background(), core.Actor{UserID: owner, AccountID: "not-a-uuid"}); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("Page = %v, want invalid", err)
	}
}

func TestAScheduledChangeIsShownAndBlocksAnotherOne(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	cur := subscribed(t, r)
	r.publish(t, team())
	if _, err := r.svc.Change(ctx, actor(owner), billing.ChangeRequest{PlanKey: "team", PlanVersion: 1, Timing: billing.TimingPeriodEnd, BasedOn: cur.ID}); err != nil {
		t.Fatal(err)
	}
	page, err := r.svc.Page(ctx, actor(owner))
	if err != nil {
		t.Fatal(err)
	}
	if page.Current == nil || page.Current.PlanKey != "free" || page.Pending == nil || page.Pending.PlanKey != "team" {
		t.Fatalf("page = current %+v pending %+v, want free running and team scheduled", page.Current, page.Pending)
	}
	for _, o := range page.Options {
		if o.Selectable {
			t.Fatalf("option %q is selectable while a change is scheduled", o.Plan.Key)
		}
	}
	_, err = r.svc.Change(ctx, actor(owner), billing.ChangeRequest{PlanKey: "team", PlanVersion: 1, Timing: billing.TimingNow, BasedOn: cur.ID})
	if !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("second change = %v, want failed precondition", err)
	}
	if err := r.svc.Cancel(ctx, actor(owner), billing.TimingNow, cur.ID); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("cancel while a change is scheduled = %v, want failed precondition", err)
	}
}

type failingRestore struct {
	*meteringtest.Subscriptions
}

func (failingRestore) RestoreStandalone(context.Context, string) error {
	return errors.New("meter down")
}

func TestAFailedSubscribeThatCannotRestoreTheAllowanceSaysBoth(t *testing.T) {
	r := newRig(t)
	r.publish(t, free())
	r.subs.SetStandalone(acct, true)
	r.subs.FailSubscribe(metering.ErrRejected)
	svc, _ := billing.NewSubscriptions(billing.SubscriptionsConfig{
		Plans: r.plans, Store: failingRestore{r.subs}, Authorize: authorize, EnsureCustomer: func(context.Context, string) error { return nil },
	})
	_, err := svc.Subscribe(context.Background(), actor(owner), "free", 1)
	if !errors.Is(err, metering.ErrRejected) || err == nil || !strings.Contains(err.Error(), "restore the allowance") {
		t.Fatalf("err = %v, want both the failed subscription and the failed restore", err)
	}
}

func TestFeeDeltaIsExactForTinyAndLargeFees(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	a := billing.Plan{Key: "a", Name: "A", Currency: "EUR", BaseFee: "0.0000000001", IncludedCredits: 1}
	b := billing.Plan{Key: "b", Name: "B", Currency: "EUR", BaseFee: "999999999999.9999999999", IncludedCredits: 1}
	r.publish(t, a)
	r.publish(t, b)
	page, _ := r.svc.Page(ctx, actor(owner))
	got := map[string]string{}
	for _, o := range page.Options {
		got[o.Plan.Key] = o.FeeDelta
	}
	if got["a"] != "0.0000000001" || got["b"] != "999999999999.9999999999" {
		t.Fatalf("deltas = %v", got)
	}
}

type hooks struct{ cleared, reapplied []string }

func rigWithHooks(t *testing.T, h *hooks, clearErr, reapplyErr error) *rig {
	t.Helper()
	r := &rig{plans: meteringtest.NewCatalog(), subs: meteringtest.NewSubscriptions()}
	svc, err := billing.NewSubscriptions(billing.SubscriptionsConfig{
		Plans: r.plans, Store: r.subs, Authorize: authorize,
		EnsureCustomer: func(context.Context, string) error { return nil },
		ClearAllowance: func(_ context.Context, id string) error { h.cleared = append(h.cleared, id); return clearErr },
		ReapplyAllowance: func(_ context.Context, id string) error {
			h.reapplied = append(h.reapplied, id)
			return reapplyErr
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	r.svc = svc
	return r
}

func TestASuccessfulSubscribeClearsTheAllowanceTheAdministratorSet(t *testing.T) {
	var h hooks
	r := rigWithHooks(t, &h, nil, nil)
	r.publish(t, free())
	r.subs.SetStandalone(acct, true)
	if _, err := r.svc.Subscribe(context.Background(), actor(owner), "free", 1); err != nil {
		t.Fatal(err)
	}
	if len(h.cleared) != 1 || h.cleared[0] != acct || len(h.reapplied) != 0 {
		t.Fatalf("hooks = %+v, want the allowance cleared once and nothing reapplied", h)
	}
}

func TestASubscribeThatCannotClearTheAllowanceSaysSo(t *testing.T) {
	var h hooks
	r := rigWithHooks(t, &h, errors.New("db down"), nil)
	r.publish(t, free())
	_, err := r.svc.Subscribe(context.Background(), actor(owner), "free", 1)
	if err == nil || !strings.Contains(err.Error(), "subscribed") || !strings.Contains(err.Error(), "db down") {
		t.Fatalf("err = %v, want it to say the account is subscribed and why the allowance stayed", err)
	}
	if _, ok, _ := r.subs.Current(context.Background(), "acct:"+acct); !ok {
		t.Fatal("the subscription must stand")
	}
}

func TestAFailedSubscribeGivesTheAdministratorsAllowanceBackItsCredits(t *testing.T) {
	var h hooks
	r := rigWithHooks(t, &h, nil, nil)
	r.publish(t, free())
	r.subs.SetStandalone(acct, true)
	r.subs.FailSubscribe(metering.ErrRejected)
	if _, err := r.svc.Subscribe(context.Background(), actor(owner), "free", 1); !errors.Is(err, metering.ErrRejected) {
		t.Fatalf("err = %v", err)
	}
	if len(h.cleared) != 0 || len(h.reapplied) != 1 || !r.subs.Standalone(acct) {
		t.Fatalf("hooks = %+v standalone=%v, want the entitlement restored and the credits reapplied", h, r.subs.Standalone(acct))
	}
}

func TestAFailedSubscribeWithoutAStandaloneAllowanceReappliesNothing(t *testing.T) {
	var h hooks
	r := rigWithHooks(t, &h, nil, nil)
	r.publish(t, free())
	r.subs.FailSubscribe(billing.ErrUnavailable)
	_, _ = r.svc.Subscribe(context.Background(), actor(owner), "free", 1)
	if len(h.reapplied) != 0 {
		t.Fatalf("reapplied = %v", h.reapplied)
	}
}

func TestAFailedReapplyIsReportedWithTheSubscribeFailure(t *testing.T) {
	var h hooks
	r := rigWithHooks(t, &h, nil, errors.New("grant refused"))
	r.publish(t, free())
	r.subs.SetStandalone(acct, true)
	r.subs.FailSubscribe(metering.ErrRejected)
	_, err := r.svc.Subscribe(context.Background(), actor(owner), "free", 1)
	if !errors.Is(err, metering.ErrRejected) || !strings.Contains(err.Error(), "grant refused") {
		t.Fatalf("err = %v, want both failures", err)
	}
}

// A subscription cancelled for the end of the period still runs, and the meter will not move it to another plan: the page must not
// offer one, and a change that is sent anyway is refused with the reason, before the owner is told it worked.
func TestACancelledSubscriptionOffersNoOtherPlanUntilItEnds(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	cur := subscribed(t, r)
	r.publish(t, team())
	if err := r.svc.Cancel(ctx, actor(owner), billing.TimingPeriodEnd, cur.ID); err != nil {
		t.Fatal(err)
	}
	page, err := r.svc.Page(ctx, actor(owner))
	if err != nil || page.Current == nil || page.Current.ActiveTo.IsZero() {
		t.Fatalf("page = %+v, %v; the cancelled plan still runs and says when it ends", page.Current, err)
	}
	for _, o := range page.Options {
		if o.Plan.Key == "team" && (o.Selectable || !strings.Contains(o.Reason, "cancelled")) {
			t.Errorf("option team = %+v, want it unselectable with the reason", o)
		}
	}
	_, err = r.svc.Change(ctx, actor(owner), billing.ChangeRequest{PlanKey: "team", PlanVersion: 1, Timing: billing.TimingNow, BasedOn: cur.ID})
	if !errors.Is(err, core.ErrFailedPrecondition) || !strings.Contains(err.Error(), "cancelled") {
		t.Fatalf("change = %v, want failed precondition naming the cancellation", err)
	}
}

// A timeout after the service created the subscription is not a failure: the subscription is the answer, the allowance that an
// administrator set is cleared, and the standalone entitlement is not restored against the plan.
func TestASubscribeWhoseAnswerWasLostIsFoundAndNotUndone(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.publish(t, free())
	cleared, reapplied := 0, 0
	r.svc2(t, &cleared, &reapplied)
	r.subs.SetStandalone(acct, true)
	r.subs.LoseSubscribeAnswer(context.DeadlineExceeded)
	sub, err := r.svc.Subscribe(ctx, actor(owner), "free", 1)
	if err != nil || sub.PlanKey != "free" {
		t.Fatalf("subscribe = %+v, %v; the subscription exists and is the answer", sub, err)
	}
	if cleared != 1 || reapplied != 0 {
		t.Fatalf("cleared %d, reapplied %d; want the allowance cleared once and not restored", cleared, reapplied)
	}
}

func (r *rig) svc2(t *testing.T, cleared, reapplied *int) {
	t.Helper()
	svc, err := billing.NewSubscriptions(billing.SubscriptionsConfig{
		Plans: r.plans, Store: r.subs, Authorize: authorize,
		EnsureCustomer:   func(context.Context, string) error { return nil },
		ClearAllowance:   func(context.Context, string) error { *cleared++; return nil },
		ReapplyAllowance: func(context.Context, string) error { *reapplied++; return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	r.svc = svc
}

// When the lookup finds nothing either, the outcome stays unknown: the standalone entitlement is not restored against a
// subscription that may still appear, and the caller is told to read the plan.
func TestASubscribeWhoseOutcomeStaysUnknownIsNotUndone(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.publish(t, free())
	cleared, reapplied := 0, 0
	r.svc2(t, &cleared, &reapplied)
	r.subs.SetStandalone(acct, true)
	r.subs.FailSubscribe(context.DeadlineExceeded) // nothing was created
	_, err := r.svc.Subscribe(ctx, actor(owner), "free", 1)
	if err == nil || !strings.Contains(err.Error(), "read the plan") {
		t.Fatalf("subscribe = %v, want an error that says the outcome is unknown", err)
	}
	if reapplied != 0 || cleared != 0 {
		t.Fatalf("cleared %d, reapplied %d; an unknown outcome undoes nothing", cleared, reapplied)
	}
}

// A refusal is an answer: the standalone entitlement and the allowance come back.
func TestASubscribeThatTheServiceRefusedRestoresTheAllowance(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.publish(t, free())
	cleared, reapplied := 0, 0
	r.svc2(t, &cleared, &reapplied)
	r.subs.SetStandalone(acct, true)
	r.subs.FailSubscribe(errors.New("the plan is not valid"))
	if _, err := r.svc.Subscribe(ctx, actor(owner), "free", 1); err == nil {
		t.Fatal("subscribe succeeded")
	}
	if reapplied != 1 || !r.subs.Standalone(acct) {
		t.Fatalf("reapplied %d, standalone %v; a refusal restores what was released", reapplied, r.subs.Standalone(acct))
	}
}
