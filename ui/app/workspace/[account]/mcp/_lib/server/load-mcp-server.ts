// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { notFound } from "next/navigation";

import { ControlApiError } from "~/lib/control-api";

import { bindingSecrets, type McpServerDetail, primaryBinding, toServerDetail } from "../mcp-wire";
import { getApiMcpServer, listApiMcpBindings } from "./mcp-api";

export type { McpServerDetail };

/** The detail of the page, and the credential of each binding as a fleet secret (the page shows their versions). */
export interface McpServerPage {
  server: McpServerDetail;
  secrets: { id: string; label: string }[];
}

export async function loadMcpServer(accountId: string, id: string): Promise<McpServerPage> {
  try {
    const [server, bindings] = await Promise.all([getApiMcpServer(accountId, id), listApiMcpBindings(accountId, id)]);
    return { server: toServerDetail(server, primaryBinding(bindings)), secrets: bindingSecrets(bindings) };
  } catch (error) {
    if (error instanceof ControlApiError && (error.status === 404 || error.status === 403)) notFound();
    throw error;
  }
}
