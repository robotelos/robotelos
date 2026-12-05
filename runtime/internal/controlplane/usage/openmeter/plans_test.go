// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package openmeter_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/billing"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/usage/openmeter"
)

func newPlanClient(t *testing.T, h http.HandlerFunc) *openmeter.Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := openmeter.New(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAPlanIsSentAsABaseFeeAndACreditsRateCardAndReadBack(t *testing.T) {
	var sent map[string]any
	c := newPlanClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/plans" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&sent)
		sent["id"], sent["version"], sent["status"] = "p1", 1, "draft"
		_ = json.NewEncoder(w).Encode(sent)
	})
	got, err := c.CreatePlan(t.Context(), billing.Plan{Key: "pro", Name: "Pro", Currency: "EUR", BaseFee: "49", IncludedCredits: 100000, CreditPrice: "0.0002"})
	if err != nil {
		t.Fatal(err)
	}
	if sent["currency"] != "EUR" || sent["billingCadence"] != "P1M" {
		t.Errorf("sent = %v", sent)
	}
	if got.BaseFee != "49" || got.IncludedCredits != 100000 || got.CreditPrice != "0.0002" || got.Status != "draft" || got.Version != 1 {
		t.Errorf("read back = %+v", got)
	}
}

func TestAPlanWithoutAFeeSendsNoBaseFeeCard(t *testing.T) {
	var cards int
	c := newPlanClient(t, func(w http.ResponseWriter, r *http.Request) {
		var p struct {
			Phases []struct {
				RateCards []json.RawMessage `json:"rateCards"`
			} `json:"phases"`
		}
		_ = json.NewDecoder(r.Body).Decode(&p)
		cards = len(p.Phases[0].RateCards)
		_, _ = w.Write([]byte(`{"id":"p1","key":"free","name":"Free","version":1,"status":"draft","phases":[]}`))
	})
	if _, err := c.CreatePlan(t.Context(), billing.Plan{Key: "free", Name: "Free", Currency: "EUR", BaseFee: "0", IncludedCredits: 1000}); err != nil {
		t.Fatal(err)
	}
	if cards != 1 {
		t.Errorf("rate cards = %d, want only the credits card", cards)
	}
}

func TestTheLifecycleCallsTheIdOfTheVersionNamed(t *testing.T) {
	var paths []string
	c := newPlanClient(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"totalCount":2,"items":[{"id":"v1","key":"pro","version":1,"status":"active","phases":[]},{"id":"v2","key":"pro","version":2,"status":"draft","phases":[]}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"x","key":"pro","version":2,"status":"active","phases":[]}`))
	})
	if _, err := c.PublishPlan(t.Context(), "pro", 2); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ArchivePlan(t.Context(), "pro", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := c.NewVersion(t.Context(), "pro"); err != nil {
		t.Fatal(err)
	}
	want := []string{"GET /api/v1/plans", "POST /api/v1/plans/v2/publish", "GET /api/v1/plans", "POST /api/v1/plans/v1/archive", "GET /api/v1/plans", "POST /api/v1/plans/v2/next"}
	if len(paths) != len(want) {
		t.Fatalf("paths = %v", paths)
	}
	for i := range want {
		if paths[i] != want[i] {
			t.Errorf("call %d = %s, want %s", i, paths[i], want[i])
		}
	}
}

func TestACatalogRefusalCarriesItsReasonAndAnOutageIsUnavailable(t *testing.T) {
	status := http.StatusBadRequest
	c := newPlanClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"totalCount":1,"items":[{"id":"v1","key":"pro","version":1,"status":"draft","phases":[]}]}`))
			return
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"detail":"validation error: only Plans in [draft scheduled] can be updated"}`))
	})
	_, err := c.PublishPlan(t.Context(), "pro", 1)
	if !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("err = %v, want failed precondition", err)
	}
	if _, err := c.GetPlan(t.Context(), "none", 0); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("an unknown key = %v, want not found", err)
	}
	status = http.StatusBadGateway
	if _, err := c.PublishPlan(t.Context(), "pro", 1); !errors.Is(err, billing.ErrUnavailable) {
		t.Errorf("a 502 = %v, want unavailable", err)
	}
}

func TestListPlansPagesThroughEveryVersionAndUpdateSendsTheDraftToItsId(t *testing.T) {
	var put string
	c := newPlanClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Query().Get("page") == "1":
			_, _ = w.Write([]byte(`{"totalCount":3,"items":[{"id":"a","key":"a","version":1,"status":"active","phases":[]},{"id":"b","key":"b","version":1,"status":"draft","phases":[]}]}`))
		case r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"totalCount":3,"items":[{"id":"c","key":"b","version":2,"status":"draft","phases":[]}]}`))
		default:
			put = r.Method + " " + r.URL.Path
			_, _ = w.Write([]byte(`{"id":"c","key":"b","version":2,"status":"draft","phases":[]}`))
		}
	})
	all, err := c.ListPlans(t.Context())
	if err != nil || len(all) != 3 {
		t.Fatalf("list = %d plans, %v; want all 3 over two pages", len(all), err)
	}
	if _, err := c.UpdatePlan(t.Context(), billing.Plan{Key: "b", Version: 2, Name: "B", Currency: "EUR"}); err != nil {
		t.Fatal(err)
	}
	if put != "PUT /api/v1/plans/c" {
		t.Errorf("update went to %q, want the id of version 2", put)
	}
	if _, err := c.UpdatePlan(t.Context(), billing.Plan{Key: "b", Version: 9}); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("update of a version that does not exist = %v, want not found", err)
	}
}

func TestACatalogConflictAndAnUnreadableRefusalAreMapped(t *testing.T) {
	status, body := http.StatusConflict, `{}`
	c := newPlanClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	})
	if _, err := c.CreatePlan(t.Context(), billing.Plan{Key: "a"}); !errors.Is(err, core.ErrConflict) {
		t.Errorf("409 = %v, want conflict", err)
	}
	status, body = http.StatusBadRequest, `not json`
	_, err := c.CreatePlan(t.Context(), billing.Plan{Key: "a"})
	if !errors.Is(err, core.ErrFailedPrecondition) || err == nil || !strings.Contains(err.Error(), "refused") {
		t.Errorf("a 400 with no reason = %v, want a failed precondition that says the catalog refused", err)
	}
	status = http.StatusForbidden
	if _, err = c.CreatePlan(t.Context(), billing.Plan{Key: "a"}); err == nil || errors.Is(err, core.ErrConflict) || errors.Is(err, billing.ErrUnavailable) {
		t.Errorf("a 403 = %v, want a plain error", err)
	}
}

func TestAnUnreachableCatalogIsUnavailableOnEveryCall(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	c, _ := openmeter.New(srv.URL, nil)
	srv.Close()
	for name, call := range map[string]func() error{
		"list":    func() error { _, err := c.ListPlans(t.Context()); return err },
		"get":     func() error { _, err := c.GetPlan(t.Context(), "a", 0); return err },
		"create":  func() error { _, err := c.CreatePlan(t.Context(), billing.Plan{Key: "a"}); return err },
		"update":  func() error { _, err := c.UpdatePlan(t.Context(), billing.Plan{Key: "a", Version: 1}); return err },
		"publish": func() error { _, err := c.PublishPlan(t.Context(), "a", 1); return err },
		"archive": func() error { _, err := c.ArchivePlan(t.Context(), "a", 1); return err },
		"next":    func() error { _, err := c.NewVersion(t.Context(), "a"); return err },
	} {
		if err := call(); !errors.Is(err, billing.ErrUnavailable) {
			t.Errorf("%s = %v, want unavailable", name, err)
		}
	}
}

func TestAPlanWithOnlyFractionalZeroFeeHasNoBaseFeeCard(t *testing.T) {
	var cards int
	c := newPlanClient(t, func(w http.ResponseWriter, r *http.Request) {
		var p struct {
			Phases []struct {
				RateCards []json.RawMessage `json:"rateCards"`
			} `json:"phases"`
		}
		_ = json.NewDecoder(r.Body).Decode(&p)
		cards = len(p.Phases[0].RateCards)
		_, _ = w.Write([]byte(`{"id":"p","key":"f","name":"F","version":1,"status":"draft","phases":[]}`))
	})
	for _, fee := range []string{"", "0", "0.00", "00"} {
		if _, err := c.CreatePlan(t.Context(), billing.Plan{Key: "f", Name: "F", Currency: "EUR", BaseFee: fee}); err != nil || cards != 1 {
			t.Errorf("fee %q: cards = %d, err = %v; want only the credits card", fee, cards, err)
		}
	}
	if _, err := c.CreatePlan(t.Context(), billing.Plan{Key: "f", Name: "F", Currency: "EUR", BaseFee: "0.01"}); err != nil || cards != 2 {
		t.Errorf("fee 0.01: cards = %d, err = %v; want two", cards, err)
	}
}
