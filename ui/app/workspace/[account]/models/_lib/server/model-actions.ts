// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use server";

import { ZodError } from "zod";

import { ControlApiError } from "~/lib/control-api";
import { isFailedPrecondition } from "~/lib/refusal-code";

import { WriteAiModelSchema } from "../schema/ai-model.schema";
import { toModelCredential, toModelSpec } from "../model-wire";
import { conflictFromDetails } from "../../../prompts/_lib/prompt-wire";
import {
  createApiModel,
  deleteApiModel,
  setApiModelArchived,
  setApiModelCredential,
  updateApiModel,
} from "./model-api";

// The server actions of the model pages, with the names and results the model pages expect. Each is
// one call of the Control API. Discovering, importing and validating models need the platform to call
// the provider, which the Go side does not do yet: they refuse with a clear message.

/**
 * What a save returns. The reason a save was refused is returned as data: a thrown message is replaced by an
 * opaque digest in production builds, and the user would only be told that something failed. A refusal because
 * the model moved on since the page loaded carries `conflict`: the page offers to save over it (force).
 */
type Saved = { pricingWarning?: string; error?: string; conflict?: { currentVersion: number } };

async function save(run: () => Promise<unknown>): Promise<Saved> {
  try {
    await run();
    return {};
  } catch (error) {
    if (error instanceof ControlApiError) {
      const conflict = conflictFromDetails(error.details);
      return conflict ? { error: error.message, conflict: { currentVersion: conflict.currentVersion } } : { error: error.message };
    }
    if (error instanceof ZodError) return { error: `The model is not valid: ${error.issues.map((issue) => issue.message).join("; ")}` };
    throw error;
  }
}

/** The model is created first, then its credential goes to the intake; a model without one says so on its page. */
export async function addModelAction(accountId: string, input: unknown): Promise<Saved> {
  return save(async () => {
    const data = WriteAiModelSchema.parse(input);
    const model = await createApiModel(accountId, toModelSpec(data));
    const credential = toModelCredential(data);
    if (credential !== undefined) await setApiModelCredential(accountId, model, credential);
  });
}

/**
 * `expectedVersion` is the version the page was loaded at; `force` saves over a newer one the user has been shown.
 * A credential typed into the form replaces the stored one; an empty field keeps it.
 */
export async function updateModelAction(accountId: string, id: string, input: unknown, expectedVersion: number, force = false): Promise<Saved> {
  return save(async () => {
    const data = WriteAiModelSchema.parse(input);
    const model = await updateApiModel(accountId, id, toModelSpec(data), force ? { force: true } : { expectedVersion });
    const credential = toModelCredential(data);
    if (credential !== undefined) await setApiModelCredential(accountId, model, credential);
  });
}

export async function deleteModelAction(
  accountId: string,
  id: string,
  expectedVersion: number,
): Promise<{ success: true } | { success: false; reason?: "in_use_by_agents"; message: string }> {
  try {
    await deleteApiModel(accountId, id, { expectedVersion });
    return { success: true };
  } catch (error) {
    // Returned as data: a thrown message is replaced by an opaque digest in production builds. A model that an
    // agent release pins is FAILED_PRECONDITION (HTTP 400): the page offers to archive it instead.
    if (error instanceof ControlApiError && isFailedPrecondition(error)) return { success: false, reason: "in_use_by_agents", message: "An agent release uses this model; archive it instead of deleting it." };
    return { success: false, message: error instanceof ControlApiError ? error.message : "Failed to delete the model." };
  }
}

/** Archive and restore return the reason as data too: the list shows it, and a stale row asks for a reload. */
export async function archiveModelAction(accountId: string, id: string, expectedVersion: number): Promise<{ error?: string }> {
  return setArchived(accountId, id, true, expectedVersion);
}

export async function unarchiveModelAction(accountId: string, id: string, expectedVersion: number): Promise<{ error?: string }> {
  return setArchived(accountId, id, false, expectedVersion);
}

async function setArchived(accountId: string, id: string, archived: boolean, expectedVersion: number): Promise<{ error?: string }> {
  try {
    await setApiModelArchived(accountId, id, archived, { expectedVersion });
    return {};
  } catch (error) {
    if (error instanceof ControlApiError) return { error: error.message };
    throw error;
  }
}

const notYet = (what: string) => new Error(`${what} is not available yet: the platform does not call model providers.`);

export async function discoverModelsAction(): Promise<
  Array<{ id: string; name?: string; provider?: string; model_id?: string; isImported?: boolean }>
> {
  throw notYet("Discovering models");
}

export async function importModelAction(_model: { name: string; provider: string; model_id: string }): Promise<void> {
  throw notYet("Importing models");
}

type Validation = { status: "valid" | "invalid" | "blocked" | "unknown" | "pending"; warning?: string | null; error?: string | null };

export async function validateModelAction(_id: string): Promise<{ result: Validation }> {
  throw notYet("Validating a model");
}

export async function validateModelsAction(): Promise<{ results: Validation[] }> {
  throw notYet("Validating models");
}
