// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use server";

import { revalidatePath } from "next/cache";

import { type z, ZodError } from "zod";

import { refusalFromZodError } from "~/lib/action-refusal";

import pathsConfig, { createWorkspaceAccountPath } from "~/config/paths.config";

import { skillSchema } from "../schema/write-skill.schema";
import { toSkillSpec } from "../skill-wire";
import { createApiSkill } from "./skill-api";
import { refusalOf } from "./skill-refusal";

export async function addSkillAction(account: string, params: z.infer<typeof skillSchema>) {
  let skill: z.infer<typeof skillSchema>;
  try {
    skill = skillSchema.parse(params);
  } catch (error) {
    if (error instanceof ZodError) return refusalFromZodError(error);
    throw error;
  }
  try {
    const created = await createApiSkill(account, toSkillSpec(skill));
    revalidatePath(createWorkspaceAccountPath(pathsConfig.app.workspaceSkills, account), "page");
    return { skill: { id: created.id }, version: { id: created.versionId }, skillVersionId: created.versionId };
  } catch (error) {
    const refusal = refusalOf(error);
    if (refusal) return refusal;
    throw error;
  }
}
