// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use server";

import { revalidatePath } from "next/cache";

import { ZodError, type z } from "zod";

import { refusalFromZodError } from "~/lib/action-refusal";

import pathsConfig, { createWorkspaceAccountPath } from "~/config/paths.config";
import { ControlApiError } from "~/lib/control-api";

import { conflictFromDetails, toPromptSpec } from "../prompt-wire";
import { WritePromptSchema } from "../schema/write-prompt.schema";
import {
  createApiPrompt,
  deleteApiPrompt,
  getApiPrompt,
  updateApiPrompt,
} from "./prompt-api";
import { refusalOf } from "./prompt-refusal";

// The server actions of the prompt pages, with the names and results the prompt pages expect. Each is one
// call of the Control API, in the account of the page's URL. What the user can act on (a broken contract, a
// taken name, a role without the right) is returned as data; a stale version comes back in the
// conflict shape, which the editor's conflict dialog reads.

const refreshLists = (account: string, id?: string) => {
  revalidatePath(createWorkspaceAccountPath(pathsConfig.app.workspacePrompts, account), "page");
  if (id) revalidatePath(createWorkspaceAccountPath(pathsConfig.app.workspacePrompt.replace(":id", id), account), "page");
};

function parse(params: z.input<typeof WritePromptSchema>) {
  try {
    return { data: WritePromptSchema.parse(params) };
  } catch (error) {
    if (error instanceof ZodError) return { refusal: refusalFromZodError(error) };
    throw error;
  }
}

export async function createPromptAction(account: string, params: z.input<typeof WritePromptSchema>) {
  const parsed = parse(params);
  if (parsed.refusal) return parsed.refusal;
  try {
    const { prompt, warnings } = await createApiPrompt(account, toPromptSpec(parsed.data));
    refreshLists(account);
    return { success: true as const, promptId: prompt.id, versionId: prompt.versionId, warnings };
  } catch (error) {
    const refusal = refusalOf(error);
    if (refusal) return refusal;
    throw error;
  }
}

export async function updatePromptAction(
  account: string,
  id: string,
  params: z.input<typeof WritePromptSchema>,
  forceSave: boolean = false,
) {
  const parsed = parse(params);
  if (parsed.refusal) return parsed.refusal;
  const data = parsed.data;
  if (!data.version) throw new Error("Missing prompt version");

  // A scope that is not stated keeps the stored one; the schema's default must not move the prompt to the team.
  const scopeStated = params != null && typeof params === "object" && (params as { scope?: unknown }).scope !== undefined;
  const spec = toPromptSpec(data);
  if (!scopeStated) spec.scope = "";

  try {
    const { prompt, warnings } = await updateApiPrompt(account, id, spec, data.version, forceSave);
    refreshLists(account, id);
    return {
      success: true as const,
      versionId: prompt.versionId,
      warnings,
      data: { version: prompt.version, updated_at: prompt.updatedAt ?? "", updated_by: null },
    };
  } catch (error) {
    if (error instanceof ControlApiError && error.status === 409) {
      const conflict = conflictFromDetails(error.details);
      if (conflict) {
        const current = await getApiPrompt(account, id);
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

/** `expectedVersion` is the version of the prompt the list showed: a prompt saved since is refused, not deleted. */
export async function deletePromptAction(account: string, id: string, expectedVersion: number) {
  try {
    await deleteApiPrompt(account, id, { expectedVersion });
    refreshLists(account);
    return { success: true as const };
  } catch (error) {
    const refusal = refusalOf(error);
    if (refusal) return refusal;
    throw error;
  }
}
