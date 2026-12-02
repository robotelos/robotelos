// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use server";

import { revalidatePath } from "next/cache";

import pathsConfig, { createWorkspaceAccountPath } from "~/config/paths.config";

import { duplicateApiSkill } from "./skill-api";
import { refusalOf } from "./skill-refusal";

export async function duplicateSkillAction(account: string, id: string) {
  try {
    await duplicateApiSkill(account, id);
    revalidatePath(createWorkspaceAccountPath(pathsConfig.app.workspaceSkills, account), "page");
    return { success: true as const };
  } catch (error) {
    const refusal = refusalOf(error);
    if (refusal) return refusal;
    throw error;
  }
}
