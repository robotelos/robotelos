// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use server";

import { revalidatePath } from "next/cache";

import pathsConfig, { createWorkspaceAccountPath } from "~/config/paths.config";

import { deleteApiSkill } from "./skill-api";
import { refusalOf } from "./skill-refusal";

/** `expectedVersion` is the version of the skill the list showed: a skill saved since is refused, not deleted. */
export async function deleteSkillAction(account: string, { id, expectedVersion }: { id: string; expectedVersion: number }) {
  if (!id) throw new Error("Missing skill id");
  try {
    await deleteApiSkill(account, id, { expectedVersion });
    revalidatePath(createWorkspaceAccountPath(pathsConfig.app.workspaceSkills, account), "page");
    return { success: true as const };
  } catch (error) {
    const refusal = refusalOf(error);
    if (refusal) return refusal;
    throw error;
  }
}
