// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

export { createClient, unwrap } from "./client.js";
export type { ClientOptions, ControlApiClient } from "./client.js";
export { ControlApiError, VERSION_CONFLICT, errorFromBody, errorFromResponse } from "./errors.js";
export type { ErrorDetail, ErrorInfo } from "./errors.js";
export { lockBody, lockQuery, versionLock } from "./lock.js";
export type { VersionLock, VersionLockInput } from "./lock.js";
export { paginate, paginateItems } from "./paging.js";
export type { PageRequest, PagingOptions } from "./paging.js";
export type { components, operations, paths } from "./generated/schema.js";
export { revokeAgentRollout } from "./rollout.js";
export type { AgentRollout, RevokeAgentRolloutInput } from "./rollout.js";
export { getSecret, revokeSecretVersion } from "./secret.js";
export type { GetSecretInput, RevokeSecretVersionInput, Secret, SecretVersion, SecretVersionState } from "./secret.js";
