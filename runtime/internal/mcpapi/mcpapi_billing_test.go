// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpapi

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/protobuf/types/known/emptypb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// fakeBilling records which RPC a tool reached and with what.
type fakeBilling struct {
	controlplanev1.UnimplementedBillingServer
	mu    sync.Mutex
	calls []string
}

func (f *fakeBilling) record(c string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, c)
}

func (f *fakeBilling) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}
func (f *fakeBilling) reset() { f.mu.Lock(); defer f.mu.Unlock(); f.calls = nil }

func (f *fakeBilling) GetPlanPage(_ context.Context, r *controlplanev1.GetPlanPageRequest) (*controlplanev1.PlanPage, error) {
	f.record("GetPlanPage:" + r.GetAccountId())
	return &controlplanev1.PlanPage{AccountId: r.GetAccountId()}, nil
}

func (f *fakeBilling) ListInvoices(_ context.Context, r *controlplanev1.ListInvoicesRequest) (*controlplanev1.ListInvoicesResponse, error) {
	f.record("ListInvoices:" + r.GetAccountId())
	return &controlplanev1.ListInvoicesResponse{Invoices: []*controlplanev1.Invoice{
		{Id: "inv-p", Status: "gathering", Preview: true, Total: "61.50", Currency: "EUR"},
		{Id: "inv-1", Number: "INV-0007", Status: "paid", Total: "49.00", Currency: "EUR"},
	}}, nil
}

func (f *fakeBilling) ExportFocus(_ context.Context, r *controlplanev1.ExportFocusRequest) (*controlplanev1.ExportFocusResponse, error) {
	f.record("ExportFocus:" + r.GetAccountId() + "/" + r.GetPeriod())
	return &controlplanev1.ExportFocusResponse{Filename: "robotelos-focus-" + r.GetPeriod() + ".csv", Content: "BilledCost\n", Rows: 0}, nil
}

func (f *fakeBilling) Subscribe(_ context.Context, r *controlplanev1.SubscribeRequest) (*controlplanev1.Subscription, error) {
	f.record(fmt.Sprintf("Subscribe:%s/%s/%d", r.GetAccountId(), r.GetPlanKey(), r.GetPlanVersion()))
	return &controlplanev1.Subscription{Id: "sub-1", PlanKey: r.GetPlanKey()}, nil
}

func (f *fakeBilling) ChangePlan(_ context.Context, r *controlplanev1.ChangePlanRequest) (*controlplanev1.Subscription, error) {
	f.record(fmt.Sprintf("ChangePlan:%s/%s/%d/%s/%s", r.GetAccountId(), r.GetPlanKey(), r.GetPlanVersion(), r.GetTiming(), r.GetBasedOnSubscriptionId()))
	return &controlplanev1.Subscription{Id: "sub-2", PlanKey: r.GetPlanKey()}, nil
}

func (f *fakeBilling) CancelSubscription(_ context.Context, r *controlplanev1.CancelSubscriptionRequest) (*emptypb.Empty, error) {
	f.record(fmt.Sprintf("CancelSubscription:%s/%s/%s", r.GetAccountId(), r.GetTiming(), r.GetBasedOnSubscriptionId()))
	return &emptypb.Empty{}, nil
}

func TestEveryBillingToolCallsItsOwnRPCAndDeclaresWhatItChanges(t *testing.T) {
	h := newHarness(t)
	session := h.connect(t, h.token(nil))
	tests := map[string]struct {
		arguments map[string]any
		want      string
		readOnly  bool
	}{
		"Billing/GetPlanPage":        {map[string]any{"account_id": "a1"}, "GetPlanPage:a1", true},
		"Billing/ListInvoices":       {map[string]any{"account_id": "a1"}, "ListInvoices:a1", true},
		"Billing/ExportFocus":        {map[string]any{"account_id": "a1", "period": "2026-11"}, "ExportFocus:a1/2026-11", true},
		"Billing/Subscribe":          {map[string]any{"account_id": "a1", "plan_key": "pro", "plan_version": 2}, "Subscribe:a1/pro/2", false},
		"Billing/ChangePlan":         {map[string]any{"account_id": "a1", "plan_key": "team", "plan_version": 4, "timing": "now", "based_on_subscription_id": "sub-1"}, "ChangePlan:a1/team/4/CHANGE_TIMING_NOW/sub-1", false},
		"Billing/CancelSubscription": {map[string]any{"account_id": "a1", "timing": "period_end", "based_on_subscription_id": "sub-1"}, "CancelSubscription:a1/CHANGE_TIMING_PERIOD_END/sub-1", false},
	}
	wantNames := map[string]string{"Billing/GetPlanPage": "get_plan_page", "Billing/ListInvoices": "list_invoices", "Billing/ExportFocus": "export_focus", "Billing/Subscribe": "subscribe_plan", "Billing/ChangePlan": "change_plan", "Billing/CancelSubscription": "cancel_subscription"}
	listed, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	annotations := map[string]*mcp.ToolAnnotations{}
	descriptions := map[string]string{}
	for _, tool := range listed.Tools {
		annotations[tool.Name] = tool.Annotations
		descriptions[tool.Name] = tool.Description
	}
	for rpc, test := range tests {
		tool := AuthoringToolForMethod[rpc]
		if tool != wantNames[rpc] {
			t.Fatalf("%s tool = %q, want %q", rpc, tool, wantNames[rpc])
		}
		if got := annotations[tool] != nil && annotations[tool].ReadOnlyHint; got != test.readOnly {
			t.Errorf("tool %s read-only = %v, want %v", tool, got, test.readOnly)
		}
		if !test.readOnly && annotations[tool] != nil && annotations[tool].IdempotentHint {
			t.Errorf("tool %s is declared idempotent", tool)
		}
		h.billing.reset()
		result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: test.arguments})
		if err != nil || result.IsError {
			t.Fatalf("%s: %+v, %v", tool, result, err)
		}
		if got := h.billing.seen(); len(got) != 1 || got[0] != test.want {
			t.Errorf("tool %s reached %v, want [%s]", tool, got, test.want)
		}
	}
	for tool, words := range map[string][]string{
		"get_plan_page":       {"billing.read"},
		"list_invoices":       {"billing.read", "preview", "newest first", "24"},
		"subscribe_plan":      {"billing.manage", "owners only"},
		"change_plan":         {"billing.manage", "get_plan_page", "currency"},
		"cancel_subscription": {"billing.manage", "get_plan_page"},
	} {
		for _, w := range words {
			if !strings.Contains(descriptions[tool], w) {
				t.Errorf("tool %s description lacks %q: %s", tool, w, descriptions[tool])
			}
		}
	}
}

func TestABillingTimingOtherThanNowOrPeriodEndNeverReachesTheServer(t *testing.T) {
	h := newHarness(t)
	session := h.connect(t, h.token(nil))
	for _, tc := range []struct {
		tool    string
		args    map[string]any
		namesIt bool // the refusal comes from the tool, not from the input schema
	}{
		{"change_plan", map[string]any{"account_id": "a1", "plan_key": "team", "plan_version": 1, "timing": "tomorrow", "based_on_subscription_id": "s"}, true},
		{"change_plan", map[string]any{"account_id": "a1", "plan_key": "team", "plan_version": 1, "based_on_subscription_id": "s"}, false},
		{"cancel_subscription", map[string]any{"account_id": "a1", "timing": "NOW", "based_on_subscription_id": "s"}, true},
	} {
		h.billing.reset()
		result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: tc.tool, Arguments: tc.args})
		if err != nil {
			t.Fatal(err)
		}
		if !result.IsError {
			t.Errorf("%s %v: want a tool error", tc.tool, tc.args)
		} else if text := result.Content[0].(*mcp.TextContent).Text; tc.namesIt && (!strings.Contains(text, "now") || !strings.Contains(text, "period_end")) {
			t.Errorf("%s error = %q, want it to name now and period_end", tc.tool, text)
		}
		if got := h.billing.seen(); len(got) != 0 {
			t.Errorf("%s reached the server: %v", tc.tool, got)
		}
	}
}

func TestListInvoicesToolReturnsThePreviewAndThePastInvoices(t *testing.T) {
	h := newHarness(t)
	session := h.connect(t, h.token(nil))
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_invoices", Arguments: map[string]any{"account_id": "a1"}})
	if err != nil || result.IsError {
		t.Fatalf("%+v, %v", result, err)
	}
	text := result.Content[0].(*mcp.TextContent).Text
	for _, want := range []string{"inv-p", "gathering", "INV-0007", "paid"} {
		if !strings.Contains(text, want) {
			t.Errorf("result lacks %q: %s", want, text)
		}
	}
}
