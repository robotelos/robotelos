// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use server";

import { revalidateAgentPages } from "../../../../agents/[id]/_lib/server/revalidate-agent-pages";
import { createApiAgentRelease, readApiAgentDraft } from "../agent-api";
import { refusalOf } from "../agent-refusal";

/**
 * "Create release": freezes the working draft into the next immutable release. The API answers a draft that holds
 * nothing new with the latest release and stores nothing; the page says so, and does not announce a release that was
 * already there (someone else released the draft while the page still offered the button). The draft is frozen at the
 * revision the page showed, so a change saved meanwhile is not released unseen. A refusal is returned as data (a
 * thrown message is masked in production builds), not as a fault.
 */
export async function createReleaseFromWorkingDraftAction(account: string, input: { agentId: string; draftRevision: number }) {
  try {
    const draft = await readApiAgentDraft(account, input.agentId);
    if (!draft.changedSinceVersion) {
      revalidateAgentPages();
      return { success: false as const, code: "nothing_to_release", message: "There is nothing new to release." };
    }
    const release = await createApiAgentRelease(account, input.agentId, input.draftRevision);
    revalidateAgentPages();
    return { success: true as const, releaseNumber: release.number };
  } catch (error) {
    const refusal = refusalOf(error);
    if (refusal) return { success: false as const, code: refusal.code, message: refusal.message };
    throw error;
  }
}
