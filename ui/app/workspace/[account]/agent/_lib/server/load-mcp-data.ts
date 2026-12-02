// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { listApiMcpServers, listApiMcpTools } from "../../../mcp/_lib/server/mcp-api";
import type { McpSelectorServer, McpSelectorTool } from "../../../skills/_components/mcp-tool-selector";
import { toAgentToolOptions } from "../agent-wire";
import { getApiAgentDraft } from "./agent-api";

export interface AgentMcpData {
  servers: McpSelectorServer[];
  /** The id of a tool here is its pin: the server and the name of the tool (toolPinKey). */
  tools: McpSelectorTool[];
}

/**
 * The tools the agent may pin: those of the servers that are not archived, by the name the current catalog of the
 * server gives them. A tool the draft already pins stays in the list although its server was archived since.
 */
export async function loadAgentMcpData(accountId: string, agentId: string): Promise<AgentMcpData> {
  const [draft, servers] = await Promise.all([getApiAgentDraft(accountId, agentId), listApiMcpServers(accountId, true)]);
  const tools = (await Promise.all(servers.map((server) => listApiMcpTools(accountId, server.id)))).flat();
  return toAgentToolOptions(servers, tools, draft.spec?.mcpServers ?? []);
}
