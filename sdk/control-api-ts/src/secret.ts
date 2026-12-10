// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { unwrap, type ControlApiClient } from "./client.js";
import type { components } from "./generated/schema.js";

// No call here carries a value: a secret is named by the id segment of its reference (the model id of
// secret://models/{id}, the binding id of secret://mcp-bindings/{id}), a version by its id, and what comes back is the
// environment and the state.

export type Secret = components["schemas"]["v1Secret"];
export type SecretVersion = components["schemas"]["v1SecretVersion"];
export type SecretVersionState = components["schemas"]["v1SecretVersionState"];

export interface GetSecretInput {
  accountId: string;
  /** The id segment of the reference. */
  id: string;
}

export interface RevokeSecretVersionInput extends GetSecretInput {
  versionId: string;
}

/**
 * Reads the versions of a secret granted to fleets, with the state of each per environment (`GET .../secrets/{id}`).
 * A secret with no granted version is NOT_FOUND (a ControlApiError with status 404); a member without the read
 * permission of the kind is refused (403).
 */
export async function getSecret(client: ControlApiClient, input: GetSecretInput): Promise<Secret> {
  const result = await client.GET("/api/v1/accounts/{accountId}/secrets/{id}", {
    params: { path: { accountId: input.accountId, id: input.id } },
  });
  return unwrap(result);
}

/**
 * Revokes one version (`POST .../secrets/{id}/versions/{versionId}:revoke`) and returns it with its state. A repeat
 * succeeds and changes nothing. It needs the manage permission of the kind; a refusal is a ControlApiError.
 */
export async function revokeSecretVersion(client: ControlApiClient, input: RevokeSecretVersionInput): Promise<SecretVersion> {
  const result = await client.POST("/api/v1/accounts/{accountId}/secrets/{id}/versions/{versionId}:revoke", {
    params: { path: { accountId: input.accountId, id: input.id, versionId: input.versionId } },
    body: {},
  });
  return unwrap(result);
}
