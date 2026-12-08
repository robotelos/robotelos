// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package billing

import (
	"bytes"
	"encoding/csv"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/metering"
)

func day(y int, m time.Month) time.Time { return time.Date(y, m, 1, 0, 0, 0, 0, time.UTC) }

func november() []metering.Invoice {
	return []metering.Invoice{{
		ID: "inv-1", Number: "RB-1", Status: "paid", Currency: "EUR",
		PeriodFrom: day(2026, 11), PeriodTo: day(2026, 12), Total: "50.10",
		Lines: []metering.InvoiceLine{
			{Name: "Team plan", Kind: metering.LineFee, Quantity: "1", Total: "49.90", PeriodFrom: day(2026, 11), PeriodTo: day(2026, 12)},
			{Name: "Credits beyond the allowance", Kind: metering.LineUsage, Quantity: "1000", Total: "0.20"},
		},
	}}
}

func rowsOf(t *testing.T, rows []FocusRow) [][]string {
	t.Helper()
	var buf bytes.Buffer
	if err := WriteFocusCSV(&buf, rows); err != nil {
		t.Fatal(err)
	}
	all, err := csv.NewReader(&buf).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func column(t *testing.T, table [][]string, row int, name string) string {
	t.Helper()
	for i, h := range table[0] {
		if h == name {
			return table[row][i]
		}
	}
	t.Fatalf("no column %s in %v", name, table[0])
	return ""
}

func TestFocusMapsAFeeAndUsageLineToTheMandatoryColumns(t *testing.T) {
	rows, err := BuildFocus("acct-1", "Northwind", november(), day(2026, 11))
	if err != nil {
		t.Fatal(err)
	}
	table := rowsOf(t, rows)
	if len(table) != 3 {
		t.Fatalf("rows incl. header: %d, want 3", len(table))
	}
	for _, mandatory := range []string{
		"BilledCost", "BillingAccountId", "BillingAccountName", "BillingCurrency", "BillingPeriodEnd", "BillingPeriodStart",
		"ChargeCategory", "ChargeClass", "ChargeDescription", "ChargePeriodEnd", "ChargePeriodStart", "ContractedCost", "EffectiveCost", "HostProviderName",
		"InvoiceIssuerName", "ListCost", "PricingQuantity", "PricingUnit", "ServiceProviderName", "ServiceCategory", "ServiceName",
	} {
		column(t, table, 0, mandatory)
	}
	fee, usage := 1, 2
	want := map[string]string{
		"BilledCost": "49.90", "ContractedCost": "49.90", "EffectiveCost": "49.90", "ListCost": "49.90",
		"BillingAccountId": "acct-1", "BillingAccountName": "Northwind", "BillingCurrency": "EUR",
		"BillingPeriodStart": "2026-11-01T00:00:00Z", "BillingPeriodEnd": "2026-12-01T00:00:00Z",
		"ChargeCategory": "Purchase", "ChargeFrequency": "Recurring", "ChargeDescription": "Team plan",
		"PricingQuantity": "1", "PricingUnit": "Month", "InvoiceId": "inv-1", "InvoiceIssuerName": "Robotelos", "ServiceProviderName": "Robotelos",
	}
	for name, v := range want {
		if got := column(t, table, fee, name); got != v {
			t.Errorf("fee line %s = %q, want %q", name, got, v)
		}
	}
	for name, v := range map[string]string{"BilledCost": "0.20", "ChargeCategory": "Usage", "ChargeFrequency": "Usage-Based", "PricingQuantity": "1000", "PricingUnit": "Credit"} {
		if got := column(t, table, usage, name); got != v {
			t.Errorf("usage line %s = %q, want %q", name, got, v)
		}
	}
	// A line without a period of its own is charged over the invoice's period.
	if got := column(t, table, usage, "ChargePeriodStart"); got != "2026-11-01T00:00:00Z" {
		t.Errorf("a line without a period starts at %q, want the invoice's start", got)
	}
	// ChargeClass is null unless the line corrects a closed period; null is an empty CSV field.
	if got := column(t, table, fee, "ChargeClass"); got != "" {
		t.Errorf("ChargeClass = %q, want null", got)
	}
}

func TestFocusLeavesOutWhatIsNotBilled(t *testing.T) {
	inv := november()
	base := inv[0]
	var all []metering.Invoice
	for _, status := range []string{"gathering", "draft.created", "issuing.syncing", "void", "deleted", "issued", "paid", "overdue"} {
		i := base
		i.ID, i.Status = "inv-"+status, status
		all = append(all, i)
	}
	rows, err := BuildFocus("a", "", all, day(2026, 11))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, r := range rows {
		seen[r.InvoiceID] = true
	}
	for _, s := range []string{"gathering", "draft.created", "issuing.syncing", "void", "deleted"} {
		if seen["inv-"+s] {
			t.Errorf("an invoice in status %q is exported", s)
		}
	}
	for _, s := range []string{"issued", "paid", "overdue"} {
		if !seen["inv-"+s] {
			t.Errorf("an invoice in status %q is not exported", s)
		}
	}
}

func TestFocusTakesOnlyTheInvoicesOfTheBillingPeriod(t *testing.T) {
	oct, nov := november()[0], november()[0]
	oct.ID, oct.PeriodFrom, oct.PeriodTo = "oct", day(2026, 10), day(2026, 11)
	nov.ID = "nov"
	dec := nov
	dec.ID, dec.PeriodFrom, dec.PeriodTo = "dec", day(2026, 12), day(2027, 1)
	rows, err := BuildFocus("a", "", []metering.Invoice{dec, oct, nov}, day(2026, 11))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.InvoiceID != "nov" {
			t.Errorf("a row of invoice %q is in the November file", r.InvoiceID)
		}
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want the 2 lines of november", len(rows))
	}
	// A time of day inside the month names the same period.
	again, err := BuildFocus("a", "", []metering.Invoice{nov}, time.Date(2026, 11, 17, 13, 0, 0, 0, time.UTC))
	if err != nil || len(again) != 2 {
		t.Fatalf("a day inside the month: %d rows, %v", len(again), err)
	}
}

func TestFocusIsDeterministicWhateverTheOrderOfTheInvoices(t *testing.T) {
	a, b := november()[0], november()[0]
	a.ID, b.ID = "a", "b"
	one, _ := BuildFocus("x", "", []metering.Invoice{a, b}, day(2026, 11))
	two, _ := BuildFocus("x", "", []metering.Invoice{b, a}, day(2026, 11))
	var x, y bytes.Buffer
	_ = WriteFocusCSV(&x, one)
	_ = WriteFocusCSV(&y, two)
	if x.String() != y.String() {
		t.Fatalf("the file depends on the order of the invoices:\n%s\n%s", x.String(), y.String())
	}
}

func TestFocusNegativeAmountsAreCredits(t *testing.T) {
	inv := november()
	inv[0].Lines = []metering.InvoiceLine{{Name: "Goodwill", Kind: metering.LineFee, Quantity: "1", Total: "-5.00"}}
	rows, err := BuildFocus("a", "", inv, day(2026, 11))
	if err != nil {
		t.Fatal(err)
	}
	table := rowsOf(t, rows)
	if got := column(t, table, 1, "ChargeCategory"); got != "Credit" {
		t.Errorf("ChargeCategory = %q, want Credit", got)
	}
	if got := column(t, table, 1, "ChargeFrequency"); got != "One-Time" {
		t.Errorf("ChargeFrequency = %q, want One-Time", got)
	}
	if got := column(t, table, 1, "BilledCost"); got != "-5.00" {
		t.Errorf("BilledCost = %q, want -5.00", got)
	}
}

func TestFocusRefusesWhatIsNotANumberOrACurrency(t *testing.T) {
	for name, mutate := range map[string]func(*metering.Invoice){
		"a total with a currency symbol": func(i *metering.Invoice) { i.Lines[0].Total = "€49.90" },
		"a total with a plus sign":       func(i *metering.Invoice) { i.Lines[0].Total = "+49.90" },
		"a total with a thousands comma": func(i *metering.Invoice) { i.Lines[0].Total = "1,049.90" },
		"an empty total":                 func(i *metering.Invoice) { i.Lines[0].Total = "" },
		"a quantity with a unit":         func(i *metering.Invoice) { i.Lines[1].Quantity = "1000 credits" },
		"no currency":                    func(i *metering.Invoice) { i.Currency = "" },
		"a lower case currency":          func(i *metering.Invoice) { i.Currency = "eur" },
	} {
		inv := november()
		mutate(&inv[0])
		if _, err := BuildFocus("a", "", inv, day(2026, 11)); err == nil {
			t.Errorf("%s was exported", name)
		}
	}
}

func TestFocusWithoutInvoicesIsAHeaderOnly(t *testing.T) {
	rows, err := BuildFocus("a", "", nil, day(2026, 11))
	if err != nil {
		t.Fatal(err)
	}
	table := rowsOf(t, rows)
	if len(table) != 1 || len(table[0]) != len(FocusColumns) {
		t.Fatalf("the empty file: %d rows, %d columns", len(table), len(table[0]))
	}
}

func TestFocusQuotesADescriptionWithACommaAndAQuote(t *testing.T) {
	inv := november()
	inv[0].Lines[0].Name = `Team, "annual" plan`
	rows, _ := BuildFocus("a", "", inv, day(2026, 11))
	var buf bytes.Buffer
	_ = WriteFocusCSV(&buf, rows)
	if !strings.Contains(buf.String(), `"Team, ""annual"" plan"`) {
		t.Fatalf("the description is not quoted: %s", buf.String())
	}
	if got := column(t, rowsOf(t, rows), 1, "ChargeDescription"); got != `Team, "annual" plan` {
		t.Fatalf("the description is %q after a round trip", got)
	}
}

func TestParseFocusPeriod(t *testing.T) {
	for in, want := range map[string]time.Time{"2026-11": day(2026, 11), "2027-01": day(2027, 1)} {
		got, err := ParseFocusPeriod(in)
		if err != nil || !got.Equal(want) {
			t.Errorf("%q = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "2026", "2026-13", "2026-00", "2026-1", "2026-11-01", "11-2026", " 2026-11"} {
		if _, err := ParseFocusPeriod(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestOnlyInvoicesKnownToBeBilledAreExported(t *testing.T) {
	for status, want := range map[string]bool{
		"issued": true, "paid": true, "overdue": true, "uncollectible": true, "payment_processing_pending": true,
		"gathering": false, "draft_created": false, "issuing_syncing": false, "voided": false, "void": false, "deleted": false, "": false, "something_new": false,
	} {
		if got := billed(status); got != want {
			t.Errorf("billed(%q) = %v, want %v", status, got, want)
		}
	}
}

func TestFocusPricesVoiceInMinutesAndCreditsInCredits(t *testing.T) {
	inv := november()
	inv[0].Lines = []metering.InvoiceLine{
		{Name: "AI credits", Kind: metering.LineUsage, Feature: metering.FeatureCredits, Quantity: "1000", Total: "0.20"},
		{Name: "Voice minutes", Kind: metering.LineUsage, Feature: metering.FeatureVoice, Quantity: "42.5", Total: "1.70"},
		{Name: "Unknown feature", Kind: metering.LineUsage, Feature: "tool_calls", Quantity: "3", Total: "0.03"},
	}
	rows, err := BuildFocus("a", "", inv, day(2026, 11))
	if err != nil {
		t.Fatal(err)
	}
	table := rowsOf(t, rows)
	for row, unit := range map[int]string{1: "Credit", 2: "Minute", 3: "Unit"} {
		if got := column(t, table, row, "PricingUnit"); got != unit {
			t.Errorf("row %d PricingUnit = %q, want %q", row, got, unit)
		}
	}
	if got := column(t, table, 2, "PricingQuantity"); got != "42.5" {
		t.Errorf("voice quantity = %q, want 42.5", got)
	}
}

func TestFocusKeepsTaxOutOfTheCostOfALineAndWritesItAsItsOwnRow(t *testing.T) {
	inv := november()
	inv[0].Lines = []metering.InvoiceLine{
		{Name: "Team plan", Kind: metering.LineFee, Quantity: "1", Total: "59.38", Tax: "9.48"},
		{Name: "Voice minutes", Kind: metering.LineUsage, Feature: metering.FeatureVoice, Quantity: "10", Total: "1.19", Tax: "0.19"},
		{Name: "Goodwill", Kind: metering.LineFee, Quantity: "1", Total: "-5.00", Tax: "0"},
	}
	rows, err := BuildFocus("a", "", inv, day(2026, 11))
	if err != nil {
		t.Fatal(err)
	}
	table := rowsOf(t, rows)
	if len(table) != 1+2+2+1 {
		t.Fatalf("rows incl. header = %d, want 6: a line and its tax, a line and its tax, a line with no tax", len(table))
	}
	type want struct {
		row            int
		cost, category string
	}
	for _, w := range []want{
		{1, "49.90", "Purchase"}, {2, "9.48", "Tax"}, {3, "1.00", "Usage"}, {4, "0.19", "Tax"}, {5, "-5.00", "Credit"},
	} {
		if got := column(t, table, w.row, "BilledCost"); got != w.cost {
			t.Errorf("row %d BilledCost = %q, want %q", w.row, got, w.cost)
		}
		if got := column(t, table, w.row, "ChargeCategory"); got != w.category {
			t.Errorf("row %d ChargeCategory = %q, want %q", w.row, got, w.category)
		}
	}
	if got := column(t, table, 2, "ChargeDescription"); got != "Tax on Team plan" {
		t.Errorf("tax description = %q", got)
	}
	for _, name := range []string{"PricingQuantity", "PricingUnit"} {
		if got := column(t, table, 2, name); got != "" {
			t.Errorf("a tax row has %s %q, FOCUS leaves it null", name, got)
		}
	}
	if got := column(t, table, 2, "ChargeFrequency"); got != "Recurring" {
		t.Errorf("tax of a fee is charged as the fee is, got %q", got)
	}
}

func TestFocusRefusesATaxThatIsNotANumber(t *testing.T) {
	inv := november()
	inv[0].Lines = []metering.InvoiceLine{{Name: "Plan", Kind: metering.LineFee, Quantity: "1", Total: "10", Tax: "ten"}}
	if _, err := BuildFocus("a", "", inv, day(2026, 11)); err == nil {
		t.Fatal("a tax that is not a decimal was exported")
	}
}

func TestFocusWritesTheTaxOfACreditAsANegativeTaxRow(t *testing.T) {
	inv := november()
	inv[0].Lines = []metering.InvoiceLine{{Name: "Goodwill", Kind: metering.LineFee, Quantity: "1", Total: "-11.90", Tax: "-1.90"}}
	rows, err := BuildFocus("a", "", inv, day(2026, 11))
	if err != nil {
		t.Fatal(err)
	}
	table := rowsOf(t, rows)
	if len(table) != 3 {
		t.Fatalf("rows incl. header = %d, want the credit and its tax", len(table))
	}
	for row, want := range map[int][2]string{1: {"-10.00", "Credit"}, 2: {"-1.90", "Tax"}} {
		if got := column(t, table, row, "BilledCost"); got != want[0] {
			t.Errorf("row %d BilledCost = %q, want %q", row, got, want[0])
		}
		if got := column(t, table, row, "ChargeCategory"); got != want[1] {
			t.Errorf("row %d ChargeCategory = %q, want %q", row, got, want[1])
		}
	}
}
