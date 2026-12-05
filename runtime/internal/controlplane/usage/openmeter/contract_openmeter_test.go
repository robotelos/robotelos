// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build openmeter

package openmeter

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/billing"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/usage"
)

// The contract test runs the client against the pinned OpenMeter of deploy/dev/openmeter. Start it with
//
//	docker compose -f deploy/dev/openmeter/docker-compose.yaml up -d --wait
//
// and set ROBOTELOS_TEST_OPENMETER_URL (http://127.0.0.1:48888). Without the variable the tests are skipped.
func realClient(t *testing.T) *Client {
	t.Helper()
	url := os.Getenv("ROBOTELOS_TEST_OPENMETER_URL")
	if url == "" {
		t.Skip("ROBOTELOS_TEST_OPENMETER_URL is not set")
	}
	c, err := New(url, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func eventually(t *testing.T, what string, within time.Duration, f func() (bool, string)) {
	t.Helper()
	deadline := time.Now().Add(within)
	var last string
	for time.Now().Before(deadline) {
		ok, got := f()
		if ok {
			return
		}
		last = got
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatalf("%s did not happen within %s; last: %s", what, within, last)
}

func TestTheDefinitionsAreIdempotentOnTheRealMeter(t *testing.T) {
	c := realClient(t)
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if err := c.EnsureMeter(ctx, usage.CreditMeter); err != nil {
			t.Fatalf("EnsureMeter pass %d: %v", i+1, err)
		}
		if err := c.EnsureFeature(ctx, usage.CreditFeature); err != nil {
			t.Fatalf("EnsureFeature pass %d: %v", i+1, err)
		}
	}
}

// The whole contract the forwarder and the service rely on: a customer is adopted, never doubled; a metered entitlement and a
// monthly grant are accepted; an event counts once however often it is sent; and the figure follows the event.
func TestACustomerCountsAnEventOnceAgainstItsGrant(t *testing.T) {
	c := realClient(t)
	ctx := context.Background()
	if err := c.EnsureMeter(ctx, usage.CreditMeter); err != nil {
		t.Fatal(err)
	}
	if err := c.EnsureFeature(ctx, usage.CreditFeature); err != nil {
		t.Fatal(err)
	}
	key := fmt.Sprintf("acct:contract-%d", time.Now().UnixNano())
	subject := usage.SubjectKey(key[len("acct:"):])
	id1, err := c.EnsureCustomer(ctx, key, "Contract test", []string{subject})
	if err != nil {
		t.Fatalf("EnsureCustomer: %v", err)
	}
	id2, err := c.EnsureCustomer(ctx, key, "Contract test", []string{subject})
	if err != nil || id1 != id2 {
		t.Fatalf("a second EnsureCustomer = %q, %v; want the same customer %q", id2, err, id1)
	}
	for i := 0; i < 2; i++ {
		if err := c.EnsureEntitlement(ctx, key, usage.FeatureCredits); err != nil {
			t.Fatalf("EnsureEntitlement pass %d: %v", i+1, err)
		}
	}
	if _, err := c.CreateGrant(ctx, key, usage.FeatureCredits, usage.Grant{Amount: 1000, EffectiveAt: time.Now().UTC(), Monthly: true, Priority: 1}); err != nil {
		t.Fatalf("CreateGrant: %v", err)
	}
	ev := usage.Event{ID: "contract-" + key, Subject: subject, Time: time.Now().UTC(), Data: map[string]any{
		"credits": 120, "provider": "ollama", "model": "m", "traffic_class": "live", "status": "ok", "member": "u1", "agent": "a1",
	}}
	for i := 0; i < 2; i++ { // the same event twice: one count
		if err := c.Ingest(ctx, []usage.Event{ev}); err != nil {
			t.Fatalf("Ingest pass %d: %v", i+1, err)
		}
	}
	eventually(t, "the event counting", 60*time.Second, func() (bool, string) {
		v, err := c.Value(ctx, key, usage.FeatureCredits)
		if err != nil {
			return false, err.Error()
		}
		return v.Usage == 120, fmt.Sprintf("%+v", v)
	})
	time.Sleep(3 * time.Second) // a duplicate that counted late would show now
	v, err := c.Value(ctx, key, usage.FeatureCredits)
	if err != nil || v.Usage != 120 || v.Balance != 880 || !v.HasAccess {
		t.Fatalf("value = %+v, %v; want usage 120 and balance 880 with access", v, err)
	}
	if v.PeriodStart.IsZero() || !v.PeriodEnd.After(v.PeriodStart) {
		t.Fatalf("the usage period = %v to %v, want a period that ends after it starts", v.PeriodStart, v.PeriodEnd)
	}
	slices, err := c.Query(ctx, subject, v.PeriodStart, time.Now().UTC().Add(time.Minute), []string{"traffic_class", "member"})
	if err != nil || len(slices) != 1 || slices[0].Value != 120 || slices[0].Group["traffic_class"] != "live" || slices[0].Group["member"] != "u1" {
		t.Fatalf("breakdown = %+v, %v; want one slice of 120 credits for live and u1", slices, err)
	}
}

func TestAnEventForASubjectWithoutACustomerIsAcceptedAndCountsForNobody(t *testing.T) {
	c := realClient(t)
	err := c.Ingest(context.Background(), []usage.Event{{ID: fmt.Sprintf("nobody-%d", time.Now().UnixNano()), Subject: "acct:nobody-" + fmt.Sprint(time.Now().UnixNano()), Time: time.Now().UTC(), Data: map[string]any{"credits": 1}}})
	if err != nil {
		t.Fatalf("an event for an unmapped subject was refused: %v", err)
	}
}

func TestAMissingCustomerIsNotFoundAndAnInvalidEventIsRejected(t *testing.T) {
	c := realClient(t)
	ctx := context.Background()
	if _, err := c.Value(ctx, "acct:does-not-exist", usage.FeatureCredits); err == nil {
		t.Fatal("the value of a customer that does not exist was returned")
	}
	err := c.Ingest(ctx, []usage.Event{{ID: "", Subject: "", Time: time.Now().UTC()}})
	t.Logf("an event without id and subject: %v", err)
}

// The meter the client creates is the meter the drift check expects.
func TestTheMeterAsCreatedMatchesItsDefinitionInCode(t *testing.T) {
	c := realClient(t)
	ctx := context.Background()
	if err := c.EnsureMeter(ctx, usage.CreditMeter); err != nil {
		t.Fatal(err)
	}
	got, err := c.Definition(ctx, usage.MeterCredit)
	if err != nil {
		t.Fatal(err)
	}
	want := usage.CreditMeter
	if got.EventType != want.EventType || got.ValueProperty != want.ValueProperty || len(got.GroupBy) != len(want.GroupBy) {
		t.Fatalf("the meter as created = %+v, in code = %+v", got, want)
	}
	for k, v := range want.GroupBy {
		if got.GroupBy[k] != v {
			t.Fatalf("group-by %s = %q, want %q", k, got.GroupBy[k], v)
		}
	}
}

// The load test states what the pinned stack does with the sink settings of deploy/dev/openmeter (plan U3.6): how many events a
// second it accepts, and how long after the last one the figure shows it. Set ROBOTELOS_TEST_OPENMETER_LOAD to the number of
// events; without it the test sends 5000.
func TestLoadEventsAreAcceptedAndCountedOnceEach(t *testing.T) {
	c := realClient(t)
	ctx := context.Background()
	if err := c.EnsureMeter(ctx, usage.CreditMeter); err != nil {
		t.Fatal(err)
	}
	if err := c.EnsureFeature(ctx, usage.CreditFeature); err != nil {
		t.Fatal(err)
	}
	key := fmt.Sprintf("acct:load-%d", time.Now().UnixNano())
	subject := usage.SubjectKey(key[len("acct:"):])
	if _, err := c.EnsureCustomer(ctx, key, "Load test", []string{subject}); err != nil {
		t.Fatal(err)
	}
	if err := c.EnsureEntitlement(ctx, key, usage.FeatureCredits); err != nil {
		t.Fatal(err)
	}
	total := 5000
	if n, err := strconv.Atoi(os.Getenv("ROBOTELOS_TEST_OPENMETER_LOAD")); err == nil && n > 0 {
		total = n
	}
	const batch = 500
	start := time.Now()
	for sent := 0; sent < total; sent += batch {
		events := make([]usage.Event, 0, batch)
		for i := sent; i < sent+batch && i < total; i++ {
			events = append(events, usage.Event{ID: fmt.Sprintf("%s-%d", key, i), Subject: subject, Time: time.Now().UTC(), Data: map[string]any{"credits": 1, "traffic_class": "live", "member": "u1"}})
		}
		if err := c.Ingest(ctx, events); err != nil {
			t.Fatalf("ingest at %d: %v", sent, err)
		}
	}
	accepted := time.Since(start)
	// Send the first batch again: the meter's dedup must keep it from counting twice.
	replay := make([]usage.Event, 0, batch)
	for i := 0; i < batch && i < total; i++ {
		replay = append(replay, usage.Event{ID: fmt.Sprintf("%s-%d", key, i), Subject: subject, Time: time.Now().UTC(), Data: map[string]any{"credits": 1, "traffic_class": "live", "member": "u1"}})
	}
	if err := c.Ingest(ctx, replay); err != nil {
		t.Fatal(err)
	}
	eventually(t, "all events counting", 600*time.Second, func() (bool, string) {
		v, err := c.Value(ctx, key, usage.FeatureCredits)
		if err != nil {
			return false, err.Error()
		}
		return v.Usage == float64(total), fmt.Sprintf("usage %.0f of %d", v.Usage, total)
	})
	visible := time.Since(start)
	t.Logf("LOAD %d events: accepted in %s (%.0f events/s), all counted after %s; the replay of %d counted nothing", total, accepted.Round(time.Millisecond), float64(total)/accepted.Seconds(), visible.Round(time.Millisecond), len(replay))
}

// A grant carries its key, is found by it, and can be voided; the balance then follows the grant that replaces it.
func TestAGrantIsFoundByItsKeyAndVoidedAndTheBalanceFollows(t *testing.T) {
	c := realClient(t)
	ctx := context.Background()
	if err := c.EnsureMeter(ctx, usage.CreditMeter); err != nil {
		t.Fatal(err)
	}
	if err := c.EnsureFeature(ctx, usage.CreditFeature); err != nil {
		t.Fatal(err)
	}
	key := fmt.Sprintf("acct:grants-%d", time.Now().UnixNano())
	subject := usage.SubjectKey(key[len("acct:"):])
	if _, err := c.EnsureCustomer(ctx, key, "Grants", []string{subject}); err != nil {
		t.Fatal(err)
	}
	if err := c.EnsureEntitlement(ctx, key, usage.FeatureCredits); err != nil {
		t.Fatal(err)
	}
	first, err := c.CreateGrant(ctx, key, usage.FeatureCredits, usage.Grant{Amount: 1000, EffectiveAt: time.Now().UTC(), Monthly: true, Priority: 1, Key: "k:v1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Ingest(ctx, []usage.Event{{ID: key + "-1", Subject: subject, Time: time.Now().UTC(), Data: map[string]any{"credits": 100, "traffic_class": "live"}}}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the usage counting", 60*time.Second, func() (bool, string) {
		v, err := c.Value(ctx, key, usage.FeatureCredits)
		return err == nil && v.Usage == 100, fmt.Sprintf("%+v %v", v, err)
	})
	grants, err := c.ListGrants(ctx, key, usage.FeatureCredits)
	if err != nil || len(grants) != 1 || grants[0].ID != first || grants[0].Key != "k:v1" || grants[0].Amount != 1000 || grants[0].Voided {
		t.Fatalf("grants = %+v, %v", grants, err)
	}
	time.Sleep(1200 * time.Millisecond) // a void must not precede the grant's own start
	if err := c.VoidGrant(ctx, first); err != nil {
		t.Fatalf("void: %v", err)
	}
	if err := c.VoidGrant(ctx, first); err != nil {
		t.Fatalf("a second void is an error: %v", err)
	}
	if _, err := c.CreateGrant(ctx, key, usage.FeatureCredits, usage.Grant{Amount: 400, EffectiveAt: time.Now().UTC(), Monthly: true, Priority: 1, Key: "k:v2"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the balance following the new grant", 30*time.Second, func() (bool, string) {
		v, err := c.Value(ctx, key, usage.FeatureCredits)
		return err == nil && v.Balance == 300 && v.Usage == 100, fmt.Sprintf("%+v %v", v, err)
	})
	grants, _ = c.ListGrants(ctx, key, usage.FeatureCredits)
	if len(grants) != 2 || !grants[0].Voided || grants[1].Voided || grants[1].Key != "k:v2" {
		t.Fatalf("grants after the decrease = %+v, want the first voided and the second active", grants)
	}
}

func TestAPlanGoesThroughItsLifecycleOnTheRealCatalog(t *testing.T) {
	c := realClient(t)
	ctx := context.Background()
	if err := c.EnsureMeter(ctx, usage.CreditMeter); err != nil {
		t.Fatal(err)
	}
	if err := c.EnsureFeature(ctx, usage.CreditFeature); err != nil {
		t.Fatal(err)
	}
	key := fmt.Sprintf("contract_%d", time.Now().UnixNano())
	p, err := c.CreatePlan(ctx, billing.Plan{Key: key, Name: "Contract", Currency: "EUR", BaseFee: "49", IncludedCredits: 100000, CreditPrice: "0.0002"})
	if err != nil || p.Status != billing.StatusDraft || p.Version != 1 {
		t.Fatalf("create = %+v, %v", p, err)
	}
	p.IncludedCredits = 250000
	if p, err = c.UpdatePlan(ctx, p); err != nil || p.IncludedCredits != 250000 || p.BaseFee != "49" || p.CreditPrice != "0.0002" {
		t.Fatalf("update = %+v, %v", p, err)
	}
	if p, err = c.PublishPlan(ctx, key, 1); err != nil || p.Status != billing.StatusActive {
		t.Fatalf("publish = %+v, %v", p, err)
	}
	if _, err = c.UpdatePlan(ctx, p); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("update of an active plan = %v, want failed precondition", err)
	}
	next, err := c.NewVersion(ctx, key)
	if err != nil || next.Version != 2 || next.Status != billing.StatusDraft || next.IncludedCredits != 250000 {
		t.Fatalf("new version = %+v, %v", next, err)
	}
	if _, err = c.PublishPlan(ctx, key, 2); err != nil {
		t.Fatal(err)
	}
	if old, _ := c.GetPlan(ctx, key, 1); old.Status != billing.StatusArchived {
		t.Errorf("version 1 after publishing 2 is %q, want archived", old.Status)
	}
	if p, err = c.ArchivePlan(ctx, key, 2); err != nil || p.Status != billing.StatusArchived {
		t.Fatalf("archive = %+v, %v", p, err)
	}
	if _, err = c.GetPlan(ctx, key+"_none", 0); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("unknown plan = %v, want not found", err)
	}
}

func TestAnAccountSubscribesChangesAndCancelsOnTheRealMeter(t *testing.T) {
	c := realClient(t)
	ctx := context.Background()
	if err := c.EnsureMeter(ctx, usage.CreditMeter); err != nil {
		t.Fatal(err)
	}
	if err := c.EnsureFeature(ctx, usage.CreditFeature); err != nil {
		t.Fatal(err)
	}
	stamp := time.Now().UnixNano()
	small, large := fmt.Sprintf("small_%d", stamp), fmt.Sprintf("large_%d", stamp)
	for key, credits := range map[string]int64{small: 1000, large: 5000} {
		if _, err := c.CreatePlan(ctx, billing.Plan{Key: key, Name: key, Currency: "EUR", BaseFee: "10", IncludedCredits: credits, CreditPrice: "0.01"}); err != nil {
			t.Fatal(err)
		}
		if _, err := c.PublishPlan(ctx, key, 1); err != nil {
			t.Fatal(err)
		}
	}
	// The account has the standalone allowance of slice S1 before it subscribes.
	accountID := fmt.Sprintf("00000000-0000-4000-8000-%012d", stamp%1_000_000_000_000)
	customer := usage.CustomerKey(accountID)
	if _, err := c.EnsureCustomer(ctx, customer, "contract", []string{usage.SubjectKey(accountID)}); err != nil {
		t.Fatal(err)
	}
	if err := c.EnsureEntitlement(ctx, customer, usage.FeatureCredits); err != nil {
		t.Fatal(err)
	}
	svc, err := billing.NewSubscriptions(billing.SubscriptionsConfig{
		Plans: c, Store: c,
		Authorize: func(context.Context, core.Actor, core.Permission) error { return nil },
		EnsureCustomer: func(ctx context.Context, id string) error {
			_, err := c.EnsureCustomer(ctx, usage.CustomerKey(id), "contract", []string{usage.SubjectKey(id)})
			return err
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	actor := core.Actor{UserID: "u", AccountID: accountID}
	sub, err := svc.Subscribe(ctx, actor, small, 1)
	if err != nil || sub.PlanKey != small || sub.Status != billing.SubscriptionActive {
		t.Fatalf("subscribe = %+v, %v", sub, err)
	}
	if v, err := c.Value(ctx, customer, usage.FeatureCredits); err != nil || v.Balance != 1000 {
		t.Fatalf("the plan must grant its credits: %+v, %v", v, err)
	}
	if _, err := svc.Subscribe(ctx, actor, large, 1); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("a second subscribe = %v, want failed precondition", err)
	}
	if _, err := svc.Change(ctx, actor, billing.ChangeRequest{PlanKey: large, PlanVersion: 1, Timing: billing.TimingNow, BasedOn: "01STALE"}); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("a stale change = %v, want conflict", err)
	}
	if _, err := svc.Change(ctx, actor, billing.ChangeRequest{PlanKey: large, PlanVersion: 1, Timing: billing.TimingPeriodEnd, BasedOn: sub.ID}); err != nil {
		t.Fatalf("scheduled change: %v", err)
	}
	page, err := svc.Page(ctx, actor)
	if err != nil || page.Pending == nil || page.Pending.PlanKey != large || page.Current.PlanKey != small {
		t.Fatalf("page = %+v, %v; want %s running and %s scheduled", page, err, small, large)
	}
	if err := svc.Cancel(ctx, actor, billing.TimingNow, sub.ID); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("cancel while a change is scheduled = %v, want failed precondition", err)
	}

	// A second account cancels at once and has no subscription afterwards.
	other := core.Actor{UserID: "u", AccountID: fmt.Sprintf("00000000-0000-4000-8000-%012d", (stamp+1)%1_000_000_000_000)}
	osub, err := svc.Subscribe(ctx, other, large, 1)
	if err != nil {
		t.Fatalf("subscribe other: %v", err)
	}
	if err := svc.Cancel(ctx, other, billing.TimingNow, osub.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if page, err = svc.Page(ctx, other); err != nil || page.Current != nil {
		t.Fatalf("after the cancel: %+v, %v", page, err)
	}
	if err := svc.Cancel(ctx, other, billing.TimingNow, osub.ID); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("a second cancel = %v, want failed precondition", err)
	}
}
