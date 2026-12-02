// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use server";

import { ControlApiError } from "~/lib/control-api";

import { type AgentUpdateInput, conflictFromDetails, draftRevision, toAgentRecord, toDraftSpec } from "../../agent-wire";
import { revalidateAgentPages } from "../../../../agents/[id]/_lib/server/revalidate-agent-pages";
import { readApiAgent, readApiAgentDraft, updateApiAgent, updateApiAgentDraft } from "../agent-api";
import { refusalOf } from "../agent-refusal";
import { listAllApiAgentReleases } from "../load-agent-releases";

/**
 * Saves the agent as the editor states it. An agent is two resources with two locks: its record (name, description,
 * category; UpdateAgent, built on `Agent.version`) and its working draft (UpdateAgentDraft, built on the revision of
 * the draft). A save writes the one the person edited, or both. An agent that has moved past what the page showed
 * comes back in the conflict shape the dialog of the editor reads, with nothing stored, unless the save is forced;
 * the locks of the API stand behind that check. A save that changes nothing stores nothing.
 */
export async function updateAgentAction(account: string, input: AgentUpdateInput, forceSave = false) {
  const conflict = (current: { version: number; updateTime?: string }, attemptedVersion: number, message: string) => ({
    conflict: true as const,
    currentData: { version: current.version, updated_at: current.updateTime ?? "", updated_by: "", updatedByName: "another member" },
    attemptedVersion,
    message,
  });

  try {
    const [stored, storedDraft] = await Promise.all([readApiAgent(account, input.agent_id), readApiAgentDraft(account, input.agent_id)]);
    if (!forceSave) {
      // Nothing is written when either part has moved on: the record is not renamed while the draft is refused.
      if (input.changes.draft && draftRevision(storedDraft) !== input.draft_revision) {
        return conflict(stored, input.agent_record_version, "The working draft of the agent was changed in the meantime.");
      }
      if (input.changes.record && stored.version !== input.agent_record_version) {
        return conflict(stored, input.agent_record_version, "The agent was changed in the meantime.");
      }
    }

    if (input.changes.record) {
      await updateApiAgent(account, input.agent_id, toAgentRecord(input), forceSave ? { force: true } : { expectedVersion: input.agent_record_version });
    }
    let draft = storedDraft;
    if (input.changes.draft) {
      draft = await updateApiAgentDraft(account, input.agent_id, toDraftSpec(input, storedDraft.spec), input.draft_revision, forceSave);
    }
    // The version of the record moves with the draft, and the draft answers with its revision only.
    const [saved, releases] = await Promise.all([readApiAgent(account, input.agent_id), listAllApiAgentReleases(account, input.agent_id)]);
    revalidateAgentPages();
    return {
      success: true as const,
      data: {
        version: saved.version,
        draft_revision: draftRevision(draft),
        updated_at: saved.updateTime ?? "",
        agent_release_number: releases[0]?.number ?? 0,
        current_release_id: saved.currentReleaseId ?? null,
      },
    };
  } catch (error) {
    if (error instanceof ControlApiError && error.status === 409) {
      const moved = conflictFromDetails(error.details);
      if (moved) {
        const current = await readApiAgent(account, input.agent_id);
        return conflict(current, moved.attemptedVersion, error.message);
      }
    }
    const refusal = refusalOf(error);
    if (refusal) return refusal;
    throw error;
  }
}
