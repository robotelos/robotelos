// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { unwrap, type ControlApiClient } from "./client.js";
import type { components } from "./generated/schema.js";

export type AgentRollout = components["schemas"]["v1AgentRollout"];

export interface RevokeAgentRolloutInput {
  accountId: string;
  agentId: string;
  environment: string;
  /** When set, the call is aborted (HTTP 409) unless this is still the current generation. */
  expectedGeneration?: string;
}

/**
 * Stops an environment serving an agent (`POST .../rollout:revoke`). The rollout keeps its version and history,
 * reads back with `spec.revoked` and `status.state` REVOKED, and revoking a revoked rollout changes nothing.
 * Throws a ControlApiError when the server refuses.
 */
export async function revokeAgentRollout(client: ControlApiClient, input: RevokeAgentRolloutInput): Promise<AgentRollout> {
  const result = await client.POST("/api/v1/accounts/{accountId}/agents/{agentId}/environments/{environment}/rollout:revoke", {
    params: { path: { accountId: input.accountId, agentId: input.agentId, environment: input.environment } },
    body: input.expectedGeneration === undefined ? {} : { expectedGeneration: input.expectedGeneration },
  });
  return unwrap(result);
}
