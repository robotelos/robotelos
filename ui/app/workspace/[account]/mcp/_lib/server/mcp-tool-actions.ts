// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use server";

import { callApiMcpTool } from "./mcp-api";
import { refusalOf } from "./mcp-refusal";
import { toCallOutcome } from "../mcp-wire";

/**
 * Runs a tool once as a test. The attempt is stored by the API before the server is called. A tool that needs
 * approval is run only with `confirm`; without it the API refuses (code approval_required). The outcome is
 * `succeeded`, `failed` or `unknown`: unknown means the tool may have run, and is never reported as either.
 */
export async function callMcpToolAction(account: string, toolId: string, args: Record<string, unknown>, confirm: boolean) {
  const started = Date.now();
  try {
    const attempt = await callApiMcpTool(account, toolId, args, confirm);
    return { outcome: toCallOutcome(attempt), attemptId: attempt.id, durationMs: Date.now() - started };
  } catch (error) {
    const refusal = refusalOf(error);
    if (refusal) return refusal;
    throw error;
  }
}
