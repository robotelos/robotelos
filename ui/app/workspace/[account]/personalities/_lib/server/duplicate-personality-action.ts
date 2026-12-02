// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use server";

import { revalidatePath } from "next/cache";

import pathsConfig, { createWorkspaceAccountPath } from "~/config/paths.config";

import { duplicateApiPrompt } from "../../../prompts/_lib/server/prompt-api";
import { refusalOf } from "../../../prompts/_lib/server/prompt-refusal";

export async function duplicatePersonalityAction(account: string, id: string) {
  try {
    const copy = await duplicateApiPrompt(account, id);
    revalidatePath(createWorkspaceAccountPath(pathsConfig.app.workspacePersonalities, account), "page");
    return { success: true as const, promptId: copy.id };
  } catch (error) {
    const refusal = refusalOf(error);
    if (refusal) return refusal;
    throw error;
  }
}
