// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package meteringtest_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/metering"
	"github.com/robotelos/robotelos/metering/meteringtest"
)

var ctx = context.Background()

func plan(key string) metering.Plan {
	return metering.Plan{Key: key, Name: key, Currency: "EUR", BaseFee: "1", IncludedCredits: 10}
}

func TestCatalogFollowsTheLifecycleOfTheRealOne(t *testing.T) {
	c := meteringtest.NewCatalog()
	p, err := c.CreatePlan(ctx, plan("a"))
	if err != nil || p.Version != 1 || p.Status != metering.StatusDraft {
		t.Fatalf("create = %+v, %v", p, err)
	}
	if _, err := c.CreatePlan(ctx, plan("a")); !errors.Is(err, metering.ErrConflict) {
		t.Fatalf("duplicate key = %v, want conflict", err)
	}
	if _, err := c.ArchivePlan(ctx, "a", 1); !errors.Is(err, metering.ErrFailedPrecondition) {
		t.Fatalf("archive of a draft = %v, want failed precondition", err)
	}
	pub, err := c.PublishPlan(ctx, "a", 1)
	if err != nil || pub.Status != metering.StatusActive {
		t.Fatalf("publish = %+v, %v", pub, err)
	}
	if _, err := c.UpdatePlan(ctx, pub); !errors.Is(err, metering.ErrFailedPrecondition) {
		t.Fatalf("update of a published plan = %v, want failed precondition", err)
	}
	v2, err := c.NewVersion(ctx, "a")
	if err != nil || v2.Version != 2 || v2.Status != metering.StatusDraft {
		t.Fatalf("new version = %+v, %v", v2, err)
	}
	if got, err := c.GetPlan(ctx, "a", 0); err != nil || got.Version != 2 {
		t.Fatalf("latest = %+v, %v", got, err)
	}
	if _, err := c.GetPlan(ctx, "a", 9); !errors.Is(err, metering.ErrNotFound) {
		t.Fatalf("missing version = %v", err)
	}
	if _, err := c.GetPlan(ctx, "ghost", 0); !errors.Is(err, metering.ErrNotFound) {
		t.Fatalf("missing plan = %v", err)
	}
	if _, err := c.ArchivePlan(ctx, "a", 1); err != nil {
		t.Fatal(err)
	}
	list, err := c.ListPlans(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("list = %v, %v", list, err)
	}
	if c.Calls() == 0 {
		t.Fatal("calls are not counted")
	}
	c.Fail(metering.Errorf(metering.ErrUnavailable, "down"))
	for name, call := range map[string]func() error{
		"list":    func() error { _, e := c.ListPlans(ctx); return e },
		"get":     func() error { _, e := c.GetPlan(ctx, "a", 1); return e },
		"create":  func() error { _, e := c.CreatePlan(ctx, plan("z")); return e },
		"publish": func() error { _, e := c.PublishPlan(ctx, "a", 2); return e },
		"version": func() error { _, e := c.NewVersion(ctx, "a"); return e },
	} {
		if err := call(); !errors.Is(err, metering.ErrUnavailable) {
			t.Errorf("%s with a failing store = %v", name, err)
		}
	}
}

func TestSubscriptionsKeepOneActiveAndRefuseOverAStandaloneEntitlement(t *testing.T) {
	s := meteringtest.NewSubscriptions()
	const cust = "acct:1"
	s.SetStandalone("1", true)
	if _, err := s.Subscribe(ctx, cust, "free", 1); !errors.Is(err, metering.ErrConflict) {
		t.Fatalf("subscribe over a standalone entitlement = %v, want conflict", err)
	}
	had, err := s.ReleaseStandalone(ctx, cust)
	if err != nil || !had {
		t.Fatalf("release = %v, %v", had, err)
	}
	if had, _ := s.ReleaseStandalone(ctx, cust); had {
		t.Fatal("a second release must report nothing to release")
	}
	sub, err := s.Subscribe(ctx, cust, "free", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Subscribe(ctx, cust, "team", 1); !errors.Is(err, metering.ErrConflict) {
		t.Fatalf("second subscription = %v, want conflict", err)
	}
	cur, ok, err := s.Current(ctx, cust)
	if err != nil || !ok || cur.ID != sub.ID {
		t.Fatalf("current = %+v, %v, %v", cur, ok, err)
	}
	sched, err := s.Change(ctx, sub.ID, "team", 1, metering.TimingPeriodEnd)
	if err != nil || sched.Status != metering.SubscriptionScheduled {
		t.Fatalf("scheduled change = %+v, %v", sched, err)
	}
	if list, _ := s.List(ctx, cust); len(list) != 2 || list[0].ActiveTo.IsZero() {
		t.Fatalf("list after a period-end change = %+v", list)
	}
	if _, err := s.Change(ctx, "nope", "team", 1, metering.TimingNow); !errors.Is(err, metering.ErrNotFound) {
		t.Fatalf("change of a missing subscription = %v", err)
	}
	now, err := s.Change(ctx, sub.ID, "team", 1, metering.TimingNow)
	if err != nil || now.Status != metering.SubscriptionActive {
		t.Fatalf("immediate change = %+v, %v", now, err)
	}
	if err := s.Cancel(ctx, "nope", metering.TimingNow); !errors.Is(err, metering.ErrNotFound) {
		t.Fatalf("cancel of a missing subscription = %v", err)
	}
	if err := s.Cancel(ctx, now.ID, metering.TimingPeriodEnd); err != nil {
		t.Fatal(err)
	}
	if err := s.Cancel(ctx, now.ID, metering.TimingNow); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.Current(ctx, cust); ok {
		t.Fatal("a cancelled subscription is not current")
	}
	if err := s.RestoreStandalone(ctx, "not-an-account"); !errors.Is(err, metering.ErrInvalid) {
		t.Fatalf("restore on a foreign customer = %v", err)
	}
	if err := s.RestoreStandalone(ctx, cust); err != nil || !s.Standalone("1") {
		t.Fatalf("restore = %v, standalone %v", err, s.Standalone("1"))
	}
	s.FailSubscribe(metering.Errorf(metering.ErrUnavailable, "down"))
	if _, err := s.Subscribe(ctx, "acct:2", "free", 1); !errors.Is(err, metering.ErrUnavailable) {
		t.Fatalf("failing subscribe = %v", err)
	}
	s.FailRead(metering.Errorf(metering.ErrUnavailable, "down"))
	if _, err := s.List(ctx, cust); !errors.Is(err, metering.ErrUnavailable) {
		t.Fatalf("failing list = %v", err)
	}
	if s.Calls() == 0 {
		t.Fatal("calls are not counted")
	}
}

func TestInvoicesAreReturnedPerCallAndCanFail(t *testing.T) {
	inv := meteringtest.NewInvoices(metering.Invoice{ID: "i1"}, metering.Invoice{ID: "i2"})
	got, err := inv.ListInvoices(ctx, "acct:1")
	if err != nil || len(got) != 2 || inv.Calls() != 1 || inv.LastCustomer() != "acct:1" {
		t.Fatalf("list = %v, %v, calls %d, last %q", got, err, inv.Calls(), inv.LastCustomer())
	}
	inv.Fail(metering.Errorf(metering.ErrUnavailable, "down"))
	if _, err := inv.ListInvoices(ctx, "acct:1"); !errors.Is(err, metering.ErrUnavailable) {
		t.Fatalf("failing list = %v", err)
	}
}

func TestMeterOfTheFakeIsSafeUnderConcurrentUse(t *testing.T) {
	m := meteringtest.NewMeter()
	if _, err := m.EnsureCustomer(ctx, "acct:1", "One", []string{"acct:1"}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			_, _ = m.EnsureCustomer(ctx, "acct:1", "One", []string{"acct:1"})
			_ = m.EnsureFeature(ctx, metering.CreditFeature)
		})
	}
	wg.Wait()
	if err := m.EnsureEntitlement(ctx, "acct:1", metering.CreditFeature.Key); err != nil {
		t.Fatal(err)
	}
	m.ManageByPlan("acct:1", 5)
	if _, err := m.CreateGrant(ctx, "acct:1", metering.CreditFeature.Key, metering.Grant{Amount: 1}); !errors.Is(err, metering.ErrManagedByPlan) {
		t.Fatalf("a manual grant on a plan-managed entitlement = %v, want ErrManagedByPlan", err)
	}
	m.DropEntitlement("acct:1")
	if _, err := m.Value(ctx, "acct:1", metering.CreditFeature.Key); !errors.Is(err, metering.ErrNotFound) {
		t.Fatalf("value without an entitlement = %v, want not found", err)
	}
}

func TestVoiceMinutesAreSummedOnTheirOwnMeterAndNeverTouchTheCredits(t *testing.T) {
	ctx := context.Background()
	m := meteringtest.NewMeter()
	if _, err := m.EnsureCustomer(ctx, "acct:a", "A", []string{"acct:a"}); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	err := m.Ingest(ctx, []metering.Event{
		{ID: "c/1", Type: metering.EventTypeVoice, Subject: "acct:a", Time: at, Data: map[string]any{"minutes": 1.5, "environment": "prod"}},
		{ID: "c/2", Type: metering.EventTypeVoice, Subject: "acct:a", Time: at, Data: map[string]any{"minutes": 2.0, "environment": "prod"}},
		{ID: "c/2", Type: metering.EventTypeVoice, Subject: "acct:a", Time: at, Data: map[string]any{"minutes": 2.0, "environment": "prod"}},
		{ID: "t/1", Subject: "acct:a", Time: at, Data: map[string]any{"credits": int64(7), "environment": "prod"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	voice, err := m.QueryMeter(ctx, metering.MeterVoice, "acct:a", at, at, []string{"environment"})
	if err != nil || len(voice) != 1 || voice[0].Value != 3.5 {
		t.Fatalf("voice = %+v, %v; want 3.5 minutes, the duplicate counted once", voice, err)
	}
	credits, err := m.Query(ctx, "acct:a", at, at, []string{"environment"})
	if err != nil || len(credits) != 1 || credits[0].Value != 7 {
		t.Fatalf("credits = %+v, %v; want 7, untouched by the voice calls", credits, err)
	}
}

// The hook runs outside the fake's lock: a call it blocks holds up no other call, its error is the call's answer, and the call it
// refused changed nothing.
func TestTheBeforeHookBlocksOnlyItsOwnCallAndItsErrorIsTheAnswer(t *testing.T) {
	m := meteringtest.NewMeter()
	if _, err := m.EnsureCustomer(ctx, "c", "c", []string{"s"}); err != nil {
		t.Fatal(err)
	}
	if err := m.EnsureEntitlement(ctx, "c", metering.FeatureCredits); err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	m.SetBefore(func(_ context.Context, op string) error {
		if op == "CreateGrant" {
			close(entered)
			<-release
		}
		return nil
	})
	done := make(chan error, 1)
	go func() {
		_, err := m.CreateGrant(ctx, "c", metering.FeatureCredits, metering.Grant{Amount: 5, Key: "k"})
		done <- err
	}()
	<-entered
	listed := make(chan error, 1)
	go func() {
		_, err := m.ListGrants(ctx, "c", metering.FeatureCredits)
		listed <- err
	}()
	select {
	case err := <-listed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a call blocked in the hook held up another call")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	m.SetBefore(func(context.Context, string) error { return boom })
	if _, err := m.CreateGrant(ctx, "c", metering.FeatureCredits, metering.Grant{Amount: 7, Key: "k2"}); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want the hook's error", err)
	}
	m.SetBefore(nil)
	grants, err := m.ListGrants(ctx, "c", metering.FeatureCredits)
	if err != nil || len(grants) != 1 || m.Calls["CreateGrant"] != 1 {
		t.Fatalf("grants = %+v, %v, calls %d; want the one grant made before the refused call", grants, err, m.Calls["CreateGrant"])
	}
}
