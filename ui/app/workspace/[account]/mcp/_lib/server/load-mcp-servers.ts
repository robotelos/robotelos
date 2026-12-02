// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { type ApiMcpBinding, type McpServerRow, primaryBinding, selectServers, serverListNeedsArchived, serverListNeedsHealth, toServerRow } from "../mcp-wire";
import { listApiMcpBindings, listApiMcpServers } from "./mcp-api";

export const SERVERS_PAGE_SIZE = 10;

/** The servers of the account, for the filter of the tools list. Archived servers are not offered. */
export async function loadMcpServers(accountId: string): Promise<{ id: string; name: string }[]> {
  const servers = await listApiMcpServers(accountId, false);
  return servers.map((server) => ({ id: server.id, name: server.name })).sort((a, b) => a.name.localeCompare(b.name));
}

interface LoadServersParams {
  page: number;
  query?: string;
  status?: string;
}

/** The primary binding of each server, read one server at a time: the address and the health are the binding's. */
async function primaryBindings(accountId: string, serverIds: readonly string[]): Promise<Map<string, ApiMcpBinding>> {
  const found = await Promise.all(serverIds.map(async (id) => [id, primaryBinding(await listApiMcpBindings(accountId, id))] as const));
  const bindings = new Map<string, ApiMcpBinding>();
  for (const [id, binding] of found) if (binding) bindings.set(id, binding);
  return bindings;
}

/**
 * The servers tab. The list is filtered, sorted and cut into pages here (the page number of the address is the person's
 * own). The address and the health of a row are those of the server's primary binding: they are read for the rows of the
 * page, or for every active server when the filter narrows by health, which only a binding knows.
 */
export async function loadMcpServersTabData(accountId: string, params: LoadServersParams): Promise<{
  data: McpServerRow[];
  count: number;
  page: number;
  pageSize: number;
  pageCount: number;
}> {
  const servers = await listApiMcpServers(accountId, serverListNeedsArchived(params.status));
  const select = { query: params.query, status: params.status, page: params.page, pageSize: SERVERS_PAGE_SIZE };
  if (serverListNeedsHealth(params.status)) {
    const bindings = await primaryBindings(accountId, servers.filter((server) => !server.archivedAt).map((server) => server.id));
    const result = selectServers(servers, select, bindings);
    return { data: result.rows, count: result.count, page: result.page, pageSize: result.pageSize, pageCount: result.pageCount };
  }
  const result = selectServers(servers, select);
  const bindings = await primaryBindings(accountId, result.rows.map((row) => row.id));
  const byId = new Map(servers.map((server) => [server.id, server]));
  const data = result.rows.map((row) => toServerRow(byId.get(row.id)!, bindings.get(row.id)));
  return { data, count: result.count, page: result.page, pageSize: result.pageSize, pageCount: result.pageCount };
}
