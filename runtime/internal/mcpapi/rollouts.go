// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpapi

import (
	"context"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// RolloutToolForMethod maps the RPCs of the AgentRollouts service that have an MCP tool. Only revoke has one: the other
// rollout RPCs (apply, get, advance, list revisions) are reached through the CLI and the Control API. The parity test
// holds this map to the service: a name that is not an RPC, or a tool that is not registered, fails there.
var RolloutToolForMethod = map[string]string{
	"AgentRollouts/RevokeAgentRollout": "revoke_agent_rollout",
}

type revokeAgentRolloutInput struct {
	AccountID          string `json:"account_id" jsonschema:"the account ID"`
	AgentID            string `json:"agent_id" jsonschema:"the agent ID"`
	Environment        string `json:"environment" jsonschema:"the environment name, for example dev"`
	ExpectedGeneration *int64 `json:"expected_generation,omitempty" jsonschema:"the generation of the rollout the stop is based on; the call is refused if the rollout has moved"`
}

func addRolloutTools(server *mcp.Server, client controlplanev1.AgentRolloutsClient, logger *slog.Logger) {
	destructive := true
	add(server, client, logger, RolloutToolForMethod["AgentRollouts/RevokeAgentRollout"],
		"Stop an environment from serving an agent: the rollout keeps its version and history and shows the state REVOKED. Revoking a revoked rollout changes nothing. The agent serves again with an apply of the rollout with a version, as a new generation.", &mcp.ToolAnnotations{DestructiveHint: &destructive},
		func(ctx context.Context, c controlplanev1.AgentRolloutsClient, in revokeAgentRolloutInput) (*controlplanev1.AgentRollout, error) {
			return c.RevokeAgentRollout(ctx, &controlplanev1.RevokeAgentRolloutRequest{AccountId: in.AccountID, AgentId: in.AgentID, Environment: in.Environment, ExpectedGeneration: in.ExpectedGeneration})
		})
}
