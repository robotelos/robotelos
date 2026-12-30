// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// fakeBillingClient answers with one plan page and records what the commands sent.
type fakeBillingClient struct {
	page       *controlplanev1.PlanPage
	invoices   []*controlplanev1.Invoice
	invoiceReq *controlplanev1.ListInvoicesRequest
	focusReq   *controlplanev1.ExportFocusRequest
	pageReq    *controlplanev1.GetPlanPageRequest
	subscribed *controlplanev1.SubscribeRequest
	changed    *controlplanev1.ChangePlanRequest
	cancelled  *controlplanev1.CancelSubscriptionRequest
}

func (f *fakeBillingClient) GetPlanPage(_ context.Context, r *controlplanev1.GetPlanPageRequest, _ ...grpc.CallOption) (*controlplanev1.PlanPage, error) {
	f.pageReq = r
	return f.page, nil
}

func (f *fakeBillingClient) ListInvoices(_ context.Context, r *controlplanev1.ListInvoicesRequest, _ ...grpc.CallOption) (*controlplanev1.ListInvoicesResponse, error) {
	f.invoiceReq = r
	return &controlplanev1.ListInvoicesResponse{Invoices: f.invoices}, nil
}

func (f *fakeBillingClient) ExportFocus(_ context.Context, r *controlplanev1.ExportFocusRequest, _ ...grpc.CallOption) (*controlplanev1.ExportFocusResponse, error) {
	f.focusReq = r
	return &controlplanev1.ExportFocusResponse{Filename: "robotelos-focus-" + r.GetPeriod() + ".csv", Content: "BilledCost,BillingAccountId\n49.90,a1\n", Rows: 1}, nil
}

func (f *fakeBillingClient) Subscribe(_ context.Context, r *controlplanev1.SubscribeRequest, _ ...grpc.CallOption) (*controlplanev1.Subscription, error) {
	f.subscribed = r
	return &controlplanev1.Subscription{Id: "sub-1", PlanKey: r.GetPlanKey(), PlanVersion: r.GetPlanVersion(), Status: "active"}, nil
}

func (f *fakeBillingClient) ChangePlan(_ context.Context, r *controlplanev1.ChangePlanRequest, _ ...grpc.CallOption) (*controlplanev1.Subscription, error) {
	f.changed = r
	return &controlplanev1.Subscription{Id: "sub-2", PlanKey: r.GetPlanKey(), PlanVersion: r.GetPlanVersion(), Status: "scheduled"}, nil
}

func (f *fakeBillingClient) CancelSubscription(_ context.Context, r *controlplanev1.CancelSubscriptionRequest, _ ...grpc.CallOption) (*emptypb.Empty, error) {
	f.cancelled = r
	return &emptypb.Empty{}, nil
}

func billingPage() *controlplanev1.PlanPage {
	pro := &controlplanev1.Plan{Key: "pro", Name: "Pro", Version: 1, Currency: "EUR", BaseFee: "49", IncludedCredits: 1000}
	team := &controlplanev1.Plan{Key: "team", Name: "Team", Version: 2, Currency: "EUR", BaseFee: "199", IncludedCredits: 5000}
	usd := &controlplanev1.Plan{Key: "us", Name: "US", Version: 1, Currency: "USD", BaseFee: "59", IncludedCredits: 1000}
	return &controlplanev1.PlanPage{
		AccountId:    testAccount,
		Subscription: &controlplanev1.Subscription{Id: "sub-1", PlanKey: "pro", PlanVersion: 1, Status: "active"},
		CurrentPlan:  pro,
		Pending:      &controlplanev1.Subscription{Id: "sub-9", PlanKey: "team", PlanVersion: 2, Status: "scheduled"},
		Options: []*controlplanev1.PlanOption{
			{Plan: pro, Current: true, Reason: "this is your plan", FeeDelta: "0", CreditsDelta: 0},
			{Plan: team, Selectable: true, FeeDelta: "150", CreditsDelta: 4000},
			{Plan: usd, Reason: "a different currency", FeeDelta: "10", CreditsDelta: 0},
		},
	}
}

func TestGetBillingShowsThePlanThePendingChangeAndEveryOption(t *testing.T) {
	f := &fakeBillingClient{page: billingPage()}
	out, err := runInvocation(t, platformClients{Billing: f}, "get", "billing", "--account", testAccount)
	if err != nil {
		t.Fatal(err)
	}
	if f.pageReq.GetAccountId() != testAccount {
		t.Errorf("sent %v", f.pageReq)
	}
	for _, want := range []string{"pro", "sub-1", "scheduled", "team", "sub-9", "CURRENT", "SELECTABLE", "FEE DELTA", "CREDITS DELTA", "REASON", "a different currency", "+150", "+4000", "us"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	js, err := runInvocation(t, platformClients{Billing: f}, "get", "billing", "--account", testAccount, "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(js), &decoded); err != nil || decoded["accountId"] != testAccount {
		t.Errorf("json = %q, %v", js, err)
	}
}

func TestGetBillingOfAnAccountWithoutAPlanSaysSo(t *testing.T) {
	f := &fakeBillingClient{page: &controlplanev1.PlanPage{AccountId: testAccount, Options: billingPage().Options[1:2]}}
	out, err := runInvocation(t, platformClients{Billing: f}, "get", "billing", "--account", testAccount)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "no plan") || !strings.Contains(out, "team") {
		t.Errorf("output = %q", out)
	}
}

func TestBillingSubscribeSendsThePlanAndVersion(t *testing.T) {
	f := &fakeBillingClient{}
	out, err := runInvocation(t, platformClients{Billing: f}, "billing", "subscribe", "acct-1", "pro", "--version", "3")
	if err != nil {
		t.Fatal(err)
	}
	if r := f.subscribed; r.GetAccountId() != "acct-1" || r.GetPlanKey() != "pro" || r.GetPlanVersion() != 3 {
		t.Errorf("sent %v", r)
	}
	if !strings.Contains(out, "sub-1") || !strings.Contains(out, "pro") {
		t.Errorf("output = %q", out)
	}
	js, err := runInvocation(t, platformClients{Billing: f}, "billing", "subscribe", "acct-1", "pro", "--version", "3", "-o", "json")
	if err != nil || !strings.Contains(js, `"planKey"`) {
		t.Errorf("json = %q, %v", js, err)
	}
}

func TestBillingChangeSendsTheTimingAndTheSubscriptionRead(t *testing.T) {
	for when, want := range map[string]controlplanev1.ChangeTiming{
		"now":        controlplanev1.ChangeTiming_CHANGE_TIMING_NOW,
		"period-end": controlplanev1.ChangeTiming_CHANGE_TIMING_PERIOD_END,
	} {
		f := &fakeBillingClient{}
		out, err := runInvocation(t, platformClients{Billing: f}, "billing", "change", "acct-1", "team", "--version", "2", "--when", when, "--based-on", "sub-1")
		if err != nil {
			t.Fatal(err)
		}
		r := f.changed
		if r.GetAccountId() != "acct-1" || r.GetPlanKey() != "team" || r.GetPlanVersion() != 2 || r.GetTiming() != want || r.GetBasedOnSubscriptionId() != "sub-1" {
			t.Errorf("--when %s sent %v", when, r)
		}
		if !strings.Contains(out, "sub-2") {
			t.Errorf("output = %q", out)
		}
	}
}

func TestBillingCancelSendsTheTimingAndTheSubscriptionRead(t *testing.T) {
	f := &fakeBillingClient{}
	out, err := runInvocation(t, platformClients{Billing: f}, "billing", "cancel", "acct-1", "--when", "period-end", "--based-on", "sub-1")
	if err != nil {
		t.Fatal(err)
	}
	r := f.cancelled
	if r.GetAccountId() != "acct-1" || r.GetTiming() != controlplanev1.ChangeTiming_CHANGE_TIMING_PERIOD_END || r.GetBasedOnSubscriptionId() != "sub-1" {
		t.Errorf("sent %v", r)
	}
	if !strings.Contains(out, "acct-1") {
		t.Errorf("output = %q", out)
	}
	if _, err := runInvocation(t, platformClients{Billing: f}, "billing", "cancel", "acct-1", "--when", "now", "--based-on", "sub-1", "-o", "json"); err != nil {
		t.Errorf("json: %v", err)
	}
}

func TestBillingFocusWritesTheCsvToStdoutOrToAFile(t *testing.T) {
	f := &fakeBillingClient{}
	out, err := runInvocation(t, platformClients{Billing: f}, "billing", "focus", "acct-1", "--period", "2026-11")
	if err != nil {
		t.Fatal(err)
	}
	if f.focusReq.GetAccountId() != "acct-1" || f.focusReq.GetPeriod() != "2026-11" {
		t.Errorf("sent %v", f.focusReq)
	}
	if out != "BilledCost,BillingAccountId\n49.90,a1\n" {
		t.Errorf("stdout = %q, want the CSV and nothing else", out)
	}
	path := filepath.Join(t.TempDir(), "nov.csv")
	out, err = runInvocation(t, platformClients{Billing: f}, "billing", "focus", "acct-1", "--period", "2026-11", "--out", path)
	if err != nil {
		t.Fatal(err)
	}
	written, err := os.ReadFile(path)
	if err != nil || string(written) != "BilledCost,BillingAccountId\n49.90,a1\n" {
		t.Fatalf("file = %q, %v", written, err)
	}
	if !strings.Contains(out, "wrote 1 charges of 2026-11") {
		t.Errorf("output = %q", out)
	}
	if out, err = runInvocation(t, platformClients{Billing: f}, "billing", "focus", "acct-1", "--period", "2026-11", "-o", "json"); err != nil || !strings.Contains(out, "robotelos-focus-2026-11.csv") {
		t.Errorf("json = %q, %v", out, err)
	}
}

func TestBillingFocusNeedsAPeriodBeforeAnyCall(t *testing.T) {
	f := &fakeBillingClient{}
	if _, err := runInvocation(t, platformClients{Billing: f}, "billing", "focus", "acct-1"); err == nil {
		t.Fatal("no period was accepted")
	}
	if _, err := runInvocation(t, platformClients{Billing: f}, "billing", "focus", "--period", "2026-11"); err == nil {
		t.Fatal("no account was accepted")
	}
	if f.focusReq != nil {
		t.Fatal("a refused command made a call")
	}
}

func TestBillingUsageErrorsFailBeforeAnyCall(t *testing.T) {
	for name, args := range map[string][]string{
		"subscribe no version":     {"billing", "subscribe", "acct-1", "pro"},
		"subscribe zero version":   {"billing", "subscribe", "acct-1", "pro", "--version", "0"},
		"subscribe no plan":        {"billing", "subscribe", "acct-1", "--version", "1"},
		"change no version":        {"billing", "change", "acct-1", "team", "--when", "now", "--based-on", "s"},
		"change no when":           {"billing", "change", "acct-1", "team", "--version", "1", "--based-on", "s"},
		"change bad when":          {"billing", "change", "acct-1", "team", "--version", "1", "--when", "soon", "--based-on", "s"},
		"change underscore when":   {"billing", "change", "acct-1", "team", "--version", "1", "--when", "period_end", "--based-on", "s"},
		"change no based-on":       {"billing", "change", "acct-1", "team", "--version", "1", "--when", "now"},
		"cancel no when":           {"billing", "cancel", "acct-1", "--based-on", "s"},
		"cancel bad when":          {"billing", "cancel", "acct-1", "--when", "later", "--based-on", "s"},
		"cancel no based-on":       {"billing", "cancel", "acct-1", "--when", "now"},
		"cancel no account":        {"billing", "cancel", "--when", "now", "--based-on", "s"},
		"subscribe bad output fmt": {"billing", "subscribe", "acct-1", "pro", "--version", "1", "-o", "yaml"},
	} {
		f := &fakeBillingClient{}
		if _, err := runInvocation(t, platformClients{Billing: f}, args...); err == nil {
			t.Errorf("%s was accepted", name)
		}
		if f.subscribed != nil || f.changed != nil || f.cancelled != nil {
			t.Errorf("%s reached the server", name)
		}
	}
}

func billingInvoices() []*controlplanev1.Invoice {
	day := func(m time.Month, d int) *timestamppb.Timestamp {
		return timestamppb.New(time.Date(2026, m, d, 0, 0, 0, 0, time.UTC))
	}
	return []*controlplanev1.Invoice{
		{
			Id: "inv-p", Number: "", Status: "gathering", Currency: "EUR", PeriodFrom: day(12, 1), PeriodTo: day(12, 31), Total: "61.50", Preview: true,
			Lines: []*controlplanev1.InvoiceLine{{Name: "Pro base fee", Quantity: "1", Total: "49.00"}, {Name: "Extra credits", Quantity: "250", Total: "12.50"}},
		},
		{
			Id: "inv-1", Number: "INV-0007", Status: "paid", Currency: "EUR", PeriodFrom: day(11, 1), PeriodTo: day(11, 30), Total: "49.00",
			Lines: []*controlplanev1.InvoiceLine{{Name: "Pro base fee", Quantity: "1", Total: "49.00"}},
		},
	}
}

func TestGetInvoicesShowsThePreviewAndEachPastInvoiceWithItsLines(t *testing.T) {
	f := &fakeBillingClient{invoices: billingInvoices()}
	out, err := runInvocation(t, platformClients{Billing: f}, "get", "invoices", "--account", testAccount)
	if err != nil {
		t.Fatal(err)
	}
	if f.invoiceReq.GetAccountId() != testAccount {
		t.Errorf("sent %v", f.invoiceReq)
	}
	for _, want := range []string{"preview", "gathering", "INV-0007", "paid", "2026-11-01", "2026-11-30", "49.00 EUR", "61.50 EUR", "  Pro base fee", "Extra credits", "250", "12.50"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Index(out, "preview") > strings.Index(out, "INV-0007") {
		t.Errorf("the preview does not come first:\n%s", out)
	}
	if strings.Count(out, "preview") != 1 {
		t.Errorf("only the preview is marked:\n%s", out)
	}
	js, err := runInvocation(t, platformClients{Billing: f}, "get", "invoices", "--account", testAccount, "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Invoices []map[string]any `json:"invoices"`
	}
	if err := json.Unmarshal([]byte(js), &decoded); err != nil || len(decoded.Invoices) != 2 || decoded.Invoices[1]["number"] != "INV-0007" {
		t.Errorf("json = %q, %v", js, err)
	}
}

func TestGetInvoicesWithNoneSaysSo(t *testing.T) {
	f := &fakeBillingClient{}
	out, err := runInvocation(t, platformClients{Billing: f}, "get", "invoices", "--account", testAccount)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "no invoices") {
		t.Errorf("output = %q", out)
	}
}

func TestASubscriptionShowsWhenItStartsAndEndsAndAnAbsentDateIsADash(t *testing.T) {
	var b strings.Builder
	s := &controlplanev1.Subscription{
		Id: "s1", PlanKey: "pro", PlanVersion: 2, Status: "active",
		ActiveFrom: timestamppb.New(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)), ActiveTo: timestamppb.New(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)),
	}
	if err := printSubscription(&b, s); err != nil || !strings.Contains(b.String(), "from 2026-12-01, until 2027-01-01") {
		t.Fatalf("out = %q, %v", b.String(), err)
	}
	b.Reset()
	if err := printSubscription(&b, &controlplanev1.Subscription{Id: "s2", PlanKey: "free", Status: "active"}); err != nil || strings.Contains(b.String(), "from") || strings.Contains(b.String(), "until") {
		t.Fatalf("out = %q, %v", b.String(), err)
	}
	if cliDay(nil) != "-" {
		t.Fatal("an absent date must not print as 1970")
	}
}
