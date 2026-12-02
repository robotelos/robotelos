// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { notFound } from "next/navigation";

import { ControlApiError } from "~/lib/control-api";

import { type AgentSelections, toAgentSelections } from "../agent-wire";
import { getApiAgentDraft } from "./agent-api";

export type { AgentSelections };

/** What the working draft of the agent pins besides its model: version ids, and its tools by server and name. */
export async function loadAgentSelections(accountId: string, id: string): Promise<AgentSelections> {
  try {
    return toAgentSelections((await getApiAgentDraft(accountId, id)).spec);
  } catch (error) {
    if (error instanceof ControlApiError && (error.status === 404 || error.status === 403)) notFound();
    throw error;
  }
}
