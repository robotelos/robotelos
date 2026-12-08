// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { cache } from "react";

import { controlApi } from "~/lib/control-api";

import type { ApiAgent, ApiAgentDraft, ApiAgentRelease, ApiAgentSpec } from "../agent-wire";

// The Agents service of the Platform API (api/proto/robotelos/controlplane/v1/platform.proto), which the CLI and the MCP
// server use too. An agent is a record (name, description, category, scope), a working draft (the spec, locked by its
// revision) and numbered, immutable releases. Every call names the account it works in: the account
// of the page URL, never the active account of the user.

const agentsPath = (accountId: string, suffix = "") => `/api/v1/accounts/${encodeURIComponent(accountId)}/agents${suffix}`;
const one = (accountId: string, id: string, suffix = "") => agentsPath(accountId, `/${encodeURIComponent(id)}${suffix}`);
const withQuery = (path: string, query: URLSearchParams) => (query.size > 0 ? `${path}?${query.toString()}` : path);

/** The lock of a change of the agent record: the version it was built on (1 or more), or force. */
export interface AgentLock {
  expectedVersion?: number;
  force?: boolean;
}

export interface ApiAgentPage {
  agents: ApiAgent[];
  /** Empty on the last page. */
  nextPageToken: string;
  /** How many agents the filters match, over all pages. */
  totalSize: number;
}

export interface ApiAgentListParams {
  pageSize: number;
  pageToken?: string;
  query?: string;
  scope?: string;
  category?: string;
  orderBy?: string;
}

/** One page of the agents. The empty filters are left out, and a scope the API does not know filters nothing. */
export async function listApiAgents(accountId: string, params: ApiAgentListParams): Promise<ApiAgentPage> {
  const query = new URLSearchParams({ pageSize: String(params.pageSize) });
  if (params.pageToken) query.set("pageToken", params.pageToken);
  if (params.query?.trim()) query.set("query", params.query.trim());
  if (params.scope === "team" || params.scope === "personal") query.set("scope", params.scope);
  if (params.category?.trim()) query.set("category", params.category.trim());
  if (params.orderBy) query.set("orderBy", params.orderBy);
  const response = await controlApi<Partial<ApiAgentPage>>(withQuery(agentsPath(accountId), query));
  return { agents: response.agents ?? [], nextPageToken: response.nextPageToken ?? "", totalSize: response.totalSize ?? 0 };
}

/** The record of the agent as it is now. */
export async function readApiAgent(accountId: string, id: string): Promise<ApiAgent> {
  return controlApi<ApiAgent>(one(accountId, id));
}

/** The working draft of the agent as it is now: what the pages edit. */
export async function readApiAgentDraft(accountId: string, id: string): Promise<ApiAgentDraft> {
  return controlApi<ApiAgentDraft>(one(accountId, id, "/draft"));
}

/** The record, for the loaders of a page: one request reads it once however many of them ask. */
export const getApiAgent = cache(readApiAgent);

/** The working draft, for the loaders of a page. */
export const getApiAgentDraft = cache(readApiAgentDraft);

export interface ApiCreateAgent {
  name: string;
  description: string;
  category: string;
  scope: string;
  spec: ApiAgentSpec;
}

export interface ApiCreatedAgent {
  agent: ApiAgent;
  draft: ApiAgentDraft;
}

/** Creates the agent with its draft. It has no release yet. */
export async function createApiAgent(accountId: string, input: ApiCreateAgent): Promise<ApiCreatedAgent> {
  return controlApi<ApiCreatedAgent>(agentsPath(accountId), { method: "POST", body: input });
}

/** Replaces the name, the description and the category, and the visibility when it is given. This is no new release and does not move the draft. */
export async function updateApiAgent(accountId: string, id: string, record: { name: string; description: string; category: string; visibility?: string }, lock: AgentLock): Promise<ApiAgent> {
  return controlApi<ApiAgent>(one(accountId, id), { method: "PUT", body: { ...record, ...lockBody(lock) } });
}

/** Replaces the content of the draft, if it is still at the revision the change was built on, or forced. */
export async function updateApiAgentDraft(accountId: string, id: string, spec: ApiAgentSpec, expectedRevision: number, force: boolean): Promise<ApiAgentDraft> {
  return controlApi<ApiAgentDraft>(one(accountId, id, "/draft"), { method: "PUT", body: { spec, expectedRevision, force } });
}

/** Freezes the draft into the next release. A draft no release lacks anything of answers with that release. */
export async function createApiAgentRelease(accountId: string, id: string, expectedRevision: number): Promise<ApiAgentRelease> {
  return controlApi<ApiAgentRelease>(one(accountId, id, "/releases"), { method: "POST", body: { expectedRevision } });
}

export interface ApiAgentReleasePage {
  releases: ApiAgentRelease[];
  nextPageToken: string;
  /** How many releases the agent has. */
  totalSize: number;
}

/** One page of the releases of the agent, the oldest first unless the order says otherwise ("number desc"). */
export async function listApiAgentReleases(accountId: string, id: string, params: { pageSize: number; pageToken?: string; orderBy?: string }): Promise<ApiAgentReleasePage> {
  const query = new URLSearchParams({ pageSize: String(params.pageSize) });
  if (params.pageToken) query.set("pageToken", params.pageToken);
  if (params.orderBy) query.set("orderBy", params.orderBy);
  const response = await controlApi<Partial<ApiAgentReleasePage>>(withQuery(one(accountId, id, "/releases"), query));
  return { releases: response.releases ?? [], nextPageToken: response.nextPageToken ?? "", totalSize: response.totalSize ?? 0 };
}

/** The release of a number, with the canonical JSON text its digest covers. */
export async function getApiAgentRelease(accountId: string, id: string, version: number): Promise<ApiAgentRelease> {
  return controlApi<ApiAgentRelease>(one(accountId, id, `/releases/${version}`));
}

/** Copies the working draft under the next free name: a team agent, or a personal one of the caller. */
export async function duplicateApiAgent(accountId: string, id: string, personal: boolean): Promise<ApiCreatedAgent> {
  return controlApi<ApiCreatedAgent>(one(accountId, id, ":duplicate"), { method: "POST", body: { personal } });
}

/** Removes the agent with its draft and releases. The lock travels in the query: a DELETE has no body. */
export async function deleteApiAgent(accountId: string, id: string, lock: AgentLock): Promise<void> {
  const query = new URLSearchParams();
  if (lock.expectedVersion !== undefined) query.set("expectedVersion", String(lock.expectedVersion));
  if (lock.force) query.set("force", "true");
  await controlApi<void>(withQuery(one(accountId, id), query), { method: "DELETE" });
}

function lockBody(lock: AgentLock): AgentLock {
  return { ...(lock.expectedVersion !== undefined ? { expectedVersion: lock.expectedVersion } : {}), ...(lock.force ? { force: true } : {}) };
}
