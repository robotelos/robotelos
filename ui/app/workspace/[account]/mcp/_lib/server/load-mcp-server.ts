// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { notFound } from "next/navigation";

import { ControlApiError } from "~/lib/control-api";

import { type McpServerDetail, primaryBinding, toServerDetail } from "../mcp-wire";
import { getApiMcpServer, listApiMcpBindings } from "./mcp-api";

export type { McpServerDetail };

export async function loadMcpServer(accountId: string, id: string): Promise<McpServerDetail> {
  try {
    const [server, bindings] = await Promise.all([getApiMcpServer(accountId, id), listApiMcpBindings(accountId, id)]);
    return toServerDetail(server, primaryBinding(bindings));
  } catch (error) {
    if (error instanceof ControlApiError && (error.status === 404 || error.status === 403)) notFound();
    throw error;
  }
}
