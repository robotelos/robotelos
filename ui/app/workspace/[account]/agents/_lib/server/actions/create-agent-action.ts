// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use server";

import { revalidatePath } from "next/cache";

import { actionRefusal } from "~/lib/action-refusal";
import { getLogger } from "~/lib/logger";

import pathsConfig, { createWorkspaceAccountPath } from "~/config/paths.config";

import { type AgentCreateInput, draftRevision, toCreateAgent } from "../../../../agent/_lib/agent-wire";
import { createApiAgent, createApiAgentRelease } from "../../../../agent/_lib/server/agent-api";
import { refusalOf } from "../../../../agent/_lib/server/agent-refusal";

/**
 * Creates the agent and its first release. The API creates an agent with a draft and no release; the wizard makes
 * release 1 from that draft right away, so a new agent is one that can be deployed. They are two calls: when the second
 * fails the agent is there with its draft, and "Create release" on Release > Releases makes the release.
 */
export async function createAgentAction(account: string, input: Omit<AgentCreateInput, "prompt_version_id"> & { prompt_version_id?: string }) {
  if (!input.ai_model_version_id) {
    return actionRefusal({ code: "model_required", message: "Choose a model for the agent.", fields: { model: "Choose a model for the agent." } });
  }
  if (!input.prompt_version_id) {
    return actionRefusal({ code: "prompt_required", message: "Choose a prompt for the agent, or create one.", fields: { prompt: "Choose a prompt for the agent, or create one." } });
  }
  let agentId: string;
  let revision: number;
  try {
    const created = await createApiAgent(account, toCreateAgent({ ...input, prompt_version_id: input.prompt_version_id }));
    agentId = created.agent.id;
    revision = draftRevision(created.draft);
  } catch (error) {
    const refusal = refusalOf(error);
    if (refusal) return refusal;
    throw error;
  }
  try {
    await createApiAgentRelease(account, agentId, revision);
  } catch (error) {
    // The agent exists: the person lands on it and creates the release there.
    getLogger().error({ error, agentId }, "The first release of a new agent could not be created");
  }
  revalidatePath(createWorkspaceAccountPath(pathsConfig.app.workspaceAgents, account), "page");
  return { success: true as const, agentId };
}
