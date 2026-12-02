// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use server";

import { revalidatePath } from "next/cache";

import type { z } from "zod";

import { refusalFromZodError } from "~/lib/action-refusal";

import pathsConfig, { createWorkspaceAccountPath } from "~/config/paths.config";
import { ControlApiError } from "~/lib/control-api";

import { conflictFromDetails } from "../../../prompts/_lib/prompt-wire";
import { getApiPrompt, updateApiPrompt } from "../../../prompts/_lib/server/prompt-api";
import { refusalOf } from "../../../prompts/_lib/server/prompt-refusal";
import { toPersonalitySpec } from "../personality-wire";
import { WritePersonalitySchema } from "../schema/write-personality.schema";

/** Saves the personality on the version the form was built on; a personality that moved on comes back as a conflict. */
export async function updatePersonalityAction(account: string, id: string, params: z.input<typeof WritePersonalitySchema>, forceSave: boolean = false) {
  const parsed = WritePersonalitySchema.safeParse(params);
  if (!parsed.success) return refusalFromZodError(parsed.error);
  const data = parsed.data;
  if (!data.version) throw new Error("Missing personality version");
  try {
    const { prompt } = await updateApiPrompt(account, id, toPersonalitySpec(data), data.version, forceSave);
    revalidatePath(createWorkspaceAccountPath(pathsConfig.app.workspacePersonalities, account), "page");
    revalidatePath(createWorkspaceAccountPath(pathsConfig.app.workspacePersonality.replace(":id", id), account), "page");
    return { success: true as const, data: { version: prompt.version, updated_at: prompt.updatedAt ?? "", updated_by: null } };
  } catch (error) {
    if (error instanceof ControlApiError && error.status === 409) {
      const conflict = conflictFromDetails(error.details);
      if (conflict) {
        const current = await getApiPrompt(account, id);
        return {
          conflict: true as const,
          currentData: { version: conflict.currentVersion, updated_at: current.updatedAt ?? "", updated_by: "", updatedByName: "another member" },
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
