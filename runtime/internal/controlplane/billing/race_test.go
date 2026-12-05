// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package billing_test

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/robotelos/robotelos/metering/meteringtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/billing"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

// The service under the race detector: many callers at once on the same account and on different accounts.
func newRaceRig(t *testing.T) (*billing.Subscriptions, *meteringtest.Subscriptions, *atomic.Int64) {
	t.Helper()
	plans, subs := meteringtest.NewCatalog(), meteringtest.NewSubscriptions()
	var ensured atomic.Int64
	svc, err := billing.NewSubscriptions(billing.SubscriptionsConfig{
		Plans: plans, Store: subs, Authorize: authorize,
		EnsureCustomer: func(context.Context, string) error { ensured.Add(1); return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{plans: plans, subs: subs}
	r.publish(t, free())
	r.publish(t, team())
	return svc, subs, &ensured
}

func TestConcurrentSubscribesOfOneAccountLetExactlyOneWin(t *testing.T) {
	svc, _, _ := newRaceRig(t)
	const callers = 32
	var wins atomic.Int64
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range callers {
		wg.Go(func() {
			<-start
			if _, err := svc.Subscribe(context.Background(), actor(owner), "free", 1); err == nil {
				wins.Add(1)
			}
		})
	}
	close(start)
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("%d subscribes succeeded, want exactly 1", wins.Load())
	}
	page, err := svc.Page(context.Background(), actor(owner))
	if err != nil || page.Current == nil || page.Current.PlanKey != "free" {
		t.Fatalf("page = %+v, %v", page, err)
	}
}

func TestConcurrentChangesFromTheSameSubscriptionAreFencedByTheBasedOnID(t *testing.T) {
	svc, _, _ := newRaceRig(t)
	ctx := context.Background()
	sub, err := svc.Subscribe(ctx, actor(owner), "free", 1)
	if err != nil {
		t.Fatal(err)
	}
	const callers = 16
	var wins atomic.Int64
	var wg sync.WaitGroup
	for range callers {
		wg.Go(func() {
			_, err := svc.Change(ctx, actor(owner), billing.ChangeRequest{PlanKey: "team", PlanVersion: 1, Timing: "now", BasedOn: sub.ID})
			if err == nil {
				wins.Add(1)
			}
		})
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("%d changes based on the same subscription succeeded, want exactly 1 (the others are aborted)", wins.Load())
	}
}

func TestDifferentAccountsDoNotBlockOrLeakIntoEachOther(t *testing.T) {
	svc, subs, ensured := newRaceRig(t)
	const accounts = 24
	var wg sync.WaitGroup
	for i := range accounts {
		id := fmt.Sprintf("00000000-0000-0000-0000-%012d", i)
		wg.Go(func() {
			a := core.Actor{UserID: owner, AccountID: id}
			if _, err := svc.Subscribe(context.Background(), a, "free", 1); err != nil {
				t.Errorf("account %s: %v", id, err)
				return
			}
			if _, err := svc.Page(context.Background(), a); err != nil {
				t.Errorf("account %s page: %v", id, err)
			}
		})
	}
	wg.Wait()
	if ensured.Load() != accounts {
		t.Fatalf("customers ensured = %d, want %d", ensured.Load(), accounts)
	}
	for i := range accounts {
		id := fmt.Sprintf("00000000-0000-0000-0000-%012d", i)
		cur, ok, _ := subs.Current(context.Background(), "acct:"+id)
		if !ok || cur.PlanKey != "free" {
			t.Fatalf("account %s: current = %+v, %v", id, cur, ok)
		}
	}
}
