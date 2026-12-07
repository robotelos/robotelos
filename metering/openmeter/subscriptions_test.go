// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package openmeter_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/metering"
	"github.com/robotelos/robotelos/metering/openmeter"
)

var _ metering.SubscriptionStore = (*openmeter.Client)(nil)

func mustClient(t *testing.T, url string) *openmeter.Client {
	t.Helper()
	c, err := openmeter.New(url, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestListReadsActiveAndScheduledSubscriptionsAndSkipsTheRest(t *testing.T) {
	c := newPlanClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/customers/acct:a1/subscriptions" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"items":[
			{"id":"s1","status":"active","plan":{"key":"pro","version":2},"activeFrom":"2026-12-01T00:00:00Z"},
			{"id":"s2","status":"scheduled","plan":{"key":"team","version":1},"activeFrom":"2027-01-01T00:00:00Z"},
			{"id":"s3","status":"inactive","plan":{"key":"free","version":1},"activeFrom":"2026-11-01T00:00:00Z","activeTo":"2026-12-01T00:00:00Z"},
			{"id":"s4","status":"canceled","plan":{"key":"free","version":1},"activeFrom":"2026-10-01T00:00:00Z"},
			{"id":"s5","status":"canceled","plan":{"key":"pro","version":1},"activeFrom":"2026-10-01T00:00:00Z","activeTo":"2999-01-01T00:00:00Z"},
			{"id":"s6","status":"canceled","plan":{"key":"pro","version":1},"activeFrom":"2026-09-01T00:00:00Z","activeTo":"2026-10-01T00:00:00Z"}],"totalCount":6}`))
	})
	got, err := c.List(t.Context(), "acct:a1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[2].ID != "s5" || got[2].Status != metering.SubscriptionActive || got[2].ActiveTo.IsZero() {
		t.Fatalf("a cancelled subscription that runs to the period end is still active: %+v", got)
	}
	if got[0].ID != "s1" || got[0].PlanKey != "pro" || got[0].PlanVersion != 2 || got[0].Status != metering.SubscriptionActive ||
		got[1].ID != "s2" || got[1].Status != metering.SubscriptionScheduled || got[0].ActiveFrom.IsZero() {
		t.Fatalf("got = %+v", got)
	}
}

func TestListOfAnUnknownCustomerIsEmptyAndNotAnError(t *testing.T) {
	c := newPlanClient(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"title":"Not Found"}`, http.StatusNotFound)
	})
	got, err := c.List(t.Context(), "acct:none")
	if err != nil || len(got) != 0 {
		t.Fatalf("List = %v, %v; want none and no error", got, err)
	}
}

func TestSubscribeSendsTheCustomerAndThePlanVersion(t *testing.T) {
	var sent map[string]any
	c := newPlanClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/subscriptions" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&sent)
		_, _ = w.Write([]byte(`{"id":"s9","status":"active","plan":{"key":"pro","version":3},"activeFrom":"2026-12-05T10:00:00Z"}`))
	})
	got, err := c.Subscribe(t.Context(), "acct:a1", "pro", 3)
	if err != nil {
		t.Fatal(err)
	}
	plan, _ := sent["plan"].(map[string]any)
	if sent["customerKey"] != "acct:a1" || plan["key"] != "pro" || plan["version"] != float64(3) {
		t.Errorf("sent = %v", sent)
	}
	if got.ID != "s9" || got.PlanVersion != 3 {
		t.Errorf("got = %+v", got)
	}
}

func TestChangeMapsTheTimingAndReturnsTheNextSubscription(t *testing.T) {
	for timing, want := range map[string]string{metering.TimingNow: "immediate", metering.TimingPeriodEnd: "next_billing_cycle"} {
		var sent map[string]any
		c := newPlanClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v1/subscriptions/s1/change" {
				t.Errorf("path = %s", r.URL.Path)
			}
			_ = json.NewDecoder(r.Body).Decode(&sent)
			_, _ = w.Write([]byte(`{"current":{"id":"s1","status":"active","plan":{"key":"pro","version":1}},"next":{"id":"s2","status":"scheduled","plan":{"key":"team","version":2}}}`))
		})
		got, err := c.Change(t.Context(), "s1", "team", 2, timing)
		if err != nil {
			t.Fatal(err)
		}
		if sent["timing"] != want {
			t.Errorf("timing %q sent as %v, want %q", timing, sent["timing"], want)
		}
		if got.ID != "s2" || got.PlanKey != "team" {
			t.Errorf("got %+v, want the next subscription", got)
		}
	}
}

func TestCancelMapsTheTiming(t *testing.T) {
	var sent map[string]any
	c := newPlanClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/subscriptions/s1/cancel" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&sent)
		_, _ = w.Write([]byte(`{"id":"s1"}`))
	})
	if err := c.Cancel(t.Context(), "s1", metering.TimingPeriodEnd); err != nil {
		t.Fatal(err)
	}
	if sent["timing"] != "next_billing_cycle" {
		t.Errorf("sent = %v", sent)
	}
}

func TestSubscriptionErrorsAreStatedInTheWordsOfRobotelos(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   error
	}{
		{http.StatusNotFound, `{}`, metering.ErrNotFound},
		{http.StatusConflict, `{"detail":"only one subscription"}`, metering.ErrConflict},
		{http.StatusBadRequest, `{"detail":"plan is not active"}`, metering.ErrFailedPrecondition},
		{http.StatusForbidden, `{"detail":"transition cancel in state inactive not allowed"}`, metering.ErrFailedPrecondition},
		{http.StatusInternalServerError, `{}`, metering.ErrUnavailable},
		{http.StatusBadGateway, `{}`, metering.ErrUnavailable},
	}
	for _, tc := range cases {
		c := newPlanClient(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(tc.body))
		})
		_, err := c.Subscribe(t.Context(), "acct:a1", "pro", 1)
		if !errors.Is(err, tc.want) {
			t.Errorf("status %d: err = %v, want %v", tc.status, err, tc.want)
		}
		if tc.status == http.StatusForbidden && (err == nil || !strings.Contains(err.Error(), "not allowed")) {
			t.Errorf("the meter's reason is lost: %v", err)
		}
	}
}

func TestAnUnreachableMeterIsUnavailable(t *testing.T) {
	c := newPlanClient(t, func(http.ResponseWriter, *http.Request) {})
	if _, err := c.List(t.Context(), "x"); err != nil {
		t.Fatal(err) // reachable: an empty 200 is fine
	}
	bad := mustClient(t, "http://127.0.0.1:1")
	if _, err := bad.List(t.Context(), "acct:a1"); !errors.Is(err, metering.ErrUnavailable) {
		t.Fatalf("List = %v, want unavailable", err)
	}
}

func TestReleaseStandaloneDeletesTheEntitlementAndSaysWhetherThereWasOne(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   bool
	}{{http.StatusNoContent, true}, {http.StatusNotFound, false}} {
		c := newPlanClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodDelete || r.URL.Path != "/api/v2/customers/acct:a1/entitlements/"+metering.FeatureCredits {
				t.Errorf("request = %s %s", r.Method, r.URL.Path)
			}
			w.WriteHeader(tc.status)
		})
		got, err := c.ReleaseStandalone(t.Context(), "acct:a1")
		if err != nil || got != tc.want {
			t.Errorf("status %d: released = %v, %v; want %v", tc.status, got, err, tc.want)
		}
	}
}

func TestReleaseStandaloneOfAnEntitlementThatAPlanManagesIsAnError(t *testing.T) {
	c := newPlanClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"detail":"entitlement is managed by subscription"}`))
	})
	if _, err := c.ReleaseStandalone(t.Context(), "acct:a1"); !errors.Is(err, metering.ErrFailedPrecondition) {
		t.Fatalf("ReleaseStandalone = %v, want failed precondition", err)
	}
}

func TestRestoreStandaloneCreatesTheEntitlementAgain(t *testing.T) {
	var path string
	c := newPlanClient(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{}`))
	})
	if err := c.RestoreStandalone(t.Context(), "acct:a1"); err != nil {
		t.Fatal(err)
	}
	if path != "/api/v2/customers/acct:a1/entitlements" {
		t.Errorf("path = %s", path)
	}
}

func TestInvoicesAreReadForTheCustomerWithTheirLinesAndSandboxStatus(t *testing.T) {
	var paths []string
	c := newPlanClient(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.RequestURI())
		switch r.URL.Path {
		case "/api/v1/customers/acct:a1":
			_, _ = w.Write([]byte(`{"id":"cust1","key":"acct:a1"}`))
		case "/api/v1/billing/invoices":
			_, _ = w.Write([]byte(`{"totalCount":2,"items":[
			 {"id":"i1","number":"GATHER-1","status":"gathering","currency":"EUR","period":{"from":"2026-12-05T00:00:00Z","to":"2027-01-05T00:00:00Z"},"totals":{"total":"10"},
			  "lines":[{"type":"flat_fee","name":"Base","quantity":"1","totals":{"total":"10"},"period":{"from":"2026-12-05T00:00:00Z","to":"2027-01-05T00:00:00Z"}},{"type":"usage_based","name":"AI credits","featureKey":"ai_credits","quantity":"0","totals":{"total":"0"}},{"type":"usage_based","name":"Voice","featureKey":"voice_minutes","quantity":"3","totals":{"total":"1.19","taxesTotal":"0.19"}}]},
			 {"id":"i2","number":"INV-9","status":"paid","currency":"EUR","totals":{"total":"59.90"}}]}`))
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	})
	got, err := c.ListInvoices(t.Context(), "acct:a1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Number != "GATHER-1" || got[0].Total != "10" || len(got[0].Lines) != 3 || got[0].Lines[1].Feature != "ai_credits" || got[0].Lines[2].Feature != "voice_minutes" || got[0].Lines[2].Tax != "0.19" || got[0].Lines[1].Name != "AI credits" || got[0].Lines[0].Kind != "fee" || got[0].Lines[1].Kind != "usage" || got[1].Total != "59.90" || got[0].PeriodTo.IsZero() {
		t.Fatalf("got = %+v", got)
	}
	if len(paths) != 2 || !strings.Contains(paths[1], "customers=cust1") || !strings.Contains(paths[1], "expand=lines") {
		t.Errorf("requests = %v, want the invoices of customer cust1 with their lines", paths)
	}
}

func TestInvoicesOfAnUnknownCustomerAreNone(t *testing.T) {
	c := newPlanClient(t, func(w http.ResponseWriter, _ *http.Request) { http.Error(w, `{}`, http.StatusNotFound) })
	got, err := c.ListInvoices(t.Context(), "acct:none")
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestInvoicesPageThroughEveryPage(t *testing.T) {
	calls := 0
	c := newPlanClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/customers/acct:a1" {
			_, _ = w.Write([]byte(`{"id":"c"}`))
			return
		}
		calls++
		if r.URL.Query().Get("page") == "1" {
			_, _ = w.Write([]byte(`{"totalCount":2,"items":[{"id":"a","status":"paid"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"totalCount":2,"items":[{"id":"b","status":"paid"}]}`))
	})
	got, err := c.ListInvoices(t.Context(), "acct:a1")
	if err != nil || len(got) != 2 || calls != 2 {
		t.Fatalf("got %d invoices in %d calls, %v", len(got), calls, err)
	}
}

func TestInvoicesReportAnUnavailableMeteringService(t *testing.T) {
	c := newPlanClient(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	if _, err := c.ListInvoices(t.Context(), "acct:a1"); !errors.Is(err, metering.ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
}
