// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build openmeter

package billing_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/robotelos/robotelos/metering"
	"github.com/robotelos/robotelos/metering/openmeter"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/billing"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

// The service-level contract test runs the subscription service against the pinned OpenMeter of deploy/dev/openmeter, as the
// adapter's own contract test does (set ROBOTELOS_TEST_OPENMETER_URL; without it the test is skipped).
func realOpenMeter(t *testing.T) *openmeter.Client {
	t.Helper()
	url := os.Getenv("ROBOTELOS_TEST_OPENMETER_URL")
	if url == "" {
		t.Skip("ROBOTELOS_TEST_OPENMETER_URL is not set")
	}
	c, err := openmeter.New(url, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAnAccountSubscribesChangesAndCancelsOnTheRealMeter(t *testing.T) {
	c := realOpenMeter(t)
	ctx := context.Background()
	if err := c.EnsureMeter(ctx, metering.CreditMeter); err != nil {
		t.Fatal(err)
	}
	if err := c.EnsureFeature(ctx, metering.CreditFeature); err != nil {
		t.Fatal(err)
	}
	stamp := time.Now().UnixNano()
	small, large := fmt.Sprintf("small_%d", stamp), fmt.Sprintf("large_%d", stamp)
	for key, credits := range map[string]int64{small: 1000, large: 5000} {
		if _, err := c.CreatePlan(ctx, metering.Plan{Key: key, Name: key, Currency: "EUR", BaseFee: "10", IncludedCredits: credits, CreditPrice: "0.01"}); err != nil {
			t.Fatal(err)
		}
		if _, err := c.PublishPlan(ctx, key, 1); err != nil {
			t.Fatal(err)
		}
	}
	// The account has the standalone allowance of slice S1 before it subscribes.
	accountID := fmt.Sprintf("00000000-0000-4000-8000-%012d", stamp%1_000_000_000_000)
	customer := metering.CustomerKey(accountID)
	if _, err := c.EnsureCustomer(ctx, customer, "contract", []string{metering.SubjectKey(accountID)}); err != nil {
		t.Fatal(err)
	}
	if err := c.EnsureEntitlement(ctx, customer, metering.FeatureCredits); err != nil {
		t.Fatal(err)
	}
	svc, err := billing.NewSubscriptions(billing.SubscriptionsConfig{
		Plans: c, Store: c,
		Authorize: func(context.Context, core.Actor, core.Permission) error { return nil },
		EnsureCustomer: func(ctx context.Context, id string) error {
			_, err := c.EnsureCustomer(ctx, metering.CustomerKey(id), "contract", []string{metering.SubjectKey(id)})
			return err
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	actor := core.Actor{UserID: "u", AccountID: accountID}
	sub, err := svc.Subscribe(ctx, actor, small, 1)
	if err != nil || sub.PlanKey != small || sub.Status != metering.SubscriptionActive {
		t.Fatalf("subscribe = %+v, %v", sub, err)
	}
	if v, err := c.Value(ctx, customer, metering.FeatureCredits); err != nil || v.Balance != 1000 {
		t.Fatalf("the plan must grant its credits: %+v, %v", v, err)
	}
	if _, err := svc.Subscribe(ctx, actor, large, 1); !errors.Is(err, metering.ErrFailedPrecondition) {
		t.Fatalf("a second subscribe = %v, want failed precondition", err)
	}
	if _, err := svc.Change(ctx, actor, billing.ChangeRequest{PlanKey: large, PlanVersion: 1, Timing: metering.TimingNow, BasedOn: "01STALE"}); !errors.Is(err, metering.ErrConflict) {
		t.Fatalf("a stale change = %v, want conflict", err)
	}
	if _, err := svc.Change(ctx, actor, billing.ChangeRequest{PlanKey: large, PlanVersion: 1, Timing: metering.TimingPeriodEnd, BasedOn: sub.ID}); err != nil {
		t.Fatalf("scheduled change: %v", err)
	}
	page, err := svc.Page(ctx, actor)
	if err != nil || page.Pending == nil || page.Pending.PlanKey != large || page.Current.PlanKey != small {
		t.Fatalf("page = %+v, %v; want %s running and %s scheduled", page, err, small, large)
	}
	if err := svc.Cancel(ctx, actor, metering.TimingNow, sub.ID); !errors.Is(err, metering.ErrFailedPrecondition) {
		t.Fatalf("cancel while a change is scheduled = %v, want failed precondition", err)
	}

	// A second account cancels at once and has no subscription afterwards.
	other := core.Actor{UserID: "u", AccountID: fmt.Sprintf("00000000-0000-4000-8000-%012d", (stamp+1)%1_000_000_000_000)}
	osub, err := svc.Subscribe(ctx, other, large, 1)
	if err != nil {
		t.Fatalf("subscribe other: %v", err)
	}
	if err := svc.Cancel(ctx, other, metering.TimingNow, osub.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if page, err = svc.Page(ctx, other); err != nil || page.Current != nil {
		t.Fatalf("after the cancel: %+v, %v", page, err)
	}
	if err := svc.Cancel(ctx, other, metering.TimingNow, osub.ID); !errors.Is(err, metering.ErrFailedPrecondition) {
		t.Fatalf("a second cancel = %v, want failed precondition", err)
	}
}
