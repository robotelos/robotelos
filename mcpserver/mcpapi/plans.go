// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpapi

import (
	"context"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

type listPlansToolInput struct{}

type getPlanToolInput struct {
	Key     string `json:"key" jsonschema:"the plan key"`
	Version int32  `json:"version,omitempty" jsonschema:"the version; 0 or left out is the latest"`
}

// planToolInput carries the fields of a plan that an administrator chooses.
type planToolInput struct {
	Key             string `json:"key" jsonschema:"the plan key: lower case letters, digits, - and _"`
	Name            string `json:"name" jsonschema:"the plan name"`
	Description     string `json:"description,omitempty" jsonschema:"what the plan is for"`
	Currency        string `json:"currency" jsonschema:"ISO 4217 code in capitals such as EUR; chosen by you, no default, and it cannot change later"`
	BaseFee         string `json:"base_fee,omitempty" jsonschema:"price per month as a decimal such as 49 or 49.90; empty for no fee"`
	IncludedCredits int64  `json:"included_credits" jsonschema:"credits granted each month"`
	CreditPrice     string `json:"credit_price,omitempty" jsonschema:"price of one credit beyond the included ones, such as 0.0002; empty for none"`
}

type updatePlanToolInput struct {
	planToolInput
	BasedOnVersion int32 `json:"based_on_version" jsonschema:"the version of the draft last read with get_plan"`
}

type planVersionToolInput struct {
	Key     string `json:"key" jsonschema:"the plan key"`
	Version int32  `json:"version" jsonschema:"the version"`
}

type createPlanVersionToolInput struct {
	Key string `json:"key" jsonschema:"the plan key"`
}

func planOf(in planToolInput) *controlplanev1.Plan {
	return &controlplanev1.Plan{Key: in.Key, Name: in.Name, Description: in.Description, Currency: in.Currency, BaseFee: in.BaseFee, IncludedCredits: in.IncludedCredits, CreditPrice: in.CreditPrice}
}

// addPlanAdminTools offers the plan catalog to platform administrators; the Control API refuses everyone else.
func addPlanAdminTools(server *mcp.Server, client controlplanev1.PlanAdminClient, logger *slog.Logger) {
	readonly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	idempotent := &mcp.ToolAnnotations{IdempotentHint: true}
	changing := &mcp.ToolAnnotations{}
	add(server, client, logger, AuthoringToolForMethod["PlanAdmin/ListPlans"], "List every version of every plan, archived ones included. Platform administrators only.", readonly, func(ctx context.Context, c controlplanev1.PlanAdminClient, _ listPlansToolInput) (*controlplanev1.ListPlansResponse, error) {
		return c.ListPlans(ctx, &controlplanev1.ListPlansRequest{})
	})
	add(server, client, logger, AuthoringToolForMethod["PlanAdmin/GetPlan"], "Show one version of a plan, or the latest. Platform administrators only.", readonly, func(ctx context.Context, c controlplanev1.PlanAdminClient, in getPlanToolInput) (*controlplanev1.Plan, error) {
		return c.GetPlan(ctx, &controlplanev1.GetPlanRequest{Key: in.Key, Version: in.Version})
	})
	add(server, client, logger, AuthoringToolForMethod["PlanAdmin/CreatePlan"], "Create version 1 of a plan as a draft. You must choose the currency. A draft is not offered to accounts until it is published. Platform administrators only.", changing, func(ctx context.Context, c controlplanev1.PlanAdminClient, in planToolInput) (*controlplanev1.Plan, error) {
		return c.CreatePlan(ctx, &controlplanev1.CreatePlanRequest{Plan: planOf(in)})
	})
	add(server, client, logger, AuthoringToolForMethod["PlanAdmin/UpdatePlan"], "Change the draft of a plan. based_on_version is the version last read; a published version is never edited, create a new version instead. The currency cannot change. Platform administrators only.", idempotent, func(ctx context.Context, c controlplanev1.PlanAdminClient, in updatePlanToolInput) (*controlplanev1.Plan, error) {
		return c.UpdatePlan(ctx, &controlplanev1.UpdatePlanRequest{Key: in.Key, Plan: planOf(in.planToolInput), BasedOnVersion: in.BasedOnVersion})
	})
	add(server, client, logger, AuthoringToolForMethod["PlanAdmin/PublishPlan"], "Publish a draft so that accounts can subscribe to it; the version it follows is archived. Platform administrators only.", changing, func(ctx context.Context, c controlplanev1.PlanAdminClient, in planVersionToolInput) (*controlplanev1.Plan, error) {
		return c.PublishPlan(ctx, &controlplanev1.PlanVersionRequest{Key: in.Key, Version: in.Version})
	})
	add(server, client, logger, AuthoringToolForMethod["PlanAdmin/ArchivePlan"], "Archive a published version so that no new subscription uses it. Existing subscriptions are not changed. Platform administrators only.", changing, func(ctx context.Context, c controlplanev1.PlanAdminClient, in planVersionToolInput) (*controlplanev1.Plan, error) {
		return c.ArchivePlan(ctx, &controlplanev1.PlanVersionRequest{Key: in.Key, Version: in.Version})
	})
	add(server, client, logger, AuthoringToolForMethod["PlanAdmin/CreatePlanVersion"], "Create the next draft of a plan from its latest version; refused while a draft is open. Platform administrators only.", changing, func(ctx context.Context, c controlplanev1.PlanAdminClient, in createPlanVersionToolInput) (*controlplanev1.Plan, error) {
		return c.CreatePlanVersion(ctx, &controlplanev1.CreatePlanVersionRequest{Key: in.Key})
	})
}
