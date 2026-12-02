// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use server";

import { revalidatePath } from "next/cache";

import type { z } from "zod";

import { refusalFromZodError } from "~/lib/action-refusal";

import pathsConfig, { createWorkspaceAccountPath } from "~/config/paths.config";

import { createApiPrompt } from "../../../prompts/_lib/server/prompt-api";
import { refusalOf } from "../../../prompts/_lib/server/prompt-refusal";
import { toPersonalitySpec } from "../personality-wire";
import { WritePersonalitySchema } from "../schema/write-personality.schema";

// The actions of the personality pages. A refusal (a taken name, a role without the right) is returned as data: a
// thrown message is masked in production builds.

export async function addPersonalityAction(account: string, params: z.input<typeof WritePersonalitySchema>) {
  const parsed = WritePersonalitySchema.safeParse(params);
  if (!parsed.success) return refusalFromZodError(parsed.error);
  try {
    const { prompt } = await createApiPrompt(account, toPersonalitySpec(parsed.data));
    revalidatePath(createWorkspaceAccountPath(pathsConfig.app.workspacePersonalities, account), "page");
    return { success: true as const, promptId: prompt.id, versionId: prompt.versionId };
  } catch (error) {
    const refusal = refusalOf(error);
    if (refusal) return refusal;
    throw error;
  }
}
