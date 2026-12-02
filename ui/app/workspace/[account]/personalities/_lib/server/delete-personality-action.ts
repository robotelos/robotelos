// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use server";

import { revalidatePath } from "next/cache";

import pathsConfig, { createWorkspaceAccountPath } from "~/config/paths.config";

import { deleteApiPrompt } from "../../../prompts/_lib/server/prompt-api";
import { refusalOf } from "../../../prompts/_lib/server/prompt-refusal";

/** Deletes the personality. One that an agent pins is refused (FAILED_PRECONDITION) and the refusal is returned. */
export async function deletePersonalityAction(account: string, id: string, expectedVersion: number) {
  try {
    await deleteApiPrompt(account, id, { expectedVersion });
    revalidatePath(createWorkspaceAccountPath(pathsConfig.app.workspacePersonalities, account), "page");
    return { success: true as const };
  } catch (error) {
    const refusal = refusalOf(error);
    if (refusal) return refusal;
    throw error;
  }
}
