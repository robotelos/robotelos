// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package billing

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/robotelos/robotelos/metering"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/usage"
)

// The cost file follows FOCUS 1.4 (Cost and Usage dataset, https://focus.finops.org/docs/specification/v1-4/datasets/cost-and-usage/).
// It carries the mandatory columns, ChargeFrequency and ServiceSubcategory (recommended) and InvoiceId (conditional). Every
// figure is the amount the metering service billed: there are no discounts, so billed, list, contracted and effective cost are one.
// A null is an empty field. Dates are UTC, ISO 8601 extended with the Z. Amounts are decimals with a leading minus for a negative
// one, no plus sign, no separators and no currency symbol. The conformance of the file is checked by the focus-validator in CI;
// which columns that validator requires of a 1.4 file is unverified until it ran against a file of this code.
const (
	providerName       = "Robotelos"
	serviceName        = "Robotelos Agent Platform"
	serviceCategory    = "AI and Machine Learning"
	serviceSubcategory = "Generative AI"
)

// FocusColumns are the columns of the file, in order.
var FocusColumns = []string{
	"BilledCost", "BillingAccountId", "BillingAccountName", "BillingCurrency", "BillingPeriodEnd", "BillingPeriodStart",
	"ChargeCategory", "ChargeClass", "ChargeDescription", "ChargeFrequency", "ChargePeriodEnd", "ChargePeriodStart",
	"ContractedCost", "EffectiveCost", "HostProviderName", "InvoiceId", "InvoiceIssuerName", "ListCost",
	"PricingQuantity", "PricingUnit", "ServiceCategory", "ServiceName", "ServiceProviderName", "ServiceSubcategory",
}

// FocusRow is one charge of the file: one line of one invoice.
type FocusRow struct {
	BilledCost, BillingAccountID, BillingAccountName, BillingCurrency string
	BillingPeriodStart, BillingPeriodEnd                              time.Time
	ChargeCategory, ChargeClass, ChargeDescription, ChargeFrequency   string
	ChargePeriodStart, ChargePeriodEnd                                time.Time
	InvoiceID, PricingQuantity, PricingUnit                           string
}

var (
	decimal  = regexp.MustCompile(`^-?\d+(\.\d+)?$`)
	currency = regexp.MustCompile(`^[A-Z]{3}$`)
	period   = regexp.MustCompile(`^\d{4}-(0[1-9]|1[012])$`)
)

// ParseFocusPeriod reads a billing period named YYYY-MM and returns its first instant in UTC.
func ParseFocusPeriod(s string) (time.Time, error) {
	if !period.MatchString(s) {
		return time.Time{}, core.Errorf(core.ErrInvalid, "the period is a month written YYYY-MM, for example 2026-11")
	}
	t, err := time.Parse("2006-01", s)
	if err != nil {
		return time.Time{}, core.Errorf(core.ErrInvalid, "the period is a month written YYYY-MM, for example 2026-11")
	}
	return t.UTC(), nil
}

// billed says whether an invoice in this status holds charges that were billed. The preview (gathering), the drafts, the invoices
// that are being issued, the voided or deleted ones and any status not known to be billed are not (an allow list).
func billed(status string) bool {
	switch {
	case status == "issued", status == "overdue", status == "paid", status == "uncollectible", strings.HasPrefix(status, "payment_processing"):
		return true
	}
	return false
}

// BuildFocus returns the charges of the invoices whose period starts in the month of `month`, in a stable order. It refuses an
// amount, a quantity or a currency that is not in the form FOCUS requires, and returns no partial file.
func BuildFocus(accountID, accountName string, invoices []metering.Invoice, month time.Time) ([]FocusRow, error) {
	start := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 1, 0)
	selected := make([]metering.Invoice, 0, len(invoices))
	for _, inv := range invoices {
		if billed(inv.Status) && !inv.PeriodFrom.Before(start) && inv.PeriodFrom.Before(end) {
			selected = append(selected, inv)
		}
	}
	sort.SliceStable(selected, func(i, j int) bool {
		if !selected[i].PeriodFrom.Equal(selected[j].PeriodFrom) {
			return selected[i].PeriodFrom.Before(selected[j].PeriodFrom)
		}
		return selected[i].ID < selected[j].ID
	})
	rows := make([]FocusRow, 0)
	for _, inv := range selected {
		if !currency.MatchString(inv.Currency) {
			return nil, fmt.Errorf("invoice %s has the currency %q, which is not an ISO 4217 code", inv.ID, inv.Currency)
		}
		for _, l := range inv.Lines {
			row, err := focusRow(accountID, accountName, inv, l)
			if err != nil {
				return nil, err
			}
			rows = append(rows, row)
		}
	}
	return rows, nil
}

func focusRow(accountID, accountName string, inv metering.Invoice, l metering.InvoiceLine) (FocusRow, error) {
	if !decimal.MatchString(l.Total) {
		return FocusRow{}, fmt.Errorf("invoice %s, line %q: the amount %q is not a decimal", inv.ID, l.Name, l.Total)
	}
	r := FocusRow{
		BilledCost: l.Total, BillingAccountID: accountID, BillingAccountName: accountName, BillingCurrency: inv.Currency,
		BillingPeriodStart: inv.PeriodFrom, BillingPeriodEnd: inv.PeriodTo, ChargeDescription: l.Name, InvoiceID: inv.ID,
		ChargePeriodStart: l.PeriodFrom, ChargePeriodEnd: l.PeriodTo,
	}
	if r.ChargePeriodStart.IsZero() || r.ChargePeriodEnd.IsZero() {
		r.ChargePeriodStart, r.ChargePeriodEnd = inv.PeriodFrom, inv.PeriodTo
	}
	negative := strings.HasPrefix(l.Total, "-")
	switch {
	case negative:
		r.ChargeCategory, r.ChargeFrequency = "Credit", "One-Time"
	case l.Kind == metering.LineUsage:
		r.ChargeCategory, r.ChargeFrequency = "Usage", "Usage-Based"
	default:
		r.ChargeCategory, r.ChargeFrequency = "Purchase", "Recurring"
	}
	if l.Kind == metering.LineUsage {
		if !decimal.MatchString(l.Quantity) {
			return FocusRow{}, fmt.Errorf("invoice %s, line %q: the quantity %q is not a decimal", inv.ID, l.Name, l.Quantity)
		}
		r.PricingQuantity, r.PricingUnit = l.Quantity, "Credit"
	} else {
		r.PricingQuantity, r.PricingUnit = "1", "Month"
	}
	return r, nil
}

// WriteFocusCSV writes the header and the rows as RFC 4180 CSV.
func WriteFocusCSV(w io.Writer, rows []FocusRow) error {
	cw := csv.NewWriter(w)
	if err := cw.Write(FocusColumns); err != nil {
		return fmt.Errorf("write the header: %w", err)
	}
	utc := func(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05Z") }
	for _, r := range rows {
		rec := []string{
			r.BilledCost, r.BillingAccountID, r.BillingAccountName, r.BillingCurrency, utc(r.BillingPeriodEnd), utc(r.BillingPeriodStart),
			r.ChargeCategory, r.ChargeClass, r.ChargeDescription, r.ChargeFrequency, utc(r.ChargePeriodEnd), utc(r.ChargePeriodStart),
			r.BilledCost, r.BilledCost, "", r.InvoiceID, providerName, r.BilledCost,
			r.PricingQuantity, r.PricingUnit, serviceCategory, serviceName, providerName, serviceSubcategory,
		}
		if err := cw.Write(rec); err != nil {
			return fmt.Errorf("write a row: %w", err)
		}
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return fmt.Errorf("flush the file: %w", err)
	}
	return nil
}

// FocusExport is a cost file of one billing period.
type FocusExport struct {
	// Filename is the suggested name of the file.
	Filename string
	// Content is the CSV.
	Content string
	// Rows is the number of charges in it.
	Rows int
}

// FocusExport returns the FOCUS cost file of the account for the month named YYYY-MM. It needs billing.read. A month without
// billed invoices gives a file with the header only.
func (s *Subscriptions) FocusExport(ctx context.Context, actor core.Actor, month string) (FocusExport, error) {
	if err := s.check(ctx, actor, core.PermBillingRead); err != nil {
		return FocusExport{}, err
	}
	start, err := ParseFocusPeriod(month)
	if err != nil {
		return FocusExport{}, err
	}
	if s.cfg.Invoices == nil {
		return FocusExport{}, core.Errorf(core.ErrFailedPrecondition, "invoices are not available: no billing app is configured")
	}
	all, err := s.cfg.Invoices.ListInvoices(ctx, usage.CustomerKey(actor.AccountID))
	if err != nil {
		return FocusExport{}, fmt.Errorf("read the invoices: %w", err)
	}
	rows, err := BuildFocus(actor.AccountID, "", all, start)
	if err != nil {
		return FocusExport{}, fmt.Errorf("build the cost file: %w", err)
	}
	var b strings.Builder
	if err := WriteFocusCSV(&b, rows); err != nil {
		return FocusExport{}, err
	}
	return FocusExport{Filename: "robotelos-focus-" + month + ".csv", Content: b.String(), Rows: len(rows)}, nil
}
