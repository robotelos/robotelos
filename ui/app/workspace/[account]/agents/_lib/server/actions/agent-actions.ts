// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use server";

import { revalidatePath } from "next/cache";

import pathsConfig, { createWorkspaceAccountPath } from "~/config/paths.config";

import { deleteApiAgent, duplicateApiAgent, readApiAgent } from "../../../../agent/_lib/server/agent-api";
import { refusalOf } from "../../../../agent/_lib/server/agent-refusal";

// The row actions of the agents list and the personal copy of the form. A refusal (a deployment uses a version,
// a role without the right) is returned as data: a thrown message is masked in production builds.

const refreshList = (account: string) => revalidatePath(createWorkspaceAccountPath(pathsConfig.app.workspaceAgents, account), "page");

/**
 * Deletes the agent with its draft, and its releases. The delete names the version of the agent it was
 * decided on: the one read here, as the CLI does (`robotelos agent delete`), so an agent that is changed between the
 * read and the delete is not removed unseen.
 */
export async function deleteAgentAction(account: string, input: { id: string }) {
  try {
    const agent = await readApiAgent(account, input.id);
    await deleteApiAgent(account, input.id, { expectedVersion: agent.version });
    refreshList(account);
    return { success: true as const };
  } catch (error) {
    const refusal = refusalOf(error);
    if (refusal) return { success: false as const, code: refusal.code, message: refusal.message };
    throw error;
  }
}

async function duplicate(account: string, id: string, personal: boolean) {
  try {
    const copy = await duplicateApiAgent(account, id, personal);
    refreshList(account);
    return { success: true as const, agentId: copy.agent.id };
  } catch (error) {
    const refusal = refusalOf(error);
    if (refusal) return { success: false as const, code: refusal.code, message: refusal.message };
    throw error;
  }
}

/** Copies the working draft whole, with its pins, under the next free name. The copy has no version yet. */
export async function duplicateAgentAction(account: string, input: { id: string }) {
  return duplicate(account, input.id, false);
}

/** Makes a personal copy, for the caller, of a team agent. */
export async function duplicatePersonalAgentAction(account: string, input: { id: string }) {
  return duplicate(account, input.id, true);
}
