// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpapi

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

type getPlanPageToolInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
}

type listInvoicesToolInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
}

type exportFocusToolInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
	Period    string `json:"period" jsonschema:"the billing month, written YYYY-MM"`
}

type subscribePlanToolInput struct {
	AccountID   string `json:"account_id" jsonschema:"the account ID"`
	PlanKey     string `json:"plan_key" jsonschema:"the plan key, as listed by get_plan_page"`
	PlanVersion int32  `json:"plan_version" jsonschema:"the plan version, as listed by get_plan_page"`
}

type changePlanToolInput struct {
	AccountID             string `json:"account_id" jsonschema:"the account ID"`
	PlanKey               string `json:"plan_key" jsonschema:"the plan key to move to"`
	PlanVersion           int32  `json:"plan_version" jsonschema:"the plan version to move to"`
	Timing                string `json:"timing" jsonschema:"when the change takes effect: now or period_end"`
	BasedOnSubscriptionID string `json:"based_on_subscription_id" jsonschema:"the subscription id last read with get_plan_page"`
}

type cancelSubscriptionToolInput struct {
	AccountID             string `json:"account_id" jsonschema:"the account ID"`
	Timing                string `json:"timing" jsonschema:"when the cancellation takes effect: now or period_end"`
	BasedOnSubscriptionID string `json:"based_on_subscription_id" jsonschema:"the subscription id last read with get_plan_page"`
}

// changeTimingOf maps the tool's words to the enum. Anything else, an empty value included, is refused here, so
// the Control API never receives an unspecified timing on behalf of a model that left it out.
func changeTimingOf(s string) (controlplanev1.ChangeTiming, error) {
	switch s {
	case "now":
		return controlplanev1.ChangeTiming_CHANGE_TIMING_NOW, nil
	case "period_end":
		return controlplanev1.ChangeTiming_CHANGE_TIMING_PERIOD_END, nil
	}
	return controlplanev1.ChangeTiming_CHANGE_TIMING_UNSPECIFIED, status.Error(codes.InvalidArgument, fmt.Sprintf("timing must be now or period_end, got %q", s))
}

// addBillingTools offers the plan page and the moves between plans of one account.
func addBillingTools(server *mcp.Server, client controlplanev1.BillingClient, logger *slog.Logger) {
	readonly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	changing := &mcp.ToolAnnotations{}
	add(server, client, logger, AuthoringToolForMethod["Billing/GetPlanPage"], "Show the plan of the account, a change scheduled for the end of the period, and every plan it could be on with what moving there changes in fee and credits, and why a plan is not selectable. Reading needs billing.read (owners, maintainers). The subscription id it returns is the one change_plan and cancel_subscription must name.", readonly, func(ctx context.Context, c controlplanev1.BillingClient, in getPlanPageToolInput) (*controlplanev1.PlanPage, error) {
		return c.GetPlanPage(ctx, &controlplanev1.GetPlanPageRequest{AccountId: in.AccountID})
	})
	add(server, client, logger, AuthoringToolForMethod["Billing/ListInvoices"], "List the invoices of the account: the bill preview first (preview true, not final), then past invoices newest first, at most 24, each with its lines. Needs billing.read (owners, maintainers).", readonly, func(ctx context.Context, c controlplanev1.BillingClient, in listInvoicesToolInput) (*controlplanev1.ListInvoicesResponse, error) {
		return c.ListInvoices(ctx, &controlplanev1.ListInvoicesRequest{AccountId: in.AccountID})
	})
	add(server, client, logger, AuthoringToolForMethod["Billing/ExportFocus"], "Export the cost file of one billing month (period, YYYY-MM) as FOCUS 1.4 CSV: one row per line of every billed invoice of the month. The bill preview, drafts and void invoices are not in it; a month without invoices returns the header only. Returns the file name, the CSV and the number of rows. Needs billing.read (owners, maintainers).", readonly, func(ctx context.Context, c controlplanev1.BillingClient, in exportFocusToolInput) (*controlplanev1.ExportFocusResponse, error) {
		return c.ExportFocus(ctx, &controlplanev1.ExportFocusRequest{AccountId: in.AccountID, Period: in.Period})
	})
	add(server, client, logger, AuthoringToolForMethod["Billing/Subscribe"], "Put an account that has no plan on an active plan version; the allowance set outside a plan is replaced by the plan's credits. Needs billing.manage (owners only).", changing, func(ctx context.Context, c controlplanev1.BillingClient, in subscribePlanToolInput) (*controlplanev1.Subscription, error) {
		return c.Subscribe(ctx, &controlplanev1.SubscribeRequest{AccountId: in.AccountID, PlanKey: in.PlanKey, PlanVersion: in.PlanVersion})
	})
	add(server, client, logger, AuthoringToolForMethod["Billing/ChangePlan"], "Move the account to another active plan version, now or at the end of the period (timing: now or period_end). based_on_subscription_id is the subscription id last read with get_plan_page; the call is refused when the subscription has moved since. A change to a plan in another currency is refused. Needs billing.manage (owners only).", changing, func(ctx context.Context, c controlplanev1.BillingClient, in changePlanToolInput) (*controlplanev1.Subscription, error) {
		timing, err := changeTimingOf(in.Timing)
		if err != nil {
			return nil, err
		}
		return c.ChangePlan(ctx, &controlplanev1.ChangePlanRequest{AccountId: in.AccountID, PlanKey: in.PlanKey, PlanVersion: in.PlanVersion, Timing: timing, BasedOnSubscriptionId: in.BasedOnSubscriptionID})
	})
	add(server, client, logger, AuthoringToolForMethod["Billing/CancelSubscription"], "End the account's plan, now or at the end of the period (timing: now or period_end). based_on_subscription_id is the subscription id last read with get_plan_page. Refused while a change is scheduled. Needs billing.manage (owners only).", changing, func(ctx context.Context, c controlplanev1.BillingClient, in cancelSubscriptionToolInput) (*emptypb.Empty, error) {
		timing, err := changeTimingOf(in.Timing)
		if err != nil {
			return nil, err
		}
		return c.CancelSubscription(ctx, &controlplanev1.CancelSubscriptionRequest{AccountId: in.AccountID, Timing: timing, BasedOnSubscriptionId: in.BasedOnSubscriptionID})
	})
}
