// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { type Lock, MAX_PAGE_SIZE, collectPages, lockFields, lockQuery } from "~/lib/api-lock";
import { controlApi, putCredential } from "~/lib/control-api";

import type { ApiMcpBinding, ApiMcpBindingSpec, ApiMcpServer, ApiMcpServerSpec, ApiMcpTool, ApiMcpToolCall } from "../mcp-wire";

// The McpServers service of the Control API (api/proto/robotelos/controlplane/v1/mcp_servers.proto). Every call
// names the account it works in: the account of the page URL, never the active account of the user.

const accountPath = (accountId: string) => `/api/v1/accounts/${encodeURIComponent(accountId)}`;
const serverPath = (accountId: string, id: string, suffix = "") => `${accountPath(accountId)}/mcp-servers/${encodeURIComponent(id)}${suffix}`;
const toolPath = (accountId: string, id: string, suffix = "") => `${accountPath(accountId)}/mcp-tools/${encodeURIComponent(id)}${suffix}`;

/** Every server of the account, read page by page; archived ones only when asked for. */
export async function listApiMcpServers(accountId: string, includeArchived = false): Promise<ApiMcpServer[]> {
  return collectPages(async (pageToken) => {
    const query = new URLSearchParams({ pageSize: String(MAX_PAGE_SIZE) });
    if (includeArchived) query.set("includeArchived", "true");
    if (pageToken) query.set("pageToken", pageToken);
    const response = await controlApi<{ servers?: ApiMcpServer[]; nextPageToken?: string }>(`${accountPath(accountId)}/mcp-servers?${query}`);
    return { items: response.servers ?? [], nextPageToken: response.nextPageToken };
  });
}

export async function getApiMcpServer(accountId: string, id: string): Promise<ApiMcpServer> {
  return controlApi<ApiMcpServer>(serverPath(accountId, id));
}

/** A server is created with its first binding, which holds the address: the spec has none. */
export async function createApiMcpServer(accountId: string, spec: ApiMcpServerSpec, initialBinding: ApiMcpBindingSpec): Promise<ApiMcpServer> {
  return controlApi<ApiMcpServer>(`${accountPath(accountId)}/mcp-servers`, { method: "POST", body: { spec, initialBinding } });
}

export async function updateApiMcpServer(accountId: string, id: string, spec: ApiMcpServerSpec, expectedVersion: number, force: boolean): Promise<ApiMcpServer> {
  return controlApi<ApiMcpServer>(serverPath(accountId, id), { method: "PUT", body: { spec, ...lockFields(force ? { force: true } : { expectedVersion }) } });
}

export async function archiveApiMcpServer(accountId: string, id: string, lock: Lock): Promise<ApiMcpServer> {
  return controlApi<ApiMcpServer>(serverPath(accountId, id, `:archive${lockQuery(lock)}`), { method: "POST" });
}

export async function unarchiveApiMcpServer(accountId: string, id: string, lock: Lock): Promise<ApiMcpServer> {
  return controlApi<ApiMcpServer>(serverPath(accountId, id, `:unarchive${lockQuery(lock)}`), { method: "POST" });
}

export async function deleteApiMcpServer(accountId: string, id: string, lock: Lock): Promise<void> {
  await controlApi<void>(serverPath(accountId, id, lockQuery(lock)), { method: "DELETE" });
}

const environmentQuery = (environment: string) => (environment ? `?environment=${encodeURIComponent(environment)}` : "");

/** Discovers the tools through the binding of the environment; empty means the default one (dev, or the binding for all). */
export async function syncApiMcpServerTools(accountId: string, id: string, environment = ""): Promise<ApiMcpTool[]> {
  const response = await controlApi<{ tools?: ApiMcpTool[] }>(serverPath(accountId, id, `:syncTools${environmentQuery(environment)}`), { method: "POST" });
  return response.tools ?? [];
}

/** The health is the binding's: the check returns the binding with its new status. */
export async function checkApiMcpServerHealth(accountId: string, id: string, environment = ""): Promise<ApiMcpBinding> {
  return controlApi<ApiMcpBinding>(serverPath(accountId, id, `:checkHealth${environmentQuery(environment)}`), { method: "POST" });
}

export async function listApiMcpTools(accountId: string, serverId: string): Promise<ApiMcpTool[]> {
  return collectPages(async (pageToken) => {
    const query = new URLSearchParams({ pageSize: String(MAX_PAGE_SIZE) });
    if (pageToken) query.set("pageToken", pageToken);
    const response = await controlApi<{ tools?: ApiMcpTool[]; nextPageToken?: string }>(`${serverPath(accountId, serverId, "/tools")}?${query}`);
    return { items: response.tools ?? [], nextPageToken: response.nextPageToken };
  });
}

/** The bindings of a server, the default one (environment "all") first. */
export async function listApiMcpBindings(accountId: string, serverId: string): Promise<ApiMcpBinding[]> {
  const response = await controlApi<{ bindings?: ApiMcpBinding[] }>(serverPath(accountId, serverId, "/bindings"));
  return response.bindings ?? [];
}

export async function getApiMcpBinding(accountId: string, serverId: string, environment: string): Promise<ApiMcpBinding> {
  return controlApi<ApiMcpBinding>(serverPath(accountId, serverId, `/bindings/${encodeURIComponent(environment)}`));
}

/** Changes the address of a binding; it has its own lock, the number of its current version. */
export async function updateApiMcpBinding(accountId: string, serverId: string, environment: string, url: string, lock: Lock): Promise<ApiMcpBinding> {
  return controlApi<ApiMcpBinding>(serverPath(accountId, serverId, `/bindings/${encodeURIComponent(environment)}`), { method: "PUT", body: { url, ...lockFields(lock) } });
}

/** Stores or rotates the credential of a binding at its reference. The binding does not change. */
export async function setApiMcpBindingCredential(accountId: string, binding: Pick<ApiMcpBinding, "id" | "secretRef">, value: string): Promise<void> {
  await putCredential(accountId, binding.secretRef || `secret://mcp-bindings/${binding.id}`, value);
}

export async function getApiMcpTool(accountId: string, id: string): Promise<ApiMcpTool> {
  return controlApi<ApiMcpTool>(toolPath(accountId, id));
}

export async function callApiMcpTool(accountId: string, id: string, args: Record<string, unknown>, confirm: boolean): Promise<ApiMcpToolCall> {
  return controlApi<ApiMcpToolCall>(toolPath(accountId, id, ":call"), { method: "POST", body: { arguments: args, confirm } });
}
