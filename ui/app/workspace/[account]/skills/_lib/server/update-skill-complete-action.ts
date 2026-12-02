// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use server";

import { revalidatePath } from "next/cache";

import { z, ZodError } from "zod";

import { refusalFromZodError } from "~/lib/action-refusal";

import pathsConfig, { createWorkspaceAccountPath } from "~/config/paths.config";
import { ControlApiError } from "~/lib/control-api";

import { conflictFromDetails, toSkillSpec } from "../skill-wire";
import { getApiSkill, updateApiSkill } from "./skill-api";
import { refusalOf } from "./skill-refusal";

const UpdateSkillCompleteSchema = z.object({
  skill_id: z.string(),
  name: z.string().min(1, "Skill name is required"),
  description: z.string().min(1, "Description is required"),
  version: z.number(),
  instructions: z.string().min(1, "Instructions are required"),
  modality: z.enum(["text", "voice", "both"]),
  channels: z.array(z.string()).min(1, "At least one channel is required"),
  examples: z.array(z.string()).min(5, "At least 5 examples are required"),
  tool_ids: z.array(z.string()).optional(),
  features: z
    .object({
      contextDependency: z
        .object({
          requiredPaths: z.array(z.string()).prefault([]),
          optionalPaths: z.array(z.string()).prefault([]),
        })
        .optional(),
      labels: z.record(z.string(), z.string()).optional(),
    })
    .optional()
    .prefault({}),
});

/**
 * Saves the skill as the form states it. The update names the version the form was built on; a skill that has
 * moved on comes back in the conflict shape the dialog of the editor reads, unless the save is forced.
 */
export async function updateSkillCompleteAction(account: string, params: z.input<typeof UpdateSkillCompleteSchema>, forceSave = false) {
  let data: z.output<typeof UpdateSkillCompleteSchema>;
  try {
    data = UpdateSkillCompleteSchema.parse(params);
  } catch (error) {
    if (error instanceof ZodError) return refusalFromZodError(error);
    throw error;
  }
  try {
    const saved = await updateApiSkill(account, data.skill_id, toSkillSpec({ ...data, toolIds: data.tool_ids }), data.version, forceSave);
    revalidatePath(createWorkspaceAccountPath(pathsConfig.app.workspaceSkills, account), "page");
    revalidatePath(createWorkspaceAccountPath(pathsConfig.app.workspaceSkill.replace(":id", data.skill_id), account), "page");
    return { success: true as const, skillVersionId: saved.versionId, versionNumber: saved.version };
  } catch (error) {
    if (error instanceof ControlApiError && error.status === 409) {
      const conflict = conflictFromDetails(error.details);
      if (conflict) {
        const current = await getApiSkill(account, data.skill_id);
        return {
          conflict: true as const,
          currentData: {
            version: conflict.currentVersion,
            updated_at: current.updatedAt ?? "",
            updated_by: "",
            updatedByName: "another member",
          },
          attemptedVersion: conflict.attemptedVersion,
          message: error.message,
        };
      }
    }
    const refusal = refusalOf(error);
    if (refusal) return refusal;
    throw error;
  }
}
