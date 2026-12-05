// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpapi

import (
	"context"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

type getUsageToolInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
}

// addUsageTools offers what the account has used of its allowance.
func addUsageTools(server *mcp.Server, client controlplanev1.UsageClient, logger *slog.Logger) {
	readonly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	add(server, client, logger, AuthoringToolForMethod["Usage/GetUsage"], "Show the credits the account has used this period, what is left of its allowance, and whether the allowance is suspended. Owners and maintainers only. The figures follow the metering service by a few seconds.", readonly, func(ctx context.Context, c controlplanev1.UsageClient, in getUsageToolInput) (*controlplanev1.UsageReport, error) {
		return c.GetUsage(ctx, &controlplanev1.GetUsageRequest{AccountId: in.AccountID})
	})
}

type usageAllowanceToolInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
}

type setUsageAllowanceToolInput struct {
	AccountID      string `json:"account_id" jsonschema:"the account ID"`
	Credits        int64  `json:"credits" jsonschema:"credits per month; 0 is an allowance of zero"`
	BasedOnVersion int64  `json:"based_on_version" jsonschema:"0 to create the allowance, otherwise the version last read with get_usage_allowance"`
}

type suspendUsageAllowanceToolInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
	Suspended bool   `json:"suspended" jsonschema:"true to suspend, false to lift the suspension"`
	Reason    string `json:"reason,omitempty" jsonschema:"why the allowance is suspended; required to suspend"`
}

// addUsageAdminTools offers the allowance of an account to platform administrators; the Control API refuses everyone else.
func addUsageAdminTools(server *mcp.Server, client controlplanev1.UsageAdminClient, logger *slog.Logger) {
	readonly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	idempotent := &mcp.ToolAnnotations{IdempotentHint: true}
	add(server, client, logger, AuthoringToolForMethod["UsageAdmin/GetUsageAllowance"], "Show the allowance of an account: credits per month, its version and whether it is suspended. Platform administrators only.", readonly, func(ctx context.Context, c controlplanev1.UsageAdminClient, in usageAllowanceToolInput) (*controlplanev1.UsageAllowance, error) {
		return c.GetUsageAllowance(ctx, &controlplanev1.GetUsageAllowanceRequest{AccountId: in.AccountID})
	})
	add(server, client, logger, AuthoringToolForMethod["UsageAdmin/SetUsageAllowance"], "Set the credits per month of an account. based_on_version is 0 to create the allowance and otherwise the version last read; a stale version is refused. A lower amount keeps what the period has used. Platform administrators only.", idempotent, func(ctx context.Context, c controlplanev1.UsageAdminClient, in setUsageAllowanceToolInput) (*controlplanev1.UsageAllowance, error) {
		return c.SetUsageAllowance(ctx, &controlplanev1.SetUsageAllowanceRequest{AccountId: in.AccountID, Credits: in.Credits, BasedOnVersion: in.BasedOnVersion})
	})
	add(server, client, logger, AuthoringToolForMethod["UsageAdmin/SuspendUsageAllowance"], "Suspend the allowance of an account with a reason, or lift the suspension. Suspension is its own state and not the same as an exhausted allowance. Platform administrators only.", idempotent, func(ctx context.Context, c controlplanev1.UsageAdminClient, in suspendUsageAllowanceToolInput) (*controlplanev1.UsageAllowance, error) {
		return c.SuspendUsageAllowance(ctx, &controlplanev1.SuspendUsageAllowanceRequest{AccountId: in.AccountID, Suspended: in.Suspended, Reason: in.Reason})
	})
}
