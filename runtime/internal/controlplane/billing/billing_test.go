// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package billing_test

import (
	"context"
	"errors"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/billing"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/billing/billingtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

const admin = "u-admin"

func newService(t *testing.T) (*billing.Service, *billingtest.Catalog) {
	t.Helper()
	c := billingtest.New()
	s, err := billing.NewService(c, func(id string) bool { return id == admin })
	if err != nil {
		t.Fatal(err)
	}
	return s, c
}

func pro() billing.Plan {
	return billing.Plan{Key: "pro", Name: "Pro", Currency: "EUR", BaseFee: "49", IncludedCredits: 100000, CreditPrice: "0.0002"}
}

func TestOnlyAPlatformAdministratorManagesPlans(t *testing.T) {
	s, c := newService(t)
	ctx := context.Background()
	if _, err := s.CreatePlan(ctx, "u-other", pro()); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("create by a non-administrator = %v, want forbidden", err)
	}
	if _, err := s.ListPlans(ctx, "u-other"); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("list by a non-administrator = %v, want forbidden", err)
	}
	if c.Calls() != 0 {
		t.Errorf("the catalog was called %d times before the refusal", c.Calls())
	}
}

func TestAPlanNeedsAKeyANameAndACurrency(t *testing.T) {
	s, _ := newService(t)
	for name, mutate := range map[string]func(*billing.Plan){
		"no key":           func(p *billing.Plan) { p.Key = "" },
		"bad key":          func(p *billing.Plan) { p.Key = "Pro Plan!" },
		"no name":          func(p *billing.Plan) { p.Name = "" },
		"no currency":      func(p *billing.Plan) { p.Currency = "" },
		"lower case":       func(p *billing.Plan) { p.Currency = "eur" },
		"negative credits": func(p *billing.Plan) { p.IncludedCredits = -1 },
		"bad fee":          func(p *billing.Plan) { p.BaseFee = "ten" },
		"negative fee":     func(p *billing.Plan) { p.BaseFee = "-1" },
		"bad credit price": func(p *billing.Plan) { p.CreditPrice = "1,5" },
	} {
		p := pro()
		mutate(&p)
		if _, err := s.CreatePlan(context.Background(), admin, p); !errors.Is(err, core.ErrInvalid) {
			t.Errorf("%s: err = %v, want invalid", name, err)
		}
	}
}

func TestADraftIsEditedPublishedAndThenOnlyASuccessorIsEdited(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	p, err := s.CreatePlan(ctx, admin, pro())
	if err != nil || p.Version != 1 || p.Status != billing.StatusDraft {
		t.Fatalf("create = %+v, %v; want draft version 1", p, err)
	}
	p.IncludedCredits = 250000
	p, err = s.UpdatePlan(ctx, admin, p, 1)
	if err != nil || p.IncludedCredits != 250000 {
		t.Fatalf("update = %+v, %v", p, err)
	}
	if p, err = s.PublishPlan(ctx, admin, "pro", 1); err != nil || p.Status != billing.StatusActive {
		t.Fatalf("publish = %+v, %v; want active", p, err)
	}
	if _, err = s.UpdatePlan(ctx, admin, p, 1); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("editing a published plan = %v, want failed precondition", err)
	}
	next, err := s.NewVersion(ctx, admin, "pro")
	if err != nil || next.Version != 2 || next.Status != billing.StatusDraft || next.IncludedCredits != 250000 {
		t.Fatalf("new version = %+v, %v; want draft 2 with the credits of 1", next, err)
	}
	if _, err = s.NewVersion(ctx, admin, "pro"); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("a second draft = %v, want failed precondition", err)
	}
}

func TestAnUpdateOfAMovedVersionIsRefused(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	p, _ := s.CreatePlan(ctx, admin, pro())
	if _, err := s.UpdatePlan(ctx, admin, p, 7); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("update on version 7 of a plan at 1 = %v, want conflict", err)
	}
}

func TestAnUnknownPlanIsNotFoundAndAnArchivedPlanStaysListed(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	if _, err := s.GetPlan(ctx, admin, "none", 0); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("get = %v, want not found", err)
	}
	_, _ = s.CreatePlan(ctx, admin, pro())
	_, _ = s.PublishPlan(ctx, admin, "pro", 1)
	if p, err := s.ArchivePlan(ctx, admin, "pro", 1); err != nil || p.Status != billing.StatusArchived {
		t.Fatalf("archive = %+v, %v", p, err)
	}
	if list, _ := s.ListPlans(ctx, admin); len(list) != 1 || list[0].Status != billing.StatusArchived {
		t.Errorf("list = %+v, want the archived plan", list)
	}
}

func TestAnUnavailableCatalogIsReportedAsSuch(t *testing.T) {
	s, c := newService(t)
	c.Fail(billing.ErrUnavailable)
	if _, err := s.ListPlans(context.Background(), admin); !errors.Is(err, billing.ErrUnavailable) {
		t.Fatalf("err = %v, want unavailable", err)
	}
}

func TestTheCurrencyOfAPlanIsFixedAtCreation(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	p, _ := s.CreatePlan(ctx, admin, pro())
	p.Currency = "USD"
	if _, err := s.UpdatePlan(ctx, admin, p, 1); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("a currency change = %v, want invalid", err)
	}
}

func TestAServiceNeedsACatalogAndAnAdministratorCheck(t *testing.T) {
	if _, err := billing.NewService(nil, func(string) bool { return true }); err == nil {
		t.Error("a service with no catalog was built")
	}
	if _, err := billing.NewService(billingtest.New(), nil); err == nil {
		t.Error("a service with no administrator check was built")
	}
}

func TestEveryOperationRefusesAnEmptyUserAndANonAdministrator(t *testing.T) {
	s, c := newService(t)
	ctx := context.Background()
	for _, user := range []string{"", "u-other"} {
		calls := map[string]func() error{
			"get":     func() error { _, err := s.GetPlan(ctx, user, "pro", 0); return err },
			"update":  func() error { _, err := s.UpdatePlan(ctx, user, pro(), 1); return err },
			"publish": func() error { _, err := s.PublishPlan(ctx, user, "pro", 1); return err },
			"archive": func() error { _, err := s.ArchivePlan(ctx, user, "pro", 1); return err },
			"version": func() error { _, err := s.NewVersion(ctx, user, "pro"); return err },
		}
		for name, call := range calls {
			if err := call(); !errors.Is(err, core.ErrForbidden) {
				t.Errorf("%s by %q = %v, want forbidden", name, user, err)
			}
		}
	}
	if c.Calls() != 0 {
		t.Errorf("the catalog was called %d times", c.Calls())
	}
}

func TestAnUnknownPlanIsNotFoundForUpdateAndNewVersion(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	if _, err := s.UpdatePlan(ctx, admin, pro(), 1); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("update = %v, want not found", err)
	}
	if _, err := s.NewVersion(ctx, admin, "none"); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("new version = %v, want not found", err)
	}
}

func TestPublishingASecondVersionArchivesTheFirstAndAnArchivedPlanCannotBePublishedAgain(t *testing.T) {
	s, c := newService(t)
	ctx := context.Background()
	_, _ = s.CreatePlan(ctx, admin, pro())
	_, _ = s.PublishPlan(ctx, admin, "pro", 1)
	_, _ = s.NewVersion(ctx, admin, "pro")
	_, _ = s.PublishPlan(ctx, admin, "pro", 2)
	if v1, _ := c.GetPlan(ctx, "pro", 1); v1.Status != billing.StatusArchived {
		t.Errorf("version 1 = %q, want archived", v1.Status)
	}
	if _, err := s.PublishPlan(ctx, admin, "pro", 1); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Errorf("publishing an archived version = %v, want failed precondition", err)
	}
	if _, err := s.ArchivePlan(ctx, admin, "pro", 1); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Errorf("archiving an archived version = %v, want failed precondition", err)
	}
	if _, err := s.PublishPlan(ctx, admin, "pro", 9); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("publishing a version that does not exist = %v, want not found", err)
	}
}

func TestAKeyOrCurrencyOrFeeAtTheLimitsOfTheRules(t *testing.T) {
	long := make([]byte, 64)
	for i := range long {
		long[i] = 'a'
	}
	for name, tc := range map[string]struct {
		mutate func(*billing.Plan)
		valid  bool
	}{
		"63 character key":    {func(p *billing.Plan) { p.Key = string(long[:63]) }, true},
		"64 character key":    {func(p *billing.Plan) { p.Key = string(long) }, false},
		"key with dash":       {func(p *billing.Plan) { p.Key = "pro-eu_2" }, true},
		"key starting dash":   {func(p *billing.Plan) { p.Key = "-pro" }, false},
		"no fee":              {func(p *billing.Plan) { p.BaseFee = "" }, true},
		"zero credits":        {func(p *billing.Plan) { p.IncludedCredits = 0 }, true},
		"fractional fee":      {func(p *billing.Plan) { p.BaseFee = "49.90" }, true},
		"ten decimals":        {func(p *billing.Plan) { p.CreditPrice = "0.0000000001" }, true},
		"eleven decimals":     {func(p *billing.Plan) { p.CreditPrice = "0.00000000001" }, false},
		"trailing dot":        {func(p *billing.Plan) { p.BaseFee = "49." }, false},
		"two letter currency": {func(p *billing.Plan) { p.Currency = "EU" }, false},
	} {
		s, _ := newService(t)
		p := pro()
		tc.mutate(&p)
		_, err := s.CreatePlan(context.Background(), admin, p)
		if (err == nil) != tc.valid {
			t.Errorf("%s: err = %v, valid = %v", name, err, tc.valid)
		}
	}
}
