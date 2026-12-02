// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { type WorkingDraftStateView } from "../working-draft-card";
import { draftRevision, toWorkingDraftState } from "../agent-wire";
import { getApiAgent, getApiAgentDraft } from "./agent-api";
import { listAllApiAgentReleases } from "./load-agent-releases";

/** The working draft of the agent: whether it holds something no release has taken, and the revision a release is created from. */
export async function loadAgentWorkingDraftState(accountId: string, id: string): Promise<{ state: WorkingDraftStateView; draftRevision: number }> {
  const [agent, draft, releases] = await Promise.all([getApiAgent(accountId, id), getApiAgentDraft(accountId, id), listAllApiAgentReleases(accountId, id)]);
  return { state: toWorkingDraftState(agent, draft, releases[0]?.number ?? null), draftRevision: draftRevision(draft) };
}
