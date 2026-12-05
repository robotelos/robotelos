// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package openmeter_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/billing"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/usage"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/usage/openmeter"
)

var _ billing.SubscriptionStore = (*openmeter.Client)(nil)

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
	if len(got) != 3 || got[2].ID != "s5" || got[2].Status != billing.SubscriptionActive || got[2].ActiveTo.IsZero() {
		t.Fatalf("a cancelled subscription that runs to the period end is still active: %+v", got)
	}
	if got[0].ID != "s1" || got[0].PlanKey != "pro" || got[0].PlanVersion != 2 || got[0].Status != billing.SubscriptionActive ||
		got[1].ID != "s2" || got[1].Status != billing.SubscriptionScheduled || got[0].ActiveFrom.IsZero() {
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
	for timing, want := range map[string]string{billing.TimingNow: "immediate", billing.TimingPeriodEnd: "next_billing_cycle"} {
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
	if err := c.Cancel(t.Context(), "s1", billing.TimingPeriodEnd); err != nil {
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
		{http.StatusNotFound, `{}`, core.ErrNotFound},
		{http.StatusConflict, `{"detail":"only one subscription"}`, core.ErrConflict},
		{http.StatusBadRequest, `{"detail":"plan is not active"}`, core.ErrFailedPrecondition},
		{http.StatusForbidden, `{"detail":"transition cancel in state inactive not allowed"}`, core.ErrFailedPrecondition},
		{http.StatusInternalServerError, `{}`, billing.ErrUnavailable},
		{http.StatusBadGateway, `{}`, billing.ErrUnavailable},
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
	if _, err := bad.List(t.Context(), "acct:a1"); !errors.Is(err, billing.ErrUnavailable) {
		t.Fatalf("List = %v, want unavailable", err)
	}
}

func TestReleaseStandaloneDeletesTheEntitlementAndSaysWhetherThereWasOne(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   bool
	}{{http.StatusNoContent, true}, {http.StatusNotFound, false}} {
		c := newPlanClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodDelete || r.URL.Path != "/api/v2/customers/acct:a1/entitlements/"+usage.FeatureCredits {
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
	if _, err := c.ReleaseStandalone(t.Context(), "acct:a1"); !errors.Is(err, core.ErrFailedPrecondition) {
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
