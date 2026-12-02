// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { listApiMcpServers, listApiMcpTools } from "../../../mcp/_lib/server/mcp-api";
import { type McpToolOption, toToolOptions } from "../../../mcp/_lib/mcp-wire";

export interface McpToolChoices {
  servers: { id: string; name: string; title: string | null; description: string | null }[];
  tools: McpToolOption[];
}

/**
 * The tools a skill may be given: those the account's servers have synced, except the tools of archived servers
 * and tools that were removed by a later sync. A tool the skill already allows is kept even if its server was
 * archived since (marked), so that saving the skill does not drop it silently.
 */
export async function loadMcpToolOptions(accountId: string, alreadyAllowed: readonly string[] = []): Promise<McpToolChoices> {
  const servers = await listApiMcpServers(accountId, alreadyAllowed.length > 0);
  const offered = alreadyAllowed.length > 0 ? servers : servers.filter((server) => !server.archivedAt);
  const tools = (await Promise.all(offered.map((server) => listApiMcpTools(accountId, server.id)))).flat();
  const options = toToolOptions(servers, tools, alreadyAllowed);
  const withTools = new Set(options.map((option) => option.serverId));
  return {
    servers: servers
      .filter((server) => withTools.has(server.id))
      .map((server) => ({ id: server.id, name: server.name, title: server.title ?? null, description: server.description ?? null }))
      .sort((a, b) => (a.title ?? a.name).localeCompare(b.title ?? b.name)),
    tools: options,
  };
}
