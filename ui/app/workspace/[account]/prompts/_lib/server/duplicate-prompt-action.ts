// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use server";

import { revalidatePath } from "next/cache";

import pathsConfig, { createWorkspaceAccountPath } from "~/config/paths.config";

import { duplicateApiPrompt } from "./prompt-api";
import { refusalOf } from "./prompt-refusal";

export async function duplicatePromptAction(account: string, id: string) {
  try {
    await duplicateApiPrompt(account, id);
    revalidatePath(createWorkspaceAccountPath(pathsConfig.app.workspacePrompts, account), "page");
    return { success: true as const };
  } catch (error) {
    const refusal = refusalOf(error);
    if (refusal) return refusal;
    throw error;
  }
}
