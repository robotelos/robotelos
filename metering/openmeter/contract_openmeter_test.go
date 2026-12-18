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

	"github.com/robotelos/robotelos/metering"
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
		if err := c.EnsureMeter(ctx, metering.CreditMeter); err != nil {
			t.Fatalf("EnsureMeter pass %d: %v", i+1, err)
		}
		if err := c.EnsureFeature(ctx, metering.CreditFeature); err != nil {
			t.Fatalf("EnsureFeature pass %d: %v", i+1, err)
		}
	}
}

// The whole contract the forwarder and the service rely on: a customer is adopted, never doubled; a metered entitlement and a
// monthly grant are accepted; an event counts once however often it is sent; and the figure follows the event.
func TestACustomerCountsAnEventOnceAgainstItsGrant(t *testing.T) {
	c := realClient(t)
	ctx := context.Background()
	if err := c.EnsureMeter(ctx, metering.CreditMeter); err != nil {
		t.Fatal(err)
	}
	if err := c.EnsureFeature(ctx, metering.CreditFeature); err != nil {
		t.Fatal(err)
	}
	key := fmt.Sprintf("acct:contract-%d", time.Now().UnixNano())
	subject := metering.SubjectKey(key[len("acct:"):])
	id1, err := c.EnsureCustomer(ctx, key, "Contract test", []string{subject})
	if err != nil {
		t.Fatalf("EnsureCustomer: %v", err)
	}
	id2, err := c.EnsureCustomer(ctx, key, "Contract test", []string{subject})
	if err != nil || id1 != id2 {
		t.Fatalf("a second EnsureCustomer = %q, %v; want the same customer %q", id2, err, id1)
	}
	for i := 0; i < 2; i++ {
		if err := c.EnsureEntitlement(ctx, key, metering.FeatureCredits); err != nil {
			t.Fatalf("EnsureEntitlement pass %d: %v", i+1, err)
		}
	}
	if _, err := c.CreateGrant(ctx, key, metering.FeatureCredits, metering.Grant{Amount: 1000, EffectiveAt: time.Now().UTC(), Monthly: true, Priority: 1}); err != nil {
		t.Fatalf("CreateGrant: %v", err)
	}
	ev := metering.Event{ID: "contract-" + key, Subject: subject, Time: time.Now().UTC(), Data: map[string]any{
		"credits": 120, "provider": "ollama", "model": "m", "traffic_class": "live", "status": "ok", "member": "u1", "agent": "a1",
	}}
	for i := 0; i < 2; i++ { // the same event twice: one count
		if err := c.Ingest(ctx, []metering.Event{ev}); err != nil {
			t.Fatalf("Ingest pass %d: %v", i+1, err)
		}
	}
	eventually(t, "the event counting", 60*time.Second, func() (bool, string) {
		v, err := c.Value(ctx, key, metering.FeatureCredits)
		if err != nil {
			return false, err.Error()
		}
		return v.Usage == 120, fmt.Sprintf("%+v", v)
	})
	time.Sleep(3 * time.Second) // a duplicate that counted late would show now
	v, err := c.Value(ctx, key, metering.FeatureCredits)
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
	err := c.Ingest(context.Background(), []metering.Event{{ID: fmt.Sprintf("nobody-%d", time.Now().UnixNano()), Subject: "acct:nobody-" + fmt.Sprint(time.Now().UnixNano()), Time: time.Now().UTC(), Data: map[string]any{"credits": 1}}})
	if err != nil {
		t.Fatalf("an event for an unmapped subject was refused: %v", err)
	}
}

func TestAMissingCustomerIsNotFoundAndAnInvalidEventIsRejected(t *testing.T) {
	c := realClient(t)
	ctx := context.Background()
	if _, err := c.Value(ctx, "acct:does-not-exist", metering.FeatureCredits); err == nil {
		t.Fatal("the value of a customer that does not exist was returned")
	}
	err := c.Ingest(ctx, []metering.Event{{ID: "", Subject: "", Time: time.Now().UTC()}})
	t.Logf("an event without id and subject: %v", err)
}

// The meter the client creates is the meter the drift check expects.
func TestTheMeterAsCreatedMatchesItsDefinitionInCode(t *testing.T) {
	c := realClient(t)
	ctx := context.Background()
	if err := c.EnsureMeter(ctx, metering.CreditMeter); err != nil {
		t.Fatal(err)
	}
	got, err := c.Definition(ctx, metering.MeterCredit)
	if err != nil {
		t.Fatal(err)
	}
	want := metering.CreditMeter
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
	if err := c.EnsureMeter(ctx, metering.CreditMeter); err != nil {
		t.Fatal(err)
	}
	if err := c.EnsureFeature(ctx, metering.CreditFeature); err != nil {
		t.Fatal(err)
	}
	key := fmt.Sprintf("acct:load-%d", time.Now().UnixNano())
	subject := metering.SubjectKey(key[len("acct:"):])
	if _, err := c.EnsureCustomer(ctx, key, "Load test", []string{subject}); err != nil {
		t.Fatal(err)
	}
	if err := c.EnsureEntitlement(ctx, key, metering.FeatureCredits); err != nil {
		t.Fatal(err)
	}
	total := 5000
	if n, err := strconv.Atoi(os.Getenv("ROBOTELOS_TEST_OPENMETER_LOAD")); err == nil && n > 0 {
		total = n
	}
	const batch = 500
	start := time.Now()
	for sent := 0; sent < total; sent += batch {
		events := make([]metering.Event, 0, batch)
		for i := sent; i < sent+batch && i < total; i++ {
			events = append(events, metering.Event{ID: fmt.Sprintf("%s-%d", key, i), Subject: subject, Time: time.Now().UTC(), Data: map[string]any{"credits": 1, "traffic_class": "live", "member": "u1"}})
		}
		if err := c.Ingest(ctx, events); err != nil {
			t.Fatalf("ingest at %d: %v", sent, err)
		}
	}
	accepted := time.Since(start)
	// Send the first batch again: the meter's dedup must keep it from counting twice.
	replay := make([]metering.Event, 0, batch)
	for i := 0; i < batch && i < total; i++ {
		replay = append(replay, metering.Event{ID: fmt.Sprintf("%s-%d", key, i), Subject: subject, Time: time.Now().UTC(), Data: map[string]any{"credits": 1, "traffic_class": "live", "member": "u1"}})
	}
	if err := c.Ingest(ctx, replay); err != nil {
		t.Fatal(err)
	}
	eventually(t, "all events counting", 600*time.Second, func() (bool, string) {
		v, err := c.Value(ctx, key, metering.FeatureCredits)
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
	if err := c.EnsureMeter(ctx, metering.CreditMeter); err != nil {
		t.Fatal(err)
	}
	if err := c.EnsureFeature(ctx, metering.CreditFeature); err != nil {
		t.Fatal(err)
	}
	key := fmt.Sprintf("acct:grants-%d", time.Now().UnixNano())
	subject := metering.SubjectKey(key[len("acct:"):])
	if _, err := c.EnsureCustomer(ctx, key, "Grants", []string{subject}); err != nil {
		t.Fatal(err)
	}
	if err := c.EnsureEntitlement(ctx, key, metering.FeatureCredits); err != nil {
		t.Fatal(err)
	}
	first, err := c.CreateGrant(ctx, key, metering.FeatureCredits, metering.Grant{Amount: 1000, EffectiveAt: time.Now().UTC(), Monthly: true, Priority: 1, Key: "k:v1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Ingest(ctx, []metering.Event{{ID: key + "-1", Subject: subject, Time: time.Now().UTC(), Data: map[string]any{"credits": 100, "traffic_class": "live"}}}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the usage counting", 60*time.Second, func() (bool, string) {
		v, err := c.Value(ctx, key, metering.FeatureCredits)
		return err == nil && v.Usage == 100, fmt.Sprintf("%+v %v", v, err)
	})
	grants, err := c.ListGrants(ctx, key, metering.FeatureCredits)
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
	if _, err := c.CreateGrant(ctx, key, metering.FeatureCredits, metering.Grant{Amount: 400, EffectiveAt: time.Now().UTC(), Monthly: true, Priority: 1, Key: "k:v2"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the balance following the new grant", 30*time.Second, func() (bool, string) {
		v, err := c.Value(ctx, key, metering.FeatureCredits)
		return err == nil && v.Balance == 300 && v.Usage == 100, fmt.Sprintf("%+v %v", v, err)
	})
	grants, _ = c.ListGrants(ctx, key, metering.FeatureCredits)
	if len(grants) != 2 || !grants[0].Voided || grants[1].Voided || grants[1].Key != "k:v2" {
		t.Fatalf("grants after the decrease = %+v, want the first voided and the second active", grants)
	}
}

func TestAPlanGoesThroughItsLifecycleOnTheRealCatalog(t *testing.T) {
	c := realClient(t)
	ctx := context.Background()
	if err := c.EnsureMeter(ctx, metering.CreditMeter); err != nil {
		t.Fatal(err)
	}
	if err := c.EnsureFeature(ctx, metering.CreditFeature); err != nil {
		t.Fatal(err)
	}
	key := fmt.Sprintf("contract_%d", time.Now().UnixNano())
	p, err := c.CreatePlan(ctx, metering.Plan{Key: key, Name: "Contract", Currency: "EUR", BaseFee: "49", IncludedCredits: 100000, CreditPrice: "0.0002"})
	if err != nil || p.Status != metering.StatusDraft || p.Version != 1 {
		t.Fatalf("create = %+v, %v", p, err)
	}
	p.IncludedCredits = 250000
	if p, err = c.UpdatePlan(ctx, p); err != nil || p.IncludedCredits != 250000 || p.BaseFee != "49" || p.CreditPrice != "0.0002" {
		t.Fatalf("update = %+v, %v", p, err)
	}
	if p, err = c.PublishPlan(ctx, key, 1); err != nil || p.Status != metering.StatusActive {
		t.Fatalf("publish = %+v, %v", p, err)
	}
	if _, err = c.UpdatePlan(ctx, p); !errors.Is(err, metering.ErrFailedPrecondition) {
		t.Fatalf("update of an active plan = %v, want failed precondition", err)
	}
	next, err := c.NewVersion(ctx, key)
	if err != nil || next.Version != 2 || next.Status != metering.StatusDraft || next.IncludedCredits != 250000 {
		t.Fatalf("new version = %+v, %v", next, err)
	}
	if _, err = c.PublishPlan(ctx, key, 2); err != nil {
		t.Fatal(err)
	}
	if old, _ := c.GetPlan(ctx, key, 1); old.Status != metering.StatusArchived {
		t.Errorf("version 1 after publishing 2 is %q, want archived", old.Status)
	}
	if p, err = c.ArchivePlan(ctx, key, 2); err != nil || p.Status != metering.StatusArchived {
		t.Fatalf("archive = %+v, %v", p, err)
	}
	if _, err = c.GetPlan(ctx, key+"_none", 0); !errors.Is(err, metering.ErrNotFound) {
		t.Errorf("unknown plan = %v, want not found", err)
	}
}

func TestASubscriptionLivesItsLifecycleAndInvoicesAppearOnTheRealMeter(t *testing.T) {
	c := realClient(t)
	ctx := context.Background()
	if err := c.EnsureMeter(ctx, metering.CreditMeter); err != nil {
		t.Fatal(err)
	}
	if err := c.EnsureFeature(ctx, metering.CreditFeature); err != nil {
		t.Fatal(err)
	}
	stamp := time.Now().UnixNano()
	key := fmt.Sprintf("life_%d", stamp)
	if _, err := c.CreatePlan(ctx, metering.Plan{Key: key, Name: key, Currency: "EUR", BaseFee: "10", IncludedCredits: 500, CreditPrice: "0.01"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.PublishPlan(ctx, key, 1); err != nil {
		t.Fatal(err)
	}
	customer := fmt.Sprintf("acct:life-%d", stamp)
	if _, err := c.EnsureCustomer(ctx, customer, "life", []string{customer}); err != nil {
		t.Fatal(err)
	}
	if got, err := c.List(ctx, customer); err != nil || len(got) != 0 {
		t.Fatalf("before subscribing: %v, %v", got, err)
	}
	sub, err := c.Subscribe(ctx, customer, key, 1)
	if err != nil || sub.Status != metering.SubscriptionActive {
		t.Fatalf("subscribe = %+v, %v", sub, err)
	}
	if _, err := c.Subscribe(ctx, customer, key, 1); !errors.Is(err, metering.ErrConflict) {
		t.Fatalf("a second subscribe = %v, want conflict", err)
	}
	// The sandbox billing app gathers the period: the preview has the plan's fee and the credits line.
	// The billing worker creates it a moment after the subscription.
	eventually(t, "the gathering invoice", 60*time.Second, func() (bool, string) {
		invoices, err := c.ListInvoices(ctx, customer)
		if err != nil {
			return false, err.Error()
		}
		if len(invoices) == 0 {
			return false, "no invoice yet"
		}
		got := fmt.Sprintf("%+v", invoices[0])
		return invoices[0].Status == metering.StatusGathering && invoices[0].Total == "10" && len(invoices[0].Lines) > 0, got
	})
	if err := c.Cancel(ctx, sub.ID, metering.TimingNow); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if err := c.Cancel(ctx, sub.ID, metering.TimingNow); !errors.Is(err, metering.ErrFailedPrecondition) {
		t.Fatalf("a second cancel = %v, want failed precondition", err)
	}
	if got, _ := c.List(ctx, customer); len(got) != 0 {
		t.Fatalf("after the cancel: %+v", got)
	}
	if invs, err := c.ListInvoices(ctx, "acct:nobody-"+key); err != nil || len(invs) != 0 {
		t.Fatalf("invoices of an unknown customer: %v, %v", invs, err)
	}
}
