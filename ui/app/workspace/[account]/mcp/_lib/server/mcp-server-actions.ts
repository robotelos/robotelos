// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use server";

import { revalidatePath } from "next/cache";

import { ZodError } from "zod";

import { refusalFromZodError } from "~/lib/action-refusal";

import pathsConfig, { createWorkspaceAccountPath } from "~/config/paths.config";
import { ControlApiError } from "~/lib/control-api";

import { conflictFromDetails } from "../../../skills/_lib/skill-wire";
import { CreateMcpConnectionSchema } from "../schema/mcp-connection.schema";
import { UpdateMcpServerSchema } from "../schema/mcp-server.schema";
import { primaryBinding, toBindingCredential, toBindingSpec, toServerSpec } from "../mcp-wire";
import {
  archiveApiMcpServer,
  checkApiMcpServerHealth,
  createApiMcpServer,
  deleteApiMcpServer,
  getApiMcpServer,
  listApiMcpBindings,
  setApiMcpBindingCredential,
  syncApiMcpServerTools,
  unarchiveApiMcpServer,
  updateApiMcpBinding,
  updateApiMcpServer,
} from "./mcp-api";
import { refusalOf } from "./mcp-refusal";

// Every action takes the account first (the account of the page URL) and returns what the user can act on as
// data: a thrown message is replaced by an opaque digest in production builds. Faults are rethrown.

const refreshLists = (account: string) => revalidatePath(createWorkspaceAccountPath(pathsConfig.app.workspaceMcp, account), "page");

/** The outcome of the tool discovery that follows a create: the server exists either way. */
export type McpSyncReport = { ok: true; toolCount: number } | { ok: false; message: string };

async function syncReport(account: string, id: string, environment: string): Promise<McpSyncReport> {
  try {
    return { ok: true, toolCount: (await syncApiMcpServerTools(account, id, environment)).length };
  } catch (error) {
    const refusal = refusalOf(error);
    if (refusal) return { ok: false, message: refusal.message };
    throw error;
  }
}

/**
 * Creates the server with its first binding (the address, for every environment), stores the credential the form
 * held at the binding's reference, and asks the server for its tools.
 */
export async function createMcpServerAction(account: string, params: unknown) {
  let data;
  try {
    data = CreateMcpConnectionSchema.parse(params);
  } catch (error) {
    if (error instanceof ZodError) return refusalFromZodError(error);
    throw error;
  }
  try {
    const first = toBindingSpec(data);
    const created = await createApiMcpServer(account, toServerSpec(data), first);
    const binding = primaryBinding(await listApiMcpBindings(account, created.id)) ?? { id: "", environment: first.environment };
    const credential = toBindingCredential(data);
    if (credential !== undefined && binding.id) await setApiMcpBindingCredential(account, binding, credential);
    // The tools are discovered through the binding just created: the default environment has none unless it is for all.
    const sync = await syncReport(account, created.id, binding.environment === "all" ? "" : binding.environment);
    refreshLists(account);
    return { server: { id: created.id }, sync };
  } catch (error) {
    const refusal = refusalOf(error);
    if (refusal) return refusal;
    throw error;
  }
}

/**
 * Saves the server as the form states it. The update names the version the form was built on; a server that
 * has moved on comes back in the conflict shape the dialog of the editor reads, unless the save is forced. Only
 * then is the address of the binding changed, when it differs, and the credential the form held stored. The
 * binding is the one the page showed (`environment`).
 */
export async function updateMcpServerAction(account: string, id: string, params: unknown, version: number, forceSave = false, environment = "all") {
  let data;
  try {
    data = UpdateMcpServerSchema.parse(params);
  } catch (error) {
    if (error instanceof ZodError) return refusalFromZodError(error);
    throw error;
  }
  try {
    const saved = await updateApiMcpServer(account, id, toServerSpec(data), version, forceSave);
    const bindings = await listApiMcpBindings(account, id);
    const binding = bindings.find((candidate) => candidate.environment === environment) ?? primaryBinding(bindings);
    if (binding) {
      const url = data.url.trim();
      const credential = toBindingCredential(data);
      if (url !== "" && url !== binding.url) {
        const updated = await updateApiMcpBinding(account, id, binding.environment, url, { expectedVersion: binding.version });
        binding.secretRef = updated.secretRef ?? binding.secretRef;
      }
      if (credential !== undefined) await setApiMcpBindingCredential(account, binding, credential);
    }
    refreshLists(account);
    revalidatePath(createWorkspaceAccountPath(pathsConfig.app.workspaceMcpServer.replace(":id", id), account), "page");
    return { success: true as const, version: saved.version };
  } catch (error) {
    if (error instanceof ControlApiError && error.status === 409) {
      const conflict = conflictFromDetails(error.details);
      if (conflict) {
        const current = await getApiMcpServer(account, id);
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

/**
 * Deletes the server with its tools and bindings. `expectedVersion` is the version the list showed. A server a skill
 * version uses is refused (code in_use): archive it instead.
 */
export async function deleteMcpServerAction(account: string, id: string, expectedVersion: number) {
  try {
    await deleteApiMcpServer(account, id, { expectedVersion });
    refreshLists(account);
    return { success: true as const };
  } catch (error) {
    const refusal = refusalOf(error);
    if (refusal) return refusal;
    throw error;
  }
}

/** "Disconnect": the server is hidden and not called; its versions and the skills that use its tools stay. */
export async function archiveMcpServerAction(account: string, id: string, expectedVersion: number) {
  try {
    await archiveApiMcpServer(account, id, { expectedVersion });
    refreshLists(account);
    return { success: true as const };
  } catch (error) {
    const refusal = refusalOf(error);
    if (refusal) return refusal;
    throw error;
  }
}

export async function unarchiveMcpServerAction(account: string, id: string, expectedVersion: number) {
  try {
    await unarchiveApiMcpServer(account, id, { expectedVersion });
    refreshLists(account);
    return { success: true as const };
  } catch (error) {
    const refusal = refusalOf(error);
    if (refusal) return refusal;
    throw error;
  }
}

/** `environment` is the one of the row's binding: "" for the default binding (see environmentOf). */
export async function syncMcpServerToolsAction(account: string, id: string, environment = "") {
  try {
    const tools = await syncApiMcpServerTools(account, id, environment);
    refreshLists(account);
    return { success: true as const, toolCount: tools.length };
  } catch (error) {
    const refusal = refusalOf(error);
    if (refusal) return refusal;
    throw error;
  }
}

/** The health is the binding's: the result is the status the check recorded on it. */
export async function checkMcpServerHealthAction(account: string, id: string, environment = "") {
  try {
    const binding = await checkApiMcpServerHealth(account, id, environment);
    refreshLists(account);
    return { success: true as const, status: binding.status ?? "unknown", healthPercentage: binding.healthPercentage ?? null };
  } catch (error) {
    const refusal = refusalOf(error);
    if (refusal) return refusal;
    throw error;
  }
}

