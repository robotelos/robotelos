// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package billing_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/metering/meteringtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/billing"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

func invoiceRig(t *testing.T, store *meteringtest.Invoices) *billing.Subscriptions {
	t.Helper()
	svc, err := billing.NewSubscriptions(billing.SubscriptionsConfig{
		Plans: meteringtest.NewCatalog(), Store: meteringtest.NewSubscriptions(), Authorize: authorize,
		EnsureCustomer: func(context.Context, string) error { return nil }, Invoices: store,
	})
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func day(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }

func TestInvoicesNeedTheReadPermissionAndAskTheAccountsCustomer(t *testing.T) {
	store := meteringtest.NewInvoices()
	svc := invoiceRig(t, store)
	if _, err := svc.Invoices(context.Background(), actor("u-nobody")); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a stranger = %v, want forbidden", err)
	}
	if store.Calls() != 0 {
		t.Fatal("a refused request reached the metering service")
	}
	if _, err := svc.Invoices(context.Background(), actor("u-reader")); err != nil {
		t.Fatalf("a reader = %v", err)
	}
	if got := store.LastCustomer(); got != "acct:"+acct {
		t.Fatalf("asked for customer %q", got)
	}
}

func TestTheBillPreviewComesFirstAndThePastInvoicesFollowNewestFirst(t *testing.T) {
	store := meteringtest.NewInvoices(
		billing.Invoice{ID: "i1", Number: "INV-1", Status: "paid", PeriodFrom: day(1), PeriodTo: day(8)},
		billing.Invoice{ID: "i3", Number: "INV-3", Status: "issued", PeriodFrom: day(15), PeriodTo: day(22)},
		billing.Invoice{ID: "g", Number: "GATHER-1", Status: "gathering", PeriodFrom: day(22), PeriodTo: day(29)},
		billing.Invoice{ID: "i2", Number: "INV-2", Status: "paid", PeriodFrom: day(8), PeriodTo: day(15)},
	)
	got, err := invoiceRig(t, store).Invoices(context.Background(), actor(owner))
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, i := range got {
		ids = append(ids, i.ID)
	}
	want := []string{"g", "i3", "i2", "i1"}
	if len(ids) != len(want) {
		t.Fatalf("ids = %v", ids)
	}
	for n := range want {
		if ids[n] != want[n] {
			t.Fatalf("ids = %v, want %v", ids, want)
		}
	}
	if !got[0].Preview || got[1].Preview {
		t.Fatalf("only the gathering invoice is the preview: %+v %+v", got[0], got[1])
	}
}

func TestAnAccountWithoutInvoicesGetsAnEmptyListNotAnError(t *testing.T) {
	got, err := invoiceRig(t, meteringtest.NewInvoices()).Invoices(context.Background(), actor(owner))
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestOnlyTheNewestInvoicesAreReturned(t *testing.T) {
	var all []billing.Invoice
	for i := range billing.MaxInvoices + 10 {
		all = append(all, billing.Invoice{ID: string(rune('a' + i%26)), Number: "N", Status: "paid", PeriodFrom: day(1).AddDate(0, 0, i)})
	}
	got, err := invoiceRig(t, meteringtest.NewInvoices(all...)).Invoices(context.Background(), actor(owner))
	if err != nil || len(got) != billing.MaxInvoices {
		t.Fatalf("got %d invoices, %v; want %d", len(got), err, billing.MaxInvoices)
	}
	if !got[0].PeriodFrom.After(got[len(got)-1].PeriodFrom) {
		t.Fatal("the newest must come first")
	}
}

func TestAnUnavailableMeteringServiceIsReportedForInvoices(t *testing.T) {
	store := meteringtest.NewInvoices()
	store.Fail(billing.ErrUnavailable)
	if _, err := invoiceRig(t, store).Invoices(context.Background(), actor(owner)); !errors.Is(err, billing.ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
}

func TestInvoicesAreNotConfiguredWithoutAStore(t *testing.T) {
	r := newRig(t)
	if _, err := r.svc.Invoices(context.Background(), actor(owner)); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("err = %v, want failed precondition", err)
	}
}

func TestInvoicesOfAnInvalidAccountAreRefused(t *testing.T) {
	if _, err := invoiceRig(t, meteringtest.NewInvoices()).Invoices(context.Background(), core.Actor{UserID: owner, AccountID: "x"}); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
}

func TestTheFocusFileNeedsTheReadPermissionAndTakesTheBilledInvoicesOfTheMonth(t *testing.T) {
	nov := func(d int) time.Time { return time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC) }
	store := meteringtest.NewInvoices(
		billing.Invoice{
			ID: "nov", Status: "paid", Currency: "EUR", PeriodFrom: nov(1), PeriodTo: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
			Lines: []billing.InvoiceLine{{Name: "Team", Kind: "fee", Quantity: "1", Total: "49.90"}},
		},
		billing.Invoice{
			ID: "dec", Status: "paid", Currency: "EUR", PeriodFrom: day(1), PeriodTo: day(31),
			Lines: []billing.InvoiceLine{{Name: "Team", Kind: "fee", Quantity: "1", Total: "49.90"}},
		},
		billing.Invoice{
			ID: "preview", Status: "gathering", Currency: "EUR", PeriodFrom: nov(1), PeriodTo: day(1),
			Lines: []billing.InvoiceLine{{Name: "Team", Kind: "fee", Quantity: "1", Total: "49.90"}},
		},
	)
	svc := invoiceRig(t, store)
	if _, err := svc.FocusExport(context.Background(), actor("u-nobody"), "2026-11"); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a stranger = %v, want forbidden", err)
	}
	if store.Calls() != 0 {
		t.Fatal("a refused request reached the metering service")
	}
	got, err := svc.FocusExport(context.Background(), actor("u-reader"), "2026-11")
	if err != nil {
		t.Fatal(err)
	}
	if got.Rows != 1 || got.Filename != "robotelos-focus-2026-11.csv" {
		t.Fatalf("export = %+v", got)
	}
	if strings.Contains(got.Content, "preview") || strings.Contains(got.Content, ",dec,") {
		t.Fatalf("the file holds a preview or another month:\n%s", got.Content)
	}
	if !strings.Contains(got.Content, ",nov,") || !strings.Contains(got.Content, acct) {
		t.Fatalf("the file holds neither the invoice nor the account:\n%s", got.Content)
	}
	if _, err := svc.FocusExport(context.Background(), actor("u-reader"), "November"); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("a bad period = %v, want invalid", err)
	}
}

func TestTheFocusFileIsRefusedWithoutABillingApp(t *testing.T) {
	svc, err := billing.NewSubscriptions(billing.SubscriptionsConfig{
		Plans: meteringtest.NewCatalog(), Store: meteringtest.NewSubscriptions(), Authorize: authorize,
		EnsureCustomer: func(context.Context, string) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.FocusExport(context.Background(), actor(owner), "2026-11"); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("no billing app = %v, want failed precondition", err)
	}
}
