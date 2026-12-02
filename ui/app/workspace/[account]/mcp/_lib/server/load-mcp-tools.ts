// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { type McpToolRow, selectTools } from "../mcp-wire";
import { listApiMcpServers, listApiMcpTools } from "./mcp-api";

export const TOOLS_PAGE_SIZE = 10;

interface LoadToolsParams {
  page: number;
  query?: string;
  serverId?: string;
}

/**
 * The tools of the servers that are not archived. The API lists the tools of one server, so the servers are
 * read first and their tools in parallel; the filter and the page are applied here.
 */
export async function loadMcpToolsTabData(accountId: string, params: LoadToolsParams): Promise<{
  toolsResult: { data: McpToolRow[]; count: number; page: number; pageSize: number; pageCount: number };
  serverOptions: { id: string; name: string }[];
}> {
  const servers = await listApiMcpServers(accountId, false);
  const wanted = params.serverId ? servers.filter((server) => server.id === params.serverId) : servers;
  const tools = (await Promise.all(wanted.map((server) => listApiMcpTools(accountId, server.id)))).flat();
  const result = selectTools(tools, servers, { query: params.query, page: params.page, pageSize: TOOLS_PAGE_SIZE });
  return {
    toolsResult: { data: result.rows, count: result.count, page: result.page, pageSize: result.pageSize, pageCount: result.pageCount },
    serverOptions: servers.map((server) => ({ id: server.id, name: server.name })).sort((a, b) => a.name.localeCompare(b.name)),
  };
}
