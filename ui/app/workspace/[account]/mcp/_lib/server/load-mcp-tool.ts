// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { notFound } from "next/navigation";

import { ControlApiError } from "~/lib/control-api";

import { type McpToolDetail, primaryBinding, toServerDetail, toToolDetail } from "../mcp-wire";
import { getApiMcpServer, getApiMcpTool, listApiMcpBindings } from "./mcp-api";

export async function loadMcpTool(accountId: string, id: string) {
  try {
    const tool = await getApiMcpTool(accountId, id);
    const [apiServer, bindings] = await Promise.all([getApiMcpServer(accountId, tool.serverId), listApiMcpBindings(accountId, tool.serverId)]);
    const server = toServerDetail(apiServer, primaryBinding(bindings));
    return {
      tool: toToolDetail(tool) satisfies McpToolDetail,
      server: { id: server.id, name: server.name, url: server.url, auth_type: server.auth_type, transport_type: server.transport_type, forward_user_token: server.forward_user_token, archived: server.archived },
    };
  } catch (error) {
    if (error instanceof ControlApiError && (error.status === 404 || error.status === 403)) notFound();
    throw error;
  }
}
