// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/emptypb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// fakeBillingClient answers with one plan page and records what the commands sent.
type fakeBillingClient struct {
	page       *controlplanev1.PlanPage
	pageReq    *controlplanev1.GetPlanPageRequest
	subscribed *controlplanev1.SubscribeRequest
	changed    *controlplanev1.ChangePlanRequest
	cancelled  *controlplanev1.CancelSubscriptionRequest
}

func (f *fakeBillingClient) GetPlanPage(_ context.Context, r *controlplanev1.GetPlanPageRequest, _ ...grpc.CallOption) (*controlplanev1.PlanPage, error) {
	f.pageReq = r
	return f.page, nil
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
